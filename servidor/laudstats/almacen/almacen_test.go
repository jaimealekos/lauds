package almacen

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestCargarAusente cubre el arranque en frío: sin fichero hay almacén, vacío y
// con todo no nil, y no se crea nada.
func TestCargarAusente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	if a == nil {
		t.Fatal("Cargar devolvió almacén nil")
	}
	d := a.Datos()
	if d == nil {
		t.Fatal("Datos() devolvió nil")
	}
	comprobarListasNoNil(t, d)
	if !d.Vacio() {
		t.Error("almacén recién cargado: Vacio() = false")
	}
	if _, err := os.Stat(ruta); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Cargar tocó el disco: Stat = %v", err)
	}
}

// TestIdaYVuelta comprueba que un Datos con una fila de cada tipo sobrevive al
// ciclo Publicar/Cargar sin perder nada.
func TestIdaYVuelta(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}

	original := datosCompletos()
	if err := a.Publicar(original); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}
	if a.Datos() != original {
		t.Error("Publicar no dejó como actual el conjunto publicado")
	}

	cargado, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar tras Publicar devolvió error: %v", err)
	}
	got := cargado.Datos()
	if got.Version != VersionActual {
		t.Errorf("Version en disco = %d, se esperaba %d", got.Version, VersionActual)
	}
	if !reflect.DeepEqual(got, original) {
		t.Errorf("ida y vuelta distinta:\n got = %#v\nse esperaba %#v", got, original)
	}
}

// TestNulos comprueba que los campos que en SQLite admiten NULL viajan como
// punteros: nil = ausente, y un valor real vuelve entero.
func TestNulos(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}

	d := DatosVacios()
	d.Escuchas = append(d.Escuchas, Escucha{Cuenta: 1, GUID: "plex://track/1"})
	d.Ajustes = append(d.Ajustes, Ajuste{Cuenta: 1, GUID: "plex://track/1", Tipo: 1, Rating: f64(9.5)})
	if err := a.Publicar(d); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	cargado, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	got := cargado.Datos()
	escucha := got.Escuchas[0]
	if escucha.DuracionMS != nil || escucha.ItemID != nil || escucha.ArtistaID != nil {
		t.Errorf("punteros ausentes = (%v, %v, %v), se esperaban nil",
			escucha.DuracionMS, escucha.ItemID, escucha.ArtistaID)
	}
	ajuste := got.Ajustes[0]
	if ajuste.Rating == nil || *ajuste.Rating != 9.5 {
		t.Errorf("Rating = %v, se esperaba 9.5", ajuste.Rating)
	}
}

// TestPublicarCarpetaInexistente comprueba que un fallo de escritura no cambia
// el conjunto actual ni deja temporales en la carpeta contenedora.
func TestPublicarCarpetaInexistente(t *testing.T) {
	contenedora := t.TempDir()
	ruta := filepath.Join(contenedora, "no-existe", "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	antes := a.Datos()

	if err := a.Publicar(datosCompletos()); err == nil {
		t.Fatal("Publicar con carpeta inexistente: se esperaba error")
	}
	if a.Datos() != antes {
		t.Error("Datos() cambió tras un Publicar fallido")
	}
	comprobarSinTemporales(t, contenedora)
}

// TestPublicarNoDejaTemporales comprueba que tras una escritura buena queda
// solo el fichero comprimido.
func TestPublicarNoDejaTemporales(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	if err := a.Publicar(datosCompletos()); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}
	comprobarSinTemporales(t, carpeta)

	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	if len(entradas) != 1 || entradas[0].Name() != "laudstats.json.gz" {
		t.Errorf("carpeta = %v, se esperaba solo laudstats.json.gz", entradas)
	}
}

// TestVersionMasNueva rechaza un fichero de una versión futura sin devolver
// almacén.
func TestVersionMasNueva(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	escribirGzip(t, ruta, []byte(`{"version":2}`))

	a, err := Cargar(ruta)
	if err == nil {
		t.Fatal("Cargar de una versión más nueva: se esperaba error")
	}
	if a != nil {
		t.Error("Cargar devolvió almacén no nil")
	}
	if !strings.Contains(err.Error(), "versión más nueva") {
		t.Errorf("error = %q, se esperaba que contuviera %q", err, "versión más nueva")
	}
}

// TestVersionSellada cubre los ficheros sin versión o con 0: al cargar se suben
// a VersionActual, y Publicar sella siempre, aunque el Datos venga de fuera de
// DatosVacios.
func TestVersionSellada(t *testing.T) {
	carpeta := t.TempDir()
	casos := []struct {
		nombre string
		cuerpo string
	}{
		{"sin-clave", `{"meta":{"a":"b"}}`},
		{"cero", `{"version":0,"pistas":[]}`},
	}
	for _, caso := range casos {
		ruta := filepath.Join(carpeta, caso.nombre+".gz")
		escribirGzip(t, ruta, []byte(caso.cuerpo))
		a, err := Cargar(ruta)
		if err != nil {
			t.Fatalf("%s: Cargar devolvió error: %v", caso.nombre, err)
		}
		if got := a.Datos().Version; got != VersionActual {
			t.Errorf("%s: Version = %d, se esperaba %d", caso.nombre, got, VersionActual)
		}
	}

	ruta := filepath.Join(carpeta, "publicado.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	if err := a.Publicar(&Datos{Meta: map[string]string{}}); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}
	cargado, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar tras Publicar devolvió error: %v", err)
	}
	if got := cargado.Datos().Version; got != VersionActual {
		t.Errorf("tras Publicar, Version = %d, se esperaba %d", got, VersionActual)
	}
}

// TestPublicarFallidoNoTocaElFichero comprueba que, si la escritura falla, el
// fichero anterior queda byte a byte como estaba.
func TestPublicarFallidoNoTocaElFichero(t *testing.T) {
	carpeta := t.TempDir()
	rutaBuena := filepath.Join(carpeta, "laudstats.json.gz")
	a, err := Cargar(rutaBuena)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	if err := a.Publicar(datosCompletos()); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}
	antes, err := os.ReadFile(rutaBuena)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero publicado: %v", err)
	}

	a.ruta = filepath.Join(carpeta, "no-existe", "laudstats.json.gz")
	otro := datosCompletos()
	otro.Meta["lote"] = "otro"
	if err := a.Publicar(otro); err == nil {
		t.Fatal("Publicar con carpeta inexistente: se esperaba error")
	}

	despues, err := os.ReadFile(rutaBuena)
	if err != nil {
		t.Fatalf("no se pudo releer el fichero anterior: %v", err)
	}
	if !bytes.Equal(antes, despues) {
		t.Error("un Publicar fallido modificó el fichero anterior")
	}
}

// TestCargarErroresDeFormato cubre los tres ficheros ilegibles: bytes que no son
// gzip, JSON roto y un tipo JSON equivocado.
func TestCargarErroresDeFormato(t *testing.T) {
	carpeta := t.TempDir()

	casos := []struct {
		nombre   string
		escribir func(ruta string)
		clave    string
	}{
		{"no-gzip", func(ruta string) {
			if err := os.WriteFile(ruta, []byte("no soy gzip"), 0600); err != nil {
				t.Fatalf("no se pudo preparar el fichero: %v", err)
			}
		}, "ilegible"},
		{"json-roto", func(ruta string) { escribirGzip(t, ruta, []byte("{mal")) }, "corrupto"},
		{"json-lista", func(ruta string) { escribirGzip(t, ruta, []byte(`[]`)) }, "corrupto"},
	}
	for _, caso := range casos {
		ruta := filepath.Join(carpeta, caso.nombre+".gz")
		caso.escribir(ruta)
		a, err := Cargar(ruta)
		if err == nil {
			t.Errorf("%s: se esperaba error", caso.nombre)
			continue
		}
		if a != nil {
			t.Errorf("%s: Cargar devolvió almacén no nil", caso.nombre)
		}
		if !strings.Contains(err.Error(), "laudstats.json.gz") {
			t.Errorf("%s: error = %q, se esperaba que contuviera el nombre del fichero", caso.nombre, err)
		}
		if !strings.Contains(err.Error(), caso.clave) {
			t.Errorf("%s: error = %q, se esperaba que contuviera %q", caso.nombre, err, caso.clave)
		}
	}
}

// TestConcurrencia alterna lecturas que recorren las listas con publicaciones
// que sustituyen el conjunto entero.
func TestConcurrencia(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}

	fin := make(chan struct{})
	var lectores sync.WaitGroup
	for i := 0; i < 50; i++ {
		lectores.Add(1)
		go func() {
			defer lectores.Done()
			for {
				select {
				case <-fin:
					return
				default:
				}
				d := a.Datos()
				for _, e := range d.Escuchas {
					_ = e.GUID
				}
				for _, e := range d.Etiquetas {
					_ = e.Valor
				}
			}
		}()
	}

	var publicadores sync.WaitGroup
	for i := 0; i < 5; i++ {
		publicadores.Add(1)
		go func(n int) {
			defer publicadores.Done()
			d := DatosVacios()
			d.Meta["lote"] = strconv.Itoa(n)
			d.Escuchas = append(d.Escuchas, Escucha{GUID: strconv.Itoa(n)})
			d.Etiquetas = append(d.Etiquetas, Etiqueta{Valor: strconv.Itoa(n)})
			if err := a.Publicar(d); err != nil {
				t.Errorf("Publicar(%d) devolvió error: %v", n, err)
			}
		}(i)
	}
	publicadores.Wait()
	close(fin)
	lectores.Wait()

	final := a.Datos()
	lote, ok := final.Meta["lote"]
	if !ok {
		t.Fatal("el conjunto final no es ninguno de los publicados")
	}
	if n, err := strconv.Atoi(lote); err != nil || n < 0 || n >= 5 {
		t.Errorf("lote final = %q, se esperaba uno de los publicados", lote)
	}

	// El último Publicar manda: el que llega después sustituye al anterior.
	ultimo := DatosVacios()
	ultimo.Meta["lote"] = "final"
	if err := a.Publicar(ultimo); err != nil {
		t.Fatalf("Publicar final devolvió error: %v", err)
	}
	if a.Datos() != ultimo {
		t.Error("Datos() no devuelve el último conjunto publicado")
	}
}

// TestGuardar comprueba que Guardar sin cambios previos deja un fichero que
// Cargar vuelve a leer igual.
func TestGuardar(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}

	if err := a.Guardar(); err != nil {
		t.Fatalf("Guardar devolvió error: %v", err)
	}
	cargado, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar tras Guardar devolvió error: %v", err)
	}
	if !reflect.DeepEqual(cargado.Datos(), a.Datos()) {
		t.Errorf("leído = %#v, se esperaba %#v", cargado.Datos(), a.Datos())
	}
}

// datosCompletos construye un Datos con una fila de cada tipo, con punteros
// puestos y sin poner.
func datosCompletos() *Datos {
	d := DatosVacios()
	d.Meta["ultimo_sync"] = "1700000000"
	d.Cuentas = append(d.Cuentas, Cuenta{ID: 1, Nombre: "ana"})
	d.Dispositivos = append(d.Dispositivos, Dispositivo{ID: 7, Identificador: "abc", Nombre: "móvil", Plataforma: "iOS"})
	d.Secciones = append(d.Secciones, Seccion{ID: 1, Nombre: "Música"})
	d.Escuchas = append(d.Escuchas, Escucha{
		Cuenta: 1, Seccion: 1, GUID: "plex://track/1",
		Titulo: "t", Album: "a", Artista: "ar",
		Indice: i64(3), Disco: i64(1), EscuchadoEn: 1700000000,
		Dispositivo: i64(7), DuracionMS: i64(214000), ItemID: i64(42), ArtistaID: i64(9),
	})
	d.Stats = append(d.Stats, Stat{Cuenta: 1, Dispositivo: 7, Lapso: 1, En: 1700000000, Tipo: 4, Conteo: i64(2), DuracionS: i64(428)})
	d.Artistas = append(d.Artistas, Artista{ItemID: 9, GUID: "plex://artist/9", Seccion: 1, Nombre: "ar"})
	d.Albumes = append(d.Albumes, Album{ItemID: 20, GUID: "plex://album/20", Seccion: 1, Titulo: "a", ArtistaID: i64(9), Anyo: i64(1999), ArtistaNombre: texto("ar")})
	d.Pistas = append(d.Pistas, Pista{ItemID: 42, GUID: "plex://track/1", Seccion: 1, Titulo: "t", AlbumID: i64(20), Indice: i64(3), DuracionMS: i64(214000)})
	d.Etiquetas = append(d.Etiquetas, Etiqueta{TipoItem: 10, ItemID: 42, Clase: "genero", Valor: "jazz"})
	d.Similares = append(d.Similares, Similar{ArtistaID: 9, Similar: "otro"})
	d.Ajustes = append(d.Ajustes, Ajuste{Cuenta: 1, GUID: "plex://track/1", Tipo: 1, Rating: f64(9.5), VistoN: i64(1), Saltos: i64(0), UltimoVisto: i64(1700000000), UltimoSalto: i64(1700000001)})
	d.Reasignaciones = append(d.Reasignaciones, Reasignacion{ItemViejo: 42, ItemNuevo: 43, GUIDViejo: "local://42", GUIDNuevo: "local://43", En: 1700000002})
	return d
}

// escribirGzip deja en ruta los datos comprimidos, como los espera Cargar.
func escribirGzip(t *testing.T, ruta string, datos []byte) {
	t.Helper()
	var buf bytes.Buffer
	compresor := gzip.NewWriter(&buf)
	if _, err := compresor.Write(datos); err != nil {
		t.Fatalf("gzip.Write devolvió error: %v", err)
	}
	if err := compresor.Close(); err != nil {
		t.Fatalf("gzip.Close devolvió error: %v", err)
	}
	if err := os.WriteFile(ruta, buf.Bytes(), 0600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
}

// comprobarSinTemporales falla por cada .tmp que quede en la carpeta.
func comprobarSinTemporales(t *testing.T, carpeta string) {
	t.Helper()
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	for _, entrada := range entradas {
		if strings.HasSuffix(entrada.Name(), ".tmp") {
			t.Errorf("quedó un temporal sin borrar: %s", entrada.Name())
		}
	}
}

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }
func texto(v string) *string { return &v }
