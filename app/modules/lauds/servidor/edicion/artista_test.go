package edicion

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/edicion/plexed"
)

// cambiarArtista edita el artista del disco de prueba y espera a que acabe.
func (e *entorno) cambiarArtista(nuevo string) Operacion {
	e.t.Helper()
	res := e.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"artista": nuevo}})
	return e.terminada(res, http.StatusAccepted)
}

func TestArtistaUnicoSinDestinoRenombraAlPadre(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if want := []plexed.Artista{{Clave: claveArtista, Titulo: "Otro"}}; !reflect.DeepEqual(ent.plex.renombrados, want) {
		t.Errorf("renombrados %+v, quería %+v", ent.plex.renombrados, want)
	}
	if len(ent.plex.fusiones) != 0 || len(ent.plex.vaciadas) != 0 {
		t.Errorf("no debía fusionar ni vaciar: %v %v", ent.plex.fusiones, ent.plex.vaciadas)
	}
}

func TestArtistaUnicoConDestinoFusionaElPadre(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.plex.artistas = map[string]plexed.Artista{"otro": {Clave: 77, Titulo: "otro"}}

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if want := [][2]int64{{77, claveArtista}}; !reflect.DeepEqual(ent.plex.fusiones, want) {
		t.Errorf("fusiones %v, quería %v", ent.plex.fusiones, want)
	}
	if len(ent.plex.renombrados) != 0 {
		t.Errorf("no debía renombrar: %+v", ent.plex.renombrados)
	}
}

func TestArtistaQueYaEstaEnPlexNoHaceNada(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()

	op := ent.cambiarArtista("Artista")
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if len(ent.plex.renombrados)+len(ent.plex.fusiones) != 0 {
		t.Errorf("no debía tocar al artista: %+v %v", ent.plex.renombrados, ent.plex.fusiones)
	}
}

// Un lote de la cola que entra cuando la reimportación ya tiene el turno puede
// necesitar la papelera.
func TestArtistaNoVaciaConLoteEnCurso(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	ent.plex.artistas = map[string]plexed.Artista{"otro": {Clave: 77, Titulo: "Otro"}}
	ent.ident.claves = map[int64]int64{claveDisco: 200, clavePista1: 201}
	cola := ent.rutas.cola
	ent.plex.alEscanear = func(string) {
		cola.mu.Lock()
		cola.procesando = true
		cola.mu.Unlock()
	}
	t.Cleanup(func() {
		cola.mu.Lock()
		cola.procesando = false
		cola.mu.Unlock()
	})

	if op := ent.cambiarArtista("Otro"); op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("papelera vaciada con un lote en curso: %v", ent.plex.vaciadas)
	}
}

func TestArtistaConMasDiscosReimportaLaCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	padre := filepath.Dir(carpeta)
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	ent.plex.artistas = map[string]plexed.Artista{"otro": {Clave: 77, Titulo: "Otro"}}
	ent.ident.claves = map[int64]int64{claveDisco: 200, clavePista1: 201}

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if !existe(carpeta) || existe(carpeta+sufijoReimportar) {
		t.Fatal("la carpeta tiene que quedar con su nombre")
	}
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).ArtistaDisco; got != "Otro" {
		t.Errorf("ALBUMARTIST %q", got)
	}
	// El primero es el escaneo de siempre; los otros dos, los de la reimportación.
	if want := []string{carpeta, padre, padre}; !reflect.DeepEqual(ent.plex.escaneos, want) {
		t.Errorf("escaneos %v, quería %v", ent.plex.escaneos, want)
	}
	if len(ent.plex.fusiones)+len(ent.plex.renombrados) != 0 {
		t.Errorf("con más discos no se fusiona ni se renombra")
	}
	if !reflect.DeepEqual(ent.plex.vaciadas, []int64{1}) {
		t.Errorf("papelera vaciada %v", ent.plex.vaciadas)
	}
	if !reflect.DeepEqual(ent.ident.fotos, [][]string{{carpeta}}) ||
		!reflect.DeepEqual(ent.ident.reasignaciones, []map[string]string{{carpeta: carpeta}}) {
		t.Errorf("identidad: fotos %v, reasignaciones %v", ent.ident.fotos, ent.ident.reasignaciones)
	}
	if got := ent.ultimoAsiento().Inversa[0].Clave; got != 200 {
		t.Errorf("la inversa usa la clave nueva del disco: %d", got)
	}
	// La reimportación cambió la clave: desbloquear, refrescar y fijar campos
	// tienen que ir a la nueva, no a la vieja (que Plex ya borró).
	if len(ent.plex.refrescos) != 1 || ent.plex.refrescos[0] != 200 {
		t.Errorf("el refresco va a la clave nueva del disco: %v", ent.plex.refrescos)
	}
	for _, clave := range ent.plex.desbloqueados {
		if clave == claveDisco {
			t.Errorf("se desbloqueó sobre la clave vieja %d: %v", claveDisco, ent.plex.desbloqueados)
		}
	}
	for _, f := range ent.plex.fijados {
		if f.clave == claveDisco {
			t.Errorf("se escribió sobre la clave vieja %d: %+v", claveDisco, f)
		}
	}
}

func TestArtistaReimportarSinPoderRenombrarDejaLaCarpeta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	if err := os.Mkdir(carpeta+sufijoReimportar, 0o755); err != nil {
		t.Fatal(err)
	}

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoFallo || !strings.Contains(op.Error, "la carpeta queda como estaba") {
		t.Fatalf("operación %+v", op)
	}
	if !existe(carpeta) {
		t.Fatal("la carpeta tiene que seguir con su nombre")
	}
	if want := []string{carpeta}; !reflect.DeepEqual(ent.plex.escaneos, want) {
		t.Errorf("solo el escaneo de siempre: %v", ent.plex.escaneos)
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("papelera vaciada %v", ent.plex.vaciadas)
	}
	if ent.ultimoAsiento().Estado != estadoFallo {
		t.Errorf("el asiento tiene que quedar en fallo")
	}
}

func TestArtistaReimportarSigueSiFallaElSegundoEscaneo(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	ent.plex.errEscaneos = map[int]error{3: errors.New("Plex no contesta")}

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoFallo || !strings.Contains(op.Error, "Plex no contesta") {
		t.Fatalf("operación %+v", op)
	}
	if !existe(carpeta) {
		t.Fatal("la carpeta tiene que tener su nombre")
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("con un escaneo fallido no se vacía la papelera: %v", ent.plex.vaciadas)
	}
	if len(ent.ident.reasignaciones) != 1 {
		t.Errorf("aun así se reasigna la identidad: %v", ent.ident.reasignaciones)
	}
}

func TestArtistaReimportarSinPoderDevolverElNombre(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	ent.plex.alEscanear = func(c string) {
		if c == filepath.Dir(carpeta) {
			os.Mkdir(carpeta, 0o755) // ocupa el nombre original mientras Plex escanea
		}
	}

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoFallo || !strings.Contains(op.Error, "devuélvele a mano el nombre") {
		t.Fatalf("operación %+v", op)
	}
	if !existe(carpeta + sufijoReimportar) {
		t.Fatal("la carpeta se queda con el nombre temporal")
	}
	if len(ent.plex.escaneos) != 2 || len(ent.plex.vaciadas) != 0 {
		t.Errorf("no se sigue: escaneos %v, papelera %v", ent.plex.escaneos, ent.plex.vaciadas)
	}
}

func TestDeshacerCambioDeArtistaPasaPorElMismoCamino(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoListo || !op.Deshacible {
		t.Fatalf("operación %+v", op)
	}
	// Plex ya tiene el artista nuevo: la inversa tiene que devolver el viejo.
	disco := ent.plex.discos[claveDisco]
	disco.Artista = "Otro"
	ent.plex.discos[claveDisco] = disco
	ent.plex.renombrados = nil

	res := ent.json("POST", "/api/edicion/operaciones/"+op.ID+"/deshacer", nil)
	if inversa := ent.terminada(res, http.StatusAccepted); inversa.Estado != estadoListo {
		t.Fatalf("deshacer %+v", inversa)
	}
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).ArtistaDisco; got != "Artista" {
		t.Errorf("ALBUMARTIST %q, quería Artista", got)
	}
	if want := []plexed.Artista{{Clave: claveArtista, Titulo: "Artista"}}; !reflect.DeepEqual(ent.plex.renombrados, want) {
		t.Errorf("renombrados %+v, quería %+v", ent.plex.renombrados, want)
	}
}

// La papelera guarda lo que no ha casado: con algo sin casar, reimportar no la vacía.
func TestArtistaReimportarSinCasarNoVacia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	ent.ident.sinCasar = []string{"/m/uno.flac"}

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoFallo || !strings.Contains(op.Error, mensajeSinVaciar) {
		t.Fatalf("operación %+v", op)
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("con algo sin casar no se vacía la papelera: %v", ent.plex.vaciadas)
	}
}
