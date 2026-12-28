package edicion

// Pruebas con el acceso real a Plex (plexed) contra un servidor httptest. Los
// plazos de plexed son privados y no se pueden acortar desde este paquete: el
// sondeo es de 2 s, así que cada escritura tarda unos segundos y las pruebas se
// saltan con -short y corren en paralelo.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
)

// plexHTTP es un servidor Plex de mentira que habla el protocolo de verdad:
// secciones, metadatos, hijos, refresh, emptyTrash y PUT de campos. Apunta cada
// petición.
type plexHTTP struct {
	srv   *httptest.Server
	raiz  string
	disco plexed.Disco
	// pistas del disco (sus ficheros son los del entorno).
	pistas []plexed.Pista
	// alias lleva las claves nuevas (tras reasignar) a las de siempre.
	alias map[int64]int64

	mu          sync.Mutex
	lista       []string
	marca       int // updatedAt del disco; cada refresh del disco lo sube
	refrescando int // sondeos de sección que aún dicen refreshing=true
}

// nuevoPlexHTTP levanta el servidor para el disco y las pistas dados.
func nuevoPlexHTTP(t *testing.T, raiz string, disco plexed.Disco, pistas []plexed.Pista) *plexHTTP {
	t.Helper()
	h := &plexHTTP{raiz: raiz, disco: disco, pistas: pistas, alias: map[int64]int64{}, marca: 1}
	h.srv = httptest.NewServer(http.HandlerFunc(h.atender))
	t.Cleanup(h.srv.Close)
	return h
}

// peticiones devuelve las peticiones recibidas ("MÉTODO uri"), en orden.
func (h *plexHTTP) peticiones() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.lista...)
}

// recibio dice cuántas peticiones empiezan por prefijo.
func (h *plexHTTP) recibio(prefijo string) int {
	n := 0
	for _, p := range h.peticiones() {
		if strings.HasPrefix(p, prefijo) {
			n++
		}
	}
	return n
}

func (h *plexHTTP) atender(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.lista = append(h.lista, r.Method+" "+r.URL.RequestURI())
	h.mu.Unlock()

	camino := r.URL.Path
	switch {
	case camino == "/library/sections":
		h.secciones(w)
	case strings.HasPrefix(camino, "/library/sections/"):
		if strings.HasSuffix(camino, "/refresh") {
			h.mu.Lock()
			h.refrescando = 1
			h.mu.Unlock()
		}
		io.WriteString(w, `{}`)
	case strings.HasPrefix(camino, "/library/metadata/"):
		h.metadatos(w, r)
	default:
		http.NotFound(w, r)
	}
}

// secciones responde la lista de secciones; el escaneo se ve «refrescando» en
// el primer sondeo y ya no en el siguiente.
func (h *plexHTTP) secciones(w http.ResponseWriter) {
	h.mu.Lock()
	refrescando := h.refrescando > 0
	if refrescando {
		h.refrescando--
	}
	h.mu.Unlock()
	fmt.Fprintf(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Música","type":"artist","refreshing":%t,"Location":[{"path":%q}]}]}}`,
		refrescando, h.raiz)
}

// metadatos atiende /library/metadata/<clave>[/children|/refresh] y el PUT de
// campos.
func (h *plexHTTP) metadatos(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.TrimPrefix(r.URL.Path, "/library/metadata/"), "/")
	clave, _ := strconv.ParseInt(partes[0], 10, 64)
	if viejo, ok := h.alias[clave]; ok {
		clave = viejo
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case r.Method == http.MethodPut && len(partes) == 2 && partes[1] == "refresh":
		h.marca++
		io.WriteString(w, `{}`)
	case r.Method == http.MethodPut:
		io.WriteString(w, `{}`)
	case len(partes) == 2 && partes[1] == "children":
		items := make([]string, 0, len(h.pistas))
		for _, p := range h.pistas {
			items = append(items, fmt.Sprintf(
				`{"ratingKey":"%d","title":%q,"index":%d,"parentIndex":%d,"grandparentTitle":%q,"updatedAt":1,"Media":[{"Part":[{"file":%q}]}]}`,
				p.Clave, p.Titulo, p.Numero, p.Disco, p.Artista, p.Fichero))
		}
		fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[%s]}}`, strings.Join(items, ","))
	case clave == h.disco.Clave:
		fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"%d","librarySectionID":1,"title":%q,"parentTitle":%q,"year":%d,"updatedAt":%d,"Genre":[{"tag":"Rock"}]}]}}`,
			h.disco.Clave, h.disco.Titulo, h.disco.Artista, h.disco.Anio, h.marca)
	default:
		http.NotFound(w, r)
	}
}

// conPlexReal sustituye el Plex en memoria del entorno por plexed contra un
// servidor httptest con el disco de prueba, y apunta la sesión a él.
func (e *entorno) conPlexReal() *plexHTTP {
	e.t.Helper()
	h := nuevoPlexHTTP(e.t, e.raiz, e.plex.discos[claveDisco], e.plex.pistas[claveDisco])
	acceso := plexed.Nuevo(plex.Nuevo("prueba"))
	acceso.Traductor = carpetas.Fuente(func() carpetas.Traductor {
		return e.ajustes.Leer().Traductor()
	})
	e.rutas.plex = acceso
	e.sesiones.Actualizar(e.cookie, func(s *sesiones.Sesion) {
		s.Server = &plex.Servidor{BaseURI: h.srv.URL, Token: "TOKEN", MachineID: "m1"}
	})
	return h
}

// consulta devuelve el valor de un parámetro de la query de una petición
// registrada ("MÉTODO uri").
func consulta(t *testing.T, peticion, parametro string) string {
	t.Helper()
	_, uri, _ := strings.Cut(peticion, " ")
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("uri ilegible %q: %v", uri, err)
	}
	return u.Query().Get(parametro)
}

// TestPlexRealEditarTitulo cubre el criterio 3 con plexed de verdad.
func TestPlexRealEditarTitulo(t *testing.T) {
	if testing.Short() {
		t.Skip("plexed sondea cada 2 s")
	}
	t.Parallel()
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	falso := ent.conPlexReal()

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoListo || !op.Deshacible {
		t.Fatalf("operación %+v", op)
	}
	for _, fichero := range []string{"CD1/01.flac", "CD1/02.flac", "CD2/01.mp3"} {
		if got := ent.etiquetasDe(filepath.Join(carpeta, filepath.FromSlash(fichero))).Disco; got != "Nuevo" {
			t.Errorf("%s: disco %q", fichero, got)
		}
	}
	if falso.recibio("PUT /library/metadata/100/refresh?force=1") != 1 {
		t.Errorf("falta el refresh del disco: %v", falso.peticiones())
	}
	escaneos := 0
	for _, p := range falso.peticiones() {
		if strings.HasPrefix(p, "GET /library/sections/1/refresh?") {
			escaneos++
			if consulta(t, p, "path") != carpeta {
				t.Errorf("se escanea %q, quería %q", consulta(t, p, "path"), carpeta)
			}
		}
	}
	if escaneos != 1 {
		t.Errorf("escaneos %d: %v", escaneos, falso.peticiones())
	}
	if got := falso.recibio("PUT /library/metadata/100?"); got == 0 {
		t.Errorf("Plex seguía con el título viejo: tenía que fijarse en el disco: %v", falso.peticiones())
	}
	ent.mu.Lock()
	reindexadas := ent.reindexadas
	ent.mu.Unlock()
	if !reflect.DeepEqual(reindexadas, []int64{1}) {
		t.Errorf("secciones reindexadas %v", reindexadas)
	}
	asiento := ent.ultimoAsiento()
	if asiento.ID != op.ID || asiento.Estado != estadoListo || len(asiento.Inversa) != 1 {
		t.Errorf("asiento %+v", asiento)
	}
}

// TestPlexRealRenombrarCarpeta cubre el criterio 5 con plexed de verdad.
func TestPlexRealRenombrarCarpeta(t *testing.T) {
	if testing.Short() {
		t.Skip("plexed sondea cada 2 s")
	}
	t.Parallel()
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	falso := ent.conPlexReal()
	falso.alias = map[int64]int64{200: claveDisco, 201: clavePista1, 202: clavePista2, 203: clavePista3}
	ent.ident.claves = map[int64]int64{claveDisco: 200, clavePista1: 201, clavePista2: 202, clavePista3: 203}
	nueva := filepath.Join(filepath.Dir(carpeta), "Artista - 1979 - Nuevo [FLAC]")

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"disco": map[string]any{"titulo": "Nuevo"}, "nombreCarpeta": "Artista - 1979 - Nuevo [FLAC]",
	})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if existe(carpeta) || !existe(nueva) {
		t.Fatal("la carpeta no se renombró")
	}
	if !reflect.DeepEqual(ent.ident.fotos, [][]string{{carpeta}}) ||
		!reflect.DeepEqual(ent.ident.reasignaciones, []map[string]string{{carpeta: nueva}}) {
		t.Errorf("fotos %v, reasignaciones %v", ent.ident.fotos, ent.ident.reasignaciones)
	}
	if falso.recibio("PUT /library/metadata/200/refresh?force=1") != 1 {
		t.Errorf("el refresco va a la clave nueva: %v", falso.peticiones())
	}
	if falso.recibio("PUT /library/sections/1/emptyTrash") != 1 {
		t.Errorf("falta emptyTrash: %v", falso.peticiones())
	}
	asiento := ent.ultimoAsiento()
	if len(asiento.Inversa) != 1 || asiento.Inversa[0].Clave != 200 {
		t.Errorf("la inversa registrada lleva las claves nuevas: %+v", asiento.Inversa)
	}
}

// TestPlexRealBorrarDisco cubre el criterio 10 con plexed de verdad.
func TestPlexRealBorrarDisco(t *testing.T) {
	if testing.Short() {
		t.Skip("plexed sondea cada 2 s")
	}
	t.Parallel()
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	falso := ent.conPlexReal()

	res := ent.pedir(peticion{metodo: "DELETE", ruta: "/api/edicion/disco/100"})
	m := res.esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	var detalle map[string]any
	if err := json.Unmarshal(ent.ultimoAsiento().Detalle, &detalle); err != nil {
		t.Fatal(err)
	}
	if detalle["borrados"] != float64(3) {
		t.Errorf("borrados %v", detalle["borrados"])
	}
	if existe(carpeta) {
		t.Error("la carpeta del disco tenía que desaparecer")
	}
	if falso.recibio("PUT /library/sections/1/emptyTrash") != 1 {
		t.Errorf("falta emptyTrash: %v", falso.peticiones())
	}
	for _, p := range falso.peticiones() {
		if strings.HasPrefix(p, "GET /library/sections/1/refresh?") && consulta(t, p, "path") != filepath.Dir(carpeta) {
			t.Errorf("se escanea %q, quería el padre %q", consulta(t, p, "path"), filepath.Dir(carpeta))
		}
	}
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoListo || op.Deshacible {
		t.Errorf("operación %+v", op)
	}
}
