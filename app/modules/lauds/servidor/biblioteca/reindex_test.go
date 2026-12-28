package biblioteca

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
)

func TestReindexAplazado(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, rutas, id := montar(t, f)
	rutas.reindex.espera = 10 * time.Millisecond

	_, rec := pedir(e, http.MethodPut, "/api/meta/1234",
		`{"fields":{"title":"x"},"section":5}`, id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"ok":true}`)
	rutas.reindex.esperarFondo()

	if !tieneCamino(f, "/library/sections") {
		t.Errorf("Plex no recibió /library/sections: %#v", f.vistas())
	}
	if !tieneCamino(f, "/library/sections/5/all") {
		t.Errorf("Plex no recibió las páginas de /library/sections/5/all: %#v", f.vistas())
	}
	if !strings.Contains(reg.String(), "[meta] índice de Música reconstruido tras editar") {
		t.Errorf("registro = %q", reg.String())
	}
	sinSecreto(t, reg)
}

func TestReindexSinSeccion(t *testing.T) {
	reg := capturarRegistro(t)
	cuerpos := []string{
		`{"fields":{"title":"x"}}`,
		`{"fields":{"title":"x"},"section":0}`,
		`{"fields":{"title":"x"},"section":null}`,
		`{"fields":{"title":"x"},"section":false}`,
	}
	for _, cuerpo := range cuerpos {
		t.Run(cuerpo, func(t *testing.T) {
			f := nuevoPlexFalso(t, porCamino(respuestas{}))
			e, rutas, id := montar(t, f)
			rutas.reindex.espera = 10 * time.Millisecond

			antes := reg.String()
			_, rec := pedir(e, http.MethodPut, "/api/meta/1234", cuerpo, id, xgb())
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
			rutas.reindex.esperarFondo()

			if tieneCamino(f, "/library/sections") {
				t.Errorf("se reconstruyó el índice: %#v", f.vistas())
			}
			nuevo := reg.String()[len(antes):]
			if strings.Contains(nuevo, "[meta]") {
				t.Errorf("se registró algo: %q", nuevo)
			}
		})
	}
	sinSecreto(t, reg)
}

func TestReindexAgrupacion(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("cinco de la misma sección", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, rutas, id := montar(t, f)
		rutas.reindex.espera = 30 * time.Millisecond

		antes := reg.String()
		for i := 1; i <= 5; i++ {
			_, rec := pedir(e, http.MethodPut, fmt.Sprintf("/api/meta/%d", i),
				`{"fields":{"title":"x"},"section":5}`, id, xgb())
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
		}
		rutas.reindex.esperarFondo()

		nuevo := reg.String()[len(antes):]
		if n := strings.Count(nuevo, "[meta] índice de"); n != 1 {
			t.Errorf("reconstrucciones = %d; se esperaba 1: %q", n, nuevo)
		}
	})

	t.Run("dos secciones alternas", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, rutas, id := montar(t, f)
		rutas.reindex.espera = 30 * time.Millisecond

		antes := reg.String()
		for i, seccion := range []int{5, 1, 5, 1, 5} {
			_, rec := pedir(e, http.MethodPut, fmt.Sprintf("/api/meta/%d", i),
				fmt.Sprintf(`{"fields":{"title":"x"},"section":%d}`, seccion), id, xgb())
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
		}
		rutas.reindex.esperarFondo()

		nuevo := reg.String()[len(antes):]
		if n := strings.Count(nuevo, "[meta] índice de"); n != 2 {
			t.Errorf("reconstrucciones = %d; se esperaban 2: %q", n, nuevo)
		}
	})

	t.Run("edición que falla", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			metadata: func(clave string) (int, string) { return 400, "" },
		}))
		e, rutas, id := montar(t, f)
		rutas.reindex.espera = 30 * time.Millisecond

		antes := reg.String()
		_, rec := pedir(e, http.MethodPut, "/api/meta/1",
			`{"fields":{"title":"x"},"section":5}`, id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "Plex rechazó el cambio (400)")
		rutas.reindex.esperarFondo()

		if tieneCamino(f, "/library/sections") {
			t.Errorf("se programó un reindexado: %#v", f.vistas())
		}
		nuevo := reg.String()[len(antes):]
		if strings.Contains(nuevo, "[meta]") {
			t.Errorf("se registró algo: %q", nuevo)
		}
	})
	sinSecreto(t, reg)
}

func TestReindexFallos(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("secciones 503", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) { return 503, "" },
		}))
		e, rutas, id := montar(t, f)
		rutas.reindex.espera = 10 * time.Millisecond

		_, rec := pedir(e, http.MethodPut, "/api/meta/1234",
			`{"fields":{"title":"x"},"section":5}`, id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		rutas.reindex.esperarFondo()

		if !strings.Contains(reg.String(), "[meta] no se pudo reconstruir el índice: ") {
			t.Errorf("registro = %q", reg.String())
		}
		if tieneCamino(f, "/library/sections/5/all") {
			t.Errorf("se pidieron páginas con un fallo: %#v", f.vistas())
		}
	})

	t.Run("sección que no está", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) {
				return 200, `{"MediaContainer":{"Directory":[{"key":"1","title":"Otra"}]}}`
			},
		}))
		e, rutas, id := montar(t, f)
		rutas.reindex.espera = 10 * time.Millisecond

		antes := reg.String()
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234",
			`{"fields":{"title":"x"},"section":5}`, id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		rutas.reindex.esperarFondo()

		if tieneCamino(f, "/library/sections/5/all") {
			t.Errorf("se pidieron páginas de una sección inexistente: %#v", f.vistas())
		}
		nuevo := reg.String()[len(antes):]
		if strings.Contains(nuevo, "[meta]") {
			t.Errorf("se registró algo: %q", nuevo)
		}
	})
	sinSecreto(t, reg)
}

// TestReindexarPublico comprueba el método público que usa servidor-apuntes:
// el par (servidor, sección) que recibe llega entero al programador, que lo
// reconstruye con la espera de siempre.
func TestReindexarPublico(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	_, rutas, _ := montar(t, f)
	rutas.reindex.espera = 10 * time.Millisecond

	rutas.Reindexar(plex.Servidor{
		BaseURI:   f.srv.URL,
		Token:     tokenSecreto,
		Nombre:    "casa",
		MachineID: "maquina-1",
	}, 5)
	rutas.reindex.esperarFondo()

	if !tieneCamino(f, "/library/sections") {
		t.Errorf("no se usó el servidor que se pasó: %#v", f.vistas())
	}
	if !tieneCamino(f, "/library/sections/5/all") {
		t.Errorf("no se reconstruyó la sección 5: %#v", f.vistas())
	}
	if !strings.Contains(reg.String(), "[meta] índice de Música reconstruido tras editar") {
		t.Errorf("registro = %q", reg.String())
	}
	sinSecreto(t, reg)
}

// TestReindexarPublicoAgrupa comprueba que el método público agrupa como el
// reindexado de las ediciones: dos avisos seguidos del mismo par reconstruyen
// una sola vez.
func TestReindexarPublicoAgrupa(t *testing.T) {
	capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	_, rutas, _ := montar(t, f)
	rutas.reindex.espera = 30 * time.Millisecond

	srv := plex.Servidor{BaseURI: f.srv.URL, Token: tokenSecreto, MachineID: "maquina-1"}
	rutas.Reindexar(srv, 5)
	rutas.Reindexar(srv, 5)
	rutas.reindex.esperarFondo()

	var secciones int
	for _, p := range f.vistas() {
		if p.uri == "/library/sections" {
			secciones++
		}
	}
	if secciones != 1 {
		t.Errorf("se reconstruyó %d veces, quería 1: %#v", secciones, f.vistas())
	}
}
