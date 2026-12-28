package radio

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/radio/emisoras"
	"lauds/modules/lauds/servidor/radio/historial"
)

// emisoraDePrueba crea una emisora en el almacén de la radio y la devuelve.
func (ent *entorno) emisoraDePrueba(nombre string) emisoras.Emisora {
	ent.t.Helper()
	e, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL:    "http://emisora.example/stream",
		Nombre: nombre,
		Codec:  "mp3",
	})
	if err != nil {
		ent.t.Fatalf("creando la emisora: %v", err)
	}
	return e
}

// TestHistorialFiltraYAnota cubre el criterio 10 (parte historial vía API): un
// título igual al nombre de la emisora no se anota; uno válido sí, y aparece en
// /historial?dia=.
func TestHistorialFiltraYAnota(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Fórmula")
	ahora := time.Now()

	// Se descartan: igual al nombre, menos de 3 runas y sin letras.
	ent.rutas.alTitulo(emisora.ID, "  radio fórmula ", ahora)
	ent.rutas.alTitulo(emisora.ID, "ab", ahora)
	ent.rutas.alTitulo(emisora.ID, "123", ahora)
	// Y se anota el válido.
	ent.rutas.alTitulo(emisora.ID, "La Macarena", ahora)

	dia := ahora.Format("2006-01-02")
	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/historial?dia=" + dia, cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET historial: %d %q", r.estado, r.cuerpo)
	}
	var entradas []historial.Entrada
	if err := json.Unmarshal(r.cuerpo, &entradas); err != nil {
		t.Fatalf("historial no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(entradas) != 1 {
		t.Fatalf("entradas = %d, quería 1: %s", len(entradas), r.cuerpo)
	}
	if entradas[0].Titulo != "La Macarena" || entradas[0].Emisora != emisora.ID || entradas[0].Nombre != "Radio Fórmula" {
		t.Errorf("entrada = %+v", entradas[0])
	}

	// El día aparece en /historial/dias.
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/historial/dias", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET historial/dias: %d %q", r.estado, r.cuerpo)
	}
	var dias []string
	if err := json.Unmarshal(r.cuerpo, &dias); err != nil {
		t.Fatalf("historial/dias no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(dias) != 1 || dias[0] != dia {
		t.Errorf("dias = %v, quería [%s]", dias, dia)
	}
}

// TestHistorialPreviaNoAnota comprueba que los títulos de las previas no se
// anotan.
func TestHistorialPreviaNoAnota(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.rutas.alTitulo(prefijoPrevia+"a1b2c3d4", "Una canción", time.Now())

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/historial/dias", cookie: ent.id})
	comprobarJSON(t, r, `[]`)
}

// TestTiempoPeriodoFechaInvalida cubre que un desde/hasta que no es AAAA-MM-DD
// da 400, mientras que vacíos siguen valiendo.
func TestTiempoPeriodoFechaInvalida(t *testing.T) {
	ent := nuevoEntorno(t, true)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/tiempo?desde=2026-1-1", cookie: ent.id})
	comprobarError(t, r, http.StatusBadRequest, mensajeFecha)

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/tiempo?hasta=ayer", cookie: ent.id})
	comprobarError(t, r, http.StatusBadRequest, mensajeFecha)

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/tiempo?desde=2026-01-01&hasta=2026-01-31", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("fechas válidas: %d %q, quería 200", r.estado, r.cuerpo)
	}
}

// TestTiempoNombreDeEmisoraBorrada cubre que las filas de tiempo de una emisora
// ya quitada conservan el nombre guardado con el tiempo.
func TestTiempoNombreDeEmisoraBorrada(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Vieja")

	if err := ent.rutas.tiempo.Sumar(emisora.ID, "Radio Vieja", time.Now().Add(-time.Minute), time.Now()); err != nil {
		t.Fatalf("sumando tiempo: %v", err)
	}
	if _, err := ent.rutas.emisoras.Quitar(emisora.ID); err != nil {
		t.Fatalf("quitando la emisora: %v", err)
	}

	dia := time.Now().Format("2006-01-02")
	r := ent.pedir(peticion{metodo: http.MethodGet,
		ruta: "/api/radio/tiempo?desde=" + dia + "&hasta=" + dia, cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET tiempo: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var filas []filaTiempo
	if err := json.Unmarshal(r.cuerpo, &filas); err != nil {
		t.Fatalf("tiempo no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(filas) != 1 || filas[0].Nombre != "Radio Vieja" {
		t.Fatalf("filas = %+v, quería el nombre guardado «Radio Vieja»", filas)
	}
}

// TestDeseos cubre el criterio 11: POST dos veces el mismo título → 201 y luego
// 200 con repetido:true; DELETE → 204.
func TestDeseos(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Fórmula")
	cuerpo := `{"emisora":"` + emisora.ID + `","nombre":"Radio Fórmula","titulo":"Canción bonita"}`

	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/deseos",
		cuerpo: cuerpo, cookie: ent.id, xgb: true})
	if r.estado != http.StatusCreated {
		t.Fatalf("primer POST: %d %q, quería 201", r.estado, r.cuerpo)
	}
	var deseo struct {
		ID       string `json:"id"`
		Titulo   string `json:"t"`
		Repetido bool   `json:"repetido"`
	}
	if err := json.Unmarshal(r.cuerpo, &deseo); err != nil {
		t.Fatalf("el deseo no es JSON: %v (%q)", err, r.cuerpo)
	}
	if deseo.ID == "" || deseo.Titulo != "Canción bonita" || deseo.Repetido {
		t.Fatalf("deseo = %+v", deseo)
	}

	// El mismo título, con otras mayúsculas: 200 y repetido:true.
	repetido := `{"emisora":"` + emisora.ID + `","nombre":"Radio Fórmula","titulo":"canción BONITA"}`
	r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/deseos",
		cuerpo: repetido, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("segundo POST: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var repetida struct {
		ID       string `json:"id"`
		Titulo   string `json:"t"`
		Repetido bool   `json:"repetido"`
	}
	if err := json.Unmarshal(r.cuerpo, &repetida); err != nil {
		t.Fatalf("el deseo repetido no es JSON: %v (%q)", err, r.cuerpo)
	}
	if repetida.ID != deseo.ID || repetida.Titulo != "Canción bonita" || !repetida.Repetido {
		t.Fatalf("deseo repetido = %+v", repetida)
	}

	// La lista trae el deseo una sola vez.
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/deseos", cookie: ent.id})
	var lista []map[string]any
	if err := json.Unmarshal(r.cuerpo, &lista); err != nil {
		t.Fatalf("deseos no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(lista) != 1 {
		t.Fatalf("deseos = %d, quería 1: %s", len(lista), r.cuerpo)
	}

	// DELETE.
	r = ent.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/radio/deseos/" + deseo.ID,
		cookie: ent.id, xgb: true})
	if r.estado != http.StatusNoContent {
		t.Fatalf("DELETE: %d %q, quería 204", r.estado, r.cuerpo)
	}
	if len(r.cuerpo) != 0 {
		t.Errorf("DELETE con cuerpo: %q", r.cuerpo)
	}

	// Un id con forma rara es 404 aunque no exista.
	r = ent.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/radio/deseos/NO-VALIDO",
		cookie: ent.id, xgb: true})
	comprobarError(t, r, http.StatusNotFound, mensajeDeseoNoEsta)
}
