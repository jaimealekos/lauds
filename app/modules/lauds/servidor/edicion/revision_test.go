package edicion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
)

const mensajeFueraDePrueba = "Esa carpeta está fuera de la biblioteca de música"

// TestDiscoConFicheroFueraDeLaRaiz: si Plex dice que una pista vive fuera de la
// biblioteca, GET, PUT y DELETE dan 400 y no tocan nada.
func TestDiscoConFicheroFueraDeLaRaiz(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ajeno := filepath.Join(t.TempDir(), "ajeno.flac")
	if err := os.WriteFile(ajeno, flacMinimo(), 0o644); err != nil {
		t.Fatal(err)
	}
	ent.plex.pistas[claveDisco] = []plexed.Pista{pistaPlexDe(clavePista1, ajeno, "Uno", 1, 1)}
	antes := ent.etiquetasDe(ajeno)

	ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/disco/100"}).
		esperarError(t, http.StatusBadRequest, mensajeFueraDePrueba)
	ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}}).
		esperarError(t, http.StatusBadRequest, mensajeFueraDePrueba)
	m := ent.pedir(peticion{metodo: "DELETE", ruta: "/api/edicion/disco/100"}).
		esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoFallo ||
		!strings.Contains(op.Error, mensajeFueraDePrueba) {
		t.Errorf("borrar un disco con ficheros de fuera tenía que fallar: %+v", op)
	}

	if !existe(ajeno) {
		t.Error("el fichero de fuera de la biblioteca no se tenía que borrar")
	}
	if despues := ent.etiquetasDe(ajeno); despues != antes {
		t.Errorf("el fichero de fuera se modificó: %+v → %+v", antes, despues)
	}
	if len(ent.plex.escaneos) != 0 || len(ent.plex.refrescos) != 0 || len(ent.plex.vaciadas) != 0 {
		t.Errorf("no se tenía que tocar Plex: %v %v %v", ent.plex.escaneos, ent.plex.refrescos, ent.plex.vaciadas)
	}
}

// TestDiscoConPistasEnDosRaices: la carpeta común de un disco con pistas en dos
// raíces es el padre de ambas, que no está dentro de ninguna: 400.
func TestDiscoConPistasEnDosRaices(t *testing.T) {
	ent := nuevoEntorno(t, true)
	raizA, raizB := filepath.Join(ent.raiz, "A"), filepath.Join(ent.raiz, "B")
	var pistas []plexed.Pista
	for i, raiz := range []string{raizA, raizB} {
		fichero := filepath.Join(raiz, "Disco", "01.flac")
		if err := os.MkdirAll(filepath.Dir(fichero), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fichero, flacMinimo(), 0o644); err != nil {
			t.Fatal(err)
		}
		pistas = append(pistas, pistaPlexDe(int64(101+i), fichero, "Pista", 1, i+1))
	}
	ent.plex.secciones = []plexed.Seccion{{ID: 1, Titulo: "Música", Ubicaciones: []string{raizA, raizB}}}
	ent.plex.pistas[claveDisco] = pistas
	cuerpo, err := json.Marshal(map[string]any{"edicionCarpetas": []map[string]string{
		{"plex": raizA, "local": raizA}, {"plex": raizB, "local": raizB},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ent.ajustes.Cambiar(cuerpo); err != nil {
		t.Fatalf("no se pudieron guardar las dos raíces: %v", err)
	}

	ent.pedir(peticion{metodo: "GET", ruta: "/api/edicion/disco/100"}).
		esperarError(t, http.StatusBadRequest, mensajeFueraDePrueba)
	m := ent.pedir(peticion{metodo: "DELETE", ruta: "/api/edicion/disco/100"}).
		esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoFallo ||
		!strings.Contains(op.Error, mensajeFueraDePrueba) {
		t.Errorf("borrar un disco con pistas en dos raíces tenía que fallar: %+v", op)
	}
	for _, raiz := range []string{raizA, raizB} {
		if !existe(filepath.Join(raiz, "Disco", "01.flac")) {
			t.Errorf("no se tenía que borrar nada de %s", raiz)
		}
	}
}

// TestDeshacerUnaOperacionEnCursoEsperaSuTurno: deshacer una operación que aún
// asienta no es un 409: espera el turno y, cuando la original ya tiene asiento,
// se deshace.
func TestDeshacerUnaOperacionEnCursoEsperaSuTurno(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.plex.entroEscaneo = make(chan struct{}, 4)
	ent.plex.bloqueoEscaneo = make(chan struct{})

	primera := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}}).
		esperarEstado(t, http.StatusAccepted)
	id := primera["operacion"].(string)
	<-ent.plex.entroEscaneo

	resultado := make(chan respuesta, 1)
	go func() { resultado <- ent.deshacerPeticion(id) }()
	esperarHasta(t, "el deshacer en cola", func() bool { return ent.operacionesEnEstado(estadoEnCola) == 1 })
	close(ent.plex.bloqueoEscaneo)

	deshecha := (<-resultado).esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if op := ent.operacion(deshecha["operacion"].(string)); op.Estado != estadoListo {
		t.Errorf("deshacer %+v", op)
	}
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Disco; got != "Titulo" {
		t.Errorf("el disco tenía que volver a «Titulo», es %q", got)
	}
}

// TestDeshacerAnotadoComoFalloNoCuentaComoDeshecho: solo un deshacer «listo»
// marca la operación como ya deshecha.
func TestDeshacerAnotadoComoFalloNoCuentaComoDeshecho(t *testing.T) {
	g := &registro{ruta: filepath.Join(t.TempDir(), ficheroRegistro)}
	detalle := json.RawMessage(`{"de":"aaaaaaaaaaaa"}`)
	g.agregar(Asiento{ID: "bbbbbbbbbbbb", H: time.Now().Unix(), Tipo: tipoDeshacer, Detalle: detalle, Estado: estadoFallo})
	if g.deshecha("aaaaaaaaaaaa") {
		t.Error("un deshacer que falló no deshace nada")
	}
	g.agregar(Asiento{ID: "cccccccccccc", H: time.Now().Unix(), Tipo: tipoDeshacer, Detalle: detalle, Estado: estadoListo})
	if !g.deshecha("aaaaaaaaaaaa") {
		t.Error("un deshacer listo sí deshace")
	}
}

// TestRegistroPodaAlAgregar: al añadir un asiento se van los de más de 30 días,
// en memoria y en el fichero.
func TestRegistroPodaAlAgregar(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), ficheroRegistro)
	g := &registro{ruta: ruta}
	ahora := time.Now()
	g.agregar(Asiento{ID: "aaaaaaaaaaaa", H: ahora.Add(-vidaRegistro - time.Hour).Unix(), Tipo: tipoEditar, Estado: estadoListo})
	g.agregar(Asiento{ID: "bbbbbbbbbbbb", H: ahora.Add(-time.Hour).Unix(), Tipo: tipoEditar, Estado: estadoListo})
	g.agregar(Asiento{ID: "cccccccccccc", H: ahora.Unix(), Tipo: tipoEditar, Estado: estadoListo})

	if _, ok := g.buscar("aaaaaaaaaaaa"); ok {
		t.Error("el asiento viejo sigue en memoria")
	}
	recargado, err := cargarRegistro(ruta, ahora)
	if err != nil {
		t.Fatal(err)
	}
	if len(recargado.asientos) != 2 || recargado.asientos[0].ID != "bbbbbbbbbbbb" || recargado.asientos[1].ID != "cccccccccccc" {
		t.Errorf("fichero tras podar: %+v", recargado.asientos)
	}
}

// TestEditarRechazaNullYClavesGrandes: null no es un valor y una clave de pista
// puede pasar de 32 bits.
func TestEditarRechazaNullYClavesGrandes(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	casos := []struct {
		nombre  string
		cuerpo  string
		mensaje string
	}{
		{"titulo null", `{"disco":{"titulo":null}}`, "«titulo» tiene que ser texto, no nulo"},
		{"anio null", `{"disco":{"anio":null}}`, "«anio» tiene que ser un entero entre 0 y 9999"},
		{"numero null", `{"pistas":[{"clave":101,"numero":null}]}`, "«numero» tiene que ser un entero mayor o igual que 0"},
		{"clave null", `{"pistas":[{"clave":null,"titulo":"x"}]}`, "«clave» tiene que ser un entero mayor o igual que 0"},
		{"clave de texto", `{"pistas":[{"clave":"101","titulo":"x"}]}`, "«clave» tiene que ser un entero mayor o igual que 0"},
		{"clave de más de 32 bits", `{"pistas":[{"clave":5000000000,"titulo":"x"}]}`, "La pista 5000000000 no es de este disco"},
	}
	for _, c := range casos {
		res := ent.pedir(peticion{metodo: "PUT", ruta: "/api/edicion/disco/100", cuerpo: []byte(c.cuerpo), tipo: "application/json"})
		if res.estado != http.StatusBadRequest || res.comoJSON(t)["error"] != c.mensaje {
			t.Errorf("%s: %d %s, quería 400 %q", c.nombre, res.estado, res.cuerpo, c.mensaje)
		}
	}
}

// TestFalloAlDevolverEtiquetasDiceCuales: si la vuelta atrás también falla, el
// mensaje del 500 nombra los ficheros que quedaron cambiados.
func TestFalloAlDevolverEtiquetasDiceCuales(t *testing.T) {
	silenciarRegistro(t)
	titulo := "Nuevo"
	fantasma := filepath.Join(t.TempDir(), "01.flac")
	sinDevolver := devolverEtiquetas([]escritura{{
		pista:   pistaLeida{Pista: plexed.Pista{Fichero: fantasma}},
		cambios: cambioPista{Titulo: &titulo},
	}})
	if len(sinDevolver) != 1 || sinDevolver[0] != "01.flac" {
		t.Fatalf("sin devolver: %v", sinDevolver)
	}

	err := conRestos(errorEscritura("/m/02.flac", errors.New("disco lleno")), sinDevolver)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != http.StatusInternalServerError {
		t.Fatalf("error %v", err)
	}
	quiere := "No se pudo escribir «02.flac»: disco lleno. No se pudieron devolver a sus valores: 01.flac"
	if f.Mensaje != quiere {
		t.Errorf("mensaje %q, quería %q", f.Mensaje, quiere)
	}
	if err := conRestos(errorEscritura("/m/02.flac", errors.New("x")), nil); err.Error() != "No se pudo escribir «02.flac»: x" {
		t.Errorf("sin ficheros que devolver el mensaje no cambia: %v", err)
	}
}

// TestEscribirSueltaElTurnoAunqueElTrabajoPanique: el turno no se queda cogido.
func TestEscribirSueltaElTurnoAunqueElTrabajoPanique(t *testing.T) {
	ent := nuevoEntorno(t, true)
	func() {
		defer func() { recover() }()
		req := httptest.NewRequest(http.MethodPut, "/", nil)
		ent.rutas.escribir(httptest.NewRecorder(), req, contexto{}, tipoEditar,
			func(_ context.Context) (efecto, error) { panic("fallo de prueba") }, http.StatusAccepted)
	}()
	if len(ent.rutas.turno) != 0 {
		t.Error("el turno sigue cogido tras el pánico")
	}
}

// TestEsRaiz: solo las raíces de la biblioteca lo son.
func TestEsRaiz(t *testing.T) {
	ent := nuevoEntorno(t, true)
	guarda, err := ficheros.NuevaGuarda([]string{ent.raiz})
	if err != nil {
		t.Fatal(err)
	}
	c := contexto{guarda: guarda}
	hija := filepath.Join(ent.raiz, "ROCK")
	if err := os.Mkdir(hija, 0o755); err != nil {
		t.Fatal(err)
	}
	for ruta, quiere := range map[string]bool{
		ent.raiz:                              true,
		ent.raiz + string(filepath.Separator): true,
		hija:                                  false,
		filepath.Dir(ent.raiz):                false,
	} {
		if got := c.esRaiz(ruta); got != quiere {
			t.Errorf("esRaiz(%q) = %v, quería %v", ruta, got, quiere)
		}
	}
}
