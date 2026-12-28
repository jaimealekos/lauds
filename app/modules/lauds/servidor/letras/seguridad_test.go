package letras

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
)

// soloLetra deja la letra de una fuente, sin su marca de fallo de red.
func soloLetra(letra *conLetra, _ bool) *conLetra { return letra }

// escribirFichero crea un fichero de prueba.
func escribirFichero(t *testing.T, ruta, contenido string) {
	t.Helper()
	if err := os.WriteFile(ruta, []byte(contenido), 0o644); err != nil {
		t.Fatal(err)
	}
}

// D1: el Plex de la sesión dicta la ruta, y solo se lee junto a un audio que
// existe de verdad.
func TestLetraDeDiscoExigeAudio(t *testing.T) {
	d := t.TempDir()
	escribirFichero(t, filepath.Join(d, "secreto.dat"), "datos")
	escribirFichero(t, filepath.Join(d, "secreto.txt"), "Hola")
	escribirFichero(t, filepath.Join(d, "falta.lrc"), "Hola")
	escribirFichero(t, filepath.Join(d, "tema.flac"), "audio")
	escribirFichero(t, filepath.Join(d, "tema.lrc"), "[00:01]Hola")
	// En sistemas con mayúsculas y minúsculas el fichero de extensión en
	// mayúsculas tiene que existir con ese nombre: la extensión se reconoce sin
	// distinguirlas, pero la ruta se abre tal cual.
	escribirFichero(t, filepath.Join(d, "mayus.FLAC"), "audio")
	escribirFichero(t, filepath.Join(d, "mayus.lrc"), "[00:01]Hola")
	if err := os.Mkdir(filepath.Join(d, "carpeta.flac"), 0o755); err != nil {
		t.Fatal(err)
	}
	escribirFichero(t, filepath.Join(d, "carpeta.lrc"), "Hola")

	for nombre, ruta := range map[string]string{
		"no es audio":     filepath.Join(d, "secreto.dat"),
		"audio ausente":   filepath.Join(d, "falta.flac"),
		"audio carpeta":   filepath.Join(d, "carpeta.flac"),
		"sin extensión":   filepath.Join(d, "secreto"),
		"la propia letra": filepath.Join(d, "secreto.txt"),
	} {
		if letra := letraDeDisco(ruta); letra != nil {
			t.Errorf("%s: leyó %+v", nombre, letra)
		}
	}

	if letra := letraDeDisco(filepath.Join(d, "tema.flac")); letra == nil {
		t.Error("no leyó la letra junto al audio")
	}
	if letra := letraDeDisco(d + "/otra/../mayus.FLAC"); letra == nil {
		t.Error("no limpió la ruta o distinguió mayúsculas en la extensión")
	}

	relativa, err := os.MkdirTemp(".", "letra-relativa-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(relativa) })
	escribirFichero(t, filepath.Join(relativa, "tema.flac"), "audio")
	escribirFichero(t, filepath.Join(relativa, "tema.lrc"), "Hola")
	if letra := letraDeDisco(filepath.Join(relativa, "tema.flac")); letra != nil {
		t.Errorf("una ruta relativa leyó %+v", letra)
	}
}

// D1: una letra que pasa del tope no se lee.
func TestLetraDeDiscoConTope(t *testing.T) {
	d := t.TempDir()
	escribirFichero(t, filepath.Join(d, "justo.flac"), "audio")
	escribirFichero(t, filepath.Join(d, "justo.txt"), strings.Repeat("a", topeLetraBytes))
	escribirFichero(t, filepath.Join(d, "grande.flac"), "audio")
	escribirFichero(t, filepath.Join(d, "grande.txt"), strings.Repeat("a", topeLetraBytes+1))

	if letra := letraDeDisco(filepath.Join(d, "justo.flac")); letra == nil {
		t.Error("no leyó la letra que llega justo al tope")
	}
	if letra := letraDeDisco(filepath.Join(d, "grande.flac")); letra != nil {
		t.Error("leyó la letra que pasa del tope")
	}
}

// D4: un flujo de Plex que pasa del tope se salta y se prueba el siguiente.
func TestLetraDePlexConTope(t *testing.T) {
	_, srv := nuevoPlexPruebas(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/s/grande" {
			io.WriteString(w, strings.Repeat("a", topeLetraBytes+1))
			return
		}
		io.WriteString(w, "Hola")
	})
	l := &Letras{Plex: clientePlexPrueba(), plazoFlujo: PlazoFlujo}
	letra, _ := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL},
		[]flujoPlex{{Key: "/s/grande", Format: "txt"}, {Key: "/s/bien", Format: "txt"}})
	daLosBytes(t, letra, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"}]}`)
}

// D4: el plazo de un flujo de Plex cubre también el cuerpo, no solo las cabeceras.
func TestLetraDePlexPlazoEnElCuerpo(t *testing.T) {
	_, srv := nuevoPlexPruebas(t, "", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "Ho")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	l := &Letras{Plex: clientePlexPrueba(), plazoFlujo: 50 * time.Millisecond}
	inicio := time.Now()
	letra, falloRed := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL},
		[]flujoPlex{{Key: "/s/lento", Format: "txt"}})
	if transcurrido := time.Since(inicio); transcurrido > 2*time.Second {
		t.Fatalf("tardó %v", transcurrido)
	}
	if letra != nil || !falloRed {
		t.Fatalf("letra = %+v, falloRed = %v", letra, falloRed)
	}
}

// D4: una respuesta de LRCLIB que pasa del tope no se analiza.
func TestLetraDeFueraConTope(t *testing.T) {
	_, srv := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"plainLyrics":"`+strings.Repeat("a", topeLetraBytes)+`"}`)
	})
	l := &Letras{LetrasFuera: true, BaseLRCLIB: srv.URL, HTTP: &http.Client{}, plazoLRCLIB: PlazoLRCLIB}
	letra, falloRed := l.letraDeFuera(context.Background(), "A", "T", "D", 1)
	if letra != nil || !falloRed {
		t.Fatalf("letra = %+v, falloRed = %v", letra, falloRed)
	}
}

// pistaSinFlujos es la respuesta de Plex de una pista sin letra propia.
func pistaSinFlujos(t *testing.T) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pistaJSON(t, map[string]any{"title": "Tema", "grandparentTitle": "Artista"}))
	}
}

// D5: LRCLIB caído no deja la pista como «sin letra» en la caché.
func TestFalloDeLRCLIBNoSeGuarda(t *testing.T) {
	caido := true
	lr, srvLR := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
		if caido {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, `{"plainLyrics":"Hola"}`)
	})
	_, srv := nuevoPlexPruebas(t, tokenSecreto, pistaSinFlujos(t))
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto, MachineID: "m"})
	l := letrasPrueba(almacen)
	l.LetrasFuera = true
	l.BaseLRCLIB = srvLR.URL

	if rec := pedirLetra(t, l, id, "/api/lyrics/1"); !strings.Contains(rec.Body.String(), `"hay":false`) {
		t.Fatalf("con LRCLIB caído = %q", rec.Body.String())
	}
	caido = false
	if rec := pedirLetra(t, l, id, "/api/lyrics/1"); !strings.Contains(rec.Body.String(), `"hay":true`) {
		t.Fatalf("con LRCLIB de vuelta = %q", rec.Body.String())
	}
	if n := len(lr.vistas()); n != 2 {
		t.Errorf("LRCLIB recibió %d peticiones, quería 2", n)
	}
}

// D5: un flujo de Plex con fallo del servidor tampoco se guarda como «sin letra»;
// un 404 de cualquiera de los dos sí es una respuesta.
func TestFalloDeFlujoNoSeGuardaY404Si(t *testing.T) {
	for _, caso := range []struct {
		nombre string
		estado int
		guarda bool
	}{
		{"caído", http.StatusBadGateway, false},
		{"no existe", http.StatusNotFound, true},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/s/a" {
					w.WriteHeader(caso.estado)
					return
				}
				io.WriteString(w, pistaJSON(t, map[string]any{
					"title": "Tema",
					"Media": []any{map[string]any{"Part": []any{map[string]any{
						"Stream": []any{map[string]any{"streamType": 4, "key": "/s/a", "format": "txt"}},
					}}}},
				}))
			})
			servidor := plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto, MachineID: "m"}
			almacen, id := sesionNueva(t, &servidor)
			l := letrasPrueba(almacen)
			pedirLetra(t, l, id, "/api/lyrics/1")
			if _, ok := l.leer(claveCache(servidor, "1")); ok != caso.guarda {
				t.Errorf("guardada = %v, quería %v", ok, caso.guarda)
			}
		})
	}
}

// D5: la misma key en otro Plex es otra pista.
func TestCachePorServidor(t *testing.T) {
	plexCon := func(texto string) string {
		_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/s/a" {
				io.WriteString(w, texto)
				return
			}
			io.WriteString(w, pistaJSON(t, map[string]any{
				"title": "Tema",
				"Media": []any{map[string]any{"Part": []any{map[string]any{
					"Stream": []any{map[string]any{"streamType": 4, "key": "/s/a", "format": "txt"}},
				}}}},
			}))
		})
		return srv.URL
	}
	almacenA, idA := sesionNueva(t, &plex.Servidor{BaseURI: plexCon("De A"), Token: tokenSecreto, MachineID: "a"})
	almacenB, idB := sesionNueva(t, &plex.Servidor{BaseURI: plexCon("De B"), Token: tokenSecreto, MachineID: "b"})

	l := letrasPrueba(almacenA)
	if rec := pedirLetra(t, l, idA, "/api/lyrics/1"); !strings.Contains(rec.Body.String(), "De A") {
		t.Fatalf("servidor A = %q", rec.Body.String())
	}
	l.Sesiones = almacenB
	if rec := pedirLetra(t, l, idB, "/api/lyrics/1"); !strings.Contains(rec.Body.String(), "De B") {
		t.Fatalf("servidor B = %q", rec.Body.String())
	}
}
