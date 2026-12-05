package exportar

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// fechaPrueba es la fecha fija de las pruebas del zip, en una zona no UTC para
// comprobar que la hora DOS es la local.
var fechaPrueba = time.Date(2026, 9, 17, 13, 45, 31, 0, time.FixedZone("prueba", 2*3600))

// datos devuelve n bytes con el patrón que fija el contrato.
func datos(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

// fuentePrueba entrega sus datos en lecturas de 1.000 bytes como mucho, cuenta
// sus Close y puede ejecutar una función al empezar su llamada n.ª a Read.
type fuentePrueba struct {
	datos    []byte
	pos      int
	lecturas int
	alLeer   func(lectura int) error
	alCerrar func()
	cerrada  int
}

func (f *fuentePrueba) Read(p []byte) (int, error) {
	f.lecturas++
	if f.alLeer != nil {
		if err := f.alLeer(f.lecturas); err != nil {
			return 0, err
		}
	}
	if f.pos >= len(f.datos) {
		return 0, io.EOF
	}
	n := len(p)
	if n > 1000 {
		n = 1000
	}
	if resto := len(f.datos) - f.pos; n > resto {
		n = resto
	}
	copy(p, f.datos[f.pos:f.pos+n])
	f.pos += n
	return n, nil
}

func (f *fuentePrueba) Close() error {
	f.cerrada++
	if f.alCerrar != nil {
		f.alCerrar()
	}
	return nil
}

// destinoPrueba es el bytes.Buffer de siempre más un Close que anota si se
// llamó: EscribirZip no debe cerrar el destino.
type destinoPrueba struct {
	bytes.Buffer
	cerrado bool
}

func (d *destinoPrueba) Close() error {
	d.cerrado = true
	return nil
}

// destinoRoto falla en cuanto lo escrito pasaría de 60.000 bytes.
type destinoRoto struct {
	escrito int
	err     error
}

func (d *destinoRoto) Write(p []byte) (int, error) {
	if d.escrito+len(p) > 60000 {
		return 0, d.err
	}
	d.escrito += len(p)
	return len(p), nil
}

// destinoFlush escribe en una respuesta HTTP y hace Flush tras cada escritura,
// para que el cliente vea el zip según se escribe.
type destinoFlush struct {
	w http.ResponseWriter
}

func (d destinoFlush) Write(p []byte) (int, error) {
	n, err := d.w.Write(p)
	if f, ok := d.w.(http.Flusher); ok {
		f.Flush()
	}
	return n, err
}

// entradasPrueba arma tres entradas cuyo contenido da contenido(i). Al abrir la
// i-ésima anota "abrir i", crea una fuentePrueba, llama a ajustar (si no es nil)
// y, si ajustar devuelve error, Abrir devuelve ese error. Cerrar anota
// "cerrar i".
func entradasPrueba(eventos *[]string, contenido func(i int) []byte, ajustar func(i int, f *fuentePrueba) error) []Entrada {
	entradas := make([]Entrada, 3)
	for i := range entradas {
		entradas[i] = Entrada{
			Nombre: fmt.Sprintf("%d", i),
			Abrir: func(ctx context.Context) (io.ReadCloser, error) {
				*eventos = append(*eventos, fmt.Sprintf("abrir %d", i))
				f := &fuentePrueba{datos: contenido(i)}
				f.alCerrar = func() { *eventos = append(*eventos, fmt.Sprintf("cerrar %d", i)) }
				if ajustar != nil {
					if err := ajustar(i, f); err != nil {
						return nil, err
					}
				}
				return f, nil
			},
		}
	}
	return entradas
}

// leerZip abre con archive/zip lo que se acaba de escribir.
func leerZip(t *testing.T, b []byte) *zip.Reader {
	t.Helper()
	lector, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("zip.NewReader falló: %v", err)
	}
	return lector
}

// contenidoZip lee entero el contenido de un fichero del zip.
func contenidoZip(t *testing.T, f *zip.File) []byte {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatalf("no se pudo abrir %q: %v", f.Name, err)
	}
	defer rc.Close()
	contenido, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("no se pudo leer %q: %v", f.Name, err)
	}
	return contenido
}

// comprobarCortado comprueba lo común a los zips que se abandonan a medias: la
// entrada 2 no se abrió, cada fuente abierta se cerró una vez y lo escrito no
// es un zip válido.
func comprobarCortado(t *testing.T, eventos []string, destino []byte) {
	t.Helper()
	if slices.Contains(eventos, "abrir 2") {
		t.Error("se abrió la entrada 2")
	}
	// Cada fuente abierta se cierra antes de abrir la siguiente. Puede quedar
	// una sin cerrar: la última, cuando Abrir devolvió error y no dio fuente.
	abierto := ""
	cerrados := map[string]bool{}
	for _, e := range eventos {
		if nombre, ok := strings.CutPrefix(e, "abrir "); ok {
			if abierto != "" {
				t.Errorf("se abrió %q sin cerrar la entrada %s", e, abierto)
			}
			abierto = nombre
			continue
		}
		if nombre, ok := strings.CutPrefix(e, "cerrar "); ok {
			if abierto != nombre {
				t.Errorf("%q sin su abrir", e)
				continue
			}
			if cerrados[e] {
				t.Errorf("%q repetido", e)
			}
			cerrados[e] = true
			abierto = ""
		}
	}
	if _, err := zip.NewReader(bytes.NewReader(destino), int64(len(destino))); err == nil {
		t.Error("el zip cortado se leyó sin error")
	}
}

// TestZipCorrecto comprueba los bytes de un zip normal y el orden en que se
// abren y cierran las fuentes.
func TestZipCorrecto(t *testing.T) {
	nombres := []string{"Mi lista.m3u8", "01 - Canción.flac", "02 - Vacía.mp3"}
	contenidos := [][]byte{[]byte("#EXTM3U\n"), datos(100000), {}}
	var eventos []string
	var destino destinoPrueba
	ajustar := func(i int, f *fuentePrueba) error {
		if i == 2 && destino.Len() < 90000 {
			t.Errorf("al abrir la tercera entrada el destino tenía %d bytes", destino.Len())
		}
		return nil
	}
	entradas := entradasPrueba(&eventos, func(i int) []byte { return contenidos[i] }, ajustar)
	for i := range entradas {
		entradas[i].Nombre = nombres[i]
	}
	if err := EscribirZip(context.Background(), &destino, entradas, fechaPrueba); err != nil {
		t.Fatalf("EscribirZip devolvió error: %v", err)
	}

	esperados := []string{"abrir 0", "cerrar 0", "abrir 1", "cerrar 1", "abrir 2", "cerrar 2"}
	if !slices.Equal(eventos, esperados) {
		t.Errorf("orden de aperturas y cierres = %q, se esperaba %q", eventos, esperados)
	}
	if destino.cerrado {
		t.Error("EscribirZip cerró el destino")
	}

	lector := leerZip(t, destino.Bytes())
	if len(lector.File) != 3 {
		t.Fatalf("el zip tiene %d ficheros, se esperaban 3", len(lector.File))
	}
	for i, f := range lector.File {
		if f.Name != nombres[i] {
			t.Errorf("fichero %d: nombre = %q, se esperaba %q", i, f.Name, nombres[i])
		}
		if f.Method != zip.Store {
			t.Errorf("fichero %d: método = %d, se esperaba Store", i, f.Method)
		}
		if f.Flags != 0x808 {
			t.Errorf("fichero %d: banderas = %#x, se esperaban 0x808", i, f.Flags)
		}
		if f.CompressedSize64 != uint64(len(contenidos[i])) || f.UncompressedSize64 != uint64(len(contenidos[i])) {
			t.Errorf("fichero %d: tamaños = %d/%d, se esperaban %d",
				i, f.CompressedSize64, f.UncompressedSize64, len(contenidos[i]))
		}
		if f.CRC32 != crc32.ChecksumIEEE(contenidos[i]) {
			t.Errorf("fichero %d: CRC = %#x, se esperaba %#x", i, f.CRC32, crc32.ChecksumIEEE(contenidos[i]))
		}
		if f.ModifiedTime != 28079 || f.ModifiedDate != 23857 {
			t.Errorf("fichero %d: hora DOS = %d/%d, se esperaba 28079/23857", i, f.ModifiedTime, f.ModifiedDate)
		}
		if !f.Modified.Equal(fechaPrueba) {
			t.Errorf("fichero %d: fecha = %v, se esperaba %v", i, f.Modified, fechaPrueba)
		}
		if contenido := contenidoZip(t, f); !bytes.Equal(contenido, contenidos[i]) {
			t.Errorf("fichero %d: contenido de %d bytes, se esperaban %d", i, len(contenido), len(contenidos[i]))
		}
	}
}

// TestZipVacio comprueba que sin entradas sale un zip vacío de 22 bytes.
func TestZipVacio(t *testing.T) {
	var destino bytes.Buffer
	if err := EscribirZip(context.Background(), &destino, nil, fechaPrueba); err != nil {
		t.Fatalf("EscribirZip devolvió error: %v", err)
	}
	if destino.Len() != 22 {
		t.Errorf("el zip vacío mide %d bytes, se esperaban 22", destino.Len())
	}
	lector := leerZip(t, destino.Bytes())
	if len(lector.File) != 0 {
		t.Errorf("el zip vacío tiene %d ficheros", len(lector.File))
	}
}

// TestZipAbrirFalla: si Abrir de una entrada falla, se devuelve su error y no
// se abre la siguiente.
func TestZipAbrirFalla(t *testing.T) {
	roto := errors.New("se cortó")
	var eventos []string
	entradas := entradasPrueba(&eventos, func(i int) []byte { return datos(50000) }, func(i int, f *fuentePrueba) error {
		if i == 1 {
			return roto
		}
		return nil
	})
	var destino bytes.Buffer
	err := EscribirZip(context.Background(), &destino, entradas, fechaPrueba)
	if err != roto {
		t.Fatalf("error = %v, se esperaba %v", err, roto)
	}
	if esperados := []string{"abrir 0", "cerrar 0", "abrir 1"}; !slices.Equal(eventos, esperados) {
		t.Errorf("eventos = %q, se esperaba %q", eventos, esperados)
	}
	comprobarCortado(t, eventos, destino.Bytes())
}

// TestZipLecturaFalla: un error de la fuente se propaga tal cual.
func TestZipLecturaFalla(t *testing.T) {
	roto := errors.New("se cortó")
	var eventos []string
	entradas := entradasPrueba(&eventos, func(i int) []byte { return datos(50000) }, func(i int, f *fuentePrueba) error {
		if i == 1 {
			f.alLeer = func(lectura int) error {
				if lectura == 10 {
					return roto
				}
				return nil
			}
		}
		return nil
	})
	var destino bytes.Buffer
	err := EscribirZip(context.Background(), &destino, entradas, fechaPrueba)
	if err != roto {
		t.Fatalf("error = %v, se esperaba %v", err, roto)
	}
	if !slices.Equal(eventos, []string{"abrir 0", "cerrar 0", "abrir 1", "cerrar 1"}) {
		t.Errorf("eventos = %q", eventos)
	}
	comprobarCortado(t, eventos, destino.Bytes())
}

// TestZipCancelado cubre las tres formas de cancelar: antes de empezar, a mitad
// de una lectura y en Abrir.
func TestZipCancelado(t *testing.T) {
	t.Run("antes de empezar", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var eventos []string
		entradas := entradasPrueba(&eventos, func(i int) []byte { return datos(50000) }, nil)
		var destino bytes.Buffer
		if err := EscribirZip(ctx, &destino, entradas, fechaPrueba); err != context.Canceled {
			t.Fatalf("error = %v, se esperaba context.Canceled", err)
		}
		if len(eventos) != 0 {
			t.Errorf("se abrieron entradas: %q", eventos)
		}
		if destino.Len() != 0 {
			t.Errorf("se escribieron %d bytes antes de cancelar", destino.Len())
		}
	})

	t.Run("en una lectura", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var eventos []string
		var fuente1 *fuentePrueba
		entradas := entradasPrueba(&eventos, func(i int) []byte { return datos(50000) }, func(i int, f *fuentePrueba) error {
			if i == 1 {
				fuente1 = f
				f.alLeer = func(lectura int) error {
					if lectura == 10 {
						cancel()
					}
					return nil
				}
			}
			return nil
		})
		var destino bytes.Buffer
		if err := EscribirZip(ctx, &destino, entradas, fechaPrueba); err != context.Canceled {
			t.Fatalf("error = %v, se esperaba context.Canceled", err)
		}
		if fuente1 == nil {
			t.Fatal("no se abrió la fuente de la entrada 1")
		}
		if fuente1.pos >= len(fuente1.datos) {
			t.Error("la fuente de la entrada 1 se leyó entera: faltó cortar en el bucle de lectura")
		}
		if !slices.Equal(eventos, []string{"abrir 0", "cerrar 0", "abrir 1", "cerrar 1"}) {
			t.Errorf("eventos = %q", eventos)
		}
		comprobarCortado(t, eventos, destino.Bytes())
	})

	t.Run("en abrir", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		otra := errors.New("otra")
		var eventos []string
		entradas := entradasPrueba(&eventos, func(i int) []byte { return datos(50000) }, func(i int, f *fuentePrueba) error {
			if i == 1 {
				cancel()
				return otra
			}
			return nil
		})
		var destino bytes.Buffer
		if err := EscribirZip(ctx, &destino, entradas, fechaPrueba); err != context.Canceled {
			t.Fatalf("error = %v, se esperaba context.Canceled", err)
		}
		if !slices.Equal(eventos, []string{"abrir 0", "cerrar 0", "abrir 1"}) {
			t.Errorf("eventos = %q", eventos)
		}
		if _, err := zip.NewReader(bytes.NewReader(destino.Bytes()), int64(destino.Len())); err == nil {
			t.Error("el zip cortado se leyó sin error")
		}
	})
}

// TestZipDestinoRoto: el error de destino llega tal cual y no se abre la
// entrada siguiente.
func TestZipDestinoRoto(t *testing.T) {
	var eventos []string
	entradas := entradasPrueba(&eventos, func(i int) []byte { return datos(50000) }, nil)
	destino := &destinoRoto{err: errors.New("destino roto")}
	err := EscribirZip(context.Background(), destino, entradas, fechaPrueba)
	if err == nil || err.Error() != "destino roto" {
		t.Fatalf("error = %v, se esperaba \"destino roto\"", err)
	}
	if esperados := []string{"abrir 0", "cerrar 0", "abrir 1", "cerrar 1"}; !slices.Equal(eventos, esperados) {
		t.Errorf("eventos = %q, se esperaba %q", eventos, esperados)
	}
}

// TestNombreDemasiadoLargo: un nombre de más de 65.535 bytes se rechaza antes
// de abrir la entrada, y uno de exactamente 65.535 sí entra.
func TestNombreDemasiadoLargo(t *testing.T) {
	nombre := strings.Repeat("ñ", 32768)
	var eventos []string
	entradas := []Entrada{
		{Nombre: "0", Abrir: func(context.Context) (io.ReadCloser, error) {
			eventos = append(eventos, "abrir 0")
			return &fuentePrueba{datos: datos(50000), alCerrar: func() { eventos = append(eventos, "cerrar 0") }}, nil
		}},
		{Nombre: nombre, Abrir: func(context.Context) (io.ReadCloser, error) {
			eventos = append(eventos, "abrir 1")
			return io.NopCloser(strings.NewReader("")), nil
		}},
		{Nombre: "2", Abrir: func(context.Context) (io.ReadCloser, error) {
			eventos = append(eventos, "abrir 2")
			return io.NopCloser(strings.NewReader("")), nil
		}},
	}
	var destino bytes.Buffer
	err := EscribirZip(context.Background(), &destino, entradas, fechaPrueba)
	esperado := "La entrada «" + nombre + "» tiene un nombre de más de 65.535 bytes en UTF-8"
	if err == nil || err.Error() != esperado {
		t.Fatalf("error = %v, se esperaba %q", err, esperado)
	}
	if !slices.Equal(eventos, []string{"abrir 0", "cerrar 0"}) {
		t.Errorf("eventos = %q, se esperaba solo la entrada 0", eventos)
	}

	nombreLargo := strings.Repeat("a", 65535)
	var unico bytes.Buffer
	una := []Entrada{{Nombre: nombreLargo, Abrir: func(context.Context) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("x")), nil
	}}}
	if err := EscribirZip(context.Background(), &unico, una, fechaPrueba); err != nil {
		t.Fatalf("EscribirZip con un nombre de 65.535 bytes devolvió error: %v", err)
	}
	lector := leerZip(t, unico.Bytes())
	if len(lector.File) != 1 {
		t.Fatalf("ficheros = %d, se esperaba 1", len(lector.File))
	}
	if lector.File[0].Name != nombreLargo {
		t.Errorf("nombre = %q, se esperaba el de 65.535 bytes", lector.File[0].Name)
	}
}

// TestZip64: 65.535 entradas llevan el registro ZIP64 de fin de directorio.
func TestZip64(t *testing.T) {
	entradas := make([]Entrada, 0xFFFF)
	for i := range entradas {
		entradas[i] = Entrada{
			Nombre: fmt.Sprintf("%05d", i),
			Abrir: func(context.Context) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader("")), nil
			},
		}
	}
	var destino bytes.Buffer
	if err := EscribirZip(context.Background(), &destino, entradas, fechaPrueba); err != nil {
		t.Fatalf("EscribirZip devolvió error: %v", err)
	}
	lector := leerZip(t, destino.Bytes())
	if len(lector.File) != 0xFFFF {
		t.Fatalf("el zip tiene %d ficheros, se esperaban 65535", len(lector.File))
	}
	if ultimo := lector.File[0xFFFF-1].Name; ultimo != "65534" {
		t.Errorf("último fichero = %q, se esperaba 65534", ultimo)
	}
	b := destino.Bytes()
	inicio := len(b) - 22 - 20 - 56
	if firma := string(b[inicio : inicio+4]); firma != "PK\x06\x06" {
		t.Errorf("firma en %d = %q, se esperaba el registro ZIP64", inicio, firma)
	}
}

// TestZipSinCodigoManual vigila que zip.go deje las cuentas y el ZIP64 a
// archive/zip, sin tocar desplazamientos ni tamaños a mano.
func TestZipSinCodigoManual(t *testing.T) {
	fuente, err := os.ReadFile("zip.go")
	if err != nil {
		t.Fatalf("no se pudo leer zip.go: %v", err)
	}
	for _, prohibido := range []string{
		"CreateRaw", "SetOffset", "CompressedSize", "UncompressedSize",
		"0xFFFFFFFF", "0xffffffff", "4294967295",
	} {
		if bytes.Contains(fuente, []byte(prohibido)) {
			t.Errorf("zip.go contiene %q", prohibido)
		}
	}
}

// fuenteCorta espera a que termine el contexto y devuelve su error.
type fuenteCorta struct {
	ctx     context.Context
	cerrada int
}

func (f *fuenteCorta) Read(p []byte) (int, error) {
	<-f.ctx.Done()
	return 0, f.ctx.Err()
}

func (f *fuenteCorta) Close() error {
	f.cerrada++
	return nil
}

// TestClienteCorta servido por HTTP: al cerrar el cliente, EscribirZip vuelve
// con context.Canceled, la fuente en curso se cierra y no se abre la
// siguiente.
func TestClienteCorta(t *testing.T) {
	for intento := 0; intento < 20; intento++ {
		var fuente1 *fuenteCorta
		var abrio2 bool
		entradas := []Entrada{
			{Nombre: "0", Abrir: func(context.Context) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(datos(5000))), nil
			}},
			{Nombre: "1", Abrir: func(ctx context.Context) (io.ReadCloser, error) {
				fuente1 = &fuenteCorta{ctx: ctx}
				return fuente1, nil
			}},
			{Nombre: "2", Abrir: func(context.Context) (io.ReadCloser, error) {
				abrio2 = true
				return io.NopCloser(strings.NewReader("")), nil
			}},
		}
		resultado := make(chan error, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			resultado <- EscribirZip(r.Context(), destinoFlush{w: w}, entradas, fechaPrueba)
		}))

		respuesta, err := http.Get(srv.URL)
		if err != nil {
			srv.Close()
			t.Fatalf("intento %d: http.Get falló: %v", intento, err)
		}
		un := make([]byte, 1)
		if _, err := io.ReadFull(respuesta.Body, un); err != nil {
			respuesta.Body.Close()
			srv.Close()
			t.Fatalf("intento %d: no se pudo leer un byte: %v", intento, err)
		}
		respuesta.Body.Close()

		select {
		case err := <-resultado:
			if err != context.Canceled {
				t.Errorf("intento %d: EscribirZip devolvió %v, se esperaba context.Canceled", intento, err)
			}
		case <-time.After(time.Second):
			srv.Close()
			t.Fatalf("intento %d: EscribirZip no volvió tras cortar el cliente", intento)
		}
		if fuente1 == nil {
			t.Errorf("intento %d: no se abrió la fuente 1", intento)
		} else if fuente1.cerrada != 1 {
			t.Errorf("intento %d: la fuente 1 se cerró %d veces, se esperaba 1", intento, fuente1.cerrada)
		}
		if abrio2 {
			t.Errorf("intento %d: se abrió la entrada 2", intento)
		}
		srv.Close()
	}
}
