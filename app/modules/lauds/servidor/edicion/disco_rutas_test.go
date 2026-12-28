package edicion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
)

// rutasDeLaTabla son todas las rutas de la API, con una clave o un id de
// ejemplo, para las pruebas de sesión y de módulo apagado.
var rutasDeLaTabla = []struct{ metodo, ruta string }{
	{"GET", "/api/edicion/disco/100"},
	{"PUT", "/api/edicion/disco/100"},
	{"PUT", "/api/edicion/disco/100/caratula"},
	{"DELETE", "/api/edicion/disco/100"},
	{"GET", "/api/edicion/carpetas"},
	{"POST", "/api/edicion/carpetas"},
	{"PUT", "/api/edicion/carpetas/renombrar"},
	{"PUT", "/api/edicion/carpetas/mover"},
	{"POST", "/api/edicion/carpetas/borrar"},
	{"GET", "/api/edicion/operaciones"},
	{"GET", "/api/edicion/operaciones/aaaaaaaaaaaa"},
	{"POST", "/api/edicion/operaciones/aaaaaaaaaaaa/deshacer"},
}

func TestSinSesionTodasLas401(t *testing.T) {
	ent := nuevoEntorno(t, true)
	for _, r := range rutasDeLaTabla {
		res := ent.pedir(peticion{metodo: r.metodo, ruta: r.ruta, cookie: "-"})
		if res.estado != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión: %d, quería 401", r.metodo, r.ruta, res.estado)
		}
	}
}

func TestModuloApagadoTodasLas409(t *testing.T) {
	ent := nuevoEntorno(t, false)
	for _, r := range rutasDeLaTabla {
		res := ent.pedir(peticion{metodo: r.metodo, ruta: r.ruta})
		res.esperarError(t, http.StatusConflict, "El módulo Edición está apagado: actívalo en Ajustes › Sonido › Módulos")
	}
}

func TestClaveInvalida(t *testing.T) {
	ent := nuevoEntorno(t, true)
	for _, clave := range []string{"0", "-3", "abc"} {
		ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/disco/" + clave}).
			esperarError(t, http.StatusBadRequest, "Clave inválida")
	}
}

func TestLeerDisco(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()

	var disco discoJSON
	res := ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/disco/100"})
	if err := json.Unmarshal(res.cuerpo, &disco); err != nil || res.estado != 200 {
		t.Fatalf("respuesta %d %s", res.estado, res.cuerpo)
	}
	if disco.Carpeta != carpeta || disco.NombreCarpeta != "Artista - 1979 - Titulo [FLAC]" {
		t.Errorf("carpeta %q / %q", disco.Carpeta, disco.NombreCarpeta)
	}
	if disco.Disco.Titulo != "Titulo" || disco.Disco.Artista != "Artista" || disco.Disco.Anio != 1979 || disco.Disco.Genero != "" {
		t.Errorf("valores de disco %+v", disco.Disco)
	}
	if !reflect.DeepEqual(disco.VariosValores, []string{"genero"}) {
		t.Errorf("variosValores %v, quería [genero]", disco.VariosValores)
	}
	claves := []int64{}
	for _, p := range disco.Pistas {
		claves = append(claves, p.Clave)
		if !p.Editable {
			t.Errorf("la pista %d debería ser editable", p.Clave)
		}
	}
	if !reflect.DeepEqual(claves, []int64{clavePista1, clavePista2, clavePista3}) {
		t.Errorf("orden de pistas %v", claves)
	}
	if disco.Pistas[2].Formato != "mp3" || disco.Pistas[2].Disco != 2 || disco.Pistas[0].Fichero != "01.flac" {
		t.Errorf("pistas %+v", disco.Pistas)
	}
	if disco.Caratula {
		t.Error("sin imagen ni cover.jpg, caratula debería ser false")
	}
}

func TestLeerDiscoConPistaNoEditable(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	m4a := filepath.Join(carpeta, "CD2", "02.m4a")
	if err := os.WriteFile(m4a, []byte("no es audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	pistas := append(ent.plex.pistas[claveDisco], pistaPlexDe(104, m4a, "Cuatro", 2, 2))
	ent.plex.pistas[claveDisco] = pistas
	if err := os.WriteFile(filepath.Join(carpeta, "Cover.JPG"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	var disco discoJSON
	res := ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/disco/100"})
	if err := json.Unmarshal(res.cuerpo, &disco); err != nil || res.estado != 200 {
		t.Fatalf("respuesta %d %s", res.estado, res.cuerpo)
	}
	ultima := disco.Pistas[len(disco.Pistas)-1]
	if ultima.Clave != 104 || ultima.Editable || ultima.Formato != "otro" || ultima.Titulo != "Cuatro" || ultima.Numero != 2 {
		t.Errorf("pista no editable %+v", ultima)
	}
	if !disco.Caratula {
		t.Error("con Cover.JPG en la carpeta, caratula debería ser true")
	}
}

func TestLeerDiscoSinPistas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/disco/999"}).
		esperarError(t, http.StatusNotFound, "Ese disco no tiene pistas en Plex")
}

func TestEditarTituloDeDisco(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	m := res.esperarEstado(t, http.StatusAccepted)
	if m["carpeta"] != carpeta {
		t.Errorf("carpeta %v, quería %v", m["carpeta"], carpeta)
	}
	ent.rutas.esperarFondo()
	op := ent.operacion(m["operacion"].(string))
	if op.Estado != estadoListo || !op.Deshacible || op.Tipo != tipoEditar {
		t.Errorf("operación %+v", op)
	}
	for _, f := range []string{"CD1/01.flac", "CD1/02.flac", "CD2/01.mp3"} {
		if got := ent.etiquetasDe(filepath.Join(carpeta, filepath.FromSlash(f))).Disco; got != "Nuevo" {
			t.Errorf("%s: disco %q, quería Nuevo", f, got)
		}
	}
	if len(ent.plex.refrescos) != 1 || ent.plex.refrescos[0] != claveDisco {
		t.Errorf("refrescos %v", ent.plex.refrescos)
	}
	if !reflect.DeepEqual(ent.plex.escaneos, []string{carpeta}) {
		t.Errorf("escaneos %v", ent.plex.escaneos)
	}
	if !reflect.DeepEqual(ent.reindexadas, []int64{1}) {
		t.Errorf("secciones reindexadas %v", ent.reindexadas)
	}
	if len(ent.plex.fijados) != 1 || ent.plex.fijados[0].campos["title"] != "Nuevo" {
		t.Errorf("campos fijados en Plex %+v", ent.plex.fijados)
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("editar sin cambiar de carpeta no vacía la papelera: %v", ent.plex.vaciadas)
	}

	asiento := ent.ultimoAsiento()
	if asiento.Tipo != tipoEditar || asiento.Estado != estadoListo || asiento.Usuario != "ana" || asiento.ID != op.ID {
		t.Errorf("asiento %+v", asiento)
	}
	if len(asiento.Inversa) != 1 || asiento.Inversa[0].Tipo != pasoEditar || asiento.Inversa[0].Clave != claveDisco {
		t.Fatalf("inversa %+v", asiento.Inversa)
	}
	var cuerpo cuerpoEditar
	if err := json.Unmarshal(asiento.Inversa[0].Cuerpo, &cuerpo); err != nil || len(cuerpo.Pistas) != 3 {
		t.Fatalf("cuerpo de la inversa %s", asiento.Inversa[0].Cuerpo)
	}
	if v := cuerpo.Pistas[0].TituloDisco; v == nil || *v != "Titulo" {
		t.Errorf("la inversa tiene que traer el título viejo: %s", asiento.Inversa[0].Cuerpo)
	}
}

func TestEditarCamposDePista(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"pistas": []any{map[string]any{"clave": clavePista2, "titulo": "Segunda", "numero": 5, "disco": 3, "artista": "Otro"}},
	})
	ent.terminada(res, http.StatusAccepted)
	et := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "02.flac"))
	if et.Titulo != "Segunda" || et.NumeroPista != 5 || et.NumeroDisco != 3 || et.Artista != "Otro" {
		t.Errorf("etiquetas %+v", et)
	}
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Titulo; got != "Uno" {
		t.Errorf("la pista 1 no debía cambiar: %q", got)
	}
	campos := ent.plex.fijados[len(ent.plex.fijados)-1].campos
	if campos["title"] != "Segunda" || campos["index"] != "5" || campos["parentIndex"] != "3" || campos["originalTitle"] != "Otro" {
		t.Errorf("campos de Plex %v", campos)
	}
}

func TestEditarPistaNoEditableSoloEnPlex(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	m4a := filepath.Join(carpeta, "CD2", "02.m4a")
	if err := os.WriteFile(m4a, []byte("no es audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	ent.plex.pistas[claveDisco] = append(ent.plex.pistas[claveDisco], pistaPlexDe(104, m4a, "Cuatro", 2, 2))

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"pistas": []any{map[string]any{"clave": 104, "titulo": "Cuarta"}},
	})
	ent.terminada(res, http.StatusAccepted)
	if len(ent.plex.fijados) != 1 || ent.plex.fijados[0].clave != 104 || ent.plex.fijados[0].campos["title"] != "Cuarta" {
		t.Errorf("fijados %+v", ent.plex.fijados)
	}
	if len(ent.plex.refrescos) != 0 {
		t.Errorf("sin etiquetas escritas no se refresca: %v", ent.plex.refrescos)
	}
}

func TestEditarValidaElCuerpo(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	casos := []struct {
		nombre  string
		cuerpo  string
		estado  int
		mensaje string
	}{
		{"campo de disco desconocido", `{"disco":{"x":1}}`, 400, "Campo desconocido: «x»"},
		{"campo de pista desconocido", `{"pistas":[{"clave":101,"genero":"a"}]}`, 400, "Campo desconocido: «genero»"},
		{"año fuera de rango", `{"disco":{"anio":10000}}`, 400, "«anio» tiene que ser un entero entre 0 y 9999"},
		{"número negativo", `{"pistas":[{"clave":101,"numero":-1}]}`, 400, "«numero» tiene que ser un entero mayor o igual que 0"},
		{"disco negativo", `{"pistas":[{"clave":101,"disco":-1}]}`, 400, "«disco» tiene que ser un entero mayor o igual que 0"},
		{"texto que no es texto", `{"disco":{"titulo":4}}`, 400, "«titulo» tiene que ser texto, no número"},
		{"pista ajena", `{"pistas":[{"clave":555,"titulo":"x"}]}`, 400, "La pista 555 no es de este disco"},
		{"nada que cambiar", `{}`, 400, "Nada que cambiar"},
		{"nombre inválido", `{"nombreCarpeta":"a/b"}`, 400, "El nombre no puede llevar «/»"},
	}
	for _, c := range casos {
		res := ent.pedir(peticion{metodo: "PUT", ruta: "/api/edicion/disco/100", cuerpo: []byte(c.cuerpo), tipo: "application/json"})
		if res.estado != c.estado || res.comoJSON(t)["error"] != c.mensaje {
			t.Errorf("%s: %d %s, quería %d %q", c.nombre, res.estado, res.cuerpo, c.estado, c.mensaje)
		}
	}
	ent.rutas.esperarFondo()
}

func TestEditarCarpetaExistenteEsConflicto(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	if err := os.Mkdir(filepath.Join(filepath.Dir(carpeta), "Ya Existe"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"disco": map[string]any{"titulo": "Nuevo"}, "nombreCarpeta": "ya existe",
	})
	res.esperarError(t, http.StatusConflict, "Ya hay algo llamado «ya existe» en esa carpeta")
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Disco; got != "Titulo" {
		t.Errorf("no se tenía que escribir nada, pero el disco es %q", got)
	}
}

func TestEditarFalloRevierteLosYaEscritos(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	// En Linux el renombrado atómico sustituye un fichero de solo lectura; se
	// fuerza el fallo en la segunda escritura con una costura, igual en todas
	// las plataformas.
	escribir := escribirCampos
	t.Cleanup(func() { escribirCampos = escribir })
	escribirCampos = func(ruta string, c etiquetas.Cambios) error {
		if filepath.Base(ruta) == "02.flac" {
			return errors.New("permiso denegado")
		}
		return escribir(ruta, c)
	}

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	m := res.esperarEstado(t, http.StatusInternalServerError)
	if mensaje, _ := m["error"].(string); !strings.HasPrefix(mensaje, "No se pudo escribir «02.flac»: ") {
		t.Errorf("error %q", mensaje)
	}
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Disco; got != "Titulo" {
		t.Errorf("el primer fichero tenía que volver a su valor, pero es %q", got)
	}
	asiento := ent.ultimoAsiento()
	if asiento.Estado != estadoFallo || asiento.Inversa != nil {
		t.Errorf("asiento %+v", asiento)
	}
	if len(ent.plex.escaneos) != 0 {
		t.Errorf("tras un fallo de disco no se asienta: %v", ent.plex.escaneos)
	}
	// El turno se soltó: otra escritura puede pasar.
	ent.json("POST", "/api/edicion/carpetas", map[string]any{"padre": ent.raiz, "nombre": "Libre"}).
		esperarEstado(t, http.StatusCreated)
}

func TestEditarConNuevoNombreDeCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.ident.claves = map[int64]int64{claveDisco: 200, clavePista1: 201, clavePista2: 202, clavePista3: 203}
	nuevaCarpeta := filepath.Join(filepath.Dir(carpeta), "Artista - 1979 - Nuevo [FLAC]")

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"disco": map[string]any{"titulo": "Nuevo"}, "nombreCarpeta": "Artista - 1979 - Nuevo [FLAC]",
	})
	m := res.esperarEstado(t, http.StatusAccepted)
	if m["carpeta"] != nuevaCarpeta {
		t.Errorf("carpeta %v, quería %v", m["carpeta"], nuevaCarpeta)
	}
	ent.rutas.esperarFondo()
	if existe(carpeta) || !existe(nuevaCarpeta) {
		t.Fatal("la carpeta no se renombró")
	}
	if got := ent.etiquetasDe(filepath.Join(nuevaCarpeta, "CD2", "01.mp3")).Disco; got != "Nuevo" {
		t.Errorf("disco %q", got)
	}
	if !reflect.DeepEqual(ent.ident.fotos, [][]string{{carpeta}}) {
		t.Errorf("fotos %v", ent.ident.fotos)
	}
	if !reflect.DeepEqual(ent.ident.reasignaciones, []map[string]string{{carpeta: nuevaCarpeta}}) {
		t.Errorf("reasignaciones %v", ent.ident.reasignaciones)
	}
	if !reflect.DeepEqual(ent.plex.escaneos, []string{filepath.Dir(carpeta)}) {
		t.Errorf("se escanea el padre: %v", ent.plex.escaneos)
	}
	if len(ent.plex.vaciadas) != 1 {
		t.Errorf("tras cambiar de carpeta se vacía la papelera: %v", ent.plex.vaciadas)
	}
	if len(ent.plex.refrescos) != 1 || ent.plex.refrescos[0] != 200 {
		t.Errorf("el refresco va a la clave nueva del disco: %v", ent.plex.refrescos)
	}
	// La operación lleva el mapa clave vieja → nueva para el navegador.
	op := ent.operacion(m["operacion"].(string))
	if op.Claves["100"] != 200 || op.Claves["101"] != 201 {
		t.Errorf("la operación no lleva el mapa de claves: %+v", op.Claves)
	}

	asiento := ent.ultimoAsiento()
	if asiento.Inversa[0].Clave != 200 {
		t.Errorf("la inversa usa la clave nueva: %+v", asiento.Inversa[0])
	}
	var cuerpo cuerpoEditar
	if err := json.Unmarshal(asiento.Inversa[0].Cuerpo, &cuerpo); err != nil {
		t.Fatal(err)
	}
	claves := []int64{}
	for _, p := range cuerpo.Pistas {
		claves = append(claves, p.Clave)
	}
	if !reflect.DeepEqual(claves, []int64{201, 202, 203}) {
		t.Errorf("claves de pista en la inversa %v", claves)
	}
	if cuerpo.NombreCarpeta == nil || *cuerpo.NombreCarpeta != "Artista - 1979 - Titulo [FLAC]" {
		t.Errorf("nombre viejo en la inversa: %s", asiento.Inversa[0].Cuerpo)
	}
}

func TestOperacionesDeUnaEnUna(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.plex.entroEscaneo = make(chan struct{}, 4)
	ent.plex.bloqueoEscaneo = make(chan struct{})

	primera := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Uno"}})
	idPrimera := primera.esperarEstado(t, http.StatusAccepted)["operacion"].(string)
	<-ent.plex.entroEscaneo // la primera está asentando, con el turno cogido

	resultado := make(chan respuesta, 1)
	go func() {
		resultado <- ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Dos"}})
	}()
	esperarHasta(t, "la segunda en cola", func() bool { return ent.operacionesEnEstado(estadoEnCola) == 1 })
	if op := ent.operacion(idPrimera); op.Estado != estadoEscaneando {
		t.Errorf("la primera debería estar escaneando: %+v", op)
	}
	select {
	case <-resultado:
		t.Fatal("la segunda no puede responder mientras la primera asienta")
	case <-time.After(50 * time.Millisecond):
	}

	close(ent.plex.bloqueoEscaneo)
	segunda := (<-resultado).esperarEstado(t, http.StatusAccepted)
	if op := ent.operacion(idPrimera); op.Estado != estadoListo {
		t.Errorf("la primera tenía que haber terminado antes de la 202 de la segunda: %+v", op)
	}
	ent.rutas.esperarFondo()
	if op := ent.operacion(segunda["operacion"].(string)); op.Estado != estadoListo {
		t.Errorf("la segunda %+v", op)
	}
}

// TestEditarNoEsperaElReindexado: con el reindexado de la primera edición
// bloqueado, la segunda consigue el turno y su operación avanza: el reindexado
// ya no retiene el turno.
func TestEditarNoEsperaElReindexado(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()

	empezado := make(chan struct{}, 1)
	seguir := make(chan struct{})
	cerrado := false
	cerrar := func() {
		if !cerrado {
			cerrado = true
			close(seguir)
		}
	}
	t.Cleanup(cerrar)
	ent.rutas.reconstruir = func(_ context.Context, _ plex.Servidor, _ indice.Seccion) error {
		select {
		case empezado <- struct{}{}:
		default:
		}
		<-seguir
		return nil
	}

	primera := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Uno"}})
	idPrimera := primera.esperarEstado(t, http.StatusAccepted)["operacion"].(string)
	<-empezado // el reindexado de la primera está en marcha y bloqueado

	esperarHasta(t, "la primera en listo", func() bool { return ent.operacion(idPrimera).Estado == estadoListo })

	// El turno está libre pese al reindexado de la primera.
	segunda := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Dos"}})
	idSegunda := segunda.esperarEstado(t, http.StatusAccepted)["operacion"].(string)
	esperarHasta(t, "la segunda en listo", func() bool { return ent.operacion(idSegunda).Estado == estadoListo })

	cerrar()
	ent.rutas.esperarFondo()
}

// TestEditarRenombradoSinClaveNuevaLoBuscaPorCarpeta: la reasignación no dio
// clave nueva al disco, pero se encuentra por su carpeta nueva: los campos se
// fijan sobre esa clave (nunca sobre la vieja) y la operación acaba lista.
func TestEditarRenombradoSinClaveNuevaLoBuscaPorCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	nueva := filepath.Join(filepath.Dir(carpeta), "Artista - 1979 - Nuevo [FLAC]")
	// La identidad no casa nada (claves vacías), pero Plex sí tiene el disco
	// nuevo bajo la carpeta nueva.
	ent.plex.porCarpeta[nueva] = 300

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"disco": map[string]any{"titulo": "Nuevo"}, "nombreCarpeta": "Artista - 1979 - Nuevo [FLAC]",
	})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoListo {
		t.Fatalf("la operación debía acabar lista: %+v", op)
	}
	for _, f := range ent.plex.fijados {
		if f.clave == claveDisco {
			t.Errorf("se escribió sobre la clave vieja %d: %+v", claveDisco, f)
		}
	}
	encontrado := false
	for _, f := range ent.plex.fijados {
		if f.clave == 300 && f.campos["title"] == "Nuevo" {
			encontrado = true
		}
	}
	if !encontrado {
		t.Errorf("los campos debían fijarse sobre la clave nueva 300: %+v", ent.plex.fijados)
	}
	if len(ent.plex.refrescos) != 1 || ent.plex.refrescos[0] != 300 {
		t.Errorf("el refresco va a la clave nueva: %v", ent.plex.refrescos)
	}
	// El disco hallado por su carpeta viaja en `claves` (vieja → nueva) para
	// que el navegador remapee el disco y `#/album/N`; las pistas no, que no
	// hay mapa de pistas.
	if op.Claves["100"] != 300 {
		t.Errorf("la operación debía llevar el disco viejo → nuevo: %+v", op.Claves)
	}
	if _, hay := op.Claves["101"]; hay {
		t.Errorf("sin mapa de pistas no puede haber claves de pista: %+v", op.Claves)
	}
	// Sin mapa de pistas, no se guarda una inversa con claves muertas.
	if a := ent.ultimoAsiento(); a.Inversa != nil {
		t.Errorf("no debía guardarse inversa: %+v", a.Inversa)
	}
}

// TestEditarRenombradoSinClaveNiCarpetaFallaSinTocarClavesViejas: la
// reasignación no dio clave nueva y el disco no aparece por su carpeta nueva:
// la operación acaba en fallo y no se hace ni un PUT sobre la clave vieja.
func TestEditarRenombradoSinClaveNiCarpetaFallaSinTocarClavesViejas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"disco": map[string]any{"titulo": "Nuevo"}, "nombreCarpeta": "Artista - 1979 - Nuevo [FLAC]",
	})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoFallo {
		t.Fatalf("la operación debía acabar en fallo: %+v", op)
	}
	if !strings.Contains(op.Error, "no se encontró en Plex el disco nuevo") {
		t.Errorf("mensaje de fallo poco claro: %q", op.Error)
	}
	if len(ent.plex.fijados) != 0 {
		t.Errorf("no se debía escribir nada: %+v", ent.plex.fijados)
	}
	if len(ent.plex.desbloqueados) != 0 {
		t.Errorf("no se debía desbloquear nada: %+v", ent.plex.desbloqueados)
	}
	if a := ent.ultimoAsiento(); a.Inversa != nil {
		t.Errorf("no debía guardarse inversa: %+v", a.Inversa)
	}
}

func TestOperacionCaduca(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	op := ent.terminada(res, http.StatusAccepted)

	ent.rutas.ahora = func() time.Time { return time.Now().Add(vidaOperacion - time.Minute) }
	ent.operacion(op.ID)
	ent.rutas.ahora = func() time.Time { return time.Now().Add(vidaOperacion + time.Minute) }
	ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/operaciones/" + op.ID}).
		esperarError(t, http.StatusNotFound, "Esa operación ya no existe")
}

func TestOperacionesListaSoloLasNoFinales(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ops := ent.rutas.ops
	enCola := ops.crear("disco")
	apartada := ops.crear("disco")
	ops.apartada(apartada, true)
	acabada := ops.crear("disco")
	ops.terminar(acabada, estadoListo, "", false)

	res := ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/operaciones"})
	if res.estado != http.StatusOK {
		t.Fatalf("estado %d: %s", res.estado, res.cuerpo)
	}
	var lista struct {
		Operaciones []Operacion `json:"operaciones"`
	}
	if err := json.Unmarshal(res.cuerpo, &lista); err != nil {
		t.Fatalf("lista ilegible: %v", err)
	}
	vistas := map[string]Operacion{}
	for _, op := range lista.Operaciones {
		vistas[op.ID] = op
	}
	if len(vistas) != 2 {
		t.Fatalf("esperaba 2 operaciones sin terminar, hay %d: %s", len(vistas), res.cuerpo)
	}
	if _, ok := vistas[enCola]; !ok {
		t.Errorf("falta la operación en cola: %s", res.cuerpo)
	}
	if !vistas[apartada].Apartada {
		t.Errorf("la apartada debe verse como tal: %s", res.cuerpo)
	}
}

func TestOperacionesSinNingunaDaListaVacia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	res := ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/operaciones"})
	var lista map[string][]Operacion
	if err := json.Unmarshal(res.cuerpo, &lista); err != nil {
		t.Fatalf("lista ilegible: %v", err)
	}
	if ops, ok := lista["operaciones"]; !ok || ops == nil || len(ops) != 0 {
		t.Fatalf("esperaba lista vacía, no null: %s", res.cuerpo)
	}
}

func TestOperacionIDInvalido(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/operaciones/NO-ES-UN-ID"}).
		esperarError(t, http.StatusNotFound, "Esa operación ya no existe")
}

// operacionesEnEstado cuenta las operaciones en memoria con ese estado.
func (e *entorno) operacionesEnEstado(estado string) int {
	e.rutas.ops.mu.Lock()
	defer e.rutas.ops.mu.Unlock()
	n := 0
	for _, o := range e.rutas.ops.mapa {
		if o.op.Estado == estado {
			n++
		}
	}
	return n
}

// esperarHasta sondea la condición hasta dos segundos.
func esperarHasta(t *testing.T, que string, condicion func() bool) {
	t.Helper()
	limite := time.Now().Add(2 * time.Second)
	for !condicion() {
		if time.Now().After(limite) {
			t.Fatalf("se esperaba %s y no llegó", que)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
