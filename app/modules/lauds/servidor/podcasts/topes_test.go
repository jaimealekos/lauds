package podcasts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/podcasts/capitulos"
	"lauds/modules/lauds/servidor/podcasts/transcripciones"
)

// D7: el audio descargado se sirve con el tipo del feed y sin que el navegador
// pueda adivinar otro.
func TestAudioDescargadoTipoYNosniff(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	eid := episodios[0].ID
	descarga := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts/descargas", cuerpo: fmt.Sprintf(`{"ids":[%q]}`, eid), cookie: ent.id, xgb: true})
	if descarga.estado != http.StatusAccepted {
		t.Fatalf("POST descargas: %d %s", descarga.estado, descarga.cuerpo)
	}
	ent.esperarDescarga(eid)

	// Un fichero sin extensión con pinta de HTML: sin el tipo fijado, ServeContent
	// lo adivinaría por el contenido y el navegador lo ejecutaría como página.
	hostil := filepath.Join(t.TempDir(), "episodio")
	if err := os.WriteFile(hostil, []byte("<html><script>alert(1)</script></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ent.rutas.almacen.GuardarDescarga(eid, almacen.Descarga{Ruta: hostil, Estado: almacen.DescargaLista}); err != nil {
		t.Fatal(err)
	}

	audio := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + eid + "/audio", cookie: ent.id})
	if audio.estado != http.StatusOK {
		t.Fatalf("audio descargado: %d %s", audio.estado, audio.cuerpo)
	}
	if got := audio.cabeceras.Get("Content-Type"); got != "audio/mpeg" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := audio.cabeceras.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
}

// D7: lo que declara el feed manda si es audio o vídeo; si no, la extensión; lo
// demás es binario, nunca HTML.
func TestTipoDeDescarga(t *testing.T) {
	casos := []struct{ tipo, ruta, quiero string }{
		{"audio/ogg", "a.mp3", "audio/ogg"},
		{"video/mp4", "a.mp3", "video/mp4"},
		{"", "a.mp3", "audio/mpeg"},
		{"", "a.M4A", "audio/mp4"},
		{"text/html", "a.opus", "audio/opus"},
		{"text/html", "a.html", tipoBinario},
		{"", "a", tipoBinario},
	}
	for _, c := range casos {
		if got := tipoDeDescarga(c.tipo, c.ruta); got != c.quiero {
			t.Errorf("tipoDeDescarga(%q, %q) = %q, quería %q", c.tipo, c.ruta, got, c.quiero)
		}
	}
}

// D11: las dos cachés de la API no pasan de su tope al servir un episodio nuevo,
// y guardan ese episodio.
func TestCachesDeEpisodiosConTope(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)
	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	futuro := ""
	for _, e := range episodios {
		if e.Titulo == "Episodio futuro" {
			futuro = e.ID
		}
	}

	for i := 0; i < topeCacheEpisodios; i++ {
		clave := fmt.Sprintf("relleno-%d", i)
		ent.rutas.capitulosCache[clave] = []capitulos.Capitulo{}
		ent.rutas.transcripcionCache[clave] = []transcripciones.Segmento{}
	}
	for _, recurso := range []string{"capitulos", "transcripcion"} {
		respuesta := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + futuro + "/" + recurso, cookie: ent.id})
		if respuesta.estado != http.StatusOK {
			t.Fatalf("%s = %d %s", recurso, respuesta.estado, respuesta.cuerpo)
		}
	}
	if n := len(ent.rutas.capitulosCache); n != topeCacheEpisodios {
		t.Errorf("caché de capítulos = %d, quería %d", n, topeCacheEpisodios)
	}
	if n := len(ent.rutas.transcripcionCache); n != topeCacheEpisodios {
		t.Errorf("caché de transcripciones = %d, quería %d", n, topeCacheEpisodios)
	}
	if _, ok := ent.rutas.capitulosCache[futuro]; !ok {
		t.Error("los capítulos pedidos no quedaron en la caché")
	}
	if _, ok := ent.rutas.transcripcionCache[futuro]; !ok {
		t.Error("la transcripción pedida no quedó en la caché")
	}
}

// D11: actualizar una entrada con la caché llena no echa a otra.
func TestGuardarEnCacheActualizaSinEchar(t *testing.T) {
	cache := map[string]int{}
	for i := 0; i < topeCacheEpisodios; i++ {
		guardarEnCache(cache, fmt.Sprintf("k%d", i), i)
	}
	guardarEnCache(cache, "k0", 99)
	if len(cache) != topeCacheEpisodios || cache["k0"] != 99 {
		t.Errorf("len = %d, k0 = %d", len(cache), cache["k0"])
	}
}
