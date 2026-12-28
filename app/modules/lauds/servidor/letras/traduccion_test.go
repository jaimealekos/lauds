// Pruebas de la traducción de la ruta del audio antes de mirar el disco: sin
// par no se lee nada, con par se lee la letra de al lado y una ruta de Plex que
// se escapa no se toca.
package letras

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
)

// plexConFichero responde la pista con el fichero dado y sin flujos de letra.
func plexConFichero(t *testing.T, fichero string) (*sesiones.Almacen, string) {
	t.Helper()
	_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pistaJSON(t, map[string]any{
			"title":            "Tema",
			"grandparentTitle": "Artista",
			"Media": []any{map[string]any{"Part": []any{map[string]any{
				"file": fichero,
			}}}},
		}))
	})
	return sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
}

// escribirTema deja un audio y su letra junto a él.
func escribirTema(t *testing.T, audio string) {
	t.Helper()
	if err := os.WriteFile(audio, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(strings.TrimSuffix(audio, filepath.Ext(audio))+".lrc", []byte("[00:01]Hola"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLetraDeDiscoTraducida cubre el criterio 7.
func TestLetraDeDiscoTraducida(t *testing.T) {
	local := t.TempDir()
	escribirTema(t, filepath.Join(local, "tema.flac"))

	t.Run("con par se lee", func(t *testing.T) {
		almacen, id := plexConFichero(t, "/plex/m/tema.flac")
		l := letrasPrueba(almacen)
		l.Traductor = carpetas.Fuente(func() carpetas.Traductor {
			return carpetas.Nuevo([]carpetas.Par{{Plex: "/plex/m", Local: local}})
		})
		rec := pedirLetra(t, l, id, "/api/lyrics/1")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"fuente":"fichero"`) {
			t.Fatalf("cuerpo = %q; se esperaba la letra del fichero", rec.Body.String())
		}
	})

	t.Run("sin par no se lee una ruta real", func(t *testing.T) {
		audio := filepath.Join(local, "tema.flac")
		almacen, id := plexConFichero(t, audio)
		l := letrasPrueba(almacen)
		rec := pedirLetra(t, l, id, "/api/lyrics/1")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hay":false`) {
			t.Fatalf("cuerpo = %q; se esperaba un «sin letra» sin error", rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"fuente":"fichero"`) {
			t.Errorf("cuerpo = %q; sin par no se debía leer el fichero", rec.Body.String())
		}
	})

	t.Run("ruta hostil no se lee", func(t *testing.T) {
		base := t.TempDir()
		plexRoot := filepath.Join(base, "plex", "m")
		fuera := filepath.Join(base, "secreto.flac")
		escribirTema(t, fuera)
		// Si no se traduce, esta ruta se escapa de la carpeta de Plex y llega
		// a un fichero real: la prueba lo detecta.
		hostil := plexRoot + "/../../secreto.flac"
		almacen, id := plexConFichero(t, hostil)
		l := letrasPrueba(almacen)
		l.Traductor = carpetas.Fuente(func() carpetas.Traductor {
			return carpetas.Nuevo([]carpetas.Par{{Plex: plexRoot, Local: filepath.Join(base, "local")}})
		})
		rec := pedirLetra(t, l, id, "/api/lyrics/1")
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"fuente":"fichero"`) {
			t.Fatalf("cuerpo = %q; no debía leer la ruta hostil", rec.Body.String())
		}
	})
}

// TestCacheSeVaciaAlCambiarLosPares: la caché de letras depende de los pares;
// pasar de sin pares a un par identidad (misma huella, "") debe releer.
func TestCacheSeVaciaAlCambiarLosPares(t *testing.T) {
	local := t.TempDir()
	escribirTema(t, filepath.Join(local, "tema.flac"))
	almacen, id := plexConFichero(t, filepath.Join(local, "tema.flac"))

	pares := []carpetas.Par(nil)
	l := letrasPrueba(almacen)
	l.Traductor = carpetas.Fuente(func() carpetas.Traductor {
		return carpetas.Nuevo(pares)
	})

	sin := pedirLetra(t, l, id, "/api/lyrics/1")
	if !strings.Contains(sin.Body.String(), `"hay":false`) {
		t.Fatalf("cuerpo sin pares = %q; se esperaba un «sin letra»", sin.Body.String())
	}

	pares = []carpetas.Par{{Plex: local, Local: local}}
	con := pedirLetra(t, l, id, "/api/lyrics/1")
	if !strings.Contains(con.Body.String(), `"hay":true`) ||
		!strings.Contains(con.Body.String(), `"fuente":"fichero"`) {
		t.Fatalf("cuerpo con par identidad = %q; la caché no se vació", con.Body.String())
	}
}
