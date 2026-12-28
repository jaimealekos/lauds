package emisoras

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// instanteFijo es el reloj que usan las pruebas para que `Alta` sea
// determinista; sustituye al `time.Now` de `Cargar`.
var instanteFijo = time.Unix(1700000000, 0)

// almacenVacio carga un almacén de un fichero que no existe, con el reloj fijo.
func almacenVacio(t *testing.T) (*Almacen, string) {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "emisoras.json")
	a, aviso, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar sin fichero devolvió error: %v", err)
	}
	if aviso != "" {
		t.Fatalf("Cargar sin fichero devolvió aviso: %q", aviso)
	}
	a.ahora = func() time.Time { return instanteFijo }
	return a, ruta
}

// exigirFallo comprueba que err es un *fallo.Error con ese estado y devuelve el
// mensaje para revisarlo.
func exigirFallo(t *testing.T, err error, estado int) string {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un fallo %d y no hubo error", estado)
	}
	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("error sin estado (%T): %v", err, err)
	}
	if f.Estado != estado {
		t.Fatalf("estado %d, se esperaba %d (%v)", f.Estado, estado, err)
	}
	return f.Mensaje
}

// idsDe saca los ids en el orden de la lista.
func idsDe(l Lista) []string {
	ids := make([]string, len(l.Emisoras))
	for i, e := range l.Emisoras {
		ids[i] = e.ID
	}
	return ids
}

// Criterio 1: sin fichero la lista arranca vacía y `Crear` la escribe entera.
func TestCargarSinFicheroYCrearEscribe(t *testing.T) {
	a, ruta := almacenVacio(t)

	inicial := a.Leer()
	if inicial.Carpetas == nil || inicial.Emisoras == nil {
		t.Fatalf("las listas vacías no pueden ser nil: %+v", inicial)
	}
	if len(inicial.Carpetas) != 0 || len(inicial.Emisoras) != 0 {
		t.Fatalf("lista inicial no vacía: %+v", inicial)
	}

	e, err := a.Crear(Nueva{Nombre: "Cero", URL: "http://radio.es/live"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	if len(e.ID) != 12 {
		t.Fatalf("id inesperado: %q", e.ID)
	}
	if e.Alta != instanteFijo.Unix() {
		t.Fatalf("Alta = %d, se esperaba %d", e.Alta, instanteFijo.Unix())
	}
	if e.Volumen != 1 {
		t.Fatalf("Volumen por defecto = %v, se esperaba 1", e.Volumen)
	}

	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero guardado: %v", err)
	}
	if !strings.HasPrefix(string(datos), `{"carpetas":[],"emisoras":[`) {
		t.Fatalf("JSON inesperado: %s", datos)
	}
	if !strings.Contains(string(datos), `"nombre":"Cero"`) {
		t.Fatalf("falta la emisora en el JSON: %s", datos)
	}
}

// Criterio 2: sin nombre se usa el host de la URL quitando `www.`.
func TestCrearSinNombreUsaElHost(t *testing.T) {
	a, _ := almacenVacio(t)
	e, err := a.Crear(Nueva{URL: "https://www.radio.es/live"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	if e.Nombre != "radio.es" {
		t.Fatalf("nombre = %q, se esperaba radio.es", e.Nombre)
	}
}

// Criterio 3: la misma URL con otro esquema, mayúsculas o barra final choca.
func TestCrearURLRepetida(t *testing.T) {
	a, _ := almacenVacio(t)
	if _, err := a.Crear(Nueva{Nombre: "Primera", URL: "http://radio.es/live"}); err != nil {
		t.Fatalf("primera Crear: %v", err)
	}
	_, err := a.Crear(Nueva{URL: "HTTP://Radio.es/live/"})
	msg := exigirFallo(t, err, 409)
	if !strings.Contains(msg, "«Primera»") {
		t.Fatalf("el 409 no nombra a la primera: %q", msg)
	}
}

// Criterio 4: solo http y https con host.
func TestCrearURLInvalida(t *testing.T) {
	for _, cruda := range []string{"ftp://x", "", "radio.es/live", "http://", "https:///sin-host"} {
		t.Run(cruda, func(t *testing.T) {
			a, _ := almacenVacio(t)
			_, err := a.Crear(Nueva{URL: cruda})
			exigirFallo(t, err, 400)
		})
	}
}

// Criterio 5: volumen válido, fuera de rango y nombre en blanco.
func TestCambiarVolumenYNombre(t *testing.T) {
	a, _ := almacenVacio(t)
	e, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}

	medio := 0.5
	cambiada, err := a.Cambiar(e.ID, Cambios{Volumen: &medio})
	if err != nil {
		t.Fatalf("Cambiar volumen: %v", err)
	}
	if cambiada.Volumen != 0.5 {
		t.Fatalf("volumen = %v, se esperaba 0,5", cambiada.Volumen)
	}

	alto := 1.5
	_, err = a.Cambiar(e.ID, Cambios{Volumen: &alto})
	exigirFallo(t, err, 400)
	if got, _ := a.Obtener(e.ID); got.Volumen != 0.5 {
		t.Fatalf("el volumen cambió tras el 400: %v", got.Volumen)
	}

	blanco := "   "
	_, err = a.Cambiar(e.ID, Cambios{Nombre: &blanco})
	exigirFallo(t, err, 400)
	if got, _ := a.Obtener(e.ID); got.Nombre != "Uno" {
		t.Fatalf("el nombre cambió tras el 400: %q", got.Nombre)
	}

	minimo := 0.05
	if _, err := a.Cambiar(e.ID, Cambios{Volumen: &minimo}); err != nil {
		t.Fatalf("volumen 0,05: %v", err)
	}
	maximo := 1.0
	if _, err := a.Cambiar(e.ID, Cambios{Volumen: &maximo}); err != nil {
		t.Fatalf("volumen 1: %v", err)
	}
}

// Criterio 6: la carpeta nueva se añade a Carpetas una sola vez.
func TestCrearCarpetaNueva(t *testing.T) {
	a, _ := almacenVacio(t)
	e1, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a", Carpeta: " Jazz "})
	if err != nil {
		t.Fatalf("Crear uno: %v", err)
	}
	e2, err := a.Crear(Nueva{Nombre: "Dos", URL: "http://radio.es/b", Carpeta: "Jazz"})
	if err != nil {
		t.Fatalf("Crear dos: %v", err)
	}
	if l := a.Leer(); !reflect.DeepEqual(l.Carpetas, []string{"Jazz"}) {
		t.Fatalf("Carpetas = %v, se esperaba [Jazz]", l.Carpetas)
	}
	if e1.Carpeta != "Jazz" || e2.Carpeta != "Jazz" {
		t.Fatalf("carpetas = %q, %q", e1.Carpeta, e2.Carpeta)
	}
}

// Criterio 7: Ordenar exige una permutación exacta y persiste el resultado.
func TestOrdenar(t *testing.T) {
	a, ruta := almacenVacio(t)
	ids := make([]string, 0, 3)
	for i, u := range []string{"http://radio.es/a", "http://radio.es/b", "http://radio.es/c"} {
		e, err := a.Crear(Nueva{Nombre: string(rune('A' + i)), URL: u})
		if err != nil {
			t.Fatalf("Crear %d: %v", i, err)
		}
		ids = append(ids, e.ID)
	}

	for nombre, entrada := range map[string][]string{
		"falta un id": ids[:2],
		"id de más":   append(append([]string{}, ids...), "ffffffffffff"),
		"id repetido": {ids[0], ids[0], ids[1]},
	} {
		if _, err := a.Ordenar(entrada, nil); err != nil {
			exigirFallo(t, err, 400)
		} else {
			t.Fatalf("%s debía fallar", nombre)
		}
	}

	invertidos := []string{ids[2], ids[1], ids[0]}
	nueva, err := a.Ordenar(invertidos, []string{"Rock"})
	if err != nil {
		t.Fatalf("Ordenar válido: %v", err)
	}
	if !reflect.DeepEqual(idsDe(nueva), invertidos) {
		t.Fatalf("orden devuelto = %v, se esperaba %v", idsDe(nueva), invertidos)
	}
	if !reflect.DeepEqual(nueva.Carpetas, []string{"Rock"}) {
		t.Fatalf("carpetas = %v, se esperaba [Rock]", nueva.Carpetas)
	}

	recargado, aviso, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar tras Ordenar devolvió error: %v", err)
	}
	if aviso != "" {
		t.Fatalf("Cargar tras Ordenar devolvió aviso: %q", aviso)
	}
	if l := recargado.Leer(); !reflect.DeepEqual(idsDe(l), invertidos) {
		t.Fatalf("orden persistido = %v, se esperaba %v", idsDe(l), invertidos)
	}
}

// Ordenar rechaza carpetas repetidas o que falten las que están en uso.
func TestOrdenarCarpetas(t *testing.T) {
	a, _ := almacenVacio(t)
	e1, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a", Carpeta: "Jazz"})
	if err != nil {
		t.Fatalf("Crear uno: %v", err)
	}
	e2, err := a.Crear(Nueva{Nombre: "Dos", URL: "http://radio.es/b", Carpeta: "Rock"})
	if err != nil {
		t.Fatalf("Crear dos: %v", err)
	}
	ids := []string{e1.ID, e2.ID}

	_, err = a.Ordenar(ids, []string{"Jazz"})
	exigirFallo(t, err, 400)

	_, err = a.Ordenar(ids, []string{"Jazz", "Rock", "Jazz"})
	exigirFallo(t, err, 400)

	nueva, err := a.Ordenar(ids, []string{"Rock", "Jazz", "Vacía"})
	if err != nil {
		t.Fatalf("Ordenar con carpeta vacía: %v", err)
	}
	if !reflect.DeepEqual(nueva.Carpetas, []string{"Rock", "Jazz", "Vacía"}) {
		t.Fatalf("carpetas = %v", nueva.Carpetas)
	}
}

// Criterio 8: renombrar a vacío quita la carpeta; a una existente la fusiona.
func TestRenombrarCarpeta(t *testing.T) {
	a, ruta := almacenVacio(t)
	eJazz, err := a.Crear(Nueva{Nombre: "Jazz1", URL: "http://radio.es/j", Carpeta: "Jazz"})
	if err != nil {
		t.Fatalf("Crear jazz: %v", err)
	}
	eRock, err := a.Crear(Nueva{Nombre: "Rock1", URL: "http://radio.es/r", Carpeta: "Rock"})
	if err != nil {
		t.Fatalf("Crear rock: %v", err)
	}

	l, err := a.RenombrarCarpeta("Jazz", "Rock")
	if err != nil {
		t.Fatalf("fusión: %v", err)
	}
	if !reflect.DeepEqual(l.Carpetas, []string{"Rock"}) {
		t.Fatalf("tras fusionar = %v, se esperaba [Rock]", l.Carpetas)
	}
	if got, _ := a.Obtener(eJazz.ID); got.Carpeta != "Rock" {
		t.Fatalf("la emisora de Jazz quedó en %q", got.Carpeta)
	}
	if got, _ := a.Obtener(eRock.ID); got.Carpeta != "Rock" {
		t.Fatalf("la emisora de Rock quedó en %q", got.Carpeta)
	}

	l, err = a.RenombrarCarpeta("Rock", "")
	if err != nil {
		t.Fatalf("quitar: %v", err)
	}
	if len(l.Carpetas) != 0 {
		t.Fatalf("tras quitar = %v, se esperaba vacío", l.Carpetas)
	}
	if got, _ := a.Obtener(eJazz.ID); got.Carpeta != "" {
		t.Fatalf("la emisora quedó en %q, se esperaba sin carpeta", got.Carpeta)
	}

	_, err = a.RenombrarCarpeta("Nada", "Otra")
	exigirFallo(t, err, 404)

	recargado, aviso, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar tras renombrar devolvió error: %v", err)
	}
	if aviso != "" {
		t.Fatalf("Cargar tras renombrar devolvió aviso: %q", aviso)
	}
	if len(recargado.Leer().Carpetas) != 0 {
		t.Fatalf("carpetas persistidas = %v", recargado.Leer().Carpetas)
	}
}

// Criterio 9: un fichero corrupto se aparta y se arranca vacío.
func TestCargarFicheroCorrupto(t *testing.T) {
	for nombre, contenido := range map[string]string{
		"json roto":    "{esto no es json",
		"no es objeto": "[1,2,3]",
	} {
		t.Run(nombre, func(t *testing.T) {
			dir := t.TempDir()
			ruta := filepath.Join(dir, "emisoras.json")
			if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
				t.Fatalf("no se pudo escribir el fichero roto: %v", err)
			}

			a, aviso, errCarga := Cargar(ruta)
			if errCarga != nil {
				t.Fatalf("Cargar devolvió error: %v", errCarga)
			}
			if !strings.HasPrefix(aviso, "emisoras.json:") {
				t.Fatalf("aviso = %q", aviso)
			}
			if !strings.Contains(aviso, ".roto-") {
				t.Fatalf("el aviso no nombra el apartado: %q", aviso)
			}
			if l := a.Leer(); len(l.Carpetas) != 0 || len(l.Emisoras) != 0 {
				t.Fatalf("la lista no arrancó vacía: %+v", l)
			}
			if _, err := os.Stat(ruta); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("el fichero roto sigue en su sitio: %v", err)
			}
			coincidencias, _ := filepath.Glob(ruta + ".roto-*")
			if len(coincidencias) != 1 {
				t.Fatalf("se esperaba un fichero apartado, hay %v", coincidencias)
			}
		})
	}
}

// Criterio 10: si la escritura falla, la memoria no cambia.
func TestEscrituraFallidaNoCambiaMemoria(t *testing.T) {
	a, _ := almacenVacio(t)
	if _, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a"}); err != nil {
		t.Fatalf("Crear: %v", err)
	}
	antes := a.Leer()

	// Un directorio justo donde debería ir el fichero hace fallar el renombrado.
	bloqueada := filepath.Join(t.TempDir(), "bloqueada")
	if err := os.Mkdir(bloqueada, 0700); err != nil {
		t.Fatalf("no se pudo crear el directorio: %v", err)
	}
	a.ruta = bloqueada

	if _, err := a.Crear(Nueva{Nombre: "Dos", URL: "http://radio.es/b"}); err == nil {
		t.Fatal("Crear debía fallar con la ruta bloqueada")
	}
	if despues := a.Leer(); !reflect.DeepEqual(antes, despues) {
		t.Fatalf("la memoria cambió tras un fallo de Crear: %+v", despues)
	}

	nombre := "Otro"
	if _, err := a.Cambiar(antes.Emisoras[0].ID, Cambios{Nombre: &nombre}); err == nil {
		t.Fatal("Cambiar debía fallar con la ruta bloqueada")
	}
	if despues := a.Leer(); !reflect.DeepEqual(antes, despues) {
		t.Fatalf("la memoria cambió tras un fallo de Cambiar: %+v", despues)
	}
}

// Criterio 11: a partir de MaxEmisoras no cabe una más.
func TestMaxEmisoras(t *testing.T) {
	a, _ := almacenVacio(t)
	for i := 0; i < MaxEmisoras; i++ {
		if _, err := a.Crear(Nueva{
			Nombre: fmt.Sprintf("E%d", i),
			URL:    fmt.Sprintf("http://radio.example/%d", i),
		}); err != nil {
			t.Fatalf("Crear %d: %v", i, err)
		}
	}
	_, err := a.Crear(Nueva{Nombre: "Extra", URL: "http://radio.example/extra"})
	exigirFallo(t, err, 409)
}

// Cambiar la URL a otra válida limpia lo comprobado; a una repetida da 409.
func TestCambiarURL(t *testing.T) {
	a, _ := almacenVacio(t)
	una, err := a.Crear(Nueva{Nombre: "Una", URL: "http://radio.es/a", UUID: "abc", Codec: "mp3", Bitrate: 128, HLS: true})
	if err != nil {
		t.Fatalf("Crear una: %v", err)
	}
	if _, err := a.Crear(Nueva{Nombre: "Otra", URL: "http://radio.es/b"}); err != nil {
		t.Fatalf("Crear otra: %v", err)
	}

	repetida := "http://radio.es/b/"
	_, err = a.Cambiar(una.ID, Cambios{URL: &repetida})
	msg := exigirFallo(t, err, 409)
	if !strings.Contains(msg, "«Otra»") {
		t.Fatalf("el 409 no nombra a la otra: %q", msg)
	}

	if _, err := a.Anotar(una.ID, func(e *Emisora) {
		e.Caida = true
		e.Comprobada = 99
	}); err != nil {
		t.Fatalf("Anotar: %v", err)
	}

	nueva := "http://radio.es/nueva"
	cambiada, err := a.Cambiar(una.ID, Cambios{URL: &nueva})
	if err != nil {
		t.Fatalf("Cambiar URL: %v", err)
	}
	if cambiada.URL != nueva {
		t.Fatalf("URL = %q", cambiada.URL)
	}
	if cambiada.Caida || cambiada.Comprobada != 0 || cambiada.Codec != "" || cambiada.Bitrate != 0 {
		t.Fatalf("no se limpió lo comprobado: %+v", cambiada)
	}
	if cambiada.HLS || cambiada.UUID != "" {
		t.Fatalf("no se soltaron HLS/UUID al cambiar la URL: %+v", cambiada)
	}
}

// Quitar devuelve la emisora sacada y 404 si ya no está.
func TestQuitar(t *testing.T) {
	a, _ := almacenVacio(t)
	e, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	quitada, err := a.Quitar(e.ID)
	if err != nil {
		t.Fatalf("Quitar: %v", err)
	}
	if !reflect.DeepEqual(quitada, e) {
		t.Fatalf("quitada = %+v, se esperaba %+v", quitada, e)
	}
	if _, ok := a.Obtener(e.ID); ok {
		t.Fatal("la emisora sigue tras Quitar")
	}
	_, err = a.Quitar(e.ID)
	exigirFallo(t, err, 404)
}

// BuscarPorURL compara con la URL normalizada.
func TestBuscarPorURL(t *testing.T) {
	a, _ := almacenVacio(t)
	e, err := a.Crear(Nueva{Nombre: "Una", URL: "http://Radio.es/live/"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	got, ok := a.BuscarPorURL("HTTP://radio.es/live")
	if !ok || got.ID != e.ID {
		t.Fatalf("no se encontró la emisora: %+v, %v", got, ok)
	}
	if _, ok := a.BuscarPorURL("http://otro.es/live"); ok {
		t.Fatal("encontró una URL que no está")
	}
}

// Leer devuelve una copia profunda de la lista.
func TestLeerCopiaProfunda(t *testing.T) {
	a, _ := almacenVacio(t)
	if _, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a", Carpeta: "Jazz"}); err != nil {
		t.Fatalf("Crear: %v", err)
	}
	l := a.Leer()
	l.Emisoras[0].Nombre = "MUTADO"
	l.Carpetas[0] = "MUTADA"
	if got := a.Leer(); got.Emisoras[0].Nombre != "Uno" || got.Carpetas[0] != "Jazz" {
		t.Fatalf("Leer no devolvió una copia: %+v", got)
	}
}

// Anotar aplica el cambio, lo persiste y da 404 si no existe.
func TestAnotar(t *testing.T) {
	a, ruta := almacenVacio(t)
	e, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	nueva, err := a.Anotar(e.ID, func(x *Emisora) {
		x.Logo = "uno.png"
		x.Color = "#112233"
	})
	if err != nil {
		t.Fatalf("Anotar: %v", err)
	}
	if nueva.Logo != "uno.png" || nueva.Color != "#112233" {
		t.Fatalf("Anotar no aplicó el cambio: %+v", nueva)
	}
	recargado, _, errCarga := Cargar(ruta)
	if errCarga != nil {
		t.Fatalf("Cargar tras Anotar devolvió error: %v", errCarga)
	}
	if got, ok := recargado.Obtener(e.ID); !ok || got.Logo != "uno.png" {
		t.Fatalf("Anotar no persistió: %+v", got)
	}
	_, err = a.Anotar("no-existe", func(*Emisora) {})
	exigirFallo(t, err, 404)
}

// El nombre se corta a 120 runas y la carpeta a 60 sin saltos de línea.
func TestLimitesNombreYCarpeta(t *testing.T) {
	a, _ := almacenVacio(t)
	e, err := a.Crear(Nueva{
		URL:     "http://radio.es/a",
		Nombre:  "  " + strings.Repeat("á", 200) + "\n ",
		Carpeta: " " + strings.Repeat("x", 80) + "\n",
	})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	if got := len([]rune(e.Nombre)); got != 120 {
		t.Fatalf("nombre de %d runas, se esperaban 120", got)
	}
	if e.Carpeta != strings.Repeat("x", 60) {
		t.Fatalf("carpeta = %q", e.Carpeta)
	}
	if strings.ContainsAny(e.Carpeta, "\r\n") {
		t.Fatalf("la carpeta lleva salto de línea: %q", e.Carpeta)
	}
}

// Una URL de más de 2048 caracteres se rechaza.
func TestURLLarga(t *testing.T) {
	a, _ := almacenVacio(t)
	larga := "http://radio.es/" + strings.Repeat("a", 2048)
	_, err := a.Crear(Nueva{URL: larga})
	exigirFallo(t, err, 400)
}

// Los saltos de línea dentro del nombre se quitan, porque rompen M3U/PLS.
func TestNombreSinSaltos(t *testing.T) {
	a, _ := almacenVacio(t)
	e, err := a.Crear(Nueva{Nombre: "Ra\ndio\r\nUno", URL: "http://radio.es/a"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}
	if e.Nombre != "RadioUno" {
		t.Fatalf("nombre = %q, se esperaba sin saltos", e.Nombre)
	}
}

// AnotarLogo sella LogoVer al poner el logo y lo borra al quitarlo.
func TestAnotarLogo(t *testing.T) {
	a, ruta := almacenVacio(t)
	e, err := a.Crear(Nueva{Nombre: "Uno", URL: "http://radio.es/a"})
	if err != nil {
		t.Fatalf("Crear: %v", err)
	}

	puesta, err := a.AnotarLogo(e.ID, "uno.png", "#112233", true)
	if err != nil {
		t.Fatalf("AnotarLogo: %v", err)
	}
	if puesta.Logo != "uno.png" || puesta.Color != "#112233" || !puesta.LogoManual {
		t.Fatalf("AnotarLogo no aplicó el logo: %+v", puesta)
	}
	if puesta.LogoVer != instanteFijo.Unix() {
		t.Fatalf("LogoVer = %d, se esperaba %d", puesta.LogoVer, instanteFijo.Unix())
	}
	recargado, _, errCarga := Cargar(ruta)
	if errCarga != nil {
		t.Fatalf("Cargar tras AnotarLogo: %v", errCarga)
	}
	if got, _ := recargado.Obtener(e.ID); got.LogoVer != instanteFijo.Unix() {
		t.Fatalf("LogoVer no persistió: %+v", got)
	}

	quitada, err := a.AnotarLogo(e.ID, "", "", false)
	if err != nil {
		t.Fatalf("AnotarLogo quitar: %v", err)
	}
	if quitada.Logo != "" || quitada.LogoVer != 0 {
		t.Fatalf("AnotarLogo no quitó el logo: %+v", quitada)
	}
}

// Cargar con error de E/S (la ruta es un directorio) devuelve error y no aparta
// el original ni arranca con una lista vacía.
func TestCargarErrorLecturaNoAparta(t *testing.T) {
	dir := t.TempDir()
	ruta := filepath.Join(dir, "emisoras.json")
	if err := os.Mkdir(ruta, 0700); err != nil {
		t.Fatalf("no se pudo crear el directorio: %v", err)
	}

	a, _, err := Cargar(ruta)
	if err == nil {
		t.Fatal("Cargar con error de E/S no devolvió error")
	}
	if a != nil {
		t.Fatalf("Cargar con error de E/S devolvió un almacén: %+v", a)
	}
	if _, errStat := os.Stat(ruta); errStat != nil {
		t.Fatalf("el fichero original desapareció: %v", errStat)
	}
	apartados, _ := filepath.Glob(ruta + ".roto-*")
	if len(apartados) != 0 {
		t.Fatalf("no debería apartarse por un error de E/S: %v", apartados)
	}
}
