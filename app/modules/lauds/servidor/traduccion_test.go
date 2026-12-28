package servidor

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
)

// plexTraduccion es un Plex mínimo con rutas de Plex: una sección /plex/m, una
// pista para el índice, otra para una playlist y otra con letra en el disco.
func plexTraduccion(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/library/sections":
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"1","title":"Música","Location":[{"path":"/plex/m"}]}]}}`)
		case r.URL.Path == "/library/sections/1/all":
			if r.URL.Query().Get("type") != "10" {
				io.WriteString(w, `{"MediaContainer":{"size":0,"totalSize":0,"Metadata":[]}}`)
				return
			}
			io.WriteString(w, `{"MediaContainer":{"size":1,"totalSize":1,"Metadata":[`+
				`{"ratingKey":"9","title":"Tema","grandparentTitle":"Artista","parentTitle":"Disco","index":1,`+
				`"Media":[{"Part":[{"file":"/plex/m/audio/a.mp3","key":"/library/parts/1/1/a.mp3"}]}]}]}}`)
		case r.URL.Path == "/playlists/5/items":
			io.WriteString(w, `{"MediaContainer":{"size":1,"totalSize":1,"Metadata":[`+
				`{"ratingKey":"10","playlistItemID":1,"title":"Tema","grandparentTitle":"Artista","parentTitle":"Disco",`+
				`"Media":[{"Part":[{"file":"/plex/m/audio/p.mp3","key":"/library/parts/2/2/p.mp3"}]}]}]}}`)
		case r.URL.Path == "/library/metadata/7":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"title":"Tema","originalTitle":"Artista","parentTitle":"Disco",`+
				`"Media":[{"Part":[{"file":"/plex/m/audio/song.flac"}]}]}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// TestMontarCableaElTraductor cubre que Montar pasa la fuente de traducción al
// índice, a las playlists y a las letras; sin ella las rutas de Plex saldrían
// tal cual y no se leería la letra del disco.
func TestMontarCableaElTraductor(t *testing.T) {
	local := t.TempDir()
	audio := filepath.Join(local, "audio")
	if err := os.MkdirAll(audio, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audio, "song.flac"), []byte("fLaC"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audio, "song.lrc"), []byte("[00:01.00]hola"), 0o644); err != nil {
		t.Fatal(err)
	}

	datos := t.TempDir()
	fichero, err := json.Marshal(map[string]any{
		"edicionCarpetas": []carpetas.Par{{Plex: "/plex/m", Local: local}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(datos, "ajustes.json"), fichero, 0o644); err != nil {
		t.Fatal(err)
	}
	app, base := montarYServir(t, Configuracion{CarpetaDatos: datos})
	cabeceras := sesionCon(t, app, plexTraduccion(t))

	estado, cuerpo := peticionCon(t, "GET", base+"/api/library/index?section=1", "", cabeceras)
	if estado != http.StatusOK {
		t.Fatalf("GET índice = %d %s", estado, cuerpo)
	}
	var indice struct {
		Tracks []struct {
			Fichero string `json:"f"`
		} `json:"tracks"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &indice); err != nil {
		t.Fatalf("índice ilegible: %v", err)
	}
	if len(indice.Tracks) != 1 || indice.Tracks[0].Fichero != filepath.Join(audio, "a.mp3") {
		t.Errorf("pista del índice = %+v; se esperaba el fichero local", indice.Tracks)
	}

	estado, cuerpo = peticionCon(t, "GET", base+"/api/playlists/5/items", "", cabeceras)
	if estado != http.StatusOK {
		t.Fatalf("GET playlist = %d %s", estado, cuerpo)
	}
	var lista struct {
		Items []struct {
			Fichero string `json:"f"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &lista); err != nil {
		t.Fatalf("playlist ilegible: %v", err)
	}
	if len(lista.Items) != 1 || lista.Items[0].Fichero != filepath.Join(audio, "p.mp3") {
		t.Errorf("pista de la playlist = %+v; se esperaba el fichero local", lista.Items)
	}

	estado, cuerpo = peticionCon(t, "GET", base+"/api/lyrics/7", "", cabeceras)
	if estado != http.StatusOK || !strings.Contains(cuerpo, `"fuente":"fichero"`) {
		t.Errorf("GET letra = %d %s; se esperaba la letra del disco", estado, cuerpo)
	}
}

// TestMontarSinParesNoTraduce deja claro que sin pares la fuente nil-segura no
// rompe el montaje: las rutas de Plex se quedan como están.
func TestMontarSinParesNoTraduce(t *testing.T) {
	app, base := montarYServir(t, Configuracion{})
	cabeceras := sesionCon(t, app, plexTraduccion(t))

	estado, cuerpo := peticionCon(t, "GET", base+"/api/playlists/5/items", "", cabeceras)
	if estado != http.StatusOK {
		t.Fatalf("GET playlist = %d %s", estado, cuerpo)
	}
	var lista struct {
		Items []struct {
			Fichero string `json:"f"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &lista); err != nil {
		t.Fatalf("playlist ilegible: %v", err)
	}
	if len(lista.Items) != 1 || lista.Items[0].Fichero != "/plex/m/audio/p.mp3" {
		t.Errorf("pista = %+v; sin pares se esperaba la ruta de Plex", lista.Items)
	}
}
