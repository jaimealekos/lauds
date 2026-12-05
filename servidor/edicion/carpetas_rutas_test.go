package edicion

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// carpetasDePrueba crea <raiz>/ROCK/A (con un fichero), <raiz>/POP/B y
// <raiz>/DEST, y devuelve esas tres rutas más A.
func (e *entorno) carpetasDePrueba() (a, b, destino string) {
	e.t.Helper()
	a = filepath.Join(e.raiz, "ROCK", "A")
	b = filepath.Join(e.raiz, "POP", "B")
	destino = filepath.Join(e.raiz, "DEST")
	for _, d := range []string{a, b, destino} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			e.t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(a, "x.txt"), []byte("x"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return a, b, destino
}

func TestListarCarpetas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, _, _ := ent.carpetasDePrueba()

	raices := ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/carpetas"}).esperarEstado(t, 200)
	if raices["ruta"] != "" && raices["padre"] != "" {
		t.Errorf("las raíces no tienen padre: %v", raices)
	}
	lista := raices["carpetas"].([]any)
	if len(lista) != 1 || lista[0].(map[string]any)["ruta"] != ent.raiz {
		t.Errorf("raíces %v", lista)
	}

	listado := ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/carpetas?ruta=" + url.QueryEscape(filepath.Dir(a))}).esperarEstado(t, 200)
	hijas := listado["carpetas"].([]any)
	if len(hijas) != 1 || hijas[0].(map[string]any)["nombre"] != "A" {
		t.Errorf("listado %v", listado)
	}
	if len(ent.rutas.turno) != 0 || len(ent.asientosOVacio()) != 0 {
		t.Error("listar no usa el turno ni deja asiento")
	}
}

// asientosOVacio lee el registro si existe.
func (e *entorno) asientosOVacio() []Asiento {
	if !existe(filepath.Join(e.datos, carpetaEdicion, ficheroRegistro)) {
		return nil
	}
	return e.asientos()
}

func TestCrearCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	res := ent.json("POST", "/api/edicion/carpetas", map[string]any{"padre": ent.raiz, "nombre": "Nueva"})
	m := res.esperarEstado(t, http.StatusCreated)
	ruta := filepath.Join(ent.raiz, "Nueva")
	if m["ruta"] != ruta || !existe(ruta) {
		t.Fatalf("respuesta %v", m)
	}
	op := ent.operacion(m["operacion"].(string))
	if op.Estado != estadoListo || !op.Deshacible {
		t.Errorf("operación %+v", op)
	}
	asiento := ent.ultimoAsiento()
	if asiento.Tipo != tipoCrearCarpeta || len(asiento.Inversa) != 1 || asiento.Inversa[0].Tipo != pasoBorrarCarpetaVacia {
		t.Fatalf("asiento %+v", asiento)
	}
	if len(ent.plex.escaneos) != 0 || len(ent.reindexadas) != 0 {
		t.Error("crear una carpeta no asienta nada en segundo plano")
	}

	ent.json("POST", "/api/edicion/carpetas", map[string]any{"padre": ent.raiz, "nombre": "nueva"}).
		esperarError(t, http.StatusConflict, "Ya hay algo llamado «nueva» en esa carpeta")
}

func TestRenombrarCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, _, _ := ent.carpetasDePrueba()
	nueva := filepath.Join(filepath.Dir(a), "A2")

	res := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"})
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if m["ruta"] != nueva || existe(a) || !existe(nueva) {
		t.Fatalf("no se renombró: %v", m)
	}
	if !reflect.DeepEqual(ent.ident.fotos, [][]string{{a}}) || !reflect.DeepEqual(ent.ident.reasignaciones, []map[string]string{{a: nueva}}) {
		t.Errorf("identidad: fotos %v reasignaciones %v", ent.ident.fotos, ent.ident.reasignaciones)
	}
	if !reflect.DeepEqual(ent.plex.escaneos, []string{filepath.Dir(a)}) || len(ent.plex.vaciadas) != 1 {
		t.Errorf("Plex: escaneos %v papeleras %v", ent.plex.escaneos, ent.plex.vaciadas)
	}
	asiento := ent.ultimoAsiento()
	if len(asiento.Inversa) != 1 || asiento.Inversa[0].Tipo != pasoRenombrar {
		t.Fatalf("asiento %+v", asiento)
	}
	var cuerpo cuerpoRenombrar
	json.Unmarshal(asiento.Inversa[0].Cuerpo, &cuerpo)
	if cuerpo != (cuerpoRenombrar{Ruta: nueva, Nombre: "A"}) {
		t.Errorf("inversa %+v", cuerpo)
	}

	ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": nueva, "nombre": "mal:nombre"}).
		esperarError(t, http.StatusBadRequest, "El nombre no puede llevar «:»")
}

func TestMoverCarpetasDeDistintoPadre(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, b, destino := ent.carpetasDePrueba()

	res := ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{a, b}, "destino": destino})
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if len(m["movidas"].([]any)) != 2 || !existe(filepath.Join(destino, "A", "x.txt")) || !existe(filepath.Join(destino, "B")) {
		t.Fatalf("no se movieron: %v", m)
	}
	if existe(a) || existe(b) {
		t.Error("los orígenes tenían que desaparecer")
	}
	asiento := ent.ultimoAsiento()
	if len(asiento.Inversa) != 2 || asiento.Inversa[0].Tipo != pasoMover || asiento.Inversa[1].Tipo != pasoMover {
		t.Fatalf("la inversa tiene un paso por padre: %+v", asiento.Inversa)
	}
	want := []string{filepath.Dir(a), filepath.Dir(b), destino}
	for _, esperada := range want {
		encontrada := false
		for _, e := range ent.plex.escaneos {
			encontrada = encontrada || e == esperada
		}
		if !encontrada {
			t.Errorf("falta escanear %s (escaneos %v)", esperada, ent.plex.escaneos)
		}
	}

	// Deshacer devuelve las dos carpetas a sus padres.
	ent.terminada(ent.pedir(peticion{metodo: "POST", ruta: "/api/edicion/operaciones/" + asiento.ID + "/deshacer"}), http.StatusAccepted)
	if !existe(filepath.Join(a, "x.txt")) || !existe(b) || existe(filepath.Join(destino, "A")) {
		t.Error("deshacer no devolvió las carpetas a su sitio")
	}
}

func TestBorrarCarpetas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, b, _ := ent.carpetasDePrueba()

	res := ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{a, b}})
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	var detalle map[string]any
	if err := json.Unmarshal(ent.ultimoAsiento().Detalle, &detalle); err != nil {
		t.Fatal(err)
	}
	if detalle["borradas"] != float64(2) || existe(a) || existe(b) {
		t.Fatalf("no se borraron: %v", detalle)
	}
	op := ent.operacion(m["operacion"].(string))
	if op.Estado != estadoListo || op.Deshacible {
		t.Errorf("borrar no se puede deshacer: %+v", op)
	}
	if asiento := ent.ultimoAsiento(); asiento.Inversa != nil || asiento.Tipo != tipoBorrarCarpetas {
		t.Errorf("asiento %+v", asiento)
	}
	if len(ent.plex.vaciadas) != 1 {
		t.Errorf("papeleras %v", ent.plex.vaciadas)
	}
}

func TestRutasFueraDeLaBiblioteca(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.carpetasDePrueba()
	fuera := t.TempDir()

	ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": ent.raiz, "nombre": "X"}).
		esperarError(t, http.StatusBadRequest, "No se puede cambiar una carpeta raíz de la biblioteca")
	ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": fuera, "nombre": "X"}).
		esperarError(t, http.StatusBadRequest, "Esa carpeta está fuera de la biblioteca de música")
	// El borrado responde 202 al momento (en segundo plano) y falla al validar:
	// la carpeta de fuera no se toca.
	m := ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{ent.raiz + "X"}}).
		esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoFallo ||
		!strings.Contains(op.Error, "fuera de la biblioteca") {
		t.Errorf("borrar una carpeta de fuera tenía que fallar: %+v", op)
	}
	ent.json("POST", "/api/edicion/carpetas", map[string]any{"padre": "relativa", "nombre": "X"}).
		esperarError(t, http.StatusBadRequest, "La ruta tiene que ser absoluta")
	if len(ent.ident.fotos) != 0 {
		t.Error("con la ruta rechazada no se toma ninguna foto")
	}
}

func TestBorrarDiscoSoloEnSuCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	if err := os.WriteFile(filepath.Join(carpeta, "folder.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ent.json("DELETE", "/api/edicion/disco/100", nil)
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	var detalle map[string]any
	if err := json.Unmarshal(ent.ultimoAsiento().Detalle, &detalle); err != nil {
		t.Fatal(err)
	}
	if detalle["borrados"] != float64(3) || existe(carpeta) {
		t.Fatalf("tenía que borrarse la carpeta entera: %v", detalle)
	}
	if len(ent.plex.vaciadas) != 1 || !reflect.DeepEqual(ent.plex.escaneos, []string{filepath.Dir(carpeta)}) {
		t.Errorf("Plex: papeleras %v escaneos %v", ent.plex.vaciadas, ent.plex.escaneos)
	}
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoListo || op.Deshacible {
		t.Errorf("operación %+v", op)
	}
}

// TestBorrarDiscoNoEsperaAlTurno: con el asentar de una edición anterior
// bloqueado y el turno cogido, la DELETE responde 202 al momento (la operación
// queda «en cola») y el borrado se completa en cuanto se suelta el turno. Si la
// petición volviera a esperar el turno, se quedaría colgada (tarea 70).
func TestBorrarDiscoNoEsperaAlTurno(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.plex.entroEscaneo = make(chan struct{}, 4)
	ent.plex.bloqueoEscaneo = make(chan struct{})

	// Una edición previa asienta y retiene el turno en su escaneo, bloqueado.
	ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Uno"}}).
		esperarEstado(t, http.StatusAccepted)
	<-ent.plex.entroEscaneo

	// El borrado encola la operación y responde 202 sin esperar al turno.
	listo := make(chan respuesta, 1)
	go func() { listo <- ent.json("DELETE", "/api/edicion/disco/100", nil) }()
	var res respuesta
	select {
	case res = <-listo:
	case <-time.After(2 * time.Second):
		t.Fatal("el borrado esperó al turno: el 202 tiene que salir antes")
	}
	m := res.esperarEstado(t, http.StatusAccepted)
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoEnCola {
		t.Errorf("mientras espera turno la operación tiene que estar en cola: %+v", op)
	}
	if !existe(carpeta) {
		t.Fatal("los ficheros no se pueden borrar antes de soltarse el turno")
	}

	close(ent.plex.bloqueoEscaneo)
	ent.rutas.esperarFondo()
	if existe(carpeta) {
		t.Error("al soltarse el turno, el borrado tenía que completarse")
	}
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoListo {
		t.Errorf("la operación tenía que acabar lista: %+v", op)
	}
}

// TestBorrarDiscoTerminaSinLaPeticion: la petición se cancela justo después del
// 202 (el navegador recarga); el borrado sigue en su gorrutina con contexto
// propio y termina igual (tarea 70).
func TestBorrarDiscoTerminaSinLaPeticion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()

	ctx, cancelar := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodDelete, "/api/edicion/disco/100", nil)
	req.Header.Set("X-GB", "1")
	req.Header.Set("Cookie", "gbsid="+ent.cookie)
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()
	if !ent.router.Atender(rr, req) {
		t.Fatal("la petición no fue atendida")
	}
	if rr.Code != http.StatusAccepted {
		t.Fatalf("estado %d, quería 202: %s", rr.Code, rr.Body.String())
	}
	cancelar() // el navegador se va o recarga: la petición muere
	ent.rutas.esperarFondo()
	if existe(carpeta) {
		t.Error("el borrado tenía que completarse aunque muera la petición")
	}
	if asiento := ent.ultimoAsiento(); asiento.Estado != estadoListo {
		t.Errorf("asiento %+v", asiento)
	}
}

func TestBorrarDiscoConOtroDiscoEnLaCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ajeno := filepath.Join(carpeta, "CD1", "otro-disco.flac")
	if err := os.WriteFile(ajeno, flacMinimo(), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ent.json("DELETE", "/api/edicion/disco/100", nil)
	res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	var detalle map[string]any
	if err := json.Unmarshal(ent.ultimoAsiento().Detalle, &detalle); err != nil {
		t.Fatal(err)
	}
	if detalle["borrados"] != float64(3) {
		t.Errorf("borrados %v", detalle["borrados"])
	}
	if !existe(ajeno) || existe(filepath.Join(carpeta, "CD1", "01.flac")) || existe(filepath.Join(carpeta, "CD2", "01.mp3")) {
		t.Error("solo tenían que borrarse los ficheros de este disco")
	}
	if !reflect.DeepEqual(ent.plex.escaneos, []string{carpeta}) {
		t.Errorf("se escanea la carpeta, que sigue existiendo: %v", ent.plex.escaneos)
	}
}

func TestBorrarPistaSuelta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()

	res := ent.json("POST", "/api/edicion/disco/100/borrar-pistas", map[string]any{"pistas": []int64{clavePista2}})
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if m["borradas"] != float64(1) {
		t.Fatalf("borradas %v", m["borradas"])
	}
	if _, hay := m["disco"]; hay {
		t.Errorf("borrar una pista no es borrar el disco: %v", m)
	}
	if existe(filepath.Join(carpeta, "CD1", "02.flac")) {
		t.Error("la pista borrada sigue en el disco")
	}
	if !existe(filepath.Join(carpeta, "CD1", "01.flac")) || !existe(filepath.Join(carpeta, "CD2", "01.mp3")) {
		t.Error("solo tenía que borrarse una pista")
	}
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoListo || op.Deshacible || op.Tipo != tipoBorrarPistas {
		t.Errorf("operación %+v", op)
	}
	if asiento := ent.ultimoAsiento(); asiento.Inversa != nil || asiento.Tipo != tipoBorrarPistas {
		t.Errorf("asiento %+v", asiento)
	}
	if !reflect.DeepEqual(ent.plex.escaneos, []string{carpeta}) || len(ent.plex.vaciadas) != 1 {
		t.Errorf("Plex: escaneos %v papeleras %v", ent.plex.escaneos, ent.plex.vaciadas)
	}
}

func TestBorrarTodasLasPistasBorraElDisco(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()

	res := ent.json("POST", "/api/edicion/disco/100/borrar-pistas",
		map[string]any{"pistas": []int64{clavePista1, clavePista2, clavePista3}})
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if m["disco"] != true || m["borrados"] != float64(3) {
		t.Fatalf("pedir todas las pistas tenía que borrar el disco: %v", m)
	}
	if existe(carpeta) {
		t.Error("la carpeta tenía que borrarse entera")
	}
}

func TestBorrarPistasRechazaClaveAjena(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()

	ent.json("POST", "/api/edicion/disco/100/borrar-pistas", map[string]any{"pistas": []int64{clavePista1, 999}}).
		esperarError(t, http.StatusBadRequest, "La pista 999 no es de ese disco")
	if !existe(filepath.Join(ent.raiz, "ROCK", "Artista - 1979 - Titulo [FLAC]", "CD1", "01.flac")) {
		t.Error("una pista ajena no borra nada")
	}
}

func TestBorrarPistasRechazaListaVacia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()

	ent.json("POST", "/api/edicion/disco/100/borrar-pistas", map[string]any{"pistas": []int64{}}).
		esperarError(t, http.StatusBadRequest, mensajeSinPistasPedidas)
}
