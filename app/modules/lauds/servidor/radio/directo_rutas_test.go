package radio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/emisoras"
)

// clienteDeCatalogo apunta el catálogo a un Radio Browser de mentira.
func clienteDeCatalogo(s *httptest.Server) *catalogo.Cliente {
	return &catalogo.Cliente{
		HTTP:       s.Client(),
		Servidores: func() []string { return []string{s.URL} },
	}
}

// metaintICY es cuántos bytes de audio van entre bloques de metadatos.
const metaintICY = 16000

// metadatosICY arma un bloque ICY con un StreamTitle y su relleno NUL.
func metadatosICY(titulo string) []byte {
	crudo := []byte("StreamTitle='" + titulo + "';")
	relleno := (16 - len(crudo)%16) % 16
	crudo = append(crudo, make([]byte, relleno)...)
	return append([]byte{byte(len(crudo) / 16)}, crudo...)
}

// servidorMP3ConICY sirve un MP3 con un título ICY y deja la conexión abierta,
// para que el sintonizador no pase a «reconectando» durante la prueba.
func servidorMP3ConICY(t *testing.T, titulo string) *httptest.Server {
	t.Helper()
	// Ocho bloques de un segundo (128 kbps) con el título tras cada uno: así el
	// directo pasa del retraso mínimo del búfer y el oyente ya oye el título.
	audio := audioMP3Falso(metaintICY)
	var flujo []byte
	for i := 0; i < 8; i++ {
		flujo = append(append(flujo, audio...), metadatosICY(titulo)...)
	}

	terminado := make(chan struct{})
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("icy-metaint", strconv.Itoa(metaintICY))
		w.Header().Set("icy-name", "Radio Falsa")
		w.Write(flujo)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-terminado:
		}
	}))
	t.Cleanup(func() {
		close(terminado)
		servidor.Close()
	})
	return servidor
}

// servidorDeRutas sirve el enrutador por HTTP de verdad, para poder cortar un
// flujo cerrando el cuerpo de la respuesta.
func servidorDeRutas(t *testing.T, ent *entorno) *httptest.Server {
	t.Helper()
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ent.router.Atender(w, r) {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(servidor.Close)
	return servidor
}

// pedirAudio pide una ruta de flujo, lee unos bytes y corta la conexión.
func pedirAudio(t *testing.T, srv *httptest.Server, ent *entorno, ruta string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+ruta, nil)
	if err != nil {
		t.Fatalf("construyendo la petición: %v", err)
	}
	req.Header.Set("Cookie", "gbsid="+ent.id)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", ruta, err)
	}
	buf := make([]byte, 64)
	n, err := io.ReadFull(resp.Body, buf)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leyendo audio de %s: %v", ruta, err)
	}
	return resp, buf[:n]
}

// estadoLeido es la parte del estado que comprueban las pruebas.
type estadoLeido struct {
	Conexion   string  `json:"conexion"`
	Titulo     string  `json:"titulo"`
	Disponible float64 `json:"disponible"`
	Ultimos    []struct {
		H int64  `json:"h"`
		T string `json:"t"`
	} `json:"ultimos"`
}

// leerEstado pide el estado de una emisora hasta que aparece el título (el
// sintonizador lo recibe un poco después de empezar el flujo).
func leerEstado(t *testing.T, ent *entorno, id, titulo string) estadoLeido {
	t.Helper()
	limite := time.Now().Add(3 * time.Second)
	for {
		r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/" + id + "/estado", cookie: ent.id})
		if r.estado != http.StatusOK {
			t.Fatalf("estado: %d %q, quería 200", r.estado, r.cuerpo)
		}
		var estado estadoLeido
		if err := json.Unmarshal(r.cuerpo, &estado); err != nil {
			t.Fatalf("estado no es JSON: %v (%q)", err, r.cuerpo)
		}
		if titulo == "" || estado.Titulo == titulo {
			return estado
		}
		if time.Now().After(limite) {
			t.Fatalf("estado titulo = %q, quería %q", estado.Titulo, titulo)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestFlujoYEstado cubre el criterio 7: /flujo sirve audio MP3, /estado dice
// «sonando» con el título y lo disponible, y un retraso mal formado va a cero.
func TestFlujoYEstado(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.sinCatalogo()
	servidor := servidorMP3ConICY(t, "Grupo - Tema")
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: servidor.URL + "/stream", Nombre: "Radio Falsa"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}
	srv := servidorDeRutas(t, ent)

	resp, audio := pedirAudio(t, srv, ent, "/api/radio/"+emisora.ID+"/flujo")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("flujo: %d, quería 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "audio/mpeg" {
		t.Errorf("Content-Type = %q, quería audio/mpeg", ct)
	}
	if len(audio) == 0 {
		t.Error("el flujo no devolvió bytes")
	}

	// Un retraso que no es número se trata como cero: el flujo sigue.
	resp, audio = pedirAudio(t, srv, ent, "/api/radio/"+emisora.ID+"/flujo?retraso=abc")
	if resp.StatusCode != http.StatusOK || len(audio) == 0 {
		t.Fatalf("flujo con retraso=abc: %d, %d bytes", resp.StatusCode, len(audio))
	}

	estado := leerEstado(t, ent, emisora.ID, "Grupo - Tema")
	if estado.Conexion != "sonando" {
		t.Errorf("conexion = %q, quería «sonando»", estado.Conexion)
	}
	if estado.Disponible <= 0 {
		t.Errorf("disponible = %v, quería > 0", estado.Disponible)
	}
	if len(estado.Ultimos) == 0 || estado.Ultimos[0].T != "Grupo - Tema" {
		t.Errorf("ultimos = %+v", estado.Ultimos)
	}
}

// TestFlujoInexistente cubre el 404 del flujo de una emisora que no está.
func TestFlujoInexistente(t *testing.T) {
	ent := nuevoEntorno(t, true)
	for _, id := range []string{"000000000000", "no-valido"} {
		comprobarError(t, ent.pedir(peticion{
			metodo: http.MethodGet, ruta: "/api/radio/" + id + "/flujo", cookie: ent.id,
		}), http.StatusNotFound, mensajeEmisoraNoEsta)
	}
}

// TestEstadoSinSintonizador cubre el estado de una emisora que no suena.
func TestEstadoSinSintonizador(t *testing.T) {
	ent := nuevoEntorno(t, true)
	r := ent.pedir(peticion{
		metodo: http.MethodGet, ruta: "/api/radio/abcdefabcdef/estado", cookie: ent.id,
	})
	comprobarJSON(t, r, `{"conexion":"parada","titulo":"","disponible":0,"codec":"","bitrate":0,"ultimos":[]}`)
}

// TestPrevia sirve el audio de una emisora del catálogo falso sin añadirla.
func TestPrevia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	cat, _ := catalogoRadioFalso(t)
	ent.rutas.catalogo = clienteDeCatalogo(cat)
	srv := servidorDeRutas(t, ent)

	const uuid = "33333333-3333-3333-3333-333333333333"
	resp, audio := pedirAudio(t, srv, ent, "/api/radio/previa?uuid="+uuid)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("previa: %d, quería 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "audio/mpeg" {
		t.Errorf("Content-Type = %q, quería audio/mpeg", ct)
	}
	if len(audio) == 0 {
		t.Error("la previa no devolvió bytes")
	}
}

// TestPreviaPurgaCaducadas comprueba que al guardar una previa nueva se quitan
// las caducadas del mapa.
func TestPreviaPurgaCaducadas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	cat, _ := catalogoRadioFalso(t)
	ent.rutas.catalogo = clienteDeCatalogo(cat)

	ent.rutas.previas["caducada"] = previaGuardada{en: time.Now().Add(-duracionPrevia - time.Minute)}
	ent.rutas.previas["fresca"] = previaGuardada{en: time.Now()}

	const uuid = "22222222-2222-2222-2222-222222222222"
	if _, err := ent.rutas.previaDelCatalogo(context.Background(), uuid); err != nil {
		t.Fatalf("previaDelCatalogo: %v", err)
	}

	ent.rutas.previasMu.Lock()
	defer ent.rutas.previasMu.Unlock()
	if _, ok := ent.rutas.previas["caducada"]; ok {
		t.Error("no se purgó la previa caducada")
	}
	if _, ok := ent.rutas.previas["fresca"]; !ok {
		t.Error("se purgó una previa que aún valía")
	}
	if _, ok := ent.rutas.previas[uuid]; !ok {
		t.Error("no se guardó la previa nueva")
	}
}
