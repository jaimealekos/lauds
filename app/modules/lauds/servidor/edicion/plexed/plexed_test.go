// Pruebas de las secciones, el escaneo parcial y la papelera, con un Plex falso
// httptest que apunta las peticiones recibidas. Nada sale a la red.
package plexed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
)

// plexFalso es un Plex de mentira: apunta cada petición (método y URI) y deja
// que cada prueba decida qué responder.
type plexFalso struct {
	t        *testing.T
	srv      *httptest.Server
	servidor plex.Servidor

	mu      sync.Mutex
	lista   []string
	manejar func(w http.ResponseWriter, r *http.Request)
}

// nuevoPlexFalso levanta el servidor y devuelve el Plex de pruebas.
func nuevoPlexFalso(t *testing.T) *plexFalso {
	t.Helper()
	p := &plexFalso{t: t}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.lista = append(p.lista, r.Method+" "+r.URL.RequestURI())
		h := p.manejar
		p.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"MediaContainer":{}}`)
	}))
	t.Cleanup(p.srv.Close)
	p.servidor = plex.Servidor{BaseURI: p.srv.URL, Token: "TOKEN", Nombre: "N", MachineID: "m1"}
	return p
}

// responder fija lo que responde el Plex falso.
func (p *plexFalso) responder(h func(w http.ResponseWriter, r *http.Request)) {
	p.mu.Lock()
	p.manejar = h
	p.mu.Unlock()
}

// peticiones devuelve una copia de las peticiones recibidas, en orden.
func (p *plexFalso) peticiones() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.lista...)
}

// nuevo es el Plex de pruebas con los plazos acortados.
func (p *plexFalso) nuevo() *Plex {
	p.t.Helper()
	pl := Nuevo(plex.Nuevo("prueba"))
	pl.intervalo = time.Millisecond
	pl.esperaInicio = time.Hour
	pl.topeEscaneo = 5 * time.Second
	pl.topeRefresco = time.Second
	return pl
}

// TestSeccionesYRaices cubre el criterio 1.
func TestSeccionesYRaices(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"Directory":[
			{"key":"3","title":"Música","type":"artist","Location":[
				{"path":"/m/MUSICA-FLAC"},{"path":"/m/OTRA"}]},
			{"key":"9","title":"Películas","type":"movie","Location":[
				{"path":"/m/PELIS"}]}
		]}}`)
	})

	pl := p.nuevo()
	secciones, err := pl.Secciones(context.Background(), p.servidor)
	if err != nil {
		t.Fatalf("Secciones devolvió error: %v", err)
	}
	if len(secciones) != 1 {
		t.Fatalf("se esperaba 1 sección de música, salieron %d", len(secciones))
	}
	s := secciones[0]
	if s.ID != 3 || s.Titulo != "Música" || s.Refrescando {
		t.Fatalf("sección inesperada: %+v", s)
	}
	if len(s.Ubicaciones) != 2 || s.Ubicaciones[0] != "/m/MUSICA-FLAC" || s.Ubicaciones[1] != "/m/OTRA" {
		t.Fatalf("ubicaciones inesperadas: %v", s.Ubicaciones)
	}
}

// TestSeccionDeRuta cubre el criterio 2.
func TestSeccionDeRuta(t *testing.T) {
	secciones := []Seccion{{ID: 3, Ubicaciones: []string{"/m/MUSICA-FLAC"}}}
	if _, ok := SeccionDeRuta(secciones, "/m/MUSICA-FLACX/a"); ok {
		t.Fatal("/m/MUSICA-FLACX/a no debe caer dentro de /m/MUSICA-FLAC")
	}
	if s, ok := SeccionDeRuta(secciones, "/m/MUSICA-FLAC/a/b"); !ok || s.ID != 3 {
		t.Fatalf("/m/MUSICA-FLAC/a/b debe caer en la sección 3 (ok=%v)", ok)
	}
	if _, ok := SeccionDeRuta(secciones, "/m/OTRA/a"); ok {
		t.Fatal("/m/OTRA/a no debe caer en la sección")
	}
}

// TestEscanearCarpeta cubre el criterio 3.
func TestEscanearCarpeta(t *testing.T) {
	t.Run("refresca y acaba", func(t *testing.T) {
		p := nuevoPlexFalso(t)
		n := 0
		p.responder(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/library/sections/3/refresh" {
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, `{}`)
				return
			}
			n++
			refrescando := "false"
			if n == 2 || n == 3 {
				refrescando = "true"
			}
			fmt.Fprintf(w, `{"MediaContainer":{"Directory":[{"key":"3","type":"artist","refreshing":%s}]}}`, refrescando)
		})

		pl := p.nuevo()
		terminado, err := pl.EscanearCarpeta(context.Background(), p.servidor, 3, "/m/MUSICA-FLAC/ROCK")
		if err != nil || !terminado {
			t.Fatalf("se esperaba (true,nil), salió (%v,%v)", terminado, err)
		}
		// false, true, true, false: hacen falta al menos cuatro sondeos.
		if n < 4 {
			t.Fatalf("se esperaban al menos 4 sondeos, hubo %d", n)
		}
		peticiones := p.peticiones()
		if peticiones[0] != "GET /library/sections/3/refresh?path=%2Fm%2FMUSICA-FLAC%2FROCK" {
			t.Fatalf("la primera petición no es el escaneo codificado: %q", peticiones[0])
		}
	})

	t.Run("nunca refresca", func(t *testing.T) {
		p := nuevoPlexFalso(t)
		p.responder(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/library/sections/3/refresh" {
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, `{}`)
				return
			}
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"3","type":"artist","refreshing":false}]}}`)
		})
		pl := p.nuevo()
		pl.esperaInicio = 5 * time.Millisecond
		terminado, err := pl.EscanearCarpeta(context.Background(), p.servidor, 3, "/m")
		if err != nil || !terminado {
			t.Fatalf("se esperaba (true,nil) tras esperaInicio, salió (%v,%v)", terminado, err)
		}
	})

	t.Run("siempre refrescando", func(t *testing.T) {
		p := nuevoPlexFalso(t)
		p.responder(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/library/sections/3/refresh" {
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, `{}`)
				return
			}
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"3","type":"artist","refreshing":true}]}}`)
		})
		pl := p.nuevo()
		pl.esperaInicio = time.Millisecond
		pl.topeEscaneo = 20 * time.Millisecond
		terminado, err := pl.EscanearCarpeta(context.Background(), p.servidor, 3, "/m")
		if err != nil || terminado {
			t.Fatalf("se esperaba (false,nil) tras el tope, salió (%v,%v)", terminado, err)
		}
	})

	t.Run("un 500 en un sondeo no corta", func(t *testing.T) {
		p := nuevoPlexFalso(t)
		n := 0
		p.responder(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/library/sections/3/refresh" {
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, `{}`)
				return
			}
			n++
			if n == 2 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			refrescando := "true"
			if n >= 3 {
				refrescando = "false"
			}
			fmt.Fprintf(w, `{"MediaContainer":{"Directory":[{"key":"3","type":"artist","refreshing":%s}]}}`, refrescando)
		})
		pl := p.nuevo()
		pl.esperaInicio = time.Millisecond
		terminado, err := pl.EscanearCarpeta(context.Background(), p.servidor, 3, "/m")
		if err != nil || !terminado {
			t.Fatalf("el 500 no debía cortar; salió (%v,%v)", terminado, err)
		}
	})
}

// TestVaciarPapelera cubre el criterio 4.
func TestVaciarPapelera(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{}`)
	})
	pl := p.nuevo()
	if err := pl.VaciarPapelera(context.Background(), p.servidor, 3); err != nil {
		t.Fatalf("VaciarPapelera devolvió error: %v", err)
	}
	if p.peticiones()[0] != "PUT /library/sections/3/emptyTrash" {
		t.Fatalf("petición inesperada: %q", p.peticiones()[0])
	}

	p2 := nuevoPlexFalso(t)
	p2.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	err := p2.nuevo().VaciarPapelera(context.Background(), p2.servidor, 3)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 500 || f.Mensaje != "Plex rechazó el cambio (500)" {
		t.Fatalf("se esperaba el 500 traducido, salió %v", err)
	}
}

// TestCtxCanceladoDuranteElSondeo cubre el criterio 10.
func TestCtxCanceladoDuranteElSondeo(t *testing.T) {
	p := nuevoPlexFalso(t)
	ctx, cancelar := context.WithCancel(context.Background())
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/library/sections/3/refresh" {
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{}`)
			return
		}
		cancelar()
		io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"3","type":"artist","refreshing":true}]}}`)
	})
	pl := p.nuevo()
	pl.esperaInicio = time.Millisecond
	terminado, err := pl.EscanearCarpeta(ctx, p.servidor, 3, "/m")
	if terminado || !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, salió (%v,%v)", terminado, err)
	}
}

// traductorDe da un traductor con un solo par.
func traductorDe(plex, local string) carpetas.Fuente {
	return carpetas.Fuente(func() carpetas.Traductor {
		return carpetas.Nuevo([]carpetas.Par{{Plex: plex, Local: local}})
	})
}

// TestTraduccionDeRutas cubre el criterio 3: ubicaciones y ficheros salen
// locales.
func TestTraduccionDeRutas(t *testing.T) {
	local := t.TempDir()
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections":
			io.WriteString(w, `{"MediaContainer":{"Directory":[
				{"key":"3","title":"Música","type":"artist","Location":[{"path":"/plex/m"}]}
			]}}`)
		case "/library/metadata/10/children":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{
				"ratingKey":11,"title":"Una","index":1,"parentIndex":1,
				"Media":[{"Part":[{"file":"/plex/m/a/01.flac"}]}]
			}]}}`)
		default:
			http.NotFound(w, r)
		}
	})

	pl := p.nuevo()
	pl.Traductor = traductorDe("/plex/m", local)
	secciones, err := pl.Secciones(context.Background(), p.servidor)
	if err != nil {
		t.Fatalf("Secciones devolvió error: %v", err)
	}
	if len(secciones) != 1 || len(secciones[0].Ubicaciones) != 1 ||
		secciones[0].Ubicaciones[0] != local {
		t.Fatalf("ubicaciones = %v; se esperaba %q", secciones, local)
	}

	pistas, err := pl.PistasDeDisco(context.Background(), p.servidor, 10)
	if err != nil {
		t.Fatalf("PistasDeDisco devolvió error: %v", err)
	}
	esperado := filepath.Join(local, "a", "01.flac")
	if len(pistas) != 1 || pistas[0].Fichero != esperado {
		t.Fatalf("fichero = %q; se esperaba %q", pistas[0].Fichero, esperado)
	}
}

// TestEscanearCarpetaTraduce cubre el criterio 5.
func TestEscanearCarpetaTraduce(t *testing.T) {
	local := t.TempDir()
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/library/sections/3/refresh" {
			io.WriteString(w, `{}`)
			return
		}
		io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"3","type":"artist","refreshing":false}]}}`)
	})

	pl := p.nuevo()
	pl.Traductor = traductorDe("/plex/m", local)
	pl.esperaInicio = 5 * time.Millisecond
	terminado, err := pl.EscanearCarpeta(context.Background(), p.servidor, 3, filepath.Join(local, "a"))
	if err != nil || !terminado {
		t.Fatalf("se esperaba (true,nil), salió (%v,%v)", terminado, err)
	}
	peticiones := p.peticiones()
	if len(peticiones) == 0 || peticiones[0] != "GET /library/sections/3/refresh?path=%2Fplex%2Fm%2Fa" {
		t.Fatalf("peticiones = %v; se esperaba path=/plex/m/a", peticiones)
	}

	p2 := nuevoPlexFalso(t)
	pl2 := p2.nuevo()
	pl2.Traductor = traductorDe("/plex/m", local)
	fuera := filepath.Join(t.TempDir(), "fuera")
	_, err = pl2.EscanearCarpeta(context.Background(), p2.servidor, 3, fuera)
	var e *fallo.Error
	if !errors.As(err, &e) || e.Estado != http.StatusBadRequest ||
		e.Mensaje != "«"+fuera+"» no está dentro de tus carpetas de música" {
		t.Fatalf("error = %v; se esperaba el 400 literal", err)
	}
	if len(p2.peticiones()) != 0 {
		t.Fatalf("no debía pedirse nada a Plex: %v", p2.peticiones())
	}
}
