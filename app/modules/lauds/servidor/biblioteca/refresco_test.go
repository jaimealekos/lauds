package biblioteca

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/sesiones"
)

// elementoUpdatedAt es una respuesta de Plex con un solo elemento cuyo
// updatedAt es el dado: vale igual para el disco y para sus pistas.
func elementoUpdatedAt(updatedAt int64) string {
	return `{"MediaContainer":{"Metadata":[{"ratingKey":"1234","updatedAt":` +
		strconv.FormatInt(updatedAt, 10) + `}]}}`
}

// esDeHijos dice si la clave que recibe el Plex falso es la de las pistas.
func esDeHijos(clave string) bool { return strings.HasSuffix(clave, "/children") }

func TestRefrescar(t *testing.T) {
	reg := capturarRegistro(t)

	// El disco no cambia; cambian sus pistas. Así se comprueba que la marca
	// que se sondea incluye a los hijos.
	var lecturasHijos int32
	f := nuevoPlexFalso(t, porCamino(respuestas{
		metadata: func(clave string) (int, string) {
			if esDeHijos(clave) {
				if atomic.AddInt32(&lecturasHijos, 1) <= 1 {
					return 200, elementoUpdatedAt(100)
				}
				return 200, elementoUpdatedAt(300)
			}
			return 200, elementoUpdatedAt(100)
		},
	}))
	e, rutas, id := montar(t, f)
	rutas.intervaloRefresco = time.Millisecond
	rutas.topeRefresco = 200 * time.Millisecond

	_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"ok":true,"cambiado":true}`)

	if !tieneCamino(f, "/library/metadata/1234/children") {
		t.Errorf("no se sondearon las pistas: %#v", f.vistas())
	}
	var refresco *peticion
	for _, v := range f.vistas() {
		if v.uri == "/library/metadata/1234/refresh" {
			vv := v
			refresco = &vv
		}
	}
	if refresco == nil || refresco.metodo != http.MethodPut {
		t.Fatalf("Plex no recibió el PUT del refresco: %#v", f.vistas())
	}
	if q := consultaDe(t, *refresco); q.Get("force") != "1" {
		t.Errorf("query del refresco = %#v; se esperaba force=1", q)
	}
	sinSecreto(t, reg)
}

func TestRefrescarSinCambio(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{
		metadata: func(clave string) (int, string) { return 200, elementoUpdatedAt(100) },
	}))
	e, rutas, id := montar(t, f)
	rutas.intervaloRefresco = time.Millisecond
	rutas.topeRefresco = 20 * time.Millisecond

	// Que venza el tope no es error: Plex puede no tocar nada.
	_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"ok":true,"cambiado":false}`)

	// El refresco se ordenó igualmente antes de esperar.
	if !tieneCamino(f, "/library/metadata/1234/refresh") {
		t.Errorf("no se ordenó el refresco: %#v", f.vistas())
	}
	sinSecreto(t, reg)
}

func TestRefrescarClaveInvalida(t *testing.T) {
	reg := capturarRegistro(t)
	for _, clave := range []string{"abc", "0", "-3", "1.5", "+5", "007", "5abc", "%20"} {
		t.Run(clave, func(t *testing.T) {
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("Plex recibió %s %s con una clave inválida", r.Method, r.URL.RequestURI())
			})
			e, _, id := montar(t, f)
			_, rec := pedir(e, http.MethodPost, "/api/meta/"+clave+"/refresh", "", id, xgb())
			comprobarError(t, rec, http.StatusBadRequest, "Clave inválida")
			if len(f.vistas()) != 0 {
				t.Errorf("Plex recibió %d peticiones", len(f.vistas()))
			}
		})
	}
	sinSecreto(t, reg)
}

func TestRefrescarNoExiste(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("lista vacía", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
		comprobarError(t, rec, http.StatusNotFound, "No existe ese disco en Plex")
		if tieneCamino(f, "/library/metadata/1234/refresh") {
			t.Errorf("se ordenó el refresco de un disco que no existe: %#v", f.vistas())
		}
	})

	t.Run("Plex 404", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			metadata: func(clave string) (int, string) { return 404, "" },
		}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
		comprobarError(t, rec, http.StatusNotFound, "No existe ese disco en Plex")
	})
	sinSecreto(t, reg)
}

func TestRefrescarPlexRechaza(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{
		metadata: func(clave string) (int, string) { return 200, elementoUpdatedAt(100) },
		refresh:  func(seccion int64) (int, string) { return 403, "" },
	}))
	e, rutas, id := montar(t, f)
	rutas.intervaloRefresco = time.Millisecond
	rutas.topeRefresco = 20 * time.Millisecond

	_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
	comprobarError(t, rec, 403, "Plex rechazó el refresco (403)")
	sinSecreto(t, reg)
}

func TestRefrescarSondeoError(t *testing.T) {
	reg := capturarRegistro(t)

	// La lectura inicial del disco funciona; la del primer sondeo falla y el
	// error corta la espera en vez de tragarse.
	var lecturasDisco int32
	f := nuevoPlexFalso(t, porCamino(respuestas{
		metadata: func(clave string) (int, string) {
			if esDeHijos(clave) {
				return 200, elementoUpdatedAt(100)
			}
			if atomic.AddInt32(&lecturasDisco, 1) == 1 {
				return 200, elementoUpdatedAt(100)
			}
			return 500, ""
		},
	}))
	e, rutas, id := montar(t, f)
	rutas.intervaloRefresco = time.Millisecond
	rutas.topeRefresco = 100 * time.Millisecond

	_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
	comprobarError(t, rec, 500, "Plex 500 en /library/metadata/1234")
	sinSecreto(t, reg)
}

func TestRefrescarContextoCancelado(t *testing.T) {
	reg := capturarRegistro(t)
	var lecturas int32
	f := nuevoPlexFalso(t, porCamino(respuestas{
		metadata: func(clave string) (int, string) {
			atomic.AddInt32(&lecturas, 1)
			return 200, elementoUpdatedAt(100)
		},
	}))
	e, rutas, id := montar(t, f)
	rutas.intervaloRefresco = time.Millisecond
	rutas.topeRefresco = 200 * time.Millisecond

	base := httptest.NewRequest(http.MethodPost, "/api/meta/1234/refresh", nil)
	base.Header.Set("Cookie", "gbsid="+id)
	base.Header.Set("X-GB", "1")
	ctx, cancelar := context.WithCancel(base.Context())
	req := base.WithContext(ctx)
	rec := httptest.NewRecorder()

	hecho := make(chan bool, 1)
	go func() { hecho <- e.Atender(rec, req) }()

	// Espera a que empiece a sondear (la lectura inicial son dos) y cancela.
	esperarA(t, func() bool { return atomic.LoadInt32(&lecturas) >= 3 })
	cancelar()
	if <-hecho != true {
		t.Fatal("la petición no casó con la ruta")
	}

	// Ya no se sondea más y no se escribió respuesta. Se deja asentar primero
	// cualquier lectura que estuviera en vuelo al cancelar.
	time.Sleep(20 * time.Millisecond)
	paradas := atomic.LoadInt32(&lecturas)
	time.Sleep(20 * time.Millisecond)
	if despues := atomic.LoadInt32(&lecturas); despues != paradas {
		t.Errorf("siguió sondeando tras cancelar: %d -> %d", paradas, despues)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("escribió respuesta con el contexto cancelado: %q", rec.Body.String())
	}
	sinSecreto(t, reg)
}

func TestRefrescarSesion(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin sesión", r.Method, r.URL.RequestURI())
	})
	e, rutas, id := montar(t, f)
	// Una sesión sin servidor: la ruta responde 401 antes de mirar la clave.
	if !rutas.Sesiones.Actualizar(id, func(s *sesiones.Sesion) { s.Server = nil }) {
		t.Fatal("no se pudo quitar el servidor de la sesión")
	}
	_, rec := pedir(e, http.MethodPost, "/api/meta/1234/refresh", "", id, xgb())
	comprobarError(t, rec, http.StatusUnauthorized, "Sesión sin servidor Plex configurado")
	if len(f.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones", len(f.vistas()))
	}
	sinSecreto(t, reg)
}
