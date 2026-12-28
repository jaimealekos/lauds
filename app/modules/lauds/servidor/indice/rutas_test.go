package indice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// parteUno es el Part.key de la pista 1 de casi todas las pruebas.
const parteUno = "/library/parts/1/1/x.flac"

// pistaConFichero arma una pista con su Part.key y su fichero local.
func pistaConFichero(clave int64, rutaParte, fichero string) string {
	return fmt.Sprintf(`{"ratingKey":"%d","title":"p%d","Media":[{"Part":[{"key":%q,"file":%q}]}]}`,
		clave, clave, rutaParte, fichero)
}

// ficheroDePista devuelve el campo f de una pista del índice.
func ficheroDePista(t *testing.T, carga map[string]any, clave int64) string {
	t.Helper()
	fichero, _ := pistaDe(t, carga, clave)["f"].(string)
	return fichero
}

// baseEnDisco lee la base guardada, que es lo único que va al fichero.
func baseEnDisco(t *testing.T, a *Almacen, p *plexDePrueba) map[string]any {
	t.Helper()
	datos, err := os.ReadFile(a.rutaFichero(p.servidor, 1, ""))
	if err != nil {
		t.Fatalf("no se pudo leer la base: %v", err)
	}
	return cargaDe(t, datos)
}

// TestApuntarRutasParchea: un cambio se aplica al publicado sin reconstruir,
// sube builtAt, cambia el ETag y no pregunta a Plex. En disco queda la base.
func TestApuntarRutasParchea(t *testing.T) {
	p := plexFalso(t)
	a, r := almacenDePrueba(t)
	a.windows = false
	publicado := construirConPistas(t, a, p,
		pistaConFichero(101, "/library/parts/101/1/a.flac", "/m/Disco/a.flac"),
		pistaConFichero(102, "/library/parts/102/1/b.flac", "/m/Disco 2/b.flac"),
		pistaConFichero(103, "/library/parts/103/1/c.flac", "/m/Otro/c.flac"))
	peticionesAntes := len(p.peticiones())
	r.avanzar(5000)

	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
		{Operacion: "renombrar-1", De: "/m/Disco", A: "/m/Nuevo"},
	}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	a.esperarFondo()

	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if despues.ETag == publicado.ETag {
		t.Error("el ETag no cambió al aplicar la capa")
	}
	carga := cargaDe(t, despues.GZ)
	if f := ficheroDePista(t, carga, 101); f != "/m/Nuevo/a.flac" {
		t.Errorf("pista 101 = %q, se esperaba /m/Nuevo/a.flac", f)
	}
	if f := ficheroDePista(t, carga, 102); f != "/m/Disco 2/b.flac" {
		t.Errorf("pista 102 = %q; /m/Disco no debe tocar /m/Disco 2", f)
	}
	if carga["builtAt"] != float64(T0+5000) {
		t.Errorf("builtAt publicado = %v, se esperaba %d", carga["builtAt"], T0+5000)
	}
	estado := a.Estado(p.servidor, 1)
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0+5000 {
		t.Errorf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0+5000)
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("el cambio de rutas pidió algo a Plex")
	}

	base := baseEnDisco(t, a, p)
	if f := ficheroDePista(t, base, 101); f != "/m/Disco/a.flac" {
		t.Errorf("la base guardada tiene %q, debía conservar la ruta de Plex", f)
	}
	if base["builtAt"] != float64(T0) {
		t.Errorf("builtAt de la base = %v, se esperaba %d", base["builtAt"], T0)
	}
	if fichero, ok := a.FicheroDeParte(p.servidor, 1, "/library/parts/101/1/a.flac"); !ok || fichero != "/m/Nuevo/a.flac" {
		t.Errorf("FicheroDeParte = (%q, %v), se esperaba /m/Nuevo/a.flac", fichero, ok)
	}
}

// TestRutasPrefijos cubre el prefijo completo, los separadores y las
// mayúsculas de Windows (con la costura a.windows) y de Linux.
func TestRutasPrefijos(t *testing.T) {
	casos := []struct {
		nombre   string
		windows  bool
		fichero  string
		cambio   CambioRuta
		esperado string
	}{
		{"carpeta", false, "/m/Disco/a.flac", CambioRuta{"1", "/m/Disco", "/m/Nuevo"}, "/m/Nuevo/a.flac"},
		{"mismo prefijo sin subcarpeta", false, "/m/Disco 2/b.flac", CambioRuta{"1", "/m/Disco", "/m/Nuevo"}, "/m/Disco 2/b.flac"},
		{"fichero exacto", false, "/m/Disco/a.flac", CambioRuta{"1", "/m/Disco/a.flac", "/m/Nuevo/b.flac"}, "/m/Nuevo/b.flac"},
		{"linux distingue mayúsculas", false, "/m/Disco/a.flac", CambioRuta{"1", "/m/disco", "/m/Nuevo"}, "/m/Disco/a.flac"},
		{"linux conserva la barra invertida", false, "/m/Disco/a\\b.flac", CambioRuta{"1", "/m/Disco", "/m/Nuevo"}, "/m/Nuevo/a\\b.flac"},
		{"linux destino con barra invertida", false, "/m/Disco/a.flac", CambioRuta{"1", "/m/Disco", `/m/AC\DC`}, `/m/AC\DC/a.flac`},
		{"linux origen con barra invertida", false, `/m/AC\DC/x.flac`, CambioRuta{"1", `/m/AC\DC`, "/m/Nuevo"}, "/m/Nuevo/x.flac"},
		{"windows separadores", true, `C:\M\Disco\a.flac`, CambioRuta{"1", `C:\M\Disco`, `C:\M\Nuevo`}, `C:\M\Nuevo\a.flac`},
		{"windows mayúsculas", true, `C:\M\Disco\a.flac`, CambioRuta{"1", `c:\m\disco`, `C:\M\Nuevo`}, `C:\M\Nuevo\a.flac`},
		{"windows barras mezcladas", true, `C:/M/Disco/a.flac`, CambioRuta{"1", `C:\M\Disco`, `C:\M\Nuevo`}, `C:\M\Nuevo\a.flac`},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			a, _ := almacenDePrueba(t)
			a.windows = caso.windows
			construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", caso.fichero))
			if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{caso.cambio}); err != nil {
				t.Fatalf("ApuntarRutas devolvió error: %v", err)
			}
			publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
			if err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != caso.esperado {
				t.Errorf("fichero = %q, se esperaba %q", f, caso.esperado)
			}
		})
	}
}

// TestRutasOrdenadas: los cambios se aplican en orden de llegada y una carpeta
// con una subcarpeta en la misma capa se encadenan.
func TestRutasOrdenadas(t *testing.T) {
	casos := []struct {
		nombre   string
		fichero  string
		cambios  []CambioRuta
		esperado string
	}{
		{
			"de A a B y de B a C",
			"/m/A/x.flac",
			[]CambioRuta{{"1", "/m/A", "/m/B"}, {"2", "/m/B", "/m/C"}},
			"/m/C/x.flac",
		},
		{
			"de A a B y de B a A",
			"/m/A/x.flac",
			[]CambioRuta{{"1", "/m/A", "/m/B"}, {"2", "/m/B", "/m/A"}},
			"/m/A/x.flac",
		},
		{
			"carpeta y subcarpeta",
			"/m/A/sub/x.flac",
			[]CambioRuta{{"1", "/m/A", "/m/B"}, {"2", "/m/B/sub", "/m/B/sub2"}},
			"/m/B/sub2/x.flac",
		},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			a, _ := almacenDePrueba(t)
			a.windows = false
			construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", caso.fichero))
			if err := a.ApuntarRutas(p.servidor, 1, caso.cambios); err != nil {
				t.Fatalf("ApuntarRutas devolvió error: %v", err)
			}
			publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
			if err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != caso.esperado {
				t.Errorf("fichero = %q, se esperaba %q", f, caso.esperado)
			}
		})
	}
}

// TestPlexEstadoIntermedio: si Plex ya dejó la pista en el estado intermedio de
// una cadena, la capa la lleva hasta el final.
func TestPlexEstadoIntermedio(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p,
		pistaConFichero(1, "/library/parts/1/1/a.flac", "/m/A/x.flac"),
		pistaConFichero(2, "/library/parts/2/1/b.flac", "/m/B/y.flac"))
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
		{"op1", "/m/A", "/m/B"},
		{"op2", "/m/B", "/m/C"},
	}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	carga := cargaDe(t, publicado.GZ)
	if f := ficheroDePista(t, carga, 1); f != "/m/C/x.flac" {
		t.Errorf("pista en A = %q, se esperaba /m/C/x.flac", f)
	}
	if f := ficheroDePista(t, carga, 2); f != "/m/C/y.flac" {
		t.Errorf("pista ya en B = %q, se esperaba /m/C/y.flac", f)
	}
}

// TestLoteDesordenado: el lote llega con V2→V3 antes de V1→V2; se aplica en el
// orden dado, no reordenado por la ruta.
func TestLoteDesordenado(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p,
		pistaConFichero(1, "/library/parts/1/1/a.flac", "/m/V1/x.flac"),
		pistaConFichero(2, "/library/parts/2/1/b.flac", "/m/V2/y.flac"))
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
		{"op2", "/m/V2", "/m/V3"},
		{"op1", "/m/V1", "/m/V2"},
	}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	carga := cargaDe(t, publicado.GZ)
	if f := ficheroDePista(t, carga, 2); f != "/m/V3/y.flac" {
		t.Errorf("pista en V2 = %q, se esperaba /m/V3/y.flac", f)
	}
	if f := ficheroDePista(t, carga, 1); f != "/m/V2/x.flac" {
		t.Errorf("pista en V1 = %q; V2→V3 llegó antes y no debe aplicarse", f)
	}
}

// TestApuntarRutasValidaYDeduplica: los campos vacíos se rechazan y un
// reintento del mismo cambio no se apunta dos veces.
func TestApuntarRutasValidaYDeduplica(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))

	for _, cambio := range []CambioRuta{
		{Operacion: "", De: "/m/A", A: "/m/B"},
		{Operacion: "op1", De: "", A: "/m/B"},
		{Operacion: "op1", De: "/m/A", A: ""},
	} {
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{cambio}); err == nil {
			t.Errorf("ApuntarRutas con %+v no devolvió error", cambio)
		}
	}

	cambio := CambioRuta{Operacion: "op1", De: "/m/A", A: "/m/B"}
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{cambio, cambio}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{cambio}); err != nil {
		t.Fatalf("ApuntarRutas (reintento) devolvió error: %v", err)
	}
	a.mu.Lock()
	n := len(a.rutas[claveRutas{maquina: "m1", seccion: 1}])
	a.mu.Unlock()
	if n != 1 {
		t.Errorf("la capa tiene %d cambios, se esperaba 1", n)
	}
	if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
		t.Fatalf("ConfirmarRutas devolvió error: %v", err)
	}
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{cambio}); err != nil {
		t.Fatalf("ApuntarRutas tras confirmar devolvió error: %v", err)
	}
	a.mu.Lock()
	n = len(a.rutas[claveRutas{maquina: "m1", seccion: 1}])
	a.mu.Unlock()
	if n != 0 {
		t.Errorf("un reintento confirmado volvió a la capa: %d cambios", n)
	}
}

// TestConfirmarRutas: la operación sale de la capa y pasa a la base. Una
// construcción que empezó antes de la confirmación aplica el cambio al publicar.
func TestConfirmarRutas(t *testing.T) {
	t.Run("quita de la capa y pasa a la base", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		a.windows = false
		construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		ruta := a.rutaRutas()
		if datos, err := os.ReadFile(ruta); err != nil || !strings.Contains(string(datos), "op1") {
			t.Fatalf("la capa no se guardó: %v (%q)", err, datos)
		}
		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Fatalf("ConfirmarRutas devolvió error: %v", err)
		}
		if datos, err := os.ReadFile(ruta); err != nil || strings.Contains(string(datos), "op1") {
			t.Errorf("la operación sigue en la capa: %v (%q)", err, datos)
		}
		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/B/x.flac" {
			t.Errorf("confirmar cambió el publicado: %q", f)
		}
		if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/B/x.flac" {
			t.Errorf("la base no recibió el cambio confirmado: %q", f)
		}
	})

	t.Run("construcción anterior a confirmar aplica el cambio", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		a.windows = false
		construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}

		p.paginas("10", pagina(1, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac")))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(0))
		p.parar("10", 2)
		ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
		esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 2 })

		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Fatalf("ConfirmarRutas devolvió error: %v", err)
		}
		p.soltar("10")
		r := <-ch
		if r.err != nil {
			t.Fatalf("Obtener devolvió error: %v", r.err)
		}
		if f := ficheroDePista(t, cargaDe(t, r.publicado.GZ), 1); f != "/m/B/x.flac" {
			t.Errorf("la construcción publicó la ruta vieja: %q", f)
		}
	})
}

// TestApuntarRutasDuranteConstruccion: una construcción que empezó antes de
// ApuntarRutas aplica la capa pendiente al publicar.
func TestApuntarRutasDuranteConstruccion(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))

	p.paginas("10", pagina(1, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac")))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	p.parar("10", 2)
	ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 2 })

	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	p.soltar("10")
	r := <-ch
	if r.err != nil {
		t.Fatalf("Obtener devolvió error: %v", r.err)
	}
	if f := ficheroDePista(t, cargaDe(t, r.publicado.GZ), 1); f != "/m/B/x.flac" {
		t.Errorf("la construcción publicó la ruta vieja: %q", f)
	}
}

// TestDescartarRutas: retira el cambio y recalcula el publicado desde la base.
func TestDescartarRutas(t *testing.T) {
	t.Run("deshace el cambio", func(t *testing.T) {
		p := plexFalso(t)
		a, r := almacenDePrueba(t)
		a.windows = false
		construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		r.avanzar(5000)
		if err := a.DescartarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Fatalf("DescartarRutas devolvió error: %v", err)
		}
		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		carga := cargaDe(t, publicado.GZ)
		if f := ficheroDePista(t, carga, 1); f != "/m/A/x.flac" {
			t.Errorf("fichero = %q, se esperaba /m/A/x.flac", f)
		}
		if carga["builtAt"] != float64(T0) {
			t.Errorf("sin capa, builtAt = %v, se esperaba el de la base (%d)", carga["builtAt"], T0)
		}
	})

	t.Run("operación intermedia de una cadena", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		a.windows = false
		construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
			{"op1", "/m/A", "/m/B"},
			{"op2", "/m/B", "/m/C"},
		}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		if err := a.DescartarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Fatalf("DescartarRutas devolvió error: %v", err)
		}
		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/A/x.flac" {
			t.Errorf("fichero = %q, se esperaba /m/A/x.flac", f)
		}
	})

	t.Run("última operación de una cadena", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		a.windows = false
		construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
			{"op1", "/m/A", "/m/B"},
			{"op2", "/m/B", "/m/C"},
		}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		if err := a.DescartarRutas(p.servidor, 1, []string{"op2"}); err != nil {
			t.Fatalf("DescartarRutas devolvió error: %v", err)
		}
		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/B/x.flac" {
			t.Errorf("fichero = %q, se esperaba /m/B/x.flac", f)
		}
	})
}

// TestDescartarRutasConConstruccionEnVuelo: la construcción publica con la capa
// que quede, sin que el descarte se pierda.
func TestDescartarRutasConConstruccionEnVuelo(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}

	p.paginas("10", pagina(1, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac")))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	p.parar("10", 2)
	ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 2 })

	if err := a.DescartarRutas(p.servidor, 1, []string{"op1"}); err != nil {
		t.Fatalf("DescartarRutas devolvió error: %v", err)
	}
	p.soltar("10")
	r := <-ch
	if r.err != nil {
		t.Fatalf("Obtener devolvió error: %v", r.err)
	}
	if f := ficheroDePista(t, cargaDe(t, r.publicado.GZ), 1); f != "/m/A/x.flac" {
		t.Errorf("la construcción publicó la ruta vieja: %q", f)
	}
}

// TestDescartarRutasConParcheEnVuelo: un descarte que llega con el parche de una
// nota ya calculando con la capa vieja hace repetir el parche, que no republica
// la ruta vieja.
func TestDescartarRutasConParcheEnVuelo(t *testing.T) {
	a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
	costuraUnaVez(a, costuraParche, func() {
		if err := a.DescartarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Errorf("DescartarRutas devolvió error: %v", err)
		}
	})

	a.ApuntarNota(p.servidor, 1, conNota(8))
	a.esperarFondo()

	carga := cargaDe(t, a.entradas[clavePrueba()].gz)
	if f := ficheroDePista(t, carga, 1); f != "/m/A/x.flac" {
		t.Errorf("fichero = %q, se esperaba /m/A/x.flac", f)
	}
	if r := pistaDe(t, carga, 1)["r"]; r != float64(8) {
		t.Errorf("la nota se perdió: r = %v", r)
	}
	if r := pistaDe(t, baseEnDisco(t, a, p), 1)["r"]; r != float64(8) {
		t.Errorf("la nota no llegó a la base: r = %v", r)
	}
}

// TestReinicioCapaPendiente: al arrancar se lee la base y se aplica la capa, sin
// reaplicar lo que ya estuviera en el índice.
func TestReinicioCapaPendiente(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
		{"op1", "/m/A", "/m/B"},
		{"op2", "/m/B", "/m/C"},
	}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}

	a2, _ := almacenEn(t, a.carpeta)
	a2.windows = false
	if fichero, ok := a2.FicheroDeParte(p.servidor, 1, "/library/parts/1/1/x.flac"); !ok || fichero != "/m/C/x.flac" {
		t.Errorf("FicheroDeParte tras reiniciar = (%q, %v), se esperaba /m/C/x.flac", fichero, ok)
	}
	publicado, err := a2.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/C/x.flac" {
		t.Errorf("tras reiniciar, fichero = %q, se esperaba /m/C/x.flac", f)
	}
	if f := ficheroDePista(t, baseEnDisco(t, a2, p), 1); f != "/m/A/x.flac" {
		t.Errorf("la base en disco no es la de Plex: %q", f)
	}
}

// TestFicheroDeParte: resuelve el Part.key contra la base, aplica la capa y no
// descomprime el índice en cada llamada.
func TestFicheroDeParte(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p,
		pistaConFichero(1, "/library/parts/1/1/a.flac", "/m/Disco/a.flac"),
		pistaConFichero(2, "/library/parts/2/1/b.flac", "/m/Otro/b.flac"))
	peticionesAntes := len(p.peticiones())

	if fichero, ok := a.FicheroDeParte(p.servidor, 1, "/library/parts/1/1/a.flac"); !ok || fichero != "/m/Disco/a.flac" {
		t.Fatalf("FicheroDeParte = (%q, %v)", fichero, ok)
	}
	if fichero, ok := a.FicheroDeParte(p.servidor, 1, "/library/parts/999/1/x.flac"); ok || fichero != "" {
		t.Errorf("parte desconocida = (%q, %v), se esperaba no encontrada", fichero, ok)
	}

	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/Disco", "/m/Nuevo"}}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	if fichero, ok := a.FicheroDeParte(p.servidor, 1, "/library/parts/1/1/a.flac"); !ok || fichero != "/m/Nuevo/a.flac" {
		t.Errorf("FicheroDeParte tras el cambio = (%q, %v)", fichero, ok)
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("FicheroDeParte pidió algo a Plex")
	}
}

// TestApuntarRutasSinPoderGuardar: si la capa no se puede escribir, se devuelve
// el error y el índice no se toca.
func TestApuntarRutasSinPoderGuardar(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	publicado := construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
	if err := os.WriteFile(filepath.Join(a.carpeta, "edicion"), []byte("no soy una carpeta"), 0600); err != nil {
		t.Fatalf("no se pudo preparar el fallo: %v", err)
	}
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err == nil {
		t.Fatal("ApuntarRutas no devolvió el error de escritura")
	}
	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if despues.ETag != publicado.ETag {
		t.Error("un fallo de escritura recalculó el índice")
	}
	if fichero, ok := a.FicheroDeParte(p.servidor, 1, "/library/parts/1/1/x.flac"); !ok || fichero != "/m/A/x.flac" {
		t.Errorf("FicheroDeParte = (%q, %v), se esperaba /m/A/x.flac", fichero, ok)
	}
}

// TestConfirmarYDescartarSinPoderGuardar: el fallo de la capa no deja la base a
// medias ni recalcula el publicado.
func TestConfirmarYDescartarSinPoderGuardar(t *testing.T) {
	for _, caso := range []struct {
		nombre   string
		ejecutar func(*Almacen, *plexDePrueba) error
	}{
		{"confirmar", func(a *Almacen, p *plexDePrueba) error { return a.ConfirmarRutas(p.servidor, 1, []string{"op1"}) }},
		{"descartar", func(a *Almacen, p *plexDePrueba) error { return a.DescartarRutas(p.servidor, 1, []string{"op1"}) }},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			a, _ := almacenDePrueba(t)
			a.windows = false
			construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
			if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
				t.Fatalf("ApuntarRutas devolvió error: %v", err)
			}
			ruta := a.rutaRutas()
			if err := os.Remove(ruta); err != nil {
				t.Fatalf("no se pudo quitar la capa: %v", err)
			}
			if err := os.Mkdir(ruta, 0o755); err != nil {
				t.Fatalf("no se pudo preparar el fallo: %v", err)
			}
			if err := caso.ejecutar(a, p); err == nil {
				t.Fatalf("%s no devolvió el error de escritura", caso.nombre)
			}
			publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
			if err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/B/x.flac" {
				t.Errorf("el publicado cambió con el fallo: %q", f)
			}
			if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/A/x.flac" {
				t.Errorf("la base cambió con el fallo: %q", f)
			}
			a.mu.Lock()
			n := len(a.rutas[claveRutas{maquina: "m1", seccion: 1}])
			a.mu.Unlock()
			if n != 1 {
				t.Errorf("la capa perdió el cambio: quedan %d", n)
			}
		})
	}
}

// TestCapaCorrupta: el fichero ilegible se aparta con sufijo y hora, y no se
// pisa; ApuntarRutas devuelve error hasta reiniciar.
func TestCapaCorrupta(t *testing.T) {
	carpeta := t.TempDir()
	edicion := filepath.Join(carpeta, "edicion")
	if err := os.MkdirAll(edicion, 0o755); err != nil {
		t.Fatalf("no se pudo crear la carpeta: %v", err)
	}
	ruta := filepath.Join(edicion, "rutas-pendientes.json")
	const original = "no soy json"
	if err := os.WriteFile(ruta, []byte(original), 0600); err != nil {
		t.Fatalf("no se pudo escribir la capa: %v", err)
	}

	a, _ := almacenEn(t, carpeta)
	if err := a.ApuntarRutas(plexServidorPrueba(), 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err == nil {
		t.Fatal("ApuntarRutas no devolvió error con la capa corrupta")
	}
	apartadas, err := filepath.Glob(ruta + ".roto-*")
	if err != nil || len(apartadas) != 1 {
		t.Fatalf("ficheros apartados = %v (%v), se esperaba uno", apartadas, err)
	}
	if datos, err := os.ReadFile(apartadas[0]); err != nil || string(datos) != original {
		t.Errorf("la capa apartada no conserva el original: %v (%q)", err, datos)
	}

	// Un reinicio ya no ve el fichero roto y puede escribir.
	a2, _ := almacenEn(t, carpeta)
	if err := a2.ApuntarRutas(plexServidorPrueba(), 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
		t.Errorf("tras reiniciar, ApuntarRutas devolvió error: %v", err)
	}
}

// plexServidorPrueba es un servidor sin red para las pruebas de la capa.
func plexServidorPrueba() plex.Servidor {
	return plex.Servidor{MachineID: "m1"}
}

// TestApuntarRutasRapido mide el criterio: 37 918 pistas con campos realistas y
// menos de un segundo para ApuntarRutas, incluido el recálculo del publicado.
func TestApuntarRutasRapido(t *testing.T) {
	const total = 37918
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false

	pistas := make([]modelo.Pista, total)
	for i := range pistas {
		pistas[i] = modelo.Pista{
			Clave:        int64(i + 1),
			Titulo:       fmt.Sprintf("Tema %d", i+1),
			Artista:      "Artista de prueba",
			ClaveArtista: 1,
			TituloAlbum:  "Álbum de prueba",
			ClaveAlbum:   2,
			NumeroPista:  int64(i%20 + 1),
			Duracion:     215000,
			Anio:         1999,
			AnadidaEn:    1700000000,
			Caratula:     "/library/metadata/2/thumb/1",
			Fichero:      fmt.Sprintf("/m/Disco/%02d.flac", i+1),
			Tamano:       30000000,
			Codec:        "flac",
			RutaParte:    fmt.Sprintf("/library/parts/%d/1/f.flac", i+1),
			Bitrate:      1000,
		}
	}
	base, err := comprimir(carga{
		Servidor:     servidorCarga{Nombre: "Servidor", MachineID: "m1"},
		Seccion:      seccionPrueba(),
		ConstruidoEn: T0,
		Total:        total,
		Pistas:       pistas,
		Albumes:      map[int64]albumCarga{},
		Artistas:     map[int64]artistaCarga{},
	})
	if err != nil {
		t.Fatalf("comprimir devolvió error: %v", err)
	}
	a.mu.Lock()
	a.entradas[clavePrueba()] = &entrada{
		huella:         "",
		base:           base,
		gz:             base,
		etag:           etagDe(base),
		generacion:     1,
		construidoEn:   T0,
		construidoReal: T0,
		revisadoEn:     T0,
		totalSize:      total,
		seccion:        seccionPrueba(),
	}
	a.mu.Unlock()

	if conRace {
		t.Skip("criterio de tiempo: no se mide con el detector de carreras")
	}
	inicio := time.Now()
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/Disco", "/m/Nuevo"}}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	duracion := time.Since(inicio)
	t.Logf("ApuntarRutas con %d pistas: %v", total, duracion)
	if duracion >= time.Second {
		t.Errorf("ApuntarRutas tardó %v, el criterio es menos de 1 s", duracion)
	}
	a.esperarFondo()

	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/Nuevo/01.flac" {
		t.Errorf("fichero = %q, se esperaba /m/Nuevo/01.flac", f)
	}
}

// TestConfirmarRutasConParcheEnVuelo: una confirmación que llega con el parche de
// una nota ya calculando espera a a.escritura y parte de la base con la nota: no
// se pierde ni la nota ni el cambio confirmado.
func TestConfirmarRutasConParcheEnVuelo(t *testing.T) {
	a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
	hecho := make(chan error, 1)
	costuraUnaVez(a, costuraParche, func() {
		go func() { hecho <- a.ConfirmarRutas(p.servidor, 1, []string{"op1"}) }()
		// La confirmación se queda esperando a a.escritura, que tiene el parche.
		for a.rutasEscritura.TryLock() {
			a.rutasEscritura.Unlock()
			runtime.Gosched()
		}
	})

	a.ApuntarNota(p.servidor, 1, conNota(8))
	a.esperarFondo()
	if err := <-hecho; err != nil {
		t.Fatalf("ConfirmarRutas devolvió error: %v", err)
	}

	carga := cargaDe(t, a.entradas[clavePrueba()].gz)
	if f := ficheroDePista(t, carga, 1); f != "/m/B/x.flac" {
		t.Errorf("fichero = %q, se esperaba /m/B/x.flac", f)
	}
	if r := pistaDe(t, carga, 1)["r"]; r != float64(8) {
		t.Errorf("la nota se perdió: r = %v", r)
	}
	base := baseEnDisco(t, a, p)
	if f := ficheroDePista(t, base, 1); f != "/m/B/x.flac" {
		t.Errorf("la base no tiene el cambio confirmado: %q", f)
	}
	if r := pistaDe(t, base, 1)["r"]; r != float64(8) {
		t.Errorf("la base perdió la nota: r = %v", r)
	}
}

// TestDescartarRutasTrasReinicio: la base guardada es la de Plex; descartar una
// operación intermedia de una cadena se resuelve aplicando la capa que queda,
// sin invertir nada.
func TestDescartarRutasTrasReinicio(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, "/library/parts/1/1/x.flac", "/m/A/x.flac"))
	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{
		{"op1", "/m/A", "/m/B"},
		{"op2", "/m/B", "/m/C"},
	}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}

	a2, _ := almacenEn(t, a.carpeta)
	a2.windows = false
	if err := a2.DescartarRutas(p.servidor, 1, []string{"op1"}); err != nil {
		t.Fatalf("DescartarRutas devolvió error: %v", err)
	}
	publicado, err := a2.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if f := ficheroDePista(t, cargaDe(t, publicado.GZ), 1); f != "/m/A/x.flac" {
		t.Errorf("tras reiniciar y descartar, fichero = %q, se esperaba /m/A/x.flac", f)
	}
}

// costuraUnaVez ejecuta f la primera vez que se llega a ese punto de la costura.
func costuraUnaVez(a *Almacen, punto string, f func()) {
	var una sync.Once
	a.costura = func(p string) {
		if p == punto {
			una.Do(f)
		}
	}
}

// capaDe devuelve los cambios de la capa de la sección 1 del servidor m1.
func capaDe(a *Almacen) []cambioRuta {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]cambioRuta(nil), a.rutas[claveRutas{maquina: "m1", seccion: 1}]...)
}

// ficheroPublicado lee el fichero de una pista en el índice publicado en memoria,
// sin pasar por Obtener para no disparar revisiones ni construcciones.
func ficheroPublicado(t *testing.T, a *Almacen, clavePista int64) string {
	t.Helper()
	a.mu.Lock()
	gz := a.entradas[clavePrueba()].gz
	a.mu.Unlock()
	return ficheroDePista(t, cargaDe(t, gz), clavePista)
}

// almacenConCapa construye un índice de una pista en /m/A y apunta los cambios.
func almacenConCapa(t *testing.T, cambios ...CambioRuta) (*Almacen, *reloj, *plexDePrueba) {
	t.Helper()
	p := plexFalso(t)
	a, r := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, parteUno, "/m/A/x.flac"))
	if err := a.ApuntarRutas(p.servidor, 1, cambios); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	return a, r, p
}

// prepararReconstruccion deja en Plex las páginas de una construcción de la
// pista 1, con la ruta que Plex aún conoce.
func prepararReconstruccion(p *plexDePrueba) {
	p.paginas("10", pagina(1, pistaConFichero(1, parteUno, "/m/A/x.flac")))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
}

// TestCaducadoUsaLaConstruccionReal: subir builtAt al cambiar rutas no engaña a
// la revisión barata, que mira la hora de la construcción real.
func TestCaducadoUsaLaConstruccionReal(t *testing.T) {
	const hora = int64(3600000)
	totalUno := `{"MediaContainer":{"size":1,"totalSize":1}}`

	t.Run("nota posterior a la construcción y anterior al cambio", func(t *testing.T) {
		a, r, p := almacenConCapa(t)
		r.avanzar(hora)
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		e := a.entradas[clavePrueba()]
		if e.construidoEn != T0+hora {
			t.Fatalf("builtAt publicado = %d, se esperaba %d", e.construidoEn, T0+hora)
		}
		p.responder("10", 200, fmt.Sprintf(
			`{"MediaContainer":{"size":1,"totalSize":1,"Metadata":[{"ratingKey":"1","lastRatedAt":%d}]}}`,
			(T0+hora/2)/1000))
		if !a.caducado(context.Background(), p.servidor, 1, e, TTL) {
			t.Error("la nota es posterior a la construcción real y el índice no caducó")
		}
	})

	t.Run("edad máxima desde la construcción real", func(t *testing.T) {
		a, r, p := almacenConCapa(t)
		r.avanzar(EdadMaxima.Milliseconds() + 1)
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		p.responder("10", 200, totalUno)
		if !a.caducado(context.Background(), p.servidor, 1, a.entradas[clavePrueba()], TTL) {
			t.Error("el índice pasa de la edad máxima y no caducó")
		}
	})

	t.Run("tras reiniciar, el TTL cuenta desde la construcción real", func(t *testing.T) {
		a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
		a2, r2 := almacenEn(t, a.carpeta)
		a2.windows = false
		r2.avanzar(hora)
		e := a2.cargarDeDisco(p.servidor, 1, "")
		if e == nil {
			t.Fatal("no se cargó el índice")
		}
		p.responder("10", 200, totalUno)
		antes := len(p.peticiones())
		a2.caducado(context.Background(), p.servidor, 1, e, TTL)
		if len(p.peticiones()) != antes+1 {
			t.Error("no se preguntó a Plex: el TTL contó desde el builtAt publicado")
		}
	})
}

// TestConfirmarRutasSoloPrefijo: confirmar por delante de un cambio anterior da
// error y no cambia nada; en orden, sí se confirma y la cadena no se rompe.
func TestConfirmarRutasSoloPrefijo(t *testing.T) {
	cadena := []CambioRuta{{"op1", "/m/A", "/m/B"}, {"op2", "/m/B", "/m/C"}}

	t.Run("desorden", func(t *testing.T) {
		a, _, p := almacenConCapa(t, cadena...)
		err := a.ConfirmarRutas(p.servidor, 1, []string{"op2"})
		if err == nil || !strings.Contains(err.Error(), "op2") || !strings.Contains(err.Error(), "op1") {
			t.Fatalf("ConfirmarRutas fuera de orden devolvió %v", err)
		}
		if n := len(capaDe(a)); n != 2 {
			t.Errorf("la capa tiene %d cambios, se esperaban 2", n)
		}
		if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/A/x.flac" {
			t.Errorf("la base cambió con el error: %q", f)
		}
		if f := ficheroPublicado(t, a, 1); f != "/m/C/x.flac" {
			t.Errorf("publicado = %q, se esperaba /m/C/x.flac", f)
		}
	})

	t.Run("en orden, de uno en uno", func(t *testing.T) {
		a, _, p := almacenConCapa(t, cadena...)
		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Fatalf("ConfirmarRutas de op1 devolvió error: %v", err)
		}
		if f := ficheroPublicado(t, a, 1); f != "/m/C/x.flac" {
			t.Errorf("tras op1, publicado = %q, se esperaba /m/C/x.flac", f)
		}
		if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/B/x.flac" {
			t.Errorf("tras op1, base = %q, se esperaba /m/B/x.flac", f)
		}
		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op2"}); err != nil {
			t.Fatalf("ConfirmarRutas de op2 devolvió error: %v", err)
		}
		if f := ficheroPublicado(t, a, 1); f != "/m/C/x.flac" {
			t.Errorf("tras op2, publicado = %q, se esperaba /m/C/x.flac", f)
		}
	})

	t.Run("el lote vale en cualquier orden de lista", func(t *testing.T) {
		a, _, p := almacenConCapa(t, cadena...)
		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op2", "op1"}); err != nil {
			t.Fatalf("ConfirmarRutas del lote devolvió error: %v", err)
		}
		if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/C/x.flac" {
			t.Errorf("base = %q, se esperaba /m/C/x.flac", f)
		}
		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Errorf("un reintento de lo ya confirmado devolvió error: %v", err)
		}
	})
}

// TestFicheroDeParteDuranteReconstruccion: una reconstrucción de cero deja la
// entrada sin base, pero el índice sigue en el disco; y lo que se confirma
// entretanto llega también a ese fichero.
func TestFicheroDeParteDuranteReconstruccion(t *testing.T) {
	a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
	prepararReconstruccion(p)
	p.parar("10", 2)
	ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 2 })

	if f, ok := a.FicheroDeParte(p.servidor, 1, parteUno); !ok || f != "/m/B/x.flac" {
		t.Errorf("durante la reconstrucción = (%q, %v), se esperaba /m/B/x.flac", f, ok)
	}
	if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
		t.Fatalf("ConfirmarRutas devolvió error: %v", err)
	}
	if f, ok := a.FicheroDeParte(p.servidor, 1, parteUno); !ok || f != "/m/B/x.flac" {
		t.Errorf("tras confirmar = (%q, %v), se esperaba /m/B/x.flac", f, ok)
	}
	if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/B/x.flac" {
		t.Errorf("la base en disco no recibió lo confirmado: %q", f)
	}

	p.soltar("10")
	if r := <-ch; r.err != nil {
		t.Fatalf("Obtener devolvió error: %v", r.err)
	}
	if f := ficheroPublicado(t, a, 1); f != "/m/B/x.flac" {
		t.Errorf("la construcción publicó %q, se esperaba /m/B/x.flac", f)
	}
}

// TestFicheroDeParteSinIndice: sin fichero en disco y sin base no hay ruta.
func TestFicheroDeParteSinIndice(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	prepararReconstruccion(p)
	p.parar("10", 1)
	ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), false)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 1 })
	if f, ok := a.FicheroDeParte(p.servidor, 1, parteUno); ok {
		t.Errorf("FicheroDeParte = (%q, true), se esperaba no encontrada", f)
	}
	p.soltar("10")
	<-ch
}

// falloDePublicar es el error que provocan las pruebas al calcular un índice.
var falloDePublicar = errors.New("fallo provocado")

// publicarQueFalla da una función publicar que falla a partir de la llamada n
// (la primera es la 1).
func publicarQueFalla(n int) func([]byte, []cambioRuta, int64, bool) ([]byte, error) {
	llamadas := 0
	return func(base []byte, cambios []cambioRuta, en int64, windows bool) ([]byte, error) {
		llamadas++
		if llamadas >= n {
			return nil, falloDePublicar
		}
		return publicarDesdeBase(base, cambios, en, windows)
	}
}

// comprobarIntacto exige que la capa, el publicado y la base sigan como estaban.
func comprobarIntacto(t *testing.T, a *Almacen, p *plexDePrueba, capa int, publicado, base string) {
	t.Helper()
	if n := len(capaDe(a)); n != capa {
		t.Errorf("la capa tiene %d cambios, se esperaban %d", n, capa)
	}
	if capa == 0 {
		if datos, err := os.ReadFile(a.rutaRutas()); err == nil && strings.Contains(string(datos), "op") {
			t.Errorf("la capa en disco tiene cambios: %q", datos)
		}
	} else if datos, err := os.ReadFile(a.rutaRutas()); err != nil || strings.Count(string(datos), `"operacion"`) != capa {
		t.Errorf("la capa en disco no tiene %d cambios: %v (%q)", capa, err, datos)
	}
	if f := ficheroPublicado(t, a, 1); f != publicado {
		t.Errorf("publicado = %q, se esperaba %q", f, publicado)
	}
	if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != base {
		t.Errorf("base = %q, se esperaba %q", f, base)
	}
}

// TestRecalculoQueFallaNoCambiaNada: si el publicado no se puede calcular, los
// métodos devuelven el error y ni la capa ni el índice cambian.
func TestRecalculoQueFallaNoCambiaNada(t *testing.T) {
	t.Run("apuntar con una base que no admite la capa", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		a.windows = false
		roto := comprimido(t, fmt.Sprintf(`{"builtAt":%d,"totalSize":1,"tracks":[{"k":1,"f":"/m/A/x.flac","d":"120"}]}`, T0))
		if err := os.WriteFile(a.rutaFichero(p.servidor, 1, ""), roto, 0600); err != nil {
			t.Fatalf("no se pudo escribir el índice: %v", err)
		}
		if a.cargarDeDisco(p.servidor, 1, "") == nil {
			t.Fatal("no se cargó el índice")
		}
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err == nil {
			t.Fatal("ApuntarRutas no devolvió error")
		}
		if n := len(capaDe(a)); n != 0 {
			t.Errorf("la capa se quedó con %d cambios", n)
		}
		if _, err := os.Stat(a.rutaRutas()); !os.IsNotExist(err) {
			t.Errorf("se guardó la capa: %v", err)
		}
	})

	t.Run("apuntar", func(t *testing.T) {
		a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
		a.publicar = publicarQueFalla(1)
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op2", "/m/B", "/m/C"}}); !errors.Is(err, falloDePublicar) {
			t.Fatalf("ApuntarRutas devolvió %v", err)
		}
		comprobarIntacto(t, a, p, 1, "/m/B/x.flac", "/m/A/x.flac")
	})

	t.Run("descartar", func(t *testing.T) {
		a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
		a.publicar = publicarQueFalla(1)
		if err := a.DescartarRutas(p.servidor, 1, []string{"op1"}); !errors.Is(err, falloDePublicar) {
			t.Fatalf("DescartarRutas devolvió %v", err)
		}
		comprobarIntacto(t, a, p, 1, "/m/B/x.flac", "/m/A/x.flac")
	})

	for _, n := range []int{1, 2} {
		t.Run(fmt.Sprintf("confirmar, fallo en el cálculo %d", n), func(t *testing.T) {
			cadena := []CambioRuta{{"op1", "/m/A", "/m/B"}, {"op2", "/m/B", "/m/C"}}
			a, _, p := almacenConCapa(t, cadena...)
			a.publicar = publicarQueFalla(n)
			if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); !errors.Is(err, falloDePublicar) {
				t.Fatalf("ConfirmarRutas devolvió %v", err)
			}
			comprobarIntacto(t, a, p, 2, "/m/C/x.flac", "/m/A/x.flac")
		})
	}
}

// TestConstruccionQueNoPuedePublicar: si la capa no se puede aplicar, la
// construcción acaba con ese error y la entrada conserva lo que tenía.
func TestConstruccionQueNoPuedePublicar(t *testing.T) {
	a, r, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
	a.mu.Lock()
	antes := *a.entradas[clavePrueba()]
	a.mu.Unlock()
	r.avanzar(5000)
	prepararReconstruccion(p)
	a.publicar = publicarQueFalla(1)

	e, c := a.iniciar(p.servidor, seccionPrueba())
	if _, err := a.esperar(context.Background(), e, c); !errors.Is(err, falloDePublicar) {
		t.Fatalf("la construcción devolvió %v", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if e.construidoEn != antes.construidoEn || e.construidoReal != antes.construidoReal || e.etag != antes.etag {
		t.Errorf("la entrada cambió: builtAt %d (antes %d), real %d, etag %s", e.construidoEn, antes.construidoEn, e.construidoReal, e.etag)
	}
	if e.construccion != nil {
		t.Error("la construcción sigue en marcha")
	}
}

// TestConstruccionRehaceLaBaseSiConfirman: una confirmación entre comprimir y
// publicar hace repetir la base; si no, se publicaría la ruta vieja.
func TestConstruccionRehaceLaBaseSiConfirman(t *testing.T) {
	a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
	prepararReconstruccion(p)
	costuraUnaVez(a, costuraConstruccion, func() {
		if err := a.ConfirmarRutas(p.servidor, 1, []string{"op1"}); err != nil {
			t.Errorf("ConfirmarRutas devolvió error: %v", err)
		}
	})
	e, c := a.iniciar(p.servidor, seccionPrueba())
	if _, err := a.esperar(context.Background(), e, c); err != nil {
		t.Fatalf("la construcción devolvió error: %v", err)
	}
	if f := ficheroPublicado(t, a, 1); f != "/m/B/x.flac" {
		t.Errorf("publicado = %q, se esperaba /m/B/x.flac", f)
	}
	if f := ficheroDePista(t, baseEnDisco(t, a, p), 1); f != "/m/B/x.flac" {
		t.Errorf("base = %q, se esperaba /m/B/x.flac", f)
	}
}

// TestConstruccionRepiteSiCambiaLaCapa: un cambio mientras se calcula el publicado
// de la construcción no se pierde.
func TestConstruccionRepiteSiCambiaLaCapa(t *testing.T) {
	a, _, p := almacenConCapa(t)
	prepararReconstruccion(p)
	costuraUnaVez(a, costuraPublicacion, func() {
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Errorf("ApuntarRutas devolvió error: %v", err)
		}
	})
	e, c := a.iniciar(p.servidor, seccionPrueba())
	if _, err := a.esperar(context.Background(), e, c); err != nil {
		t.Fatalf("la construcción devolvió error: %v", err)
	}
	if f := ficheroPublicado(t, a, 1); f != "/m/B/x.flac" {
		t.Errorf("publicado = %q, se esperaba /m/B/x.flac", f)
	}
}

// TestCargaRepiteSiCambiaLaCapa: la carga de disco no se queda con una capa vieja.
func TestCargaRepiteSiCambiaLaCapa(t *testing.T) {
	a, _, p := almacenConCapa(t)
	a2, _ := almacenEn(t, a.carpeta)
	a2.windows = false
	costuraUnaVez(a2, costuraCarga, func() {
		if err := a2.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Errorf("ApuntarRutas devolvió error: %v", err)
		}
	})
	e := a2.cargarDeDisco(p.servidor, 1, "")
	if e == nil {
		t.Fatal("no se cargó el índice")
	}
	if f := ficheroDePista(t, cargaDe(t, e.gz), 1); f != "/m/B/x.flac" {
		t.Errorf("publicado = %q, se esperaba /m/B/x.flac", f)
	}
}

// TestPartesRepiteSiCambiaLaCapa: el mapa de partes no se queda con una capa vieja.
func TestPartesRepiteSiCambiaLaCapa(t *testing.T) {
	a, _, p := almacenConCapa(t)
	costuraUnaVez(a, costuraPartes, func() {
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Errorf("ApuntarRutas devolvió error: %v", err)
		}
	})
	if f, ok := a.FicheroDeParte(p.servidor, 1, parteUno); !ok || f != "/m/B/x.flac" {
		t.Errorf("FicheroDeParte = (%q, %v), se esperaba /m/B/x.flac", f, ok)
	}
}

// TestCapaRecalculaSiCambiaLaBase: si un parche publica mientras se calcula el
// cambio de capa, lo calculado no vale: se recalcula y conserva la nota. Y si la
// capa vuelve a cambiar durante ese recálculo, también se repite.
func TestCapaRecalculaSiCambiaLaBase(t *testing.T) {
	notaEnLaVentana := func(a *Almacen, p *plexDePrueba) func() {
		return func() {
			a.ApuntarNota(p.servidor, 1, conNota(8))
			a.esperarFondo()
		}
	}

	t.Run("una base nueva", func(t *testing.T) {
		a, _, p := almacenConCapa(t)
		costuraUnaVez(a, costuraCapa, notaEnLaVentana(a, p))
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		carga := cargaDe(t, a.entradas[clavePrueba()].gz)
		if f := ficheroDePista(t, carga, 1); f != "/m/B/x.flac" {
			t.Errorf("publicado = %q, se esperaba /m/B/x.flac", f)
		}
		if r := pistaDe(t, carga, 1)["r"]; r != float64(8) {
			t.Errorf("la nota se perdió: r = %v", r)
		}
	})

	t.Run("una capa nueva durante el recálculo", func(t *testing.T) {
		a, _, p := almacenConCapa(t)
		var nota, descarte sync.Once
		a.costura = func(punto string) {
			switch punto {
			case costuraCapa:
				nota.Do(notaEnLaVentana(a, p))
			case costuraRecalculo:
				descarte.Do(func() {
					if err := a.DescartarRutas(p.servidor, 1, []string{"op1"}); err != nil {
						t.Errorf("DescartarRutas devolvió error: %v", err)
					}
				})
			}
		}
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/A", "/m/B"}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		carga := cargaDe(t, a.entradas[clavePrueba()].gz)
		if f := ficheroDePista(t, carga, 1); f != "/m/A/x.flac" {
			t.Errorf("publicado = %q, se esperaba /m/A/x.flac", f)
		}
		if r := pistaDe(t, carga, 1)["r"]; r != float64(8) {
			t.Errorf("la nota se perdió: r = %v", r)
		}
	})
}

// TestHechasAcotadas: la memoria de reintentos no crece sin límite y conserva los
// cambios más recientes.
func TestHechasAcotadas(t *testing.T) {
	a, _ := almacenDePrueba(t)
	kr := claveRutas{maquina: "m1", seccion: 1}
	cambio := func(i int) CambioRuta {
		return CambioRuta{Operacion: fmt.Sprintf("op%d", i), De: "/m/A", A: "/m/B"}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := 0; i <= maxHechas; i++ {
		a.recordarHechas(kr, []cambioRuta{{CambioRuta: cambio(i)}})
	}
	if n := len(a.hechas[kr]); n != maxHechas {
		t.Errorf("se recuerdan %d cambios, el máximo es %d", n, maxHechas)
	}
	if a.yaConocido(kr, cambio(0)) {
		t.Error("el cambio más antiguo debía olvidarse")
	}
	if !a.yaConocido(kr, cambio(maxHechas)) {
		t.Error("el cambio más reciente debía recordarse")
	}
}

// TestNotaConservaElMapaDePartes: una nota no cambia rutas, así que el siguiente
// audio no descomprime el índice otra vez.
func TestNotaConservaElMapaDePartes(t *testing.T) {
	a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
	if _, ok := a.FicheroDeParte(p.servidor, 1, parteUno); !ok {
		t.Fatal("no se encontró la parte")
	}
	const centinela = "/solo/en/el/mapa/cacheado"
	a.mu.Lock()
	a.entradas[clavePrueba()].partes[centinela] = "/m/centinela"
	a.mu.Unlock()

	a.ApuntarNota(p.servidor, 1, conNota(8))
	a.esperarFondo()

	if f, ok := a.FicheroDeParte(p.servidor, 1, centinela); !ok || f != "/m/centinela" {
		t.Errorf("la nota tiró el mapa de partes: (%q, %v)", f, ok)
	}
	if r := pistaDe(t, cargaDe(t, a.entradas[clavePrueba()].gz), 1)["r"]; r != float64(8) {
		t.Errorf("la nota no se publicó: r = %v", r)
	}
}

// TestReinicioConCapaCambiaBuiltAt: una ventana que cargó antes del cambio y sondea
// después de reiniciar tiene que ver otro builtAt; sin capa, el de la base.
func TestReinicioConCapaCambiaBuiltAt(t *testing.T) {
	const espera = int64(60000)

	t.Run("con capa", func(t *testing.T) {
		a, _, p := almacenConCapa(t, CambioRuta{"op1", "/m/A", "/m/B"})
		a2, r2 := almacenEn(t, a.carpeta)
		a2.windows = false
		r2.avanzar(espera)
		e := a2.cargarDeDisco(p.servidor, 1, "")
		if e == nil {
			t.Fatal("no se cargó el índice")
		}
		if e.construidoEn != T0+espera || cargaDe(t, e.gz)["builtAt"] != float64(T0+espera) {
			t.Errorf("builtAt publicado = %d, se esperaba la hora de arranque %d", e.construidoEn, T0+espera)
		}
		if e.construidoReal != T0 {
			t.Errorf("construidoReal = %d, se esperaba %d", e.construidoReal, T0)
		}
	})

	t.Run("sin capa", func(t *testing.T) {
		a, _, p := almacenConCapa(t)
		a2, r2 := almacenEn(t, a.carpeta)
		r2.avanzar(espera)
		if e := a2.cargarDeDisco(p.servidor, 1, ""); e == nil || e.construidoEn != T0 {
			t.Errorf("sin capa, la entrada = %+v, se esperaba builtAt %d", e, T0)
		}
	})
}

// TestCapaYNotasEnParalelo: con notas entrando sin parar, tras cada cambio de capa
// el publicado es exactamente aplicar(base, capa).
func TestCapaYNotasEnParalelo(t *testing.T) {
	a, _, p := almacenConCapa(t)
	fin := make(chan struct{})
	notas := make(chan struct{})
	go func() {
		defer close(notas)
		for i := 0; ; i++ {
			select {
			case <-fin:
				return
			default:
				a.ApuntarNota(p.servidor, 1, conNota(float64(i%10)))
			}
		}
	}()
	for i := 0; i < 40; i++ {
		op := fmt.Sprintf("op%d", i)
		de, hacia := "/m/A", "/m/B"
		if i%2 == 1 {
			de, hacia = "/m/B", "/m/A"
		}
		if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{op, de, hacia}}); err != nil {
			t.Fatalf("ApuntarRutas devolvió error: %v", err)
		}
		var err error
		if i%3 == 0 {
			err = a.DescartarRutas(p.servidor, 1, []string{op})
		} else {
			err = a.ConfirmarRutas(p.servidor, 1, []string{op})
		}
		if err != nil {
			t.Fatalf("vuelta %d: %v", i, err)
		}
		a.mu.Lock()
		e := a.entradas[clavePrueba()]
		base, gz := e.base, e.gz
		capa := append([]cambioRuta(nil), a.rutas[claveRutas{maquina: "m1", seccion: 1}]...)
		a.mu.Unlock()
		pistasBase, err := pistasDeGZ(base)
		if err != nil {
			t.Fatalf("no se pudo leer la base: %v", err)
		}
		pistasGZ, err := pistasDeGZ(gz)
		if err != nil {
			t.Fatalf("no se pudo leer el publicado: %v", err)
		}
		if esperado := aplicarCambios(capa, pistasBase[0].Fichero, false); esperado != pistasGZ[0].Fichero {
			t.Errorf("vuelta %d: publicado %q, aplicar(base, capa) %q", i, pistasGZ[0].Fichero, esperado)
		}
	}
	close(fin)
	<-notas
	a.esperarFondo()
}
