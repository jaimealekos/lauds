package edicion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
)

func TestComponerMapaA_B_B_C(t *testing.T) {
	a := filepath.Join("m", "A")
	b := filepath.Join("m", "B")
	c := filepath.Join("m", "C")
	p1 := &pendiente{Mapa: map[string]string{a: b}}
	p2 := &pendiente{Mapa: map[string]string{b: c}}

	mapa := componerMapa([]*pendiente{p1, p2})
	if mapa[a] != c {
		t.Errorf("A→B y B→C dejan A→%s, no A→%s", mapa[a], c)
	}
	if mapa[b] != c {
		t.Errorf("B tenía que quedar en C: %v", mapa)
	}
	if got := aplicarMapa(mapa, filepath.Join(a, "CD1", "01.flac")); got != filepath.Join(c, "CD1", "01.flac") {
		t.Errorf("la pista queda en %s", got)
	}
}

func TestComponerMapaA_B_B_A(t *testing.T) {
	a := filepath.Join("m", "A")
	b := filepath.Join("m", "B")
	mapa := componerMapa([]*pendiente{
		{Mapa: map[string]string{a: b}},
		{Mapa: map[string]string{b: a}},
	})
	if got := aplicarMapa(mapa, a); got != a {
		t.Errorf("A→B y B→A dejan A, no %s (%v)", got, mapa)
	}
}

func TestAplicarMapaPorPrefijoCompleto(t *testing.T) {
	base := filepath.Join("m", "Disco")
	destino := filepath.Join("m", "Nuevo")
	mapa := map[string]string{base: destino}
	if got := aplicarMapa(mapa, filepath.Join("m", "Disco 2", "01.flac")); got != filepath.Join("m", "Disco 2", "01.flac") {
		t.Errorf("«Disco 2» no está dentro de «Disco»: %s", got)
	}
	if got := aplicarMapa(mapa, filepath.Join(base, "CD1", "01.flac")); got != filepath.Join(destino, "CD1", "01.flac") {
		t.Errorf("la subcarpeta queda en %s", got)
	}
}

func TestCaminoRapidoConParesNoIdentidad(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	cuerpo, err := json.Marshal(map[string]any{"edicionCarpetas": []map[string]string{
		{"plex": "/srv/m", "local": ent.raiz},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ent.ajustes.Cambiar(cuerpo); err != nil {
		t.Fatalf("no se pudo guardar el par no identidad: %v", err)
	}
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: "/srv/m/ROCK/A2/01.flac", Titulo: "Uno"}}
	ent.plex.mu.Unlock()

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}), 202)
	if op.Estado != estadoListo || op.Reconstruido {
		t.Fatalf("la traducción /srv → local no confirmó por datos: %+v", op)
	}
	if !existe(nuevo) {
		t.Error("la carpeta no se movió")
	}
}

func TestCaminoRapidoEsperaAPlexUnPoco(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	pc.alPedirPistas(func(n int) {
		if n != 3 {
			return
		}
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	})

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}), 202)
	if op.Estado != estadoListo || op.Reconstruido {
		t.Fatalf("Plex tardó dos sondeos y tenía que confirmar por datos: %+v", op)
	}
	if len(ent.reindexadas) != 0 {
		t.Errorf("sin claves nuevas no se reconstruye: %v", ent.reindexadas)
	}
}

func TestCaminoLentoConservaLaFotoDeIdentidad(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	ident.foto.Discos[0].Estrellas = 8
	ident.foto.Listas = []identidad.FotoLista{{Clave: 9, Elementos: []identidad.ElementoLista{{ClavePista: 101, IDElemento: 3}}}}
	ident.claves = map[int64]int64{101: 102}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 102, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}), 202)
	if op.Estado != estadoListo || !op.Reconstruido {
		t.Fatalf("una clave nueva obliga al camino lento: %+v", op)
	}
	if len(ident.fotosReasignar) != 1 {
		t.Fatalf("no se pasó la foto a reasignar: %v", ident.fotosReasignar)
	}
	foto := ident.fotosReasignar[0]
	if len(foto.Discos) != 1 || foto.Discos[0].Estrellas != 8 || len(foto.Listas) != 1 {
		t.Errorf("la foto perdió estrellas o listas: %+v", foto)
	}
	if len(ident.reasignaciones) != 1 || ident.reasignaciones[0][carpeta] != filepath.Dir(nuevo) {
		t.Errorf("reasignaciones %v", ident.reasignaciones)
	}
}

func TestSeAgotaElPlazoYPasaAlCaminoLento(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	ent.rutas.plazoConfirmar = 5 * time.Millisecond

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}), 202)
	if op.Estado != estadoListo || !op.Reconstruido {
		t.Fatalf("el plazo agotado tenía que pasar al camino lento: %+v", op)
	}
	if len(ent.reindexadas) != 1 {
		t.Errorf("el camino lento reconstruye: %v", ent.reindexadas)
	}
	if !existe(nuevo) {
		t.Error("la carpeta no se movió")
	}
}

func TestMoverDosVecesAntesDeConfirmar(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	viejo, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	a2 := filepath.Dir(nuevo)
	a3 := filepath.Join(filepath.Dir(carpeta), "A3")
	final := filepath.Join(a3, "01.flac")
	canal := make(chan struct{})
	pc.bloquear(canal)

	primera := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}).esperarEstado(t, 202)
	idPrimera := primera["operacion"].(string)
	esperarHasta(t, "la primera asentando", func() bool { return ent.operacion(idPrimera).Estado == estadoAsentando })
	ident.mu.Lock()
	copia := *ident.foto
	copia.Pistas = append([]identidad.FotoPista{}, ident.foto.Pistas...)
	copia.Pistas[0].Fichero = nuevo
	ident.foto = &copia
	ident.mu.Unlock()
	segunda := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a2, "nombre": "A3"}).esperarEstado(t, 202)
	idSegunda := segunda["operacion"].(string)
	esperarHasta(t, "la segunda asentando", func() bool { return ent.operacion(idSegunda).Estado == estadoAsentando })

	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: final, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	close(canal)
	esperarHasta(t, "las dos listas", func() bool {
		return ent.operacion(idPrimera).Estado == estadoListo && ent.operacion(idSegunda).Estado == estadoListo
	})
	if existe(viejo) || existe(nuevo) || !existe(final) {
		t.Error("tenía que quedar solo la carpeta A3")
	}
	if op := ent.operacion(idPrimera); op.Mapa[carpeta] != a2 {
		t.Errorf("primer mapa %v", op.Mapa)
	}
	if op := ent.operacion(idSegunda); op.Mapa[a2] != a3 {
		t.Errorf("segundo mapa %v", op.Mapa)
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) < 2 {
		t.Errorf("faltan cambios de capa: %+v", capa.apuntados)
	} else if capa.apuntados[0].De != carpeta || capa.apuntados[0].A != a2 ||
		capa.apuntados[1].De != a2 || capa.apuntados[1].A != a3 {
		t.Errorf("la capa tiene que guardar los cambios originales: %+v", capa.apuntados)
	}
	if len(capa.confirmados) == 0 {
		t.Error("no se confirmó ningún lote")
	}
}

func TestMoverYDeshacerAntesDeConfirmar(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	viejo, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	pc.caer(errors.New("Plex no contesta"))

	primera := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}).esperarEstado(t, 202)
	idPrimera := primera["operacion"].(string)
	esperarHasta(t, "la primera asentando", func() bool { return ent.operacion(idPrimera).Estado == estadoAsentando })

	deshecha := ent.deshacerPeticion(idPrimera).esperarEstado(t, 202)
	idDeshecha := deshecha["operacion"].(string)
	esperarHasta(t, "el deshacer asentando", func() bool { return ent.operacion(idDeshecha).Estado == estadoAsentando })
	if !existe(viejo) || existe(nuevo) {
		t.Fatal("el deshacer tenía que devolver la carpeta")
	}

	pc.caer(nil)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: viejo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	esperarHasta(t, "las dos listas", func() bool {
		return ent.operacion(idPrimera).Estado == estadoListo && ent.operacion(idDeshecha).Estado == estadoListo
	})
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) < 2 {
		t.Errorf("faltan los dos cambios de capa: %+v", capa.apuntados)
	}
}

func TestMoverEntreSeccionesUsaElFlujoDeHoy(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	otra, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cuerpo, _ := json.Marshal(map[string]any{"edicionCarpetas": []map[string]string{
		{"plex": ent.raiz, "local": ent.raiz},
		{"plex": otra, "local": otra},
	}})
	if _, err := ent.ajustes.Cambiar(cuerpo); err != nil {
		t.Fatal(err)
	}
	ent.plex.secciones = []plexed.Seccion{
		{ID: 1, Titulo: "Uno", Ubicaciones: []string{ent.raiz}},
		{ID: 2, Titulo: "Dos", Ubicaciones: []string{otra}},
	}
	origen := filepath.Join(ent.raiz, "ROCK", "A")
	destino := filepath.Join(otra, "DEST")
	for _, d := range []string{origen, destino} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(origen, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{origen}, "destino": destino}), 202)
	if op.Estado != estadoListo || !op.Reconstruido {
		t.Fatalf("entre secciones va por el flujo de hoy: %+v", op)
	}
	if !existe(filepath.Join(destino, "A", "x.txt")) {
		t.Error("la carpeta no se movió")
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) != 0 || len(capa.confirmados) != 0 {
		t.Errorf("entre secciones no se usa la capa: %+v %+v", capa.apuntados, capa.confirmados)
	}
}

func TestEditarEsperaAQueLaColaEsteVacia(t *testing.T) {
	ent, _, _, pc := entornoCola(t)
	carpeta := ent.discoDePrueba()
	ident := ent.rutas.identidad.(*identidadCola)
	ident.foto = &identidad.Foto{
		Seccion: 1, Carpetas: []string{carpeta},
		Pistas: []identidad.FotoPista{{Clave: clavePista1, ClaveDisco: claveDisco, Fichero: filepath.Join(carpeta, "CD1", "01.flac")}},
		Discos: []identidad.FotoDisco{{Clave: claveDisco}},
	}
	canal := make(chan struct{})
	pc.bloquear(canal)

	renombrada := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "Otro"}).esperarEstado(t, 202)
	id := renombrada["operacion"].(string)
	esperarHasta(t, "la cola con el lote en marcha", func() bool { return ent.operacion(id).Estado == estadoAsentando })

	listo := make(chan respuesta, 1)
	go func() {
		listo <- ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	}()
	select {
	case <-listo:
		t.Fatal("la edición no puede adelantar al lote de la cola")
	case <-time.After(30 * time.Millisecond):
	}

	nueva := filepath.Join(filepath.Dir(carpeta), "Otro")
	ent.plex.mu.Lock()
	for i := range ent.plex.pistas[100] {
		rel, err := filepath.Rel(carpeta, ent.plex.pistas[100][i].Fichero)
		if err == nil {
			ent.plex.pistas[100][i].Fichero = filepath.Join(nueva, rel)
		}
	}
	ent.plex.mu.Unlock()
	close(canal)
	ent.terminada(<-listo, 202)
	if op := ent.operacion(id); op.Estado != estadoListo {
		t.Errorf("el lote tenía que acabar: %+v", op)
	}
}

func TestApagadoParaSinPerderLaCola(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	pc.caer(errors.New("Plex no contesta"))

	m := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}).esperarEstado(t, 202)
	esperarHasta(t, "la operación asentando", func() bool { return ent.operacion(m["operacion"].(string)).Estado == estadoAsentando })
	ent.rutas.Cerrar()
	if !existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Error("al apagar no se puede perder lo pendiente")
	}
	if !existe(nuevo) {
		t.Error("lo que ya estaba en el disco sigue ahí")
	}
}

func TestDeshacerDeRutaLlevaMapaYReconstruido(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	carpeta, _, _ := ent.carpetasDePrueba()
	viejo, nuevo := discoDeUnaPista(t, ent, ident, carpeta)
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}
	renombrada := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": carpeta, "nombre": "A2"}), 202)

	// El deshacer vuelve a mover el disco a su nombre original.
	ident.mu.Lock()
	copia := *ident.foto
	copia.Pistas = append([]identidad.FotoPista{}, ident.foto.Pistas...)
	copia.Pistas[0].Fichero = nuevo
	ident.foto = &copia
	ident.mu.Unlock()
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: viejo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}
	res := ent.deshacerPeticion(renombrada.ID)
	m := res.esperarEstado(t, 202)
	if _, ok := m["mapa"]; !ok {
		t.Errorf("la respuesta del deshacer no lleva mapa: %v", m)
	}
	if _, ok := m["reconstruido"]; !ok {
		t.Errorf("la respuesta del deshacer no lleva reconstruido: %v", m)
	}
	deshecha := ent.terminada(res, 202)
	if deshecha.Mapa[filepath.Dir(nuevo)] != carpeta {
		t.Errorf("mapa del deshacer %v", deshecha.Mapa)
	}
}

func TestMoverFicheroSuelto(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	origen := filepath.Join(ent.raiz, "ROCK", "suelto.flac")
	destino := filepath.Join(ent.raiz, "DEST")
	for _, d := range []string{filepath.Dir(origen), destino} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(origen, flacMinimo(), 0o644); err != nil {
		t.Fatal(err)
	}
	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{origen}, "destino": destino}), 202)
	if op.Estado != estadoListo {
		t.Fatalf("mover un fichero suelto falló: %+v", op)
	}
	if !existe(filepath.Join(destino, "suelto.flac")) || existe(origen) {
		t.Error("el fichero suelto no se movió")
	}
}

func hastaListoCola(t *testing.T, ent *entorno, id string) (Operacion, bool) {
	limite := time.Now().Add(1500 * time.Millisecond)
	var op Operacion
	for time.Now().Before(limite) {
		op = ent.operacion(id)
		if op.Estado == estadoListo {
			return op, true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return op, false
}

func renombrarCola(t *testing.T, ent *entorno, ruta, nombre string) string {
	m := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": ruta, "nombre": nombre}).esperarEstado(t, 202)
	return m["operacion"].(string)
}

func TestColaRevHuerfanoEnCapaAtascaLaCola(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	real := indice.Nuevo(plex.Nuevo("prueba"), filepath.Join(ent.datos, "idx"))
	srv := plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"}
	if err := real.ApuntarRutas(srv, 1, []indice.CambioRuta{{Operacion: "huerfana0000", De: filepath.Join(ent.raiz, "X"), A: filepath.Join(ent.raiz, "Y")}}); err != nil {
		t.Fatal(err)
	}
	ent.rutas.capa = real
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	if op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, a, "A2")); !ok {
		t.Fatalf("cola atascada por huerfano: estado=%s avisos=%v", op.Estado, op.Avisos)
	}
}

func TestColaRevDisco404VaAlCaminoLento(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pc.caer(fallo.Nuevo(404, "Ese elemento no existe en Plex"))
	if op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, a, "A2")); !ok {
		t.Fatalf("disco 404 tratado como Plex caido: estado=%s avisos=%v reasignaciones=%d", op.Estado, op.Avisos, len(ident.reasignaciones))
	}
}

func TestColaRevDosEsperandoDespiertanAmbas(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	canal := make(chan struct{})
	pc.bloquear(canal)
	renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "lote en marcha", func() bool {
		ent.rutas.cola.mu.Lock()
		defer ent.rutas.cola.mu.Unlock()
		return ent.rutas.cola.procesando
	})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx, c := context.WithTimeout(context.Background(), time.Second)
			defer c()
			errs[i] = ent.rutas.cola.esperarVacia(ctx)
		}(i)
	}
	time.Sleep(100 * time.Millisecond)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	close(canal)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("una escritura se queda esperando con la cola ya vacia: %v / %v", errs[0], errs[1])
	}
}

type identidadPausadaCola struct {
	*identidadCola
	pausa chan struct{}
}

func (i *identidadPausadaCola) Fotografiar(ctx context.Context, s plex.Servidor, se indice.Seccion, c []string) (identidad.Foto, error) {
	<-i.pausa
	return i.identidadCola.Fotografiar(ctx, s, se, c)
}

func TestColaRevEdicionAdelantaAlLoteSiLlegaDuranteElDisco(t *testing.T) {
	ent, _, _, pc := entornoCola(t)
	carpeta := ent.discoDePrueba()
	base := ent.rutas.identidad.(*identidadCola)
	base.foto = &identidad.Foto{
		Seccion: 1, Carpetas: []string{carpeta},
		Pistas: []identidad.FotoPista{{Clave: clavePista1, ClaveDisco: claveDisco, Fichero: filepath.Join(carpeta, "CD1", "01.flac")}},
		Discos: []identidad.FotoDisco{{Clave: claveDisco}},
	}
	pausada := &identidadPausadaCola{identidadCola: base, pausa: make(chan struct{})}
	ent.rutas.identidad = pausada
	canal := make(chan struct{})
	defer close(canal)
	pc.bloquear(canal)
	id := renombrarCola(t, ent, carpeta, "Otro")
	esperarHasta(t, "mover con el turno", func() bool { return ent.operacion(id).Estado == estadoDisco })
	listo := make(chan respuesta, 1)
	go func() {
		listo <- ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	}()
	time.Sleep(50 * time.Millisecond)
	close(pausada.pausa)
	esperarHasta(t, "renombrar asentando", func() bool { return ent.operacion(id).Estado == estadoAsentando })
	select {
	case res := <-listo:
		t.Fatalf("la edicion adelanto al lote (renombrar=%s): %d %s", ent.operacion(id).Estado, res.estado, res.cuerpo)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestColaRevComposicionOcupaRutaVieja(t *testing.T) {
	a, b, c := filepath.Join("m", "A"), filepath.Join("m", "B"), filepath.Join("m", "C")
	mapa := componerMapa([]*pendiente{{Mapa: map[string]string{a: b}}, {Mapa: map[string]string{c: a}}})
	if got := aplicarMapa(mapa, filepath.Join(c, "x.flac")); got != filepath.Join(a, "x.flac") {
		t.Errorf("A->B, C->A: una pista de C se espera en %s, debe ser A/x.flac (mapa %v)", got, mapa)
	}
}

type mitadCola struct {
	foto  identidad.Foto
	real  *identidad.Identidad
	caido plex.Servidor
}

func (m *mitadCola) Fotografiar(context.Context, plex.Servidor, indice.Seccion, []string) (identidad.Foto, error) {
	return m.foto, nil
}
func (m *mitadCola) Reasignar(ctx context.Context, _ plex.Servidor, foto identidad.Foto, mapa map[string]string) (identidad.Informe, error) {
	return m.real.Reasignar(ctx, m.caido, foto, mapa)
}

func TestColaRevReinicioConCadena(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.MachineID = "propia" })
	dirIdx := filepath.Join(ent.datos, "idx")
	ent.rutas.capa = indice.Nuevo(plex.Nuevo("prueba"), dirIdx)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	a2 := filepath.Dir(nuevo)
	pc.caer(errors.New("Plex no contesta"))
	id1 := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "primera", func() bool { return ent.operacion(id1).Estado == estadoAsentando })
	id2 := renombrarCola(t, ent, a2, "A3")
	esperarHasta(t, "segunda", func() bool { return ent.operacion(id2).Estado == estadoAsentando })
	ent.rutas.Cerrar()

	r, err := Nuevo(Dependencias{Sesiones: ent.sesiones, Ajustes: ent.ajustes.Leer, CarpetaDatos: ent.datos, Indice: indice.Nuevo(plex.Nuevo("prueba"), dirIdx)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Cerrar)
	op1, ok1 := r.ops.obtener(id1)
	op2, ok2 := r.ops.obtener(id2)
	capa, _ := os.ReadFile(filepath.Join(dirIdx, "edicion", "rutas-pendientes.json"))
	if !ok1 || op1.Estado == estadoFallo {
		t.Errorf("la primera de la cadena, que SI se hizo, queda %s %q (ok=%v); segunda %s (ok=%v)", op1.Estado, op1.Error, ok1, op2.Estado, ok2)
	}
	var f struct {
		Secciones []struct{ Cambios []indice.CambioRuta }
	}
	json.Unmarshal(capa, &f)
	if len(f.Secciones) != 1 || len(f.Secciones[0].Cambios) != 2 {
		t.Errorf("la capa perdio el eslabon A->A2 y la base sigue en A: %s", capa)
	}
}

func TestColaRevOrdenTrasReinicio(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	ids := []string{"a00000000001", "a00000000002", "a00000000003", "a00000000004", "a00000000005", "a00000000006", "a00000000007", "a00000000008"}
	for _, id := range ids {
		if err := ent.rutas.cola.anotar(&pendiente{ID: id, Tipo: tipoRenombrar, Mapa: map[string]string{filepath.Join(ent.raiz, "no"): a}}); err != nil {
			t.Fatal(err)
		}
	}
	otra := nuevaCola(ent.rutas)
	otra.cargarPendientes()
	otra.mu.Lock()
	defer otra.mu.Unlock()
	for i, p := range otra.esperando {
		if p.ID != ids[i] {
			var got []string
			for _, q := range otra.esperando {
				got = append(got, q.ID[10:])
			}
			t.Fatalf("orden perdido: %v", got)
		}
	}
}

func TestColaRevFotoDuplicada(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pc.caer(errors.New("Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "asentando", func() bool { return ent.operacion(id).Estado == estadoAsentando })
	datos, err := os.ReadFile(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes))
	if err != nil {
		t.Fatal(err)
	}
	var lista []pendiente
	if err := json.Unmarshal(datos, &lista); err != nil {
		t.Fatal(err)
	}
	if n := len(lista[0].Foto.Pistas); n != 1 {
		t.Fatalf("una pista fotografiada queda %d veces en la foto", n)
	}
}

type capaOrdenCola struct {
	*capaFalsa
	mu    sync.Mutex
	orden *[]string
	srv   []string
}

func (c *capaOrdenCola) ConfirmarRutas(s plex.Servidor, se int64, ops []string) error {
	c.mu.Lock()
	*c.orden = append(*c.orden, "confirmar")
	c.srv = append(c.srv, s.MachineID)
	c.mu.Unlock()
	return c.capaFalsa.ConfirmarRutas(s, se, ops)
}

func TestColaRevConfirmaAntesDeReconstruir(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	var orden []string
	co := &capaOrdenCola{capaFalsa: capa, orden: &orden}
	ent.rutas.capa = co
	ent.rutas.reconstruir = func(context.Context, plex.Servidor, indice.Seccion) error {
		co.mu.Lock()
		orden = append(orden, "reconstruir")
		co.mu.Unlock()
		return nil
	}
	ent.rutas.esperaReindexarRetraso = 30 * time.Millisecond
	ent.rutas.plazoConfirmar = 5 * time.Millisecond
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	renombrarCola(t, ent, a, "A2")
	ent.rutas.esperarFondo()
	co.mu.Lock()
	defer co.mu.Unlock()
	if len(orden) != 2 || orden[0] != "reconstruir" {
		t.Fatalf("orden %v: la construccion empieza tras confirmar", orden)
	}
}

type identPausaReasignarCola struct {
	*identidadCola
	entro, sigue chan struct{}
	una          sync.Once
}

func (i *identPausaReasignarCola) Reasignar(ctx context.Context, s plex.Servidor, f identidad.Foto, m map[string]string) (identidad.Informe, error) {
	i.una.Do(func() {
		close(i.entro)
		select {
		case <-i.sigue:
		case <-ctx.Done():
		}
	})
	return i.identidadCola.Reasignar(ctx, s, f, m)
}

type plexVaciarCola struct {
	*plexCola
	cola     *cola
	mu2      sync.Mutex
	conOtras []int
}

func (p *plexVaciarCola) VaciarPapelera(ctx context.Context, s plex.Servidor, se int64) error {
	p.cola.mu.Lock()
	n := len(p.cola.esperando)
	p.cola.mu.Unlock()
	p.mu2.Lock()
	p.conOtras = append(p.conOtras, n)
	p.mu2.Unlock()
	return p.plexCola.VaciarPapelera(ctx, s, se)
}

func TestColaRevPapeleraConOtraSinCasar(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, b, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.claves = map[int64]int64{101: 102}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 102, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}
	pv := &plexVaciarCola{plexCola: pc, cola: ent.rutas.cola}
	ent.rutas.plex = pv
	pausa := &identPausaReasignarCola{identidadCola: ident, entro: make(chan struct{}), sigue: make(chan struct{})}
	ent.rutas.identidad = pausa
	id1 := renombrarCola(t, ent, a, "A2")
	<-pausa.entro
	id2 := renombrarCola(t, ent, b, "B2")
	esperarHasta(t, "segunda asentando", func() bool { return ent.operacion(id2).Estado == estadoAsentando })
	close(pausa.sigue)
	esperarHasta(t, "las dos listas", func() bool {
		return ent.operacion(id1).Estado == estadoListo && ent.operacion(id2).Estado == estadoListo
	})
	pv.mu2.Lock()
	defer pv.mu2.Unlock()
	if len(pv.conOtras) != 1 || pv.conOtras[0] != 0 {
		t.Fatalf("debe vaciarse una sola vez y sin nada esperando: %v", pv.conOtras)
	}
}

func TestColaRevConflictoPasaPorHechoEnElDisco(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	if err := os.MkdirAll(filepath.Join(filepath.Dir(a), "A2"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"})
	if res.estado != 409 {
		op := ent.terminada(res, 202)
		t.Fatalf("nombre ocupado: HTTP %d y op.estado=%s error=%q", res.estado, op.Estado, op.Error)
	}
}

func TestColaRevDeshacibleEnAsentando(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pc.caer(errors.New("Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "asentando", func() bool { return ent.operacion(id).Estado == estadoAsentando })
	if op := ent.operacion(id); !op.Deshacible {
		t.Fatalf("contrato punto 3: la API dice deshacible=%v estado=%s", op.Deshacible, op.Estado)
	}
}

func TestColaRevLoteUsaServidorDeOtraSesion(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	var orden []string
	cs := &capaOrdenCola{capaFalsa: capa, orden: &orden}
	ent.rutas.capa = cs
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.MachineID = "propia" })
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	enPistas := make(chan struct{}, 1)
	pc.alPedirPistas(func(int) {
		select {
		case enPistas <- struct{}{}:
		default:
		}
	})
	canal := make(chan struct{})
	pc.bloquear(canal)
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "asentando", func() bool { return ent.operacion(id).Estado == estadoAsentando })
	select {
	case <-enPistas:
	case <-time.After(time.Second):
		t.Fatal("el lote no llegó a consultar las pistas de Plex")
	}
	ent.rutas.cola.arrancar(plex.Servidor{MachineID: "otra"})
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	close(canal)
	ent.rutas.esperarFondo()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if len(cs.srv) != 1 || cs.srv[0] != "propia" {
		t.Fatalf("la capa de propia se confirma contra %v", cs.srv)
	}
}

func TestColaRevEscrituraEnDiscoAdelantaAlLote(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pausada := &identidadPausadaCola{identidadCola: ident, pausa: make(chan struct{})}
	ent.rutas.identidad = pausada
	canal := make(chan struct{})
	defer close(canal)
	pc.bloquear(canal)
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "mover con el turno", func() bool { return ent.operacion(id).Estado == estadoDisco })
	entro := make(chan string, 1)
	go func() {
		ent.rutas.escribir(httptest.NewRecorder(), httptest.NewRequest("PUT", "/x", nil), contexto{}, "prueba", func(context.Context) (efecto, error) {
			entro <- ent.operacion(id).Estado
			return efecto{sinAsentar: true}, nil
		}, 202)
	}()
	time.Sleep(50 * time.Millisecond)
	close(pausada.pausa)
	select {
	case estado := <-entro:
		t.Fatalf("otra escritura toca el disco con el lote sin confirmar (estado=%s)", estado)
	case <-time.After(400 * time.Millisecond):
	}
}

func TestColaRevLoteEnCursoNoCompone(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	viejo, nuevo := discoDeUnaPista(t, ent, ident, a)
	final := filepath.Join(filepath.Dir(a), "A3", filepath.Base(nuevo))
	canal := make(chan struct{})
	pc.bloquear(canal)
	id1 := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "lote 1 en marcha", func() bool {
		ent.rutas.cola.mu.Lock()
		defer ent.rutas.cola.mu.Unlock()
		return ent.rutas.cola.procesando
	})
	ident.mu.Lock()
	ident.foto = &identidad.Foto{Seccion: 1, Carpetas: []string{filepath.Dir(nuevo)},
		Pistas: []identidad.FotoPista{{Clave: 101, ClaveDisco: 100, Fichero: nuevo}},
		Discos: []identidad.FotoDisco{{Clave: 100}}}
	ident.mu.Unlock()
	id2 := renombrarCola(t, ent, filepath.Dir(nuevo), "A3")
	esperarHasta(t, "segunda", func() bool { return ent.operacion(id2).Estado == estadoAsentando })
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: final, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	close(canal)
	esperarHasta(t, "las dos", func() bool {
		return ent.operacion(id1).Estado == estadoListo && ent.operacion(id2).Estado == estadoListo
	})
	ident.mu.Lock()
	defer ident.mu.Unlock()
	if len(ident.reasignaciones) > 0 {
		got, _ := identidad.RutaNueva(viejo, ident.reasignaciones[0])
		t.Fatalf("claves intactas y Plex en la ruta final, pero va al lento: reconstruido=%v, mapa %v espera %s y el disco tiene %s", ent.operacion(id1).Reconstruido, ident.reasignaciones[0], got, final)
	}
}

func TestPlexCaeEnCaminoLentoPorTopeReintenta(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	ent.rutas.topeDiscosConfirmar = 1
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas = append(ident.foto.Pistas, identidad.FotoPista{Clave: 201, ClaveDisco: 200, Fichero: filepath.Join(a, "02.flac")})
	ident.foto.Discos = append(ident.foto.Discos, identidad.FotoDisco{Clave: 200})
	ent.plex.errEscaneos = map[int]error{1: errors.New("Plex no contesta")}
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "que se cierre al volver Plex", func() bool {
		est := ent.operacion(id).Estado
		return est == estadoListo || est == estadoFallo
	})
	if op := ent.operacion(id); op.Estado == estadoFallo {
		t.Fatalf("Plex no responde en el lento: no se cierra en fallo: %+v", op)
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 1 {
		t.Fatalf("tras recuperarse Plex tenía que confirmar: %v", capa.confirmados)
	}
}

func TestPlexCaeAlCasarMantieneLaFoto(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	caido := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer caido.Close()
	real := &identidad.Identidad{Plex: plexed.Nuevo(plex.Nuevo("prueba"))}
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	ent.rutas.identidad = &mitadCola{foto: *ident.foto, real: real, caido: plex.Servidor{BaseURI: caido.URL, Token: "T"}}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = nil
		ent.plex.mu.Unlock()
	}
	id := renombrarCola(t, ent, a, "A2")
	op := esperarReintento(t, ent, id)
	if op.Estado == estadoListo || op.Estado == estadoFallo {
		t.Fatalf("con Plex caído al casar no se puede cerrar: %+v", op)
	}
	if _, err := os.Stat(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)); err != nil {
		t.Fatalf("se perdió la foto y la cola: %v", err)
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 0 {
		t.Fatalf("no se puede confirmar con Plex caído: %v", capa.confirmados)
	}
}

// esperarReintento espera a que la cola anuncie que reintenta con Plex caído.
func esperarReintento(t *testing.T, ent *entorno, id string) Operacion {
	t.Helper()
	var op Operacion
	esperarHasta(t, "el reintento con Plex caído", func() bool {
		op = ent.operacion(id)
		return len(op.Avisos) > 0 && strings.Contains(op.Avisos[0], "Plex no responde")
	})
	return op
}

func escribirPendientes(t *testing.T, ent *entorno, lista []*pendiente) {
	t.Helper()
	d, err := json.Marshal(lista)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes), d, 0o644); err != nil {
		t.Fatal(err)
	}
}

// reiniciarConIndice cierra las rutas y las vuelve a crear sobre el índice real.
func reiniciarConIndice(t *testing.T, ent *entorno, dirIdx string) *Rutas {
	t.Helper()
	r, err := Nuevo(Dependencias{Sesiones: ent.sesiones, Ajustes: ent.ajustes.Leer, CarpetaDatos: ent.datos, Indice: indice.Nuevo(plex.Nuevo("prueba"), dirIdx)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Cerrar)
	return r
}

// preparaCaidaParcial deja la identidad real contra un Plex que responde a medias.
func preparaCaidaParcial(t *testing.T, ent *entorno, ident *identidadCola, h http.Handler) {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	real := &identidad.Identidad{Plex: plexed.Nuevo(plex.Nuevo("prueba"))}
	ent.rutas.identidad = &mitadCola{foto: *ident.foto, real: real, caido: plex.Servidor{BaseURI: s.URL, Token: "T"}}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = nil
		ent.plex.mu.Unlock()
	}
}

func comprobarSinCerrar(t *testing.T, ent *entorno, capa *capaFalsa, op Operacion) {
	t.Helper()
	if op.Estado == estadoListo || op.Estado == estadoFallo {
		t.Fatalf("con Plex caído no se puede cerrar: %+v", op)
	}
	if !existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Fatal("se perdió la foto guardada")
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 0 {
		t.Fatalf("no se puede confirmar con Plex caído: %v", capa.confirmados)
	}
}

func TestRev2PlexCaeTrasCasar(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/:/rate":
			w.WriteHeader(503)
		case strings.HasPrefix(q.URL.Path, "/library/sections/"):
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"900"}]}}`)
		case q.URL.Path == "/library/metadata/900/children":
			b, _ := json.Marshal(nuevo)
			fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"901","Media":[{"Part":[{"file":%s}]}]}]}}`, b)
		case q.URL.Path == "/library/metadata/900":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"900"}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	op := esperarReintento(t, ent, renombrarCola(t, ent, a, "A2"))
	comprobarSinCerrar(t, ent, capa, op)
}

func TestRev2PlexCaeLeyendoDiscosAlCasar(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasPrefix(q.URL.Path, "/library/sections/") {
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"900"}]}}`)
			return
		}
		w.WriteHeader(503)
	}))
	op := esperarReintento(t, ent, renombrarCola(t, ent, a, "A2"))
	comprobarSinCerrar(t, ent, capa, op)
}

func TestRev2CadenaUltimaSinDisco(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	dirIdx := filepath.Join(ent.datos, "idx")
	real := indice.Nuevo(plex.Nuevo("prueba"), dirIdx)
	a, _, _ := ent.carpetasDePrueba()
	a2 := filepath.Join(filepath.Dir(a), "A2")
	a3 := filepath.Join(filepath.Dir(a), "A3")
	srv := plex.Servidor{BaseURI: "http://x", MachineID: "m"}
	if err := real.ApuntarRutas(srv, 1, []indice.CambioRuta{{Operacion: "op1", De: a, A: a2}}); err != nil {
		t.Fatal(err)
	}
	if err := real.ApuntarRutas(srv, 1, []indice.CambioRuta{{Operacion: "op2", De: a2, A: a3}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a, a2); err != nil {
		t.Fatal(err)
	}
	foto := &identidad.Foto{Seccion: 1, Pistas: []identidad.FotoPista{{Clave: 101, ClaveDisco: 100, Fichero: filepath.Join(a, "01.flac"), Estrellas: 8}}}
	ent.rutas.Cerrar()
	escribirPendientes(t, ent, []*pendiente{
		{ID: "op1", Tipo: tipoRenombrar, Seccion: 1, Maquina: "m", Foto: foto, Mapa: map[string]string{a: a2}, Secuencia: 1},
		{ID: "op2", Tipo: tipoRenombrar, Seccion: 1, Maquina: "m", Mapa: map[string]string{a2: a3}, Secuencia: 2},
	})
	r := reiniciarConIndice(t, ent, dirIdx)
	op1, ok := r.ops.obtener("op1")
	if !ok || op1.Estado != estadoAsentando {
		t.Fatalf("op1 sí se hizo: %+v", op1)
	}
	r.cola.mu.Lock()
	defer r.cola.mu.Unlock()
	if r.cola.todos["op1"] == nil || r.cola.todos["op1"].Foto == nil {
		t.Fatal("op1 perdió su foto")
	}
	if r.cola.todos["op2"] != nil {
		t.Fatal("op2 no llegó al disco y debe descartarse")
	}
}

func TestRev2ComponerHijoDelDestino(t *testing.T) {
	raiz, _ := filepath.Abs("m")
	x, a, b := filepath.Join(raiz, "X"), filepath.Join(raiz, "A"), filepath.Join(raiz, "B")
	mapa := componerMapa([]*pendiente{
		{Mapa: map[string]string{x: filepath.Join(a, "X")}},
		{Mapa: map[string]string{a: b}},
	})
	f := filepath.Join(x, "01.flac")
	quiere := filepath.Join(b, "X", "01.flac")
	if got := aplicarMapa(mapa, f); got != quiere {
		t.Errorf("X→A/X y A→B: espera %s, el disco tiene %s (mapa %v)", got, quiere, mapa)
	}
}

func TestRev2DevolverDesordena(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	a2 := filepath.Dir(nuevo)
	a3 := filepath.Join(filepath.Dir(a2), "A3")
	a4 := filepath.Join(filepath.Dir(a2), "A4")
	pc.caer(errors.New("Plex no contesta"))
	pc.alPedirPistas(func(n int) {
		switch n {
		case 1:
			id := renombrarCola(t, ent, a2, "A3")
			esperarHasta(t, "op3", func() bool { return ent.operacion(id).Estado == estadoAsentando })
		case 2:
			id := renombrarCola(t, ent, a3, "A4")
			esperarHasta(t, "op4", func() bool { return ent.operacion(id).Estado == estadoAsentando })
		case 3:
			ent.plex.mu.Lock()
			ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: filepath.Join(a4, "01.flac"), Titulo: "Uno"}}
			ent.plex.mu.Unlock()
			pc.caer(nil)
		}
	})
	id1 := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "todo", func() bool { return ent.operacion(id1).Estado == estadoListo })
	ident.mu.Lock()
	defer ident.mu.Unlock()
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(ident.reasignaciones) > 0 {
		got, _ := identidad.RutaNueva(filepath.Join(a, "01.flac"), ident.reasignaciones[0])
		t.Fatalf("A→A2→A3→A4 con Plex ya en A4 va al lento; espera %s, disco %s; confirmados=%v", got, filepath.Join(a4, "01.flac"), capa.confirmados)
	}
}

func TestRev2OtraMaquinaBloqueaLaCola(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.MachineID = "propia" })
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	ent.rutas.cola.reencolar(&pendiente{ID: "ajena0000000", Tipo: tipoRenombrar, Maquina: "aaa-otra", Seccion: 1, Mapa: map[string]string{"/x": "/y"}})
	op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, a, "A2"))
	ctx, c := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer c()
	errV := ent.rutas.cola.esperarVacia(ctx)
	if !ok || errV != nil {
		t.Fatalf("una pendiente de otra máquina bloquea: propia=%s avisos=%v; esperarVacia=%v", op.Estado, op.Avisos, errV)
	}
}

func TestApartadaVuelveConLaSesionDeSuMaquina(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	cola := ent.rutas.cola
	cola.arrancar(plex.Servidor{BaseURI: "http://plex.local", Token: "T", MachineID: "propia"})
	p := &pendiente{ID: "ajena0000000", Tipo: tipoRenombrar, Maquina: "otra", Seccion: 1, Mapa: map[string]string{"/x": "/y"}}
	if err := cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	cola.reencolar(p)
	cola.avisar()
	esperarHasta(t, "que se aparte", func() bool {
		cola.mu.Lock()
		defer cola.mu.Unlock()
		return len(cola.apartadas) == 1 && !cola.procesando
	})
	if !existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Fatal("la apartada debe seguir guardada")
	}
	cola.arrancar(plex.Servidor{BaseURI: "http://otra.local", Token: "T", MachineID: "otra"})
	esperarHasta(t, "la confirmación", func() bool {
		capa.mu.Lock()
		defer capa.mu.Unlock()
		return len(capa.confirmados) == 1 && capa.confirmados[0][0] == p.ID
	})
}

type plexVaciarF struct {
	*plexCola
	ident *identidadCola
	mu2   sync.Mutex
	reas  []int
}

func (p *plexVaciarF) VaciarPapelera(ctx context.Context, s plex.Servidor, se int64) error {
	p.ident.mu.Lock()
	n := len(p.ident.reasignaciones)
	p.ident.mu.Unlock()
	p.mu2.Lock()
	p.reas = append(p.reas, n)
	p.mu2.Unlock()
	return p.plexCola.VaciarPapelera(ctx, s, se)
}

func TestRev2PapeleraConOtroGrupoDelLote(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	pv := &plexVaciarF{plexCola: pc, ident: ident}
	ent.rutas.plex = pv
	a, b, dest := ent.carpetasDePrueba()
	srv := plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"}
	foto := func(c int64, carpeta string) *identidad.Foto {
		return &identidad.Foto{Seccion: 1, Pistas: []identidad.FotoPista{{Clave: c, ClaveDisco: c + 1000, Fichero: filepath.Join(carpeta, "01.flac")}}, Discos: []identidad.FotoDisco{{Clave: c + 1000}}}
	}
	p0 := &pendiente{ID: "p0", Tipo: tipoMover, Seccion: 0, Foto: foto(1, a), Mapa: map[string]string{a: filepath.Join(dest, "A")}, Carpetas: []string{dest}}
	p1 := &pendiente{ID: "p1", Tipo: tipoRenombrar, Seccion: 1, Foto: foto(2, b), Mapa: map[string]string{b: b + "2"}, Carpetas: []string{filepath.Dir(b)}}
	ent.rutas.cola.arrancar(srv)
	ent.rutas.procesarLote([]*pendiente{p0, p1})
	pv.mu2.Lock()
	defer pv.mu2.Unlock()
	ident.mu.Lock()
	defer ident.mu.Unlock()
	if len(pv.reas) > 0 && pv.reas[0] < 2 {
		t.Fatalf("papelera vaciada con %d de 2 grupos reasignados (reasignaciones=%d)", pv.reas[0], len(ident.reasignaciones))
	}
}

// TestRev2TemporizadorReindexado detiene el temporizador justo después de saltar:
// programar en ese momento no puede volver a armarlo o la construcción correría
// dos veces.
func TestRev2TemporizadorReindexado(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	r := ent.rutas
	r.esperaReindexarRetraso = time.Hour
	construcciones := 0
	r.reconstruir = func(context.Context, plex.Servidor, indice.Seccion) error {
		construcciones++
		return nil
	}
	saltado, soltar := make(chan struct{}), make(chan struct{})
	r.reindexMu.Lock()
	r.fondo.Add(1)
	r.reindexTimer = time.AfterFunc(0, func() {
		close(saltado)
		<-soltar
		r.reindexarAgrupado()
	})
	r.reindexMu.Unlock()
	<-saltado

	hecho := r.programarReindexado([]plexed.Seccion{{ID: 1}}, plex.Servidor{})
	r.reindexMu.Lock()
	rearmado := r.reindexTimer.Stop()
	r.reindexMu.Unlock()
	close(soltar)
	<-hecho
	if rearmado {
		t.Fatal("se volvió a armar un temporizador que ya había saltado")
	}
	if construcciones != 1 {
		t.Fatalf("construcciones = %d, se esperaba 1 con la sección programada al saltar", construcciones)
	}
}

func TestRev2MoverParcialTrasReinicio(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	dirIdx := filepath.Join(ent.datos, "idx")
	real := indice.Nuevo(plex.Nuevo("prueba"), dirIdx)
	a, b, dest := ent.carpetasDePrueba()
	da, db := filepath.Join(dest, "A"), filepath.Join(dest, "B")
	srv := plex.Servidor{BaseURI: "http://x", MachineID: "m"}
	if err := real.ApuntarRutas(srv, 1, []indice.CambioRuta{{Operacion: "op1", De: a, A: da}, {Operacion: "op1", De: b, A: db}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a, da); err != nil {
		t.Fatal(err)
	}
	ent.rutas.Cerrar()
	escribirPendientes(t, ent, []*pendiente{{ID: "op1", Tipo: tipoMover, Seccion: 1, Maquina: "m", Mapa: map[string]string{a: da, b: db}, Secuencia: 1}})
	r := reiniciarConIndice(t, ent, dirIdx)
	capa, _ := os.ReadFile(filepath.Join(dirIdx, "edicion", "rutas-pendientes.json"))
	if strings.Contains(string(capa), "POP") {
		t.Fatalf("B sigue en origen pero la capa dice que se movió: %s", capa)
	}
	r.cola.mu.Lock()
	defer r.cola.mu.Unlock()
	mapa := r.cola.todos["op1"].Mapa
	if len(mapa) != 1 || mapa[a] != da {
		t.Fatalf("la operación debe quedarse con lo que movió: %v", mapa)
	}
}

// Tras recortar una operación, las de detrás siguen detrás en la capa: si no,
// ConfirmarRutas rechazaría el lote para siempre.
func TestRecortarConservaElOrdenDeLaCapa(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	dirIdx := filepath.Join(ent.datos, "idx")
	real := indice.Nuevo(plex.Nuevo("prueba"), dirIdx)
	a, b, dest := ent.carpetasDePrueba()
	da, db, da2 := filepath.Join(dest, "A"), filepath.Join(dest, "B"), filepath.Join(dest, "A2")
	srv := plex.Servidor{BaseURI: "http://x", MachineID: "m"}
	if err := real.ApuntarRutas(srv, 1, []indice.CambioRuta{{Operacion: "op1", De: a, A: da}, {Operacion: "op1", De: b, A: db}}); err != nil {
		t.Fatal(err)
	}
	if err := real.ApuntarRutas(srv, 1, []indice.CambioRuta{{Operacion: "op2", De: da, A: da2}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a, da2); err != nil {
		t.Fatal(err)
	}
	ent.rutas.Cerrar()
	escribirPendientes(t, ent, []*pendiente{
		{ID: "op1", Tipo: tipoMover, Seccion: 1, Maquina: "m", Mapa: map[string]string{a: da, b: db}, Secuencia: 1},
		{ID: "op2", Tipo: tipoRenombrar, Seccion: 1, Maquina: "m", Mapa: map[string]string{da: da2}, Secuencia: 2},
	})
	r := reiniciarConIndice(t, ent, dirIdx)
	if err := r.capa.ConfirmarRutas(srv, 1, []string{"op1"}); err != nil {
		t.Fatalf("op1 ya no va primero en la capa: %v", err)
	}
}

// Mover y renombrar guardan la operación antes de la capa y la capa antes del
// disco; si el disco falla, el cambio sale de la capa y un descarte fallido no se
// olvida.
func TestOrdenYFalloDeDiscoAlEscribir(t *testing.T) {
	casos := map[string]func(ent *entorno, a, dest string) string{
		"renombrar": func(ent *entorno, a, _ string) string {
			return renombrarCola(ent.t, ent, a, "A2")
		},
		"mover": func(ent *entorno, a, dest string) string {
			m := ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{a}, "destino": dest}).esperarEstado(ent.t, http.StatusAccepted)
			return m["operacion"].(string)
		},
	}
	for nombre, operar := range casos {
		for _, descarteRoto := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/descarteRoto=%v", nombre, descarteRoto), func(t *testing.T) {
				ent, capa, ident, _ := entornoCola(t)
				a, _, dest := ent.carpetasDePrueba()
				discoDeUnaPista(t, ent, ident, a)
				destino := filepath.Join(filepath.Dir(a), "A2")
				if nombre == "mover" {
					destino = filepath.Join(dest, "A")
				}
				rutaCola := filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)
				enCola, intacto := false, false
				capa.alApuntar = func() {
					datos, _ := os.ReadFile(rutaCola)
					enCola = strings.Contains(string(datos), `"id"`)
					intacto = existe(a) && !existe(destino)
					// El destino aparece ahora: el disco fallará por colisión.
					if err := os.Mkdir(destino, 0o755); err != nil {
						t.Error(err)
					}
				}
				if descarteRoto {
					capa.errDescarte = errors.New("capa rota")
				}
				id := operar(ent, a, dest)
				esperarHasta(t, "el fallo", func() bool { return ent.operacion(id).Estado == estadoFallo })

				capa.mu.Lock()
				descartados := len(capa.descartados)
				capa.mu.Unlock()
				if !enCola {
					t.Error("la capa se apuntó antes de guardar la operación en la cola")
				}
				if !intacto {
					t.Error("la capa se apuntó después de tocar el disco")
				}
				if !descarteRoto {
					if descartados != 1 || existe(rutaCola) {
						t.Fatalf("debe salir de la capa y de la cola: descartados=%d cola=%v", descartados, existe(rutaCola))
					}
					return
				}
				datos, _ := os.ReadFile(rutaCola)
				if !strings.Contains(string(datos), `"descartar":true`) || !strings.Contains(ent.operacion(id).Error, "se reintentará") {
					t.Fatalf("un descarte fallido no se puede olvidar: cola=%s op=%+v", datos, ent.operacion(id))
				}
				capa.mu.Lock()
				capa.errDescarte = nil
				capa.mu.Unlock()
				ent.rutas.cola.cargarPendientes()
				capa.mu.Lock()
				defer capa.mu.Unlock()
				if len(capa.descartados) != 1 || capa.descartados[0][0] != id || existe(rutaCola) {
					t.Fatalf("al arrancar debe limpiarse: descartados=%v cola=%v", capa.descartados, existe(rutaCola))
				}
			})
		}
	}
}

func TestDescarteFallidoAlArrancarSeReintenta(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	p := &pendiente{ID: "cccccccccccc", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{a: a + "2"}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	rutaCola := filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)
	capa.errDescarte = errors.New("capa rota")
	ent.rutas.cola.cargarPendientes()
	if !existe(rutaCola) {
		t.Fatal("con el descarte fallido la pendiente tiene que seguir guardada")
	}
	if esta, descartable := ent.rutas.cola.paraDescartar(p.ID); !esta || !descartable {
		t.Fatalf("la pendiente debe quedar marcada para descartar: esta=%v descartable=%v", esta, descartable)
	}
	capa.errDescarte = nil
	ent.rutas.cola.cargarPendientes()
	if len(capa.descartados) != 1 || existe(rutaCola) {
		t.Fatalf("el arranque siguiente debe limpiarla: descartados=%v cola=%v", capa.descartados, existe(rutaCola))
	}
}

// capaConDelantera no deja confirmar hasta que se descarte la operación de delante.
type capaConDelantera struct {
	*capaFalsa
	delante string
}

func (c *capaConDelantera) ConfirmarRutas(_ plex.Servidor, _ int64, ops []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.descartados) == 0 {
		return fmt.Errorf("no se puede confirmar %q antes que %q, que llegó primero", ops[0], c.delante)
	}
	return nil
}

// Lo que la cola aún conserva sin decidir no es un huérfano; lo marcado para
// descartar, sí.
func TestConfirmarCapaRespetaLoQueLaColaConserva(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	p := &pendiente{ID: "delante00000", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{"/x": "/y"}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.capa = &capaConDelantera{capaFalsa: capa, delante: p.ID}
	srv := plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"}
	if _, err := ent.rutas.confirmarCapa(srv, 1, []string{"detras"}); err == nil || len(capa.descartados) != 0 {
		t.Fatalf("una operación viva no se descarta: err=%v descartados=%v", err, capa.descartados)
	}
	if err := ent.rutas.cola.marcarDescartar(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ent.rutas.confirmarCapa(srv, 1, []string{"detras"}); err != nil {
		t.Fatal(err)
	}
	if esta, _ := ent.rutas.cola.paraDescartar(p.ID); esta || len(capa.descartados) != 1 {
		t.Fatalf("lo marcado debe salir de capa y cola: esta=%v descartados=%v", esta, capa.descartados)
	}
}

// Con la raíz vacía (volumen sin montar) no se decide nada; con la raíz de vuelta
// la operación sigue su curso.
func TestVolumenSinMontarNoPierdeLaCapa(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	a, a2 := filepath.Join(ent.raiz, "A"), filepath.Join(ent.raiz, "A2")
	p := &pendiente{ID: "dddddddddddd", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{a: a2}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.cargarPendientes()
	op, _ := ent.rutas.ops.obtener(p.ID)
	if op.Estado != estadoAsentando || len(op.Avisos) == 0 {
		t.Fatalf("sin volumen debe quedar sin decidir, con aviso: %+v", op)
	}
	capa.mu.Lock()
	descartados := len(capa.descartados)
	capa.mu.Unlock()
	if descartados != 0 || !existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Fatalf("sin volumen no se toca nada: descartados=%d", descartados)
	}
	if err := os.Mkdir(a2, 0o755); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.arrancar(plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"})
	esperarHasta(t, "que se confirme al volver el volumen", func() bool {
		op, _ := ent.rutas.ops.obtener(p.ID)
		return op.Estado == estadoListo
	})
}

// Un error de Stat que no es «no existe» tampoco decide nada. El byte nulo da ese
// error en todos los sistemas.
func TestErrorDeStatNoCuentaComoNoExiste(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	p := &pendiente{ID: "eeeeeeeeeeee", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{"a\x00": "b\x00"}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.cargarPendientes()
	op, _ := ent.rutas.ops.obtener(p.ID)
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if op.Estado != estadoAsentando || len(capa.descartados) != 0 {
		t.Fatalf("no se puede decidir sin saber: %+v descartados=%v", op, capa.descartados)
	}
}

type identidadFallaN struct {
	*identidadCola
	mu2   sync.Mutex
	falla int
}

func (i *identidadFallaN) Reasignar(ctx context.Context, s plex.Servidor, f identidad.Foto, m map[string]string) (identidad.Informe, error) {
	i.mu2.Lock()
	defer i.mu2.Unlock()
	if i.falla > 0 {
		i.falla--
		return identidad.Informe{}, errors.New("casar: 503")
	}
	return i.identidadCola.Reasignar(ctx, s, f, m)
}

func TestRev2FotoLlegaTrasVolverPlex(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	ident.foto.Listas = []identidad.FotoLista{{Clave: 7}}
	ent.rutas.identidad = &identidadFallaN{identidadCola: ident, falla: 3}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = nil
		ent.plex.mu.Unlock()
	}
	op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, a, "A2"))
	if !ok {
		t.Fatalf("no se confirma al volver Plex: %+v", op)
	}
	ident.mu.Lock()
	defer ident.mu.Unlock()
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(ident.fotosReasignar) != 1 || ident.fotosReasignar[0].Pistas[0].Estrellas != 8 || len(ident.fotosReasignar[0].Listas) != 1 || len(capa.confirmados) != 1 {
		t.Fatalf("foto=%+v confirmados=%v", ident.fotosReasignar, capa.confirmados)
	}
}

func TestRev2FotoSobreviveAlReinicioEnReintento(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	ident.foto.Listas = []identidad.FotoLista{{Clave: 7}}
	ent.rutas.identidad = &identidadFallaN{identidadCola: ident, falla: 1 << 30}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = nil
		ent.plex.mu.Unlock()
	}
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "aviso", func() bool { return len(ent.operacion(id).Avisos) > 0 })
	ent.rutas.Cerrar()
	r, err := Nuevo(Dependencias{Sesiones: ent.sesiones, Ajustes: ent.ajustes.Leer, CarpetaDatos: ent.datos})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Cerrar)
	r.cola.mu.Lock()
	p := r.cola.todos[id]
	r.cola.mu.Unlock()
	if p == nil || p.Foto == nil || p.Foto.Pistas[0].Estrellas != 8 || len(p.Foto.Listas) != 1 {
		t.Fatalf("foto perdida al reiniciar: %+v", p)
	}
	op, _ := r.ops.obtener(id)
	if op.Estado != estadoAsentando || !op.Deshacible {
		t.Fatalf("tras reiniciar: %+v", op)
	}
}

func TestRev2PendientesConNull(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	ent.rutas.Cerrar()
	if err := os.WriteFile(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes), []byte(`[null,{"id":"x","secuencia":1}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Nuevo(Dependencias{Sesiones: ent.sesiones, Ajustes: ent.ajustes.Leer, CarpetaDatos: ent.datos})
	if err != nil {
		t.Fatal(err)
	}
	r.Cerrar()
}

func TestRev2DeshacerConPlexCaido(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pc.caer(errors.New("Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "aviso", func() bool { return len(ent.operacion(id).Avisos) > 0 })
	if !ent.operacion(id).Deshacible {
		t.Fatal("no deshacible")
	}
	ident.mu.Lock()
	ident.errFoto = fallo.Nuevo(503, "Plex no contesta")
	ident.mu.Unlock()
	res := ent.deshacerPeticion(id)
	var m map[string]any
	if err := json.Unmarshal(res.cuerpo, &m); err != nil {
		t.Fatal(err)
	}
	idd, _ := m["operacion"].(string)
	if idd == "" {
		t.Fatalf("POST deshacer=%d cuerpo=%s", res.estado, res.cuerpo)
	}
	esperarHasta(t, "el disco del deshacer", func() bool {
		e := ent.operacion(idd).Estado
		return e == estadoAsentando || e == estadoFallo
	})
	if op := ent.operacion(idd); op.Estado == estadoFallo {
		t.Fatalf("deshacible anunciado pero falla con Plex caído: %q", op.Error)
	}
	if !existe(a) {
		t.Fatal("el deshacer no devolvió la carpeta")
	}
}

// plexRev3 rechaza por sesión, cuenta los tokens que ve y puede dejar el escaneo
// sin acabar.
type plexRev3 struct {
	*plexCola
	rechazar  func(plex.Servidor) error
	mu3       sync.Mutex
	vistos    map[string]int
	sinAcabar bool
}

func (p *plexRev3) mirar(srv plex.Servidor) error {
	p.mu3.Lock()
	if p.vistos == nil {
		p.vistos = map[string]int{}
	}
	p.vistos[srv.Token]++
	f := p.rechazar
	p.mu3.Unlock()
	if f != nil {
		return f(srv)
	}
	return nil
}

func (p *plexRev3) PistasDeDisco(ctx context.Context, srv plex.Servidor, clave int64) ([]plexed.Pista, error) {
	if err := p.mirar(srv); err != nil {
		return nil, err
	}
	return p.plexCola.PistasDeDisco(ctx, srv, clave)
}

func (p *plexRev3) EscanearCarpeta(ctx context.Context, srv plex.Servidor, s int64, c string) (bool, error) {
	if err := p.mirar(srv); err != nil {
		return false, err
	}
	ok, err := p.plexCola.EscanearCarpeta(ctx, srv, s, c)
	if p.sinAcabar {
		return false, err
	}
	return ok, err
}

// capaOrden exige el orden de llegada, con el mismo mensaje que indice/rutas.go.
type capaOrden struct {
	mu    sync.Mutex
	lista []string
}

func (c *capaOrden) ApuntarRutas(_ plex.Servidor, _ int64, cambios []indice.CambioRuta) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(cambios) > 0 {
		c.lista = append(c.lista, cambios[0].Operacion)
	}
	return nil
}

func (c *capaOrden) ConfirmarRutas(_ plex.Servidor, _ int64, ops []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.lista) > 0 && len(ops) > 0 && c.lista[0] != ops[0] {
		return fmt.Errorf("no se puede confirmar la operación %q antes que %q, que llegó primero", ops[0], c.lista[0])
	}
	if len(c.lista) >= len(ops) {
		c.lista = c.lista[len(ops):]
	}
	return nil
}

func (c *capaOrden) DescartarRutas(_ plex.Servidor, _ int64, ops []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, op := range ops {
		for i, x := range c.lista {
			if x == op {
				c.lista = append(c.lista[:i], c.lista[i+1:]...)
				break
			}
		}
	}
	return nil
}

// esperarApartada espera a que la operación quede apartada.
func esperarApartada(t *testing.T, ent *entorno, id string) Operacion {
	t.Helper()
	var op Operacion
	esperarHasta(t, "que la operación quede apartada", func() bool {
		op = ent.operacion(id)
		return op.Apartada && len(op.Avisos) > 0
	})
	return op
}

// comprobarQueNoAtasca exige que lo apartado no retenga a las escrituras.
func comprobarQueNoAtasca(t *testing.T, ent *entorno) {
	t.Helper()
	ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	if err := ent.rutas.cola.esperarVacia(ctx); err != nil {
		t.Fatalf("lo apartado retiene a las escrituras: %v", err)
	}
}

// dosRaices añade una segunda raíz de música, vacía: un volumen sin montar.
func dosRaices(t *testing.T, ent *entorno) string {
	t.Helper()
	raiz2, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cuerpo, _ := json.Marshal(map[string]any{"edicionCarpetas": []map[string]string{
		{"plex": ent.raiz, "local": ent.raiz}, {"plex": raiz2, "local": raiz2},
	}})
	if _, err := ent.ajustes.Cambiar(cuerpo); err != nil {
		t.Fatal(err)
	}
	return raiz2
}

func TestRev3Casar403NoAtascaLaCola(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.WriteHeader(403)
	}))
	op := esperarApartada(t, ent, renombrarCola(t, ent, a, "A2"))
	if strings.Contains(op.Avisos[0], "Plex no responde") {
		t.Errorf("un 403 no es Plex caído: %q", op.Avisos[0])
	}
	comprobarSinCerrar(t, ent, capa, op)
	comprobarQueNoAtasca(t, ent)
}

func TestRev3Escaneo403NoAtascaLaCola(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pr := &plexRev3{plexCola: pc, rechazar: func(plex.Servidor) error { return fallo.Nuevo(403, "Plex 403") }}
	ent.rutas.plex = pr
	op := esperarApartada(t, ent, renombrarCola(t, ent, a, "A2"))
	comprobarSinCerrar(t, ent, capa, op)
	comprobarQueNoAtasca(t, ent)
	cola := ent.rutas.cola
	cola.mu.Lock()
	defer cola.mu.Unlock()
	if len(cola.apartadas) != 1 || !cola.apartadas[0].proximo.IsZero() {
		t.Fatalf("un 403 no se reintenta solo: %+v", cola.apartadas)
	}
}

func TestRev3Rate401NoPierdeLaFoto(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/:/rate":
			w.WriteHeader(401)
		case strings.HasPrefix(q.URL.Path, "/library/sections/"):
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"900"}]}}`)
		case q.URL.Path == "/library/metadata/900/children":
			b, _ := json.Marshal(nuevo)
			fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"901","Media":[{"Part":[{"file":%s}]}]}]}}`, b)
		case q.URL.Path == "/library/metadata/900":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"900"}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	comprobarSinCerrar(t, ent, capa, esperarApartada(t, ent, renombrarCola(t, ent, a, "A2")))
}

func TestRev3EscaneoSinAcabarNoPierdeLaFoto(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ident.foto.Pistas[0].Estrellas = 8
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasPrefix(q.URL.Path, "/library/sections/") {
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[]}}`)
			return
		}
		w.WriteHeader(404)
	}))
	ent.rutas.plex = &plexRev3{plexCola: pc, sinAcabar: true}
	comprobarSinCerrar(t, ent, capa, esperarApartada(t, ent, renombrarCola(t, ent, a, "A2")))
}

func TestRev3SesionNuevaDesatasca(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.Token = "VIEJO" })
	pr := &plexRev3{plexCola: pc, rechazar: func(s plex.Servidor) error {
		if s.Token == "VIEJO" {
			return fallo.Nuevo(401, "Plex 401")
		}
		return nil
	}}
	ent.rutas.plex = pr
	id := renombrarCola(t, ent, a, "A2")
	esperarApartada(t, ent, id)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.Token = "NUEVO" })
	ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": filepath.Join(ent.raiz, "NOEXISTE"), "nombre": "../x"})
	if op, ok := hastaListoCola(t, ent, id); !ok {
		pr.mu3.Lock()
		defer pr.mu3.Unlock()
		t.Fatalf("con sesión nueva sigue el token viejo: estado=%s peticiones=%v", op.Estado, pr.vistos)
	}
}

func TestRev3MaquinaCaidaNoFrenaAOtra(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, b, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ent.rutas.plex = &plexRev3{plexCola: pc, rechazar: func(s plex.Servidor) error {
		if s.MachineID == "caida" {
			return fallo.Nuevo(502, "No se pudo conectar con Plex")
		}
		return nil
	}}
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.MachineID = "caida" })
	esperarReintento(t, ent, renombrarCola(t, ent, a, "A2"))
	ident.mu.Lock()
	ident.foto = nil
	ident.mu.Unlock()
	ent.sesiones.Actualizar(ent.cookie, func(x *sesiones.Sesion) { x.Server.MachineID = "viva" })
	if op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, b, "B2")); !ok {
		t.Fatalf("la máquina viva queda parada por la caída: estado=%s", op.Estado)
	}
}

func TestRev3BorradoConTurnoNoFrenaElDeshacer(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, b, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	pc.caer(fallo.Nuevo(502, "Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	esperarReintento(t, ent, id)
	borrado := ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{b}}).esperarEstado(t, 202)
	esperarHasta(t, "que acabe el borrado", func() bool {
		est := ent.operacion(borrado["operacion"].(string)).Estado
		return est == estadoListo || est == estadoFallo
	})
	if !ent.operacion(id).Deshacible {
		t.Fatal("no anunciada como deshacible")
	}
	idd := ent.deshacerPeticion(id).esperarEstado(t, 202)["operacion"].(string)
	esperarHasta(t, "que el deshacer devuelva la carpeta", func() bool {
		est := ent.operacion(idd).Estado
		return (est == estadoAsentando || est == estadoListo) && existe(a)
	})
}

// El turno se coge con la cola vacía: mientras no lo está no se retiene, y si deja
// de estarlo justo al cogerlo, se suelta.
func TestTurnoConColaVaciaEsperaSinElTurno(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Rutas{turno: make(chan struct{}, 1), cerrar: make(chan struct{})}
		r.cola = nuevaCola(r)
		cambiar := func(procesando bool) {
			r.cola.mu.Lock()
			r.cola.procesando = procesando
			r.cola.notificarLocked()
			r.cola.mu.Unlock()
		}
		cambiar(true)
		hecho := make(chan error, 1)
		go func() { hecho <- r.turnoConColaVacia(context.Background()) }()
		synctest.Wait()
		if len(r.turno) != 0 {
			t.Fatal("espera a la cola con el turno cogido")
		}
		// Con la cola vacía se pone a la cola del turno; llega otro lote antes de
		// cogerlo: tiene que soltarlo y seguir esperando.
		r.turno <- struct{}{}
		cambiar(false)
		synctest.Wait()
		cambiar(true)
		<-r.turno
		synctest.Wait()
		if len(r.turno) != 0 || len(hecho) != 0 {
			t.Fatal("no recomprueba la cola al coger el turno")
		}
		cambiar(false)
		synctest.Wait()
		if err := <-hecho; err != nil || len(r.turno) != 1 {
			t.Fatalf("turno=%d err=%v", len(r.turno), err)
		}
	})
}

func TestRev3ComponerNoComponeRutasReutilizadas(t *testing.T) {
	r := func(p ...string) string { return filepath.Join(append([]string{"m"}, p...)...) }
	un := func(de, a string) map[string]string { return map[string]string{de: a} }
	casos := []struct {
		nombre string
		previo []map[string]string
		nuevo  map[string]string
		quiere bool
	}{
		{"independiente", []map[string]string{un(r("A"), r("B"))}, un(r("X"), r("Y")), true},
		{"cadena", []map[string]string{un(r("A"), r("B"))}, un(r("B"), r("C")), true},
		{"vuelta", []map[string]string{un(r("A"), r("B"))}, un(r("B"), r("A")), true},
		{"carpeta del destino", []map[string]string{un(r("X"), r("A", "X"))}, un(r("A"), r("B")), true},
		{"origen reutilizado", []map[string]string{un(r("A"), r("B"))}, un(r("C"), r("A")), false},
		{"tras reutilizar", []map[string]string{un(r("A"), r("B")), un(r("C"), r("A"))}, un(r("A", "s"), r("D")), false},
		{"hijo del destino", []map[string]string{un(r("A"), r("C"))}, un(r("C", "s"), r("D", "s")), false},
		{"padre de lo movido", []map[string]string{un(r("A", "s"), r("Z"))}, un(r("A"), r("C")), false},
		{"destino dentro del destino", []map[string]string{un(r("A"), r("B"))}, un(r("Y"), r("B", "Y")), false},
		{"vuelta dentro del origen", []map[string]string{un(r("A"), r("B"))}, un(r("B"), r("A", "s")), false},
	}
	for _, caso := range casos {
		var grupo []*pendiente
		for _, m := range caso.previo {
			grupo = append(grupo, &pendiente{Mapa: m})
		}
		if got := componible(componerMapa(grupo), caso.nuevo); got != caso.quiere {
			t.Errorf("%s: componible=%v, se esperaba %v", caso.nombre, got, caso.quiere)
		}
	}
	mapa := componerMapa([]*pendiente{{Mapa: un(r("A"), r("A2"))}, {Mapa: un(r("A2"), r("A3"))}, {Mapa: un(r("X"), r("A3", "X"))}})
	if got := aplicarMapa(mapa, r("A", "1.flac")); got != r("A3", "1.flac") {
		t.Errorf("composición lineal: A/1 da %s", got)
	}
}

// hermanaDe crea una carpeta junto a la dada, para que renombrarla ocupe su nombre.
func hermanaDe(t *testing.T, carpeta string) string {
	t.Helper()
	hermana := filepath.Join(filepath.Dir(carpeta), "Hermana")
	if err := os.Mkdir(hermana, 0o755); err != nil {
		t.Fatal(err)
	}
	return hermana
}

func TestChoqueDistingueLotes(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	cola := ent.rutas.cola
	a, b := filepath.Join(ent.raiz, "A"), filepath.Join(ent.raiz, "B")
	p := &pendiente{ID: "espera000000", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{a: b}}
	if err := cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	mismo := claveLote{seccion: 1}
	if id, _ := cola.choque(mismo, map[string]string{b: a}); id != "" {
		t.Errorf("la vuelta se compone y no tropieza: %q", id)
	}
	if id, apartada := cola.choque(mismo, map[string]string{filepath.Join(ent.raiz, "C"): a}); id != p.ID || apartada {
		t.Errorf("C→A reutiliza A: id=%q apartada=%v", id, apartada)
	}
	if id, _ := cola.choque(claveLote{seccion: 2}, map[string]string{b: a}); id != p.ID {
		t.Errorf("otro lote no se compone con éste: %q", id)
	}
	if id, _ := cola.choque(mismo, map[string]string{filepath.Join(ent.raiz, "X"): filepath.Join(ent.raiz, "Y")}); id != "" {
		t.Errorf("lo independiente no tropieza: %q", id)
	}
}

func TestChoqueEsperaAQueSeAsiente(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	soltar, entrando := make(chan struct{}), make(chan struct{})
	var una sync.Once
	pc.alPedirPistas(func(int) { una.Do(func() { close(entrando) }) })
	pc.bloquear(soltar)
	id1 := renombrarCola(t, ent, a, "A2")
	<-entrando
	ident.mu.Lock()
	ident.foto = nil
	ident.mu.Unlock()
	id2 := renombrarCola(t, ent, hermanaDe(t, a), filepath.Base(a))
	if est := ent.operacion(id2).Estado; est == estadoListo || existe(a) && ent.operacion(id1).Estado != estadoListo {
		t.Fatalf("la segunda no puede tocar el disco con la primera sin asentar: %s", est)
	}
	close(soltar)
	esperarHasta(t, "que se asienten las dos", func() bool {
		return ent.operacion(id1).Estado == estadoListo && ent.operacion(id2).Estado == estadoListo
	})
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 2 || capa.confirmados[0][0] != id1 || capa.confirmados[1][0] != id2 {
		t.Fatalf("B→A espera a que se asiente A→A2, en su propio lote: %v", capa.confirmados)
	}
}

// Lo que reutiliza una ruta espera sin el turno y solo lo coge cuando se asienta lo
// de delante.
func TestTurnoSinChoqueEsperaSinElTurno(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Rutas{turno: make(chan struct{}, 1), cerrar: make(chan struct{}), carpeta: t.TempDir()}
		r.cola = nuevaCola(r)
		delante := &pendiente{ID: "delante00000", Tipo: tipoRenombrar, Mapa: map[string]string{"/m/A": "/m/B"}}
		if err := r.cola.anotar(delante); err != nil {
			t.Fatal(err)
		}
		hecho := make(chan error, 1)
		go func() { hecho <- r.turnoSinChoque(claveLote{}, map[string]string{"/m/C": "/m/A"}) }()
		synctest.Wait()
		if len(r.turno) != 0 || len(hecho) != 0 {
			t.Fatalf("no espera a lo de delante, o espera con el turno: turno=%d hecho=%d", len(r.turno), len(hecho))
		}
		if _, err := r.cola.borrarArchivo(delante.ID); err != nil {
			t.Fatal(err)
		}
		if err := <-hecho; err != nil || len(r.turno) != 1 {
			t.Fatalf("turno=%d err=%v", len(r.turno), err)
		}
	})
}

func TestChoqueConApartadaFallaSinTocarNada(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	// Con la espera de 1 ms de entornoCola, la apartada podía volver a la marcha
	// antes del segundo renombrado y no chocar con nada.
	ent.rutas.reintentosPlex = []time.Duration{time.Hour}
	pc.caer(fallo.Nuevo(502, "Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	esperarReintento(t, ent, id)
	b := hermanaDe(t, a)
	res := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": b, "nombre": filepath.Base(a)})
	if res.estado != http.StatusConflict || !strings.Contains(string(res.cuerpo), id) || !existe(b) {
		t.Fatalf("debe responder 409, decir qué estorba y no tocar el disco: %d %s, origen=%v", res.estado, res.cuerpo, existe(b))
	}
}

// Si lo de delante queda apartado mientras se espera, ya se respondió 202: la
// operación acaba en fallo, sin tocar el disco.
func TestChoqueQueSeApartaAlEsperarFalla(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ent.rutas.reintentosPlex = []time.Duration{time.Hour}
	soltar, entrando := make(chan struct{}), make(chan struct{})
	var una sync.Once
	pc.alPedirPistas(func(int) { una.Do(func() { close(entrando) }) })
	pc.bloquear(soltar)
	pc.caer(fallo.Nuevo(502, "Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	<-entrando
	b := hermanaDe(t, a)
	id2 := renombrarCola(t, ent, b, filepath.Base(a))
	close(soltar)
	esperarHasta(t, "que falle", func() bool { return ent.operacion(id2).Estado == estadoFallo })
	if !strings.Contains(ent.operacion(id2).Error, id) || !existe(b) {
		t.Fatalf("debe decir qué estorba y no tocar el disco: %q, origen=%v", ent.operacion(id2).Error, existe(b))
	}
}

func TestRev3RaizVaciaNoFrenaOtraRaiz(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	raiz2 := dosRaices(t, ent)
	capa := &capaOrden{lista: []string{"vacia0000000"}}
	ent.rutas.capa = capa
	p := &pendiente{ID: "vacia0000000", Tipo: tipoRenombrar, Seccion: 1,
		Mapa: map[string]string{filepath.Join(raiz2, "X"): filepath.Join(raiz2, "X2")}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	a, _, _ := ent.carpetasDePrueba()
	ent.rutas.cola.cargarPendientes()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	if op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, a, "A2")); !ok {
		t.Fatalf("raíz vacía ajena a la operación: estado=%s avisos=%q", op.Estado, op.Avisos)
	}
	comprobarQueNoAtasca(t, ent)
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.lista) != 1 || capa.lista[0] != p.ID {
		t.Fatalf("la apartada sigue en la capa, detrás: %v", capa.lista)
	}
}

func TestRev3OrigenYDestinoAMedias(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	de, a := filepath.Join(ent.raiz, "A"), filepath.Join(ent.raiz, "A2")
	for _, d := range []string{de, a} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(de, "01.flac"), filepath.Join(de, "02.flac"), filepath.Join(a, "01.flac")} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := &pendiente{ID: "copia0000000", Tipo: tipoMover, Seccion: 1, Mapa: map[string]string{de: a}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.cargarPendientes()
	op, _ := ent.rutas.ops.obtener(p.ID)
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if !op.Apartada || len(capa.descartados) != 0 || len(op.Avisos) == 0 {
		t.Fatalf("origen y destino a la vez queda apartada: %+v, descartados=%v", op, capa.descartados)
	}
}

func TestRev3ReindexadoRespetaElServidor(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	ent.rutas.esperaReindexarRetraso = 30 * time.Millisecond
	var mu sync.Mutex
	vistos := map[int64]string{}
	ent.rutas.reconstruir = func(_ context.Context, s plex.Servidor, sec indice.Seccion) error {
		mu.Lock()
		defer mu.Unlock()
		vistos[sec.ID] = s.MachineID
		return nil
	}
	h := ent.rutas.programarReindexado([]plexed.Seccion{{ID: 1}}, plex.Servidor{MachineID: "M1"})
	ent.rutas.programarReindexado([]plexed.Seccion{{ID: 2}}, plex.Servidor{MachineID: "M2"})
	<-h
	mu.Lock()
	defer mu.Unlock()
	if vistos[1] != "M1" || vistos[2] != "M2" {
		t.Fatalf("cada sección con su máquina: %v", vistos)
	}
}

func TestRev3ReconstruidoNoMiente(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.claves = map[int64]int64{101: 102}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 102, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}
	ent.rutas.reconstruir = func(context.Context, plex.Servidor, indice.Seccion) error {
		return fallo.Nuevo(502, "No se pudo conectar con Plex")
	}
	comprobarSinCerrar(t, ent, capa, esperarApartada(t, ent, renombrarCola(t, ent, a, "A2")))
}

// Cadena entre dos raíces: A(raíz1)→A2(raíz2)→A3(raíz1), disco ya en A3 y raíz2
// sin montar al arrancar. Al volver el volumen se juzgan juntas.
func TestRev3RedecidirVeLaCadena(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	raiz2 := dosRaices(t, ent)
	de, medio, fin := filepath.Join(ent.raiz, "A"), filepath.Join(raiz2, "A2"), filepath.Join(ent.raiz, "A3")
	if err := os.Mkdir(fin, 0o755); err != nil {
		t.Fatal(err)
	}
	p1 := &pendiente{ID: "cadena100000", Tipo: tipoMover, Seccion: 1, Mapa: map[string]string{de: medio}}
	p2 := &pendiente{ID: "cadena200000", Tipo: tipoMover, Seccion: 1, Mapa: map[string]string{medio: fin}}
	for _, p := range []*pendiente{p1, p2} {
		if err := ent.rutas.cola.anotar(p); err != nil {
			t.Fatal(err)
		}
	}
	ent.rutas.cola.cargarPendientes()
	if op, _ := ent.rutas.ops.obtener(p2.ID); !op.Apartada {
		t.Fatalf("la que encadena con una sin decidir también se aparta: %+v", op)
	}
	if err := os.WriteFile(filepath.Join(raiz2, "otra.flac"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.arrancar(plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"})
	esperarHasta(t, "que se asiente la cadena", func() bool {
		op, _ := ent.rutas.ops.obtener(p1.ID)
		return op.Estado == estadoListo || op.Estado == estadoFallo
	})
	op, _ := ent.rutas.ops.obtener(p1.ID)
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if op.Estado != estadoListo {
		t.Fatalf("la primera de la cadena, ya en disco, acaba en %s %q: descartados=%v", op.Estado, op.Error, capa.descartados)
	}
}

// Fichero de pendientes perdido y disco ya movido: el huérfano se descarta al
// confirmar otra operación, y el camino rápido no reconstruye.
func TestRev3HuerfanoDescartadoReconstruye(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.rutas.capa = &capaOrden{lista: []string{"huerfano0000"}}
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	op, ok := hastaListoCola(t, ent, renombrarCola(t, ent, a, "A2"))
	if !ok || !op.Reconstruido {
		t.Fatalf("huérfano descartado sin reconstrucción: %+v", op)
	}
}

func TestHayPendientesCuentaLoQueGuardaLaPapelera(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	cola := ent.rutas.cola
	if cola.hayPendientes() {
		t.Fatal("cola vacía")
	}
	cola.entrarDisco()
	if !cola.hayPendientes() {
		t.Error("una operación con el disco a medias cuenta")
	}
	cola.salirDisco()
	cola.mu.Lock()
	cola.procesando = true
	cola.mu.Unlock()
	if cola.hayPendientes() {
		t.Error("para el trabajador, su propio lote no cuenta")
	}
	if !cola.hayTrabajoEnCola() {
		t.Error("para las demás escrituras, el lote en curso cuenta")
	}
	cola.mu.Lock()
	cola.procesando = false
	cola.mu.Unlock()
	p := &pendiente{ID: "aparta000000", Tipo: tipoRenombrar, Maquina: "otra", Mapa: map[string]string{"/x": "/y"}}
	if err := cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	cola.apartarGrupo([]*pendiente{p}, "aviso", false)
	if !cola.hayPendientes() {
		t.Error("una apartada cuenta")
	}
}

func TestBorradoNoVaciaLaPapeleraConApartada(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	a, b, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.WriteHeader(403)
	}))
	esperarApartada(t, ent, renombrarCola(t, ent, a, "A2"))
	ent.plex.alEscanear = nil
	m := ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{b}}).esperarEstado(t, 202)
	id := m["operacion"].(string)
	esperarHasta(t, "que acabe el borrado", func() bool { return ent.operacion(id).Estado == estadoListo })
	ent.plex.mu.Lock()
	defer ent.plex.mu.Unlock()
	if len(ent.plex.vaciadas) != 0 {
		t.Fatalf("la apartada aún necesita la papelera: vaciadas=%v", ent.plex.vaciadas)
	}
}

func TestDescartarApartadaCierraYReconstruye(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	preparaCaidaParcial(t, ent, ident, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.WriteHeader(403)
	}))
	id := renombrarCola(t, ent, a, "A2")
	esperarApartada(t, ent, id)
	ruta := "/api/edicion/operaciones/" + id + "/descartar"
	ent.json("POST", ruta, map[string]any{}).esperarEstado(t, 200)
	op := ent.operacion(id)
	if op.Estado != estadoFallo || op.Apartada || !strings.Contains(op.Error, "Descartada") {
		t.Fatalf("cierra en fallo y lo dice: %+v", op)
	}
	if existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Error("la operación debía salir del fichero")
	}
	capa.mu.Lock()
	confirmados := len(capa.confirmados)
	capa.mu.Unlock()
	if confirmados != 1 {
		t.Errorf("el disco manda: se confirma la capa, confirmados=%d", confirmados)
	}
	ent.rutas.esperarFondo()
	ent.mu.Lock()
	reconstrucciones := len(ent.reindexadas)
	ent.mu.Unlock()
	if reconstrucciones == 0 {
		t.Error("descartar debe reconstruir la base")
	}
	ent.json("POST", ruta, map[string]any{}).esperarEstado(t, 404)
}

func TestDescartarSinDecidirRetiraLaCapa(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	raiz2 := dosRaices(t, ent)
	p := &pendiente{ID: "vacia0000000", Tipo: tipoRenombrar, Seccion: 1,
		Mapa: map[string]string{filepath.Join(raiz2, "X"): filepath.Join(raiz2, "X2")}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	// Plazo largo: que el trabajador no la esté juzgando al descartarla. La primera
	// petición trae sesión nueva, que hace volver lo apartado una vez.
	ent.rutas.reintentosPlex = []time.Duration{time.Hour}
	ent.rutas.cola.cargarPendientes()
	ent.json("POST", "/api/edicion/operaciones/noexiste/descartar", map[string]any{}).esperarEstado(t, 404)
	esperarHasta(t, "que siga apartada", func() bool {
		cola := ent.rutas.cola
		cola.mu.Lock()
		defer cola.mu.Unlock()
		guardada := cola.todos[p.ID]
		return guardada != nil && guardada.apartada && guardada.proximo.After(time.Now())
	})
	ent.json("POST", "/api/edicion/operaciones/"+p.ID+"/descartar", map[string]any{}).esperarEstado(t, 200)
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.descartados) != 1 || len(capa.confirmados) != 0 {
		t.Fatalf("sin saber si llegó al disco se retira, no se confirma: descartados=%v confirmados=%v", capa.descartados, capa.confirmados)
	}
}

func TestDescartarSoloLoApartado(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	p := &pendiente{ID: "enmarcha0000", Tipo: tipoRenombrar, Mapa: map[string]string{"/x": "/y"}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.json("POST", "/api/edicion/operaciones/"+p.ID+"/descartar", map[string]any{}).esperarEstado(t, 409)
}

func TestRev4BorradoNoVaciaConApartadaEnVuelo(t *testing.T) {
	ent, _, ident, pc := entornoCola(t)
	a, b, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.claves = map[int64]int64{101: 102}
	ent.rutas.reintentosPlex = []time.Duration{time.Hour}
	pc.caer(fallo.Nuevo(502, "Plex no contesta"))
	pausa := &identPausaReasignarCola{identidadCola: ident, entro: make(chan struct{}), sigue: make(chan struct{})}
	ent.rutas.identidad = pausa
	defer close(pausa.sigue)
	id := renombrarCola(t, ent, a, "A2")
	esperarApartada(t, ent, id)

	entroB, sigueB := make(chan struct{}), make(chan struct{})
	padreB := filepath.Dir(b)
	var una sync.Once
	ent.plex.mu.Lock()
	ent.plex.alEscanear = func(carpeta string) {
		if carpeta == padreB {
			una.Do(func() { close(entroB) })
			<-sigueB
			return
		}
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 102, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}
	ent.plex.mu.Unlock()
	m := ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{b}}).esperarEstado(t, 202)
	idB := m["operacion"].(string)
	<-entroB
	// Vuelve Plex: la apartada regresa con una sesión nueva, igual que al vencer su plazo.
	pc.caer(nil)
	srv, _ := ent.rutas.cola.servidor()
	srv.Token = "NUEVO"
	ent.rutas.cola.arrancar(srv)
	<-pausa.entro
	close(sigueB)
	esperarHasta(t, "borrado acabado", func() bool {
		est := ent.operacion(idB).Estado
		return est == estadoListo || est == estadoFallo
	})
	ent.plex.mu.Lock()
	defer ent.plex.mu.Unlock()
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("papelera vaciada con la apartada sin casar: %v", ent.plex.vaciadas)
	}
}

// El trabajador tampoco vacía mientras otra escritura tiene el turno.
func TestRev4LoteNoVaciaConOtraEscrituraEnCurso(t *testing.T) {
	ent, _, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.claves = map[int64]int64{101: 102}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 102, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}
	pausa := &identPausaReasignarCola{identidadCola: ident, entro: make(chan struct{}), sigue: make(chan struct{})}
	ent.rutas.identidad = pausa
	id := renombrarCola(t, ent, a, "A2")
	<-pausa.entro
	ent.rutas.turno <- struct{}{}
	defer func() { <-ent.rutas.turno }()
	close(pausa.sigue)
	esperarHasta(t, "operación lista", func() bool { return ent.operacion(id).Estado == estadoListo })
	ent.plex.mu.Lock()
	defer ent.plex.mu.Unlock()
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("vaciada con otra escritura en curso: %v", ent.plex.vaciadas)
	}
}

func TestRev4RejuzgarSinDestinoCierraLaOperacion(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	raiz2 := dosRaices(t, ent)
	x, x2 := filepath.Join(raiz2, "X"), filepath.Join(raiz2, "X2")
	p := &pendiente{ID: "fa0000000000", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{x: x2}}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.reintentosPlex = []time.Duration{20 * time.Millisecond}
	ent.rutas.cola.cargarPendientes()
	if op, _ := ent.rutas.ops.obtener(p.ID); !op.Apartada {
		t.Fatalf("no quedó apartada: %+v", op)
	}
	if err := os.MkdirAll(x, 0o755); err != nil {
		t.Fatal(err)
	}
	esperarHasta(t, "que se cierre", func() bool {
		op, _ := ent.rutas.ops.obtener(p.ID)
		return op.Estado == estadoFallo
	})
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.descartados) != 1 {
		t.Errorf("debe salir de la capa: %v", capa.descartados)
	}
	if asiento, ok := ent.rutas.registro.buscar(p.ID); !ok || asiento.Estado != estadoFallo {
		t.Errorf("el cierre debe quedar en el registro: %+v", asiento)
	}
}

// identRechazada es un Plex que rechaza devolver lo perdido, con un 4xx.
type identRechazada struct{ *identidadCola }

func (i identRechazada) Reasignar(context.Context, plex.Servidor, identidad.Foto, map[string]string) (identidad.Informe, error) {
	return identidad.Informe{Fallo: fallo.Nuevo(403, "Plex rechaza")}, nil
}

func TestRev4DescartarEntreSeccionesReconstruye(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	otra := dosRaices(t, ent)
	ent.plex.secciones = []plexed.Seccion{
		{ID: 1, Titulo: "Uno", Ubicaciones: []string{ent.raiz}},
		{ID: 2, Titulo: "Dos", Ubicaciones: []string{otra}},
	}
	origen, destino := filepath.Join(ent.raiz, "ROCK", "A"), filepath.Join(otra, "DEST")
	for _, d := range []string{origen, destino} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	discoDeUnaPista(t, ent, ident, origen)
	ent.rutas.identidad = identRechazada{ident}
	m := ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{origen}, "destino": destino}).esperarEstado(t, 202)
	id := m["operacion"].(string)
	esperarApartada(t, ent, id)
	ent.json("POST", "/api/edicion/operaciones/"+id+"/descartar", map[string]any{}).esperarEstado(t, 200)
	esperarHasta(t, "que reconstruya la otra sección", func() bool {
		ent.mu.Lock()
		defer ent.mu.Unlock()
		return slices.Contains(ent.reindexadas, 2)
	})
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) != 0 {
		t.Errorf("entre secciones no hay capa: %v", capa.apuntados)
	}
}

func TestRev4DescarteFallidoConservaLaVuelta(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.rutas.reintentosPlex = []time.Duration{100 * time.Millisecond}
	pc.caer(fallo.Nuevo(502, "Plex no contesta"))
	id := renombrarCola(t, ent, a, "A2")
	esperarApartada(t, ent, id)
	capa.mu.Lock()
	capa.errConfirm = errors.New("disco lleno")
	capa.mu.Unlock()
	esperarHasta(t, "que descartar falle", func() bool {
		return ent.json("POST", "/api/edicion/operaciones/"+id+"/descartar", map[string]any{}).estado != http.StatusConflict
	})
	capa.mu.Lock()
	capa.errConfirm = nil
	capa.mu.Unlock()
	pc.caer(nil)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	esperarHasta(t, "que vuelva sola", func() bool { return ent.operacion(id).Estado == estadoListo })
}

// Un descarte fallido tampoco da plazo a lo que no lo tenía: un 4xx sigue esperando
// a una sesión nueva.
func TestRev4DescarteFallidoNoDaPlazoAUn4xx(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	discoDeUnaPista(t, ent, ident, a)
	ent.rutas.identidad = identRechazada{ident}
	id := renombrarCola(t, ent, a, "A2")
	esperarApartada(t, ent, id)
	capa.mu.Lock()
	capa.errConfirm = errors.New("disco lleno")
	capa.mu.Unlock()
	if res := ent.json("POST", "/api/edicion/operaciones/"+id+"/descartar", map[string]any{}); res.estado != http.StatusInternalServerError {
		t.Fatalf("estado %d: %s", res.estado, res.cuerpo)
	}
	cola := ent.rutas.cola
	cola.mu.Lock()
	defer cola.mu.Unlock()
	if p := cola.todos[id]; p == nil || !p.apartada || !p.proximo.IsZero() {
		t.Fatalf("debe seguir apartada y sin plazo: %+v", p)
	}
}

func TestRev4ColaSinGuardarNoDejaFantasma(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	ruta := ent.rutas.cola.ruta
	if err := os.MkdirAll(filepath.Join(ruta, "ocupa"), 0o755); err != nil {
		t.Fatal(err)
	}
	id1 := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "primera en fallo", func() bool { return ent.operacion(id1).Estado == estadoFallo })
	if !existe(a) {
		t.Fatal("sin poder guardar la cola no se toca el disco")
	}
	ent.json("POST", "/api/edicion/operaciones/"+id1+"/descartar", map[string]any{}).esperarEstado(t, 404)
	if err := os.RemoveAll(ruta); err != nil {
		t.Fatal(err)
	}
	id2 := renombrarCola(t, ent, a, "A2")
	esperarHasta(t, "que la segunda no quede retenida", func() bool {
		est := ent.operacion(id2).Estado
		return est != estadoEnCola && est != estadoFallo
	})
}

func TestRev4CaidaEnPasarDetrasVuelveAApuntar(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	a2 := filepath.Dir(nuevo)
	if err := os.Rename(a, a2); err != nil {
		t.Fatal(err)
	}
	// Estado tras caer entre DescartarRutas y ApuntarRutas: guardada, fuera de la capa.
	p := &pendiente{ID: "ca0000000000", Tipo: tipoRenombrar, Seccion: 1, Mapa: map[string]string{a: a2}, Foto: ident.foto}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.cargarPendientes()
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) != 1 || capa.apuntados[0].De != a || capa.apuntados[0].A != a2 {
		t.Fatalf("al arrancar se vuelve a apuntar lo que llegó: %+v", capa.apuntados)
	}
}

// Una operación que ya tocó el disco sigue adelante aunque no se haya podido
// guardar: el trabajador la tiene que encontrar.
func TestRev4PublicarConservaLaQueNoSePudoGuardar(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	cola := ent.rutas.cola
	if err := os.MkdirAll(filepath.Join(cola.ruta, "ocupa"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := &pendiente{ID: "noguardada00", Tipo: tipoRenombrar, Maquina: "otra", Mapa: map[string]string{"/x": "/y"}}
	if err := cola.anotar(p); err == nil {
		t.Fatal("con la ruta ocupada, anotar debe fallar")
	}
	cola.publicarListo(p, func() {})
	cola.mu.Lock()
	defer cola.mu.Unlock()
	if cola.todos[p.ID] != p {
		t.Fatal("publicada pero desconocida para la cola")
	}
}
