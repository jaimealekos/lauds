package migracion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// consultadorFalso responde a las consultas por tabla: las filas de `datos`,
// los conteos de `conteos` (si no está, tantas como filas) y los errores de
// `errores`. `conteosCrudos` sustituye la respuesta del COUNT(*) tal cual, para
// las respuestas sin conteo aprovechable. Registra cada SQL recibido.
type consultadorFalso struct {
	llamadas      []string
	datos         map[string][]sqlite.Fila
	conteos       map[string]int64
	conteosCrudos map[string][]sqlite.Fila
	errores       map[string]error
}

func nuevoFalso() *consultadorFalso {
	return &consultadorFalso{
		datos:         make(map[string][]sqlite.Fila),
		conteos:       make(map[string]int64),
		conteosCrudos: make(map[string][]sqlite.Fila),
		errores:       make(map[string]error),
	}
}

func (c *consultadorFalso) Filas(_ context.Context, _, sql string) ([]sqlite.Fila, error) {
	c.llamadas = append(c.llamadas, sql)
	tabla := tablaDeSQL(sql)
	if err, ok := c.errores[tabla]; ok {
		return nil, err
	}
	if strings.HasPrefix(sql, "SELECT COUNT(*)") {
		if crudo, ok := c.conteosCrudos[tabla]; ok {
			return crudo, nil
		}
		n, ok := c.conteos[tabla]
		if !ok {
			n = int64(len(c.datos[tabla]))
		}
		return []sqlite.Fila{{"n": json.Number(strconv.FormatInt(n, 10))}}, nil
	}
	return c.datos[tabla], nil
}

// tablaDeSQL saca el nombre de la tabla del texto de la consulta.
func tablaDeSQL(sql string) string {
	resto := sql[strings.Index(sql, " FROM ")+len(" FROM "):]
	if i := strings.IndexByte(resto, ' '); i >= 0 {
		return resto[:i]
	}
	return resto
}

// TestTablas fija el orden de lectura y conteo.
func TestTablas(t *testing.T) {
	esperadas := []string{
		"meta", "cuentas", "dispositivos", "secciones", "escuchas",
		"stats_plex", "artistas", "albumes", "pistas", "etiquetas",
		"similares", "ajustes",
	}
	if got := Tablas(); !reflect.DeepEqual(got, esperadas) {
		t.Errorf("Tablas() = %v; se esperaba %v", got, esperadas)
	}
}

// TestSinFicheroDeOrigen cubre el arranque sin base: ni Necesita ni Ejecutar
// consultan nada.
func TestSinFicheroDeOrigen(t *testing.T) {
	_, a := almacenDePrueba(t)
	falso := nuevoFalso()
	m := Nuevo(falso, filepath.Join(t.TempDir(), "no-existe.db"))

	if m.Necesita(a.Datos()) {
		t.Error("Necesita = true sin fichero de origen")
	}
	resumen, err := m.Ejecutar(context.Background(), a)
	if err != nil {
		t.Fatalf("Ejecutar devolvió error: %v", err)
	}
	if resumen.Ejecutada {
		t.Error("Ejecutada = true sin fichero de origen")
	}
	if len(falso.llamadas) != 0 {
		t.Errorf("el consultador recibió %d llamadas; se esperaban 0", len(falso.llamadas))
	}
}

// TestMigraElOrigen es la migración completa: marcador, meta conservada,
// nulos y lista de conteos, y el destino releído igual.
func TestMigraElOrigen(t *testing.T) {
	rutaDestino, a := almacenDePrueba(t)
	rutaOrigen := crearOrigen(t)
	falso := nuevoFalso()
	falso.datos = datosDeEjemplo()
	m := Nuevo(falso, rutaOrigen)

	if !m.Necesita(a.Datos()) {
		t.Fatal("Necesita = false con origen y almacén vacío")
	}
	resumen, err := m.Ejecutar(context.Background(), a)
	if err != nil {
		t.Fatalf("Ejecutar devolvió error: %v", err)
	}
	if !resumen.Ejecutada {
		t.Error("Ejecutada = false")
	}
	for _, tabla := range Tablas() {
		if _, ok := resumen.Filas[tabla]; !ok {
			t.Errorf("Resumen.Filas no tiene %q", tabla)
		}
	}
	if resumen.Filas["escuchas"] != 1 || resumen.Filas["ajustes"] != 2 {
		t.Errorf("conteos = %v; se esperaban escuchas 1 y ajustes 2", resumen.Filas)
	}

	d := a.Datos()
	if d.Meta[Marcador] != rutaOrigen {
		t.Errorf("Meta[%q] = %q; se esperaba %q", Marcador, d.Meta[Marcador], rutaOrigen)
	}
	if d.Meta["ultimo_sync"] != "1700000000" {
		t.Errorf("Meta[ultimo_sync] = %q; se esperaba «1700000000»", d.Meta["ultimo_sync"])
	}

	escucha := d.Escuchas[0]
	if escucha.Cuenta != 1 || escucha.Seccion != 1 || escucha.GUID != "plex://track/1" ||
		escucha.EscuchadoEn != 1700000000 {
		t.Errorf("escucha convertida = %#v", escucha)
	}
	if escucha.Indice != nil || escucha.Disco != nil || escucha.Dispositivo != nil ||
		escucha.DuracionMS != nil || escucha.ItemID != nil || escucha.ArtistaID != nil {
		t.Errorf("punteros ausentes = (%v, %v, %v, %v, %v, %v); se esperaban nil",
			escucha.Indice, escucha.Disco, escucha.Dispositivo,
			escucha.DuracionMS, escucha.ItemID, escucha.ArtistaID)
	}
	if len(d.Ajustes) != 2 {
		t.Fatalf("Ajustes = %d; se esperaban 2", len(d.Ajustes))
	}
	if d.Ajustes[0].Rating != nil {
		t.Errorf("Ajustes[0].Rating = %v; se esperaba nil", d.Ajustes[0].Rating)
	}
	if d.Ajustes[1].Rating == nil || *d.Ajustes[1].Rating != 9.5 {
		t.Errorf("Ajustes[1].Rating = %v; se esperaba 9.5", d.Ajustes[1].Rating)
	}

	cargado, err := almacen.Cargar(rutaDestino)
	if err != nil {
		t.Fatalf("Cargar del destino devolvió error: %v", err)
	}
	if !reflect.DeepEqual(cargado.Datos(), d) {
		t.Errorf("el destino releído difiere:\n got = %#v\nse esperaba %#v", cargado.Datos(), d)
	}
}

// TestSegundaLlamadaNoRepite cubre la idempotencia: tras migrar, Necesita es
// false y Ejecutar no lee ni reescribe.
func TestSegundaLlamadaNoRepite(t *testing.T) {
	rutaDestino, a := almacenDePrueba(t)
	rutaOrigen := crearOrigen(t)
	falso := nuevoFalso()
	falso.datos = datosDeEjemplo()
	m := Nuevo(falso, rutaOrigen)

	if _, err := m.Ejecutar(context.Background(), a); err != nil {
		t.Fatalf("primer Ejecutar devolvió error: %v", err)
	}
	llamadas := len(falso.llamadas)
	antes, err := os.ReadFile(rutaDestino)
	if err != nil {
		t.Fatalf("no se pudo leer el destino: %v", err)
	}

	if m.Necesita(a.Datos()) {
		t.Error("Necesita = true tras migrar")
	}
	resumen, err := m.Ejecutar(context.Background(), a)
	if err != nil {
		t.Fatalf("segundo Ejecutar devolvió error: %v", err)
	}
	if resumen.Ejecutada {
		t.Error("segunda Ejecutada = true; se esperaba false")
	}
	if len(falso.llamadas) != llamadas {
		t.Errorf("el consultador recibió %d llamadas nuevas", len(falso.llamadas)-llamadas)
	}
	despues, err := os.ReadFile(rutaDestino)
	if err != nil {
		t.Fatalf("no se pudo releer el destino: %v", err)
	}
	if !bytes.Equal(antes, despues) {
		t.Error("la segunda llamada reescribió el destino")
	}
}

// TestAlmacenNoVacio comprueba que un almacén con datos no se migra aunque no
// lleve marcador.
func TestAlmacenNoVacio(t *testing.T) {
	_, a := almacenDePrueba(t)
	d := almacen.DatosVacios()
	d.Escuchas = append(d.Escuchas, almacen.Escucha{Cuenta: 1, GUID: "plex://track/1", EscuchadoEn: 1})
	if err := a.Publicar(d); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	m := Nuevo(nuevoFalso(), crearOrigen(t))
	if m.Necesita(a.Datos()) {
		t.Error("Necesita = true con almacén no vacío y sin marcador")
	}
}

// TestConteoNoCuadra cubre los abortos por conteo: filas de más en el origen,
// una fila sin campo obligatorio y otros números.
func TestConteoNoCuadra(t *testing.T) {
	casos := []struct {
		nombre   string
		filas    []sqlite.Fila
		conteo   int64
		esperado string
	}{
		{
			"origen con una de más",
			escuchasDePrueba(2, 0), 3,
			"migración abortada: escuchas: origen 3, convertidas 2",
		},
		{
			"una fila sin guid",
			escuchasDePrueba(3, 1), 3,
			"migración abortada: escuchas: origen 3, convertidas 2",
		},
		{
			"otros números",
			escuchasDePrueba(7, 2), 7,
			"migración abortada: escuchas: origen 7, convertidas 5",
		},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			rutaDestino, a := almacenDePrueba(t)
			falso := nuevoFalso()
			falso.datos["escuchas"] = caso.filas
			falso.conteos["escuchas"] = caso.conteo
			m := Nuevo(falso, crearOrigen(t))

			_, err := m.Ejecutar(context.Background(), a)
			if err == nil || err.Error() != caso.esperado {
				t.Fatalf("error = %v; se esperaba %q", err, caso.esperado)
			}
			if _, err := os.Stat(rutaDestino); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("el destino se creó pese al aborto: Stat = %v", err)
			}
		})
	}
}

// TestErrorDeLectura envuelve el fallo de lectura de la tabla y no publica.
func TestErrorDeLectura(t *testing.T) {
	rutaDestino, a := almacenDePrueba(t)
	falso := nuevoFalso()
	falso.errores["pistas"] = errors.New("base rota")
	m := Nuevo(falso, crearOrigen(t))

	_, err := m.Ejecutar(context.Background(), a)
	if err == nil || !strings.Contains(err.Error(), "migración abortada: pistas") {
		t.Fatalf("error = %v; se esperaba «migración abortada: pistas»", err)
	}
	if !strings.Contains(err.Error(), "base rota") {
		t.Errorf("error = %v; se esperaba que conservara la causa", err)
	}
	if _, err := os.Stat(rutaDestino); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("el destino se creó pese al error: Stat = %v", err)
	}
}

// TestTextoNuloNoSaltaLaFila cubre los textos anulables del origen: en
// secciones, etiquetas y similares un NULL entra como cadena vacía y la fila se
// convierte igual, así que el conteo cuadra y la migración no aborta.
func TestTextoNuloNoSaltaLaFila(t *testing.T) {
	_, a := almacenDePrueba(t)
	falso := nuevoFalso()
	falso.datos = datosDeEjemplo()
	falso.datos["secciones"] = []sqlite.Fila{{"id": json.Number("1")}}
	falso.datos["etiquetas"] = []sqlite.Fila{{"tipo_item": json.Number("10"), "item_id": json.Number("42")}}
	falso.datos["similares"] = []sqlite.Fila{{"artista_id": json.Number("9")}}
	m := Nuevo(falso, crearOrigen(t))

	if _, err := m.Ejecutar(context.Background(), a); err != nil {
		t.Fatalf("Ejecutar devolvió error: %v", err)
	}
	d := a.Datos()
	if len(d.Secciones) != 1 || d.Secciones[0].ID != 1 || d.Secciones[0].Nombre != "" {
		t.Errorf("Secciones = %#v; se esperaba una con ID 1 y Nombre vacío", d.Secciones)
	}
	if len(d.Etiquetas) != 1 || d.Etiquetas[0].ItemID != 42 || d.Etiquetas[0].Clase != "" || d.Etiquetas[0].Valor != "" {
		t.Errorf("Etiquetas = %#v; se esperaba una con ItemID 42, Clase y Valor vacíos", d.Etiquetas)
	}
	if len(d.Similares) != 1 || d.Similares[0].ArtistaID != 9 || d.Similares[0].Similar != "" {
		t.Errorf("Similares = %#v; se esperaba una con ArtistaID 9 y Similar vacío", d.Similares)
	}
}

// TestFilaSinIdentidadAborta cubre las ramas de salto de secciones, etiquetas y
// similares: sin el campo de identidad la fila no se convierte y el conteo del
// origen lo detecta.
func TestFilaSinIdentidadAborta(t *testing.T) {
	casos := []struct {
		tabla    string
		filas    []sqlite.Fila
		esperado string
	}{
		{
			"secciones",
			[]sqlite.Fila{
				{"id": json.Number("1"), "nombre": "Música"},
				{"nombre": "sin id"},
			},
			"migración abortada: secciones: origen 2, convertidas 1",
		},
		{
			"etiquetas",
			[]sqlite.Fila{
				{"tipo_item": json.Number("10"), "item_id": json.Number("42"), "clase": "genero"},
				{"tipo_item": json.Number("10"), "clase": "genero"},
			},
			"migración abortada: etiquetas: origen 2, convertidas 1",
		},
		{
			"similares",
			[]sqlite.Fila{
				{"artista_id": json.Number("9"), "similar": "otro"},
				{"similar": "sin artista"},
			},
			"migración abortada: similares: origen 2, convertidas 1",
		},
	}
	for _, caso := range casos {
		t.Run(caso.tabla, func(t *testing.T) {
			rutaDestino, a := almacenDePrueba(t)
			falso := nuevoFalso()
			falso.datos = datosDeEjemplo()
			falso.datos[caso.tabla] = caso.filas
			m := Nuevo(falso, crearOrigen(t))

			_, err := m.Ejecutar(context.Background(), a)
			if err == nil || err.Error() != caso.esperado {
				t.Fatalf("error = %v; se esperaba %q", err, caso.esperado)
			}
			if _, err := os.Stat(rutaDestino); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("el destino se creó pese al aborto: Stat = %v", err)
			}
		})
	}
}

// TestSinConteo cubre el COUNT(*) que no trae cifra: sin ella no se puede
// comprobar nada y la migración aborta sin publicar.
func TestSinConteo(t *testing.T) {
	casos := []struct {
		nombre string
		crudo  []sqlite.Fila
	}{
		{"sin filas", []sqlite.Fila{}},
		{"fila sin la columna n", []sqlite.Fila{{}}},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			rutaDestino, a := almacenDePrueba(t)
			falso := nuevoFalso()
			falso.datos = datosDeEjemplo()
			falso.conteosCrudos["secciones"] = caso.crudo
			m := Nuevo(falso, crearOrigen(t))

			const esperado = "migración abortada: secciones: sin conteo"
			_, err := m.Ejecutar(context.Background(), a)
			if err == nil || err.Error() != esperado {
				t.Fatalf("error = %v; se esperaba %q", err, esperado)
			}
			if _, err := os.Stat(rutaDestino); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("el destino se creó pese al aborto: Stat = %v", err)
			}
		})
	}
}

// TestOrigenSinFilas aísla la rama del marcador: un origen sin ninguna fila deja
// el almacén vacío, así que lo único que evita remigrar es el marcador.
func TestOrigenSinFilas(t *testing.T) {
	_, a := almacenDePrueba(t)
	rutaOrigen := crearOrigen(t)
	falso := nuevoFalso() // sin datos: todas las tablas vienen vacías
	m := Nuevo(falso, rutaOrigen)

	resumen, err := m.Ejecutar(context.Background(), a)
	if err != nil {
		t.Fatalf("Ejecutar devolvió error: %v", err)
	}
	if !resumen.Ejecutada {
		t.Fatal("Ejecutada = false con origen vacío")
	}
	for _, tabla := range Tablas() {
		if n, ok := resumen.Filas[tabla]; !ok || n != 0 {
			t.Errorf("Resumen.Filas[%q] = %d (presente: %v); se esperaba 0", tabla, n, ok)
		}
	}

	d := a.Datos()
	if !d.Vacio() {
		t.Error("Vacio() = false tras migrar un origen sin filas")
	}
	if d.Meta[Marcador] != rutaOrigen {
		t.Errorf("Meta[%q] = %q; se esperaba %q", Marcador, d.Meta[Marcador], rutaOrigen)
	}
	if m.Necesita(d) {
		t.Error("Necesita = true con almacén vacío y marcador puesto")
	}
}

// almacenDePrueba devuelve la ruta del destino y un almacén vacío cargado de
// ella, sin crear el fichero.
func almacenDePrueba(t *testing.T) (string, *almacen.Almacen) {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := almacen.Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	return ruta, a
}

// crearOrigen deja un fichero de origen vacío: al consultador falso le da igual
// su contenido, solo importa que exista.
func crearOrigen(t *testing.T) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "starsmusic.db")
	if err := os.WriteFile(ruta, nil, 0600); err != nil {
		t.Fatalf("no se pudo crear el origen: %v", err)
	}
	return ruta
}

// escuchasDePrueba arma n escuchas; las sinGUID primeras salen sin guid, para
// que se salten al convertir.
func escuchasDePrueba(n, sinGUID int) []sqlite.Fila {
	filas := make([]sqlite.Fila, 0, n)
	for i := 0; i < n; i++ {
		fila := sqlite.Fila{
			"cuenta":       json.Number("1"),
			"guid":         "plex://track/" + strconv.Itoa(i),
			"escuchado_en": json.Number("1700000000"),
		}
		if i < sinGUID {
			delete(fila, "guid")
		}
		filas = append(filas, fila)
	}
	return filas
}

// datosDeEjemplo es una fila por tabla, con los obligatorios puestos y los
// anulables ausentes donde interesa.
func datosDeEjemplo() map[string][]sqlite.Fila {
	return map[string][]sqlite.Fila{
		"meta":         {{"clave": "ultimo_sync", "valor": "1700000000"}},
		"cuentas":      {{"id": json.Number("1"), "nombre": "ana"}},
		"dispositivos": {{"id": json.Number("7"), "identificador": "abc", "nombre": "móvil", "plataforma": "iOS"}},
		"secciones":    {{"id": json.Number("1"), "nombre": "Música"}},
		"escuchas": {{
			"cuenta": json.Number("1"), "seccion": json.Number("1"),
			"guid": "plex://track/1", "titulo": "t", "album": "a", "artista": "ar",
			"escuchado_en": json.Number("1700000000"),
		}},
		"stats_plex": {{
			"cuenta": json.Number("1"), "dispositivo": json.Number("7"),
			"lapso": json.Number("1"), "en": json.Number("1700000000"), "tipo": json.Number("4"),
		}},
		"artistas": {{"item_id": json.Number("9"), "guid": "plex://artist/9", "seccion": json.Number("1"), "nombre": "ar"}},
		"albumes":  {{"item_id": json.Number("20"), "guid": "plex://album/20", "seccion": json.Number("1"), "titulo": "a"}},
		"pistas": {{
			"item_id": json.Number("42"), "guid": "plex://track/1", "seccion": json.Number("1"),
			"titulo": "t", "album_id": json.Number("20"), "indice": json.Number("3"), "duracion_ms": json.Number("214000"),
		}},
		"etiquetas": {{"tipo_item": json.Number("10"), "item_id": json.Number("42"), "clase": "genero", "valor": "jazz"}},
		"similares": {{"artista_id": json.Number("9"), "similar": "otro"}},
		"ajustes": {
			{"cuenta": json.Number("1"), "guid": "plex://track/1", "tipo": json.Number("1")},
			{"cuenta": json.Number("1"), "guid": "plex://track/2", "tipo": json.Number("1"), "rating": json.Number("9.5")},
		},
	}
}
