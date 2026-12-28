package inspiracion

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
	_ "time/tzdata"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/metricas"
)

// BASE y DIA son los del fixture, iguales que tests/test_starsmusic.py:30-31.
const (
	BASE = 1700000000
	DIA  = 86400
)

// HASTA es el «ahora» de las pruebas (test_starsmusic.py:790).
const HASTA = BASE + 90*DIA

// p y r devuelven punteros; p(0) es un cero legítimo.
func p(v int64) *int64     { return &v }
func r(v float64) *float64 { return &v }

// cargarDatos carga el almacén serializado del caso Keith Jarrett.
func cargarDatos(t *testing.T) *almacen.Datos {
	t.Helper()
	crudo, err := os.ReadFile(filepath.Join("testdata", "datos.json"))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/datos.json: %v", err)
	}
	var d almacen.Datos
	if err := json.Unmarshal(crudo, &d); err != nil {
		t.Fatalf("testdata/datos.json no es un almacen.Datos válido: %v", err)
	}
	return &d
}

// madrid carga la zona horaria de las pruebas; ninguna depende de la zona de
// la máquina.
func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("no se pudo cargar Europe/Madrid: %v", err)
	}
	return loc
}

// calculadora devuelve la calculadora de las pruebas.
func calculadora(t *testing.T) *Calculadora {
	t.Helper()
	loc := madrid(t)
	return Nueva(loc)
}

// filtro es el Filtro de los casos: toda la historia hasta HASTA.
func filtro() metricas.Filtro { return metricas.Filtro{Desde: 0, Hasta: HASTA} }

// fila devuelve una fila de una tarjeta como mapa, tal y como la ve el panel.
func fila(t *testing.T, tarjeta Tarjeta, i int) map[string]any {
	t.Helper()
	crudo, err := json.Marshal(tarjeta.Datos[i])
	if err != nil {
		t.Fatalf("la fila %d de «%s» no se pudo codificar: %v", i, tarjeta.Tipo, err)
	}
	var m map[string]any
	if err := json.Unmarshal(crudo, &m); err != nil {
		t.Fatalf("la fila %d de «%s» no es un objeto: %v", i, tarjeta.Tipo, err)
	}
	return m
}

func TestConstantes(t *testing.T) {
	if SEISMeses != 182*86400 || UnAnyo != 365*86400 {
		t.Errorf("SEISMeses = %d y UnAnyo = %d", SEISMeses, UnAnyo)
	}
	if Limite != 120 {
		t.Errorf("Limite = %d, se esperaban 120", Limite)
	}
	if MinPlaysProfundiza != 15 {
		t.Errorf("MinPlaysProfundiza = %d, se esperaban 15", MinPlaysProfundiza)
	}
}

func TestQuienFirma(t *testing.T) {
	// Los cuatro casos de test_starsmusic.py:836-843.
	if got := QuienFirma("", "", map[string]int{}); got != "" {
		t.Errorf("QuienFirma sin etiqueta ni jerarquía = %q, se esperaba \"\"", got)
	}
	if got := QuienFirma("Various Artists", "", map[string]int{}); got != "" {
		t.Errorf("un cajón firma %q, se esperaba \"\"", got)
	}
	got := QuienFirma("Keith Jarrett", "Fantasma Sort", map[string]int{"Keith Jarrett": 20})
	if got != "Keith Jarrett" {
		t.Errorf("la etiqueta que ha sonado debería mandar; salió %q", got)
	}
	if got := QuienFirma("Nombre Inventado", "Astro", map[string]int{}); got != "Astro" {
		t.Errorf("una etiqueta que nunca sonó no cuela; salió %q", got)
	}
	// La jerarquía tampoco vale si es un cajón de sastre.
	if got := QuienFirma("", "Various Artists", map[string]int{}); got != "" {
		t.Errorf("una jerarquía cajón firma %q, se esperaba \"\"", got)
	}
}

// datosCompletos añade al fixture lo justo para que salgan doce de las doce
// tarjetas y se vea el orden entero de insights.py:40-42.
func datosCompletos(t *testing.T) *almacen.Datos {
	t.Helper()
	d := cargarDatos(t)
	// Un artista abandonado con nota máxima: redescubre y amados y olvidados.
	d.Pistas = append(d.Pistas, almacen.Pista{ItemID: 900, GUID: "vieja", Titulo: "Vieja"})
	d.Ajustes = append(d.Ajustes, almacen.Ajuste{Cuenta: 1, GUID: "vieja", Tipo: 10, Rating: r(10)})
	for i := 0; i < 20; i++ {
		d.Escuchas = append(d.Escuchas, almacen.Escucha{
			Cuenta: 1, Seccion: 18, GUID: "vieja", Titulo: "Vieja",
			Artista: "Olvidado", EscuchadoEn: HASTA - SEISMeses - 100000,
		})
	}
	// Hace un año por estas fechas: estaciones.
	for i := 0; i < 2; i++ {
		d.Escuchas = append(d.Escuchas, almacen.Escucha{
			Cuenta: 1, Seccion: 18, GUID: "anyo", Titulo: "Anyo",
			Artista: "Antiguo", EscuchadoEn: HASTA - UnAnyo,
		})
	}
	// Un artista con doce temas y uno que acapara, en un tercer mes con
	// escuchas de sobra: one hit y apertura.
	julio := int64(HASTA - SEISMeses - 100000 - 40*DIA)
	for i := 1; i <= 12; i++ {
		veces := 1
		if i == 1 {
			veces = 9
		}
		for j := 0; j < veces; j++ {
			d.Escuchas = append(d.Escuchas, almacen.Escucha{
				Cuenta: 1, Seccion: 18, GUID: fmt.Sprintf("u%d", i),
				Titulo: fmt.Sprintf("Tema %d", i), Artista: "Unico",
				EscuchadoEn: julio,
			})
		}
	}
	// Un disco escuchado entero: fidelidad.
	for i := 1; i <= 6; i++ {
		d.Escuchas = append(d.Escuchas, almacen.Escucha{
			Cuenta: 1, Seccion: 18, GUID: fmt.Sprintf("f%d", i),
			Titulo: fmt.Sprintf("Corte %d", i), Album: "Entero", Artista: "Fiel",
			EscuchadoEn: HASTA - SEISMeses - 100000,
		})
	}
	// Una ficha para el similar de Astro, que es de los más oídos y a quien
	// nunca has puesto: puentes.
	d.Artistas = append(d.Artistas, almacen.Artista{
		ItemID: 700, GUID: "gotro", Seccion: 18, Nombre: "Otro Astro"})
	// Un sello para el álbum que sí suena: raíces.
	d.Etiquetas = append(d.Etiquetas, almacen.Etiqueta{
		TipoItem: 9, ItemID: 200, Clase: "sello", Valor: "ECM"})
	return d
}

func TestTodasElOrdenYLosTiposSonLosDeInsights(t *testing.T) {
	tarjetas := calculadora(t).Todas(datosCompletos(t), filtro())

	tipos := make([]string, 0, len(tarjetas))
	for _, tarjeta := range tarjetas {
		tipos = append(tipos, tarjeta.Tipo)
	}
	esperados := []string{
		"redescubre", "profundiza", "puentes", "loved_olvidados",
		"candidatos", "sobran", "franjas", "estacional", "apertura",
		"one_hit", "fidelidad", "raices",
	}
	if !reflect.DeepEqual(tipos, esperados) {
		t.Errorf("Todas = %v, se esperaban %v", tipos, esperados)
	}
}

func TestTodasNoTraeTarjetasDeErrorNiArtistasEnBlanco(t *testing.T) {
	// Porta test_starsmusic.py:846-861.
	tarjetas := calculadora(t).Todas(datosCompletos(t), filtro())
	if len(tarjetas) == 0 {
		t.Fatal("el fixture debería dar tarjetas")
	}
	for _, tarjeta := range tarjetas {
		if tarjeta.Tipo == "error" {
			t.Fatalf("ha reventado una tarjeta: %s", tarjeta.Texto)
		}
		for i := range tarjeta.Datos {
			artista, hay := fila(t, tarjeta, i)["artista"]
			if !hay {
				continue
			}
			nombre, _ := artista.(string)
			if nombre == "" {
				t.Errorf("«%s» trae una fila sin artista", tarjeta.Tipo)
			}
			if metricas.EsCajon(nombre) {
				t.Errorf("«%s» trae un cajón de sastre: %q", tarjeta.Tipo, nombre)
			}
		}
	}
}

func TestTodasConDatosVaciosDevuelveListaVacia(t *testing.T) {
	tarjetas := calculadora(t).Todas(&almacen.Datos{}, filtro())
	if tarjetas == nil {
		t.Fatal("Todas devolvió nil, se esperaba una lista vacía")
	}
	if len(tarjetas) != 0 {
		t.Errorf("Todas = %v, se esperaba vacía", tarjetas)
	}
}

func TestCadaFuncionAguantaUnDatosVacio(t *testing.T) {
	c := calculadora(t)
	funciones := map[string]func(*almacen.Datos, metricas.Filtro) *Tarjeta{
		"Redescubre": c.Redescubre, "Profundiza": c.Profundiza,
		"Puentes": c.Puentes, "LovedOlvidados": c.LovedOlvidados,
		"CandidatosLoved": c.CandidatosLoved, "QuizaSobran": c.QuizaSobran,
		"Franjas": c.Franjas, "Estacional": c.Estacional,
		"Apertura": c.Apertura, "OneHit": c.OneHit,
		"FidelidadAlbum": c.FidelidadAlbum, "SelloPaisDecada": c.SelloPaisDecada,
	}
	for nombre, fn := range funciones {
		if tarjeta := fn(&almacen.Datos{}, filtro()); tarjeta != nil {
			t.Errorf("%s sin datos devolvió %+v, se esperaba nil", nombre, tarjeta)
		}
	}
}

func TestSoloLasTarjetasDelFiltroCambianConLaCuenta(t *testing.T) {
	// Contrato «Qué usa el filtro»: las otras seis ignoran f por completo.
	d := cargarDatos(t)
	c := calculadora(t)
	otra := filtro()
	otra.Cuenta = p(7) // una cuenta sin ni una escucha en el fixture

	ignoran := map[string]func(*almacen.Datos, metricas.Filtro) *Tarjeta{
		"Profundiza": c.Profundiza, "Puentes": c.Puentes,
		"CandidatosLoved": c.CandidatosLoved, "QuizaSobran": c.QuizaSobran,
		"OneHit": c.OneHit, "FidelidadAlbum": c.FidelidadAlbum,
	}
	for nombre, fn := range ignoran {
		if !reflect.DeepEqual(fn(d, filtro()), fn(d, otra)) {
			t.Errorf("%s no debería mirar Filtro.Cuenta", nombre)
		}
	}

	usan := map[string]func(*almacen.Datos, metricas.Filtro) *Tarjeta{
		"Franjas": c.Franjas, "SelloPaisDecada": c.SelloPaisDecada,
		"Apertura": c.Apertura,
	}
	for nombre, fn := range usan {
		if fn(d, otra) != nil {
			t.Errorf("%s con una cuenta sin escuchas debería dar nil", nombre)
		}
	}
	if c.Franjas(d, filtro()) == nil {
		t.Error("Franjas con la cuenta buena sí debería dar tarjeta")
	}
}

func TestLasTarjetasSeSerializanConLasClavesDelPanel(t *testing.T) {
	d := cargarDatos(t)
	tarjetas := calculadora(t).Todas(d, filtro())
	crudo, err := json.Marshal(tarjetas[0])
	if err != nil {
		t.Fatalf("una tarjeta no se pudo codificar: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(crudo, &m); err != nil {
		t.Fatalf("la tarjeta no es un objeto: %v", err)
	}
	claves := make([]string, 0, len(m))
	for k := range m {
		claves = append(claves, k)
	}
	sort.Strings(claves)
	if !reflect.DeepEqual(claves, []string{"datos", "texto", "tipo", "titulo"}) {
		t.Errorf("claves de la tarjeta = %v", claves)
	}
}
