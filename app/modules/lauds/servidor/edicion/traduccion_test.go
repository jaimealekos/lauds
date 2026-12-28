// Pruebas de la frontera con Plex: todo lo de dentro ve rutas de este equipo y
// la guarda se arma con los pares configurados, no con lo que diga Plex.
package edicion

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
)

// cambiarPares sustituye las carpetas de música configuradas.
func (e *entorno) cambiarPares(pares ...carpetas.Par) {
	e.t.Helper()
	cuerpo, err := json.Marshal(map[string]any{"edicionCarpetas": pares})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.ajustes.Cambiar(cuerpo); err != nil {
		e.t.Fatalf("no se pudieron guardar los pares: %v", err)
	}
}

// TestPlexRaizNoDaAcceso cubre A2: un Plex que declara la raíz del volumen como
// Location no amplía la guarda, que solo admite las carpetas locales
// configuradas.
func TestPlexRaizNoDaAcceso(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.cambiarPares(carpetas.Par{Plex: "/plex/m", Local: ent.raiz})

	fuera := t.TempDir()
	// La raíz de Plex es la del volumen de `fuera`: en Windows "/" no contiene
	// C:\…, así que con "/" la guarda sacada de las secciones también rechazaría
	// la ruta y la prueba no distinguiría el fallo.
	raizPlex := filepath.VolumeName(fuera) + string(filepath.Separator)
	ent.plex.secciones = []plexed.Seccion{{ID: 1, Titulo: "Música", Ubicaciones: []string{raizPlex}}}

	fichero := filepath.Join(fuera, "no-tocar.txt")
	if err := os.WriteFile(fichero, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{fuera}}).
		esperarEstado(t, http.StatusAccepted)
	ent.rutas.esperarFondo()
	if op := ent.operacion(m["operacion"].(string)); op.Estado != estadoFallo ||
		!strings.Contains(op.Error, "fuera de la biblioteca") {
		t.Errorf("borrar con Plex en \"/\" tenía que fallar: %+v", op)
	}
	if !existe(fichero) {
		t.Error("la carpeta de fuera de los pares se borró")
	}
}

// TestSinParesNadaSeAcepta cubre el criterio 2: con Edición encendida y sin
// pares la guarda no tiene raíces y cualquier ruta se rechaza.
func TestSinParesNadaSeAcepta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.ajustes = ajustes.NuevoAlmacen(filepath.Join(t.TempDir(), "ajustes.json"),
		ajustes.Ajustes{EdicionActivo: true})
	ent.montar()
	carpeta := ent.discoDePrueba()

	ent.json("POST", "/api/edicion/carpetas/borrar", map[string]any{"rutas": []string{carpeta}}).
		esperarError(t, http.StatusBadRequest, "No hay carpetas de música: indícalas en Ajustes › Sonido › Módulos › Edición")
	if !existe(carpeta) {
		t.Error("sin pares se borró una carpeta")
	}
}

// TestEditarYDeshacerTraducenPlex cubre el criterio 6: se escribe el fichero
// local y Plex recibe su propia ruta, también al deshacer.
func TestEditarYDeshacerTraducenPlex(t *testing.T) {
	if testing.Short() {
		t.Skip("plexed sondea cada 2 s")
	}
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.cambiarPares(carpetas.Par{Plex: "/plex/m", Local: ent.raiz})
	falso := ent.conPlexReal()
	falso.raiz = "/plex/m"
	for i := range falso.pistas {
		rel, err := filepath.Rel(ent.raiz, falso.pistas[i].Fichero)
		if err != nil {
			t.Fatal(err)
		}
		falso.pistas[i].Fichero = path.Join("/plex/m", filepath.ToSlash(rel))
	}

	rel, err := filepath.Rel(ent.raiz, carpeta)
	if err != nil {
		t.Fatal(err)
	}
	esperado := path.Join("/plex/m", filepath.ToSlash(rel))
	etiqueta := filepath.Join(carpeta, "CD1", "01.flac")

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if got := ent.etiquetasDe(etiqueta).Disco; got != "Nuevo" {
		t.Errorf("el fichero local no se escribió: disco %q", got)
	}
	comprobarEscaneos(t, falso, esperado, 1)

	deshecha := ent.terminada(ent.deshacerPeticion(op.ID), http.StatusAccepted)
	if deshecha.Estado != estadoListo {
		t.Fatalf("deshacer %+v", deshecha)
	}
	if got := ent.etiquetasDe(etiqueta).Disco; got != "Titulo" {
		t.Errorf("deshacer no devolvió el título local: disco %q", got)
	}
	comprobarEscaneos(t, falso, esperado, 2)
}

// TestNuevoCableaElTraductorDePlex cubre que Nuevo pone el traductor de los
// ajustes en el acceso real a Plex; si se quita esa costura, el criterio 6 no
// traduce ni al leer ni al escribir en Plex.
func TestNuevoCableaElTraductorDePlex(t *testing.T) {
	datos := t.TempDir()
	local := t.TempDir()
	almacen := ajustes.NuevoAlmacen(filepath.Join(datos, "ajustes.json"), ajustes.Ajustes{
		EdicionCarpetas: []carpetas.Par{{Plex: "/plex/m", Local: local}},
	})
	rutas, err := Nuevo(Dependencias{
		Sesiones:     sesiones.Cargar(filepath.Join(datos, "sessions.json")),
		Ajustes:      almacen.Leer,
		CarpetaDatos: datos,
		Plex:         plex.Nuevo("prueba"),
	})
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	acceso, ok := rutas.plex.(*plexed.Plex)
	if !ok {
		t.Fatalf("el acceso a Plex es %T", rutas.plex)
	}
	if got, ok := acceso.Traductor.Actual().ALocal("/plex/m/a"); !ok || got != filepath.Join(local, "a") {
		t.Errorf("traducción = %q, %v; se esperaba %q", got, ok, filepath.Join(local, "a"))
	}
}

// TestSeccionesSeRehacenAlCambiarPares cubre que la caché de secciones no
// conserva las ubicaciones traducidas con los pares viejos.
func TestSeccionesSeRehacenAlCambiarPares(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := plex.Servidor{MachineID: "maquina"}
	ent.cambiarPares(carpetas.Par{Plex: "/plex/a", Local: t.TempDir()})
	ent.plex.secciones = []plexed.Seccion{{ID: 1, Ubicaciones: []string{"/plex/a"}}}
	if got, err := ent.rutas.seccionesDe(context.Background(), srv); err != nil || len(got) != 1 || got[0].Ubicaciones[0] != "/plex/a" {
		t.Fatalf("primeras secciones = %v, %v", got, err)
	}

	ent.cambiarPares(carpetas.Par{Plex: "/plex/b", Local: t.TempDir()})
	ent.plex.secciones = []plexed.Seccion{{ID: 1, Ubicaciones: []string{"/plex/b"}}}
	if got, err := ent.rutas.seccionesDe(context.Background(), srv); err != nil || len(got) != 1 || got[0].Ubicaciones[0] != "/plex/b" {
		t.Errorf("secciones tras cambiar los pares = %v, %v; se esperaba /plex/b", got, err)
	}
}

// comprobarEscaneos exige que cada escaneo recibido lleve la ruta de Plex.
func comprobarEscaneos(t *testing.T, falso *plexHTTP, esperada string, cuantos int) {
	t.Helper()
	vistos := 0
	for _, peticionReal := range falso.peticiones() {
		if !strings.HasPrefix(peticionReal, "GET /library/sections/1/refresh?") {
			continue
		}
		vistos++
		if got := consulta(t, peticionReal, "path"); got != esperada {
			t.Errorf("Plex recibe la ruta %q; se esperaba %q", got, esperada)
		}
	}
	if vistos != cuantos {
		t.Errorf("escaneos = %d; se esperaban %d (%v)", vistos, cuantos, falso.peticiones())
	}
}
