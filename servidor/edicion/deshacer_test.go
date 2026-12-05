package edicion

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// deshacerPeticion pide deshacer la operación id.
func (e *entorno) deshacerPeticion(id string) respuesta {
	return e.pedir(peticion{metodo: "POST", ruta: "/api/edicion/operaciones/" + id + "/deshacer"})
}

func TestDeshacerUnaEdicion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"disco":  map[string]any{"titulo": "Nuevo", "genero": "Jazz"},
		"pistas": []any{map[string]any{"clave": clavePista2, "titulo": "Segunda", "numero": 9}},
	})
	editada := ent.terminada(res, http.StatusAccepted)

	deshecha := ent.terminada(ent.deshacerPeticion(editada.ID), http.StatusAccepted)
	if deshecha.Estado != estadoListo || deshecha.Deshacible || deshecha.Tipo != tipoDeshacer {
		t.Errorf("operación de deshacer %+v", deshecha)
	}
	pruebas := []struct {
		fichero, disco, genero, titulo string
		numero                         int
	}{
		{"CD1/01.flac", "Titulo", "Rock", "Uno", 1},
		{"CD1/02.flac", "Titulo", "Rock", "Dos", 2},
		{"CD2/01.mp3", "Titulo", "Pop", "Tres", 1},
	}
	for _, p := range pruebas {
		et := ent.etiquetasDe(filepath.Join(carpeta, filepath.FromSlash(p.fichero)))
		if et.Disco != p.disco || et.Genero != p.genero || et.Titulo != p.titulo || et.NumeroPista != p.numero {
			t.Errorf("%s: %+v, quería %+v", p.fichero, et, p)
		}
	}
	asiento := ent.ultimoAsiento()
	var detalle struct {
		De string `json:"de"`
	}
	json.Unmarshal(asiento.Detalle, &detalle)
	if asiento.Tipo != tipoDeshacer || detalle.De != editada.ID || asiento.Inversa != nil {
		t.Errorf("asiento %+v", asiento)
	}

	ent.deshacerPeticion(editada.ID).esperarError(t, http.StatusConflict, "Esa operación ya se deshizo")
	ent.deshacerPeticion(deshecha.ID).esperarError(t, http.StatusConflict, "Esa operación no se puede deshacer")
}

func TestDeshacerOperacionDesconocida(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.deshacerPeticion("0123456789ab").esperarError(t, http.StatusNotFound, "Esa operación ya no existe")
	ent.deshacerPeticion("no-es-un-id").esperarError(t, http.StatusNotFound, "Esa operación ya no existe")
}

func TestDeshacerCrearCarpetaYSuFalloSiYaNoEstaVacia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	creada := ent.json("POST", "/api/edicion/carpetas", map[string]any{"padre": ent.raiz, "nombre": "Nueva"}).
		esperarEstado(t, http.StatusCreated)
	ruta := filepath.Join(ent.raiz, "Nueva")
	if err := os.WriteFile(filepath.Join(ruta, "algo.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	ent.deshacerPeticion(creada["operacion"].(string)).
		esperarError(t, http.StatusConflict, "La carpeta ya no está vacía: no se deshace para no perder nada")
	if !existe(filepath.Join(ruta, "algo.txt")) {
		t.Error("no se tenía que perder nada")
	}
	// Un deshacer fallido no cuenta como hecho: tras vaciarla, funciona.
	os.Remove(filepath.Join(ruta, "algo.txt"))
	ent.terminada(ent.deshacerPeticion(creada["operacion"].(string)), http.StatusAccepted)
	if existe(ruta) {
		t.Error("la carpeta vacía tenía que borrarse")
	}
}

func TestDeshacerRenombrarCarpetaConClavesNuevas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, _, _ := ent.carpetasDePrueba()
	nueva := filepath.Join(filepath.Dir(a), "A2")
	renombrada := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}), http.StatusAccepted)

	ent.terminada(ent.deshacerPeticion(renombrada.ID), http.StatusAccepted)
	if !existe(a) || existe(nueva) {
		t.Error("la carpeta tenía que volver a su nombre")
	}
	if len(ent.ident.fotos) != 2 {
		t.Errorf("también deshacer toma su foto de identidad: %v", ent.ident.fotos)
	}
}

func TestRegistroSePodaAlArrancar(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ruta := filepath.Join(ent.datos, carpetaEdicion, ficheroRegistro)
	vieja, _ := json.Marshal(Asiento{ID: "000000000001", H: momento(-31 * 24 * time.Hour).Unix(), Tipo: tipoEditar, Detalle: json.RawMessage("{}"), Estado: estadoListo})
	reciente, _ := json.Marshal(Asiento{ID: "000000000002", H: momento(-24 * time.Hour).Unix(), Tipo: tipoEditar, Detalle: json.RawMessage("{}"), Estado: estadoListo})
	contenido := string(vieja) + "\nesto no es JSON\n" + string(reciente) + "\n"
	if err := os.WriteFile(ruta, []byte(contenido), 0o644); err != nil {
		t.Fatal(err)
	}

	ent.montar()
	asientos := ent.asientos()
	if len(asientos) != 1 || asientos[0].ID != "000000000002" {
		t.Fatalf("tenía que quedar solo la de ayer: %+v", asientos)
	}
	if _, ok := ent.rutas.registro.buscar("000000000001"); ok {
		t.Error("la vieja no tenía que cargarse")
	}
}

func TestRegistroNoSeReescribeSiNoQuitoNada(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ruta := filepath.Join(ent.datos, carpetaEdicion, ficheroRegistro)
	reciente, _ := json.Marshal(Asiento{ID: "000000000002", H: momento(-time.Hour).Unix(), Tipo: tipoEditar, Detalle: json.RawMessage("{}"), Estado: estadoListo})
	if err := os.WriteFile(ruta, append(reciente, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	antes, _ := os.Stat(ruta)
	ent.montar()
	despues, _ := os.Stat(ruta)
	if !despues.ModTime().Equal(antes.ModTime()) {
		t.Error("sin nada que podar el fichero no se reescribe")
	}
}

func TestDeshacerTrasReiniciar(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	editada := ent.terminada(ent.json("PUT", "/api/edicion/disco/100", map[string]any{"disco": map[string]any{"titulo": "Nuevo"}}), http.StatusAccepted)

	ent.montar() // el «reinicio»: Nuevo otra vez sobre la misma carpeta de datos
	ent.terminada(ent.deshacerPeticion(editada.ID), http.StatusAccepted)
	if got := ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Disco; got != "Titulo" {
		t.Errorf("tras reiniciar, deshacer no devolvió el título: %q", got)
	}
}
