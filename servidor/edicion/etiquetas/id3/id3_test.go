package id3

import (
	"bytes"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// --- constructores de ficheros de prueba ---

// normal arma el entero normal de 4 bytes (v2.3).
func normal(n int) []byte {
	return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
}

// etiqueta arma una etiqueta ID3v2 con la versión, los flags y el cuerpo dados.
func etiqueta(version int, flags byte, cuerpo []byte) []byte {
	e := []byte{'I', 'D', '3', byte(version), 0, flags}
	e = append(e, escribirSyncsafe(len(cuerpo))...)
	return append(e, cuerpo...)
}

// marco arma un frame completo para la versión indicada.
func marco(version int, id string, flags uint16, datos []byte) []byte {
	m := []byte(id)
	if version == 4 {
		m = append(m, escribirSyncsafe(len(datos))...)
	} else {
		m = append(m, normal(len(datos))...)
	}
	m = append(m, byte(flags>>8), byte(flags))
	return append(m, datos...)
}

// textoUTF8 arma el cuerpo de un frame de texto en UTF-8.
func textoUTF8(s string) []byte {
	return append([]byte{3}, []byte(s)...)
}

// utf16Be arma unidades UTF-16 big-endian sin BOM.
func utf16Be(s string) []byte {
	unidades := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(unidades)*2)
	for _, u := range unidades {
		out = append(out, byte(u>>8), byte(u))
	}
	return out
}

// sincronizar aplica la desincronización: inserta un 0x00 tras cada 0xFF.
func sincronizar(datos []byte) []byte {
	var out []byte
	for _, b := range datos {
		out = append(out, b)
		if b == 0xFF {
			out = append(out, 0x00)
		}
	}
	return out
}

// audio genera 4.000 bytes pseudoaleatorios con semilla fija que empiezan por
// la cabecera de un frame MPEG.
func audio() []byte {
	a := make([]byte, 4000)
	rand.New(rand.NewSource(7)).Read(a)
	a[0], a[1] = 0xFF, 0xFB
	return a
}

// id3v1 arma una etiqueta ID3v1 de 128 bytes del final.
func id3v1() []byte {
	b := make([]byte, 128)
	copy(b, "TAG")
	copy(b[3:], "Cancion de prueba")
	return b
}

// fichero junta las partes en un MP3 en el directorio temporal de la prueba.
func fichero(t *testing.T, partes ...[]byte) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "prueba.mp3")
	var todo []byte
	for _, p := range partes {
		todo = append(todo, p...)
	}
	if err := os.WriteFile(ruta, todo, 0o644); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	return ruta
}

// leerFichero lee el fichero entero.
func leerFichero(t *testing.T, ruta string) []byte {
	t.Helper()
	b, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", ruta, err)
	}
	return b
}

// hayTemporal dice si quedó el temporal de reescritura.
func hayTemporal(ruta string) bool {
	_, err := os.Stat(filepath.Join(filepath.Dir(ruta), "."+filepath.Base(ruta)+".lauds-tmp"))
	return err == nil
}

// datosFrame devuelve los datos del primer frame con ese id.
func datosFrame(e Etiqueta, id string) []byte {
	for _, f := range e.Frames {
		if f.ID == id {
			return f.Datos
		}
	}
	return nil
}

// --- criterios de aceptación ---

func TestV24Texto(t *testing.T) {
	cuerpo := marco(4, "TIT2", 0, textoUTF8("Uno"))
	cuerpo = append(cuerpo, marco(4, "TPE1", 0, textoUTF8("A"))...)
	cuerpo = append(cuerpo, marco(4, "TRCK", 0, textoUTF8("3/12"))...)
	ruta := fichero(t, etiqueta(4, 0, cuerpo), audio())

	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if e.Version != 4 {
		t.Fatalf("Version = %d, se esperaba 4", e.Version)
	}
	if got := e.Texto("TIT2"); got != "Uno" {
		t.Fatalf("Texto(TIT2) = %q, se esperaba %q", got, "Uno")
	}
	if got := e.Texto("TRCK"); got != "3/12" {
		t.Fatalf("Texto(TRCK) = %q, se esperaba %q", got, "3/12")
	}
}

func TestV23UTF16Latin1YAnio(t *testing.T) {
	// «Uno» en UTF-16 little-endian con BOM.
	titulo := []byte{1, 0xFF, 0xFE, 'U', 0, 'n', 0, 'o', 0}
	album := []byte{0, 'A', 0xF1, 'o'} // «Año» con ñ en ISO-8859-1
	cuerpo := marco(3, "TIT2", 0, titulo)
	cuerpo = append(cuerpo, marco(3, "TALB", 0, album)...)
	cuerpo = append(cuerpo, marco(3, "TYER", 0, textoUTF8("1979"))...)
	ruta := fichero(t, etiqueta(3, 0, cuerpo), audio())

	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if got := e.Texto("TIT2"); got != "Uno" {
		t.Fatalf("Texto(TIT2) = %q, se esperaba %q", got, "Uno")
	}
	if got := e.Texto("TALB"); got != "Año" {
		t.Fatalf("Texto(TALB) = %q, se esperaba %q", got, "Año")
	}
	if got := e.Texto("TDRC"); got != "1979" {
		t.Fatalf("Texto(TDRC) = %q, se esperaba %q", got, "1979")
	}
}

func TestCodificacion2YVariosValores(t *testing.T) {
	cuerpo := marco(4, "TIT2", 0, append([]byte{2}, utf16Be("Canción")...))
	cuerpo = append(cuerpo, marco(4, "TPE1", 0, textoUTF8("A\x00B"))...)
	ruta := fichero(t, etiqueta(4, 0, cuerpo), audio())

	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if got := e.Texto("TIT2"); got != "Canción" {
		t.Fatalf("Texto(TIT2) = %q, se esperaba %q", got, "Canción")
	}
	if got := e.Texto("TPE1"); got != "A/B" {
		t.Fatalf("Texto(TPE1) = %q, se esperaba %q", got, "A/B")
	}
}

func TestDesincronizacion(t *testing.T) {
	// v2.3: desincronización de toda la etiqueta por bandera de cabecera.
	cuerpo23 := marco(3, "TIT2", 0, []byte{0, 'A', 0xFF, 'B'})
	ruta23 := fichero(t, etiqueta(3, 0x80, sincronizar(cuerpo23)), audio())
	e23, err := Leer(ruta23)
	if err != nil {
		t.Fatalf("Leer v2.3 devolvió error: %v", err)
	}
	if got := e23.Texto("TIT2"); got != "AÿB" {
		t.Fatalf("v2.3 desincronizada: Texto(TIT2) = %q, se esperaba %q", got, "AÿB")
	}

	// v2.4: desincronización del frame más indicador de longitud.
	carga := []byte{0, 'A', 0xFF, 'B'}
	datos := append(escribirSyncsafe(len(carga)), carga...)
	cuerpo24 := marco(4, "TIT2", 0x0003, sincronizar(datos))
	ruta24 := fichero(t, etiqueta(4, 0, cuerpo24), audio())
	e24, err := Leer(ruta24)
	if err != nil {
		t.Fatalf("Leer v2.4 devolvió error: %v", err)
	}
	if got := e24.Texto("TIT2"); got != "AÿB" {
		t.Fatalf("v2.4 desincronizada: Texto(TIT2) = %q, se esperaba %q", got, "AÿB")
	}
}

func TestCabeceraExtendida(t *testing.T) {
	// v2.3: el tamaño no se cuenta.
	ext23 := append(normal(6), make([]byte, 6)...)
	cuerpo23 := append(ext23, marco(3, "TIT2", 0, textoUTF8("Uno"))...)
	ruta23 := fichero(t, etiqueta(3, 0x40, cuerpo23), audio())
	e23, err := Leer(ruta23)
	if err != nil {
		t.Fatalf("Leer v2.3 devolvió error: %v", err)
	}
	if got := e23.Texto("TIT2"); got != "Uno" {
		t.Fatalf("v2.3 con cabecera extendida: Texto(TIT2) = %q", got)
	}

	// v2.4: el tamaño se cuenta a sí mismo.
	ext24 := append(escribirSyncsafe(6), 0, 0)
	cuerpo24 := append(ext24, marco(4, "TIT2", 0, textoUTF8("Uno"))...)
	ruta24 := fichero(t, etiqueta(4, 0x40, cuerpo24), audio())
	e24, err := Leer(ruta24)
	if err != nil {
		t.Fatalf("Leer v2.4 devolvió error: %v", err)
	}
	if got := e24.Texto("TIT2"); got != "Uno" {
		t.Fatalf("v2.4 con cabecera extendida: Texto(TIT2) = %q", got)
	}
}

func TestTXXXyUFID(t *testing.T) {
	txxx := append([]byte{0}, []byte("MusicBrainz Album Id")...)
	txxx = append(txxx, 0)
	txxx = append(txxx, []byte("abc-123")...)

	ufid := append([]byte(DuenoMusicBrainz), 0)
	ufid = append(ufid, []byte("rec-1")...)

	cuerpo := marco(4, "TXXX", 0, txxx)
	cuerpo = append(cuerpo, marco(4, "UFID", 0, ufid)...)
	ruta := fichero(t, etiqueta(4, 0, cuerpo), audio())

	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if got := e.TextoUsuario("musicbrainz album id"); got != "abc-123" {
		t.Fatalf("TextoUsuario = %q, se esperaba %q", got, "abc-123")
	}
	if got := e.UFID(DuenoMusicBrainz); got != "rec-1" {
		t.Fatalf("UFID = %q, se esperaba %q", got, "rec-1")
	}
}

func TestAPIC(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}
	datos := append([]byte{0}, []byte("image/jpeg")...)
	datos = append(datos, 0, 3)
	datos = append(datos, []byte("portada")...)
	datos = append(datos, 0)
	datos = append(datos, jpeg...)
	ruta := fichero(t, etiqueta(4, 0, marco(4, "APIC", 0, datos)), audio())

	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	imgs := e.Imagenes()
	if len(imgs) != 1 {
		t.Fatalf("Imagenes() devolvió %d, se esperaba 1", len(imgs))
	}
	if imgs[0].Tipo != TipoPortada || imgs[0].Mime != "image/jpeg" || imgs[0].Descripcion != "portada" {
		t.Fatalf("APIC leído mal: %+v", imgs[0])
	}
	if !bytes.Equal(imgs[0].Datos, jpeg) {
		t.Fatalf("datos del APIC no coinciden")
	}

	png := []byte{0x89, 'P', 'N', 'G', 9, 8}
	e.FijarImagenes([]Imagen{{Tipo: 3, Mime: "image/png", Descripcion: "nueva", Datos: png}})
	if err := Escribir(ruta, e); err != nil {
		t.Fatalf("Escribir devolvió error: %v", err)
	}
	e2, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer tras Escribir devolvió error: %v", err)
	}
	imgs2 := e2.Imagenes()
	if len(imgs2) != 1 || imgs2[0].Mime != "image/png" || !bytes.Equal(imgs2[0].Datos, png) {
		t.Fatalf("APIC tras FijarImagenes mal: %+v", imgs2)
	}
}

func TestGenero(t *testing.T) {
	casos := map[string]string{
		"(17)":     "Rock",
		"17":       "Rock",
		"(17)Rock": "Rock",
		"(RX)":     "Remix",
		"(CR)":     "Cover",
		"(200)":    "200",
		"Jazz":     "Jazz",
	}
	for entrada, esperado := range casos {
		if got := Genero(entrada); got != esperado {
			t.Errorf("Genero(%q) = %q, se esperaba %q", entrada, got, esperado)
		}
	}
}

func TestConvertirV23aV24(t *testing.T) {
	cuerpo := marco(3, "TCOM", 0, textoUTF8("Música"))
	cuerpo = append(cuerpo, marco(3, "COMM", 0, []byte{0, 's', 'p', 'a', 0, 'h', 'i', 0})...)
	cuerpo = append(cuerpo, marco(3, "PRIV", 0, []byte("dueno\x00datos\x01\x02"))...)
	cuerpo = append(cuerpo, marco(3, "TIT2", 0, textoUTF8("Viejo"))...)
	ruta := fichero(t, etiqueta(3, 0, cuerpo), audio())

	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	e.FijarTexto("TIT2", "Nuevo")
	if err := Escribir(ruta, e); err != nil {
		t.Fatalf("Escribir devolvió error: %v", err)
	}
	e2, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer tras Escribir devolvió error: %v", err)
	}
	if e2.Version != 4 {
		t.Fatalf("Version tras reescribir = %d, se esperaba 4", e2.Version)
	}
	if got := e2.Texto("TIT2"); got != "Nuevo" {
		t.Fatalf("Texto(TIT2) = %q, se esperaba %q", got, "Nuevo")
	}
	for _, id := range []string{"TCOM", "COMM", "PRIV"} {
		if !bytes.Equal(datosFrame(e, id), datosFrame(e2, id)) {
			t.Errorf("el frame %s cambió al reescribir", id)
		}
	}
}

func TestEscribirEnSitioYReescritura(t *testing.T) {
	// Cabe en el relleno: no cambia el tamaño, no hay temporal y el audio y el
	// ID3v1 que van tras la etiqueta quedan idénticos.
	base := marco(4, "TIT2", 0, textoUTF8("Viejo"))
	cuerpo := append([]byte{}, base...)
	cuerpo = append(cuerpo, make([]byte, 4096-len(base))...)
	ruta := fichero(t, etiqueta(4, 0, cuerpo), audio(), id3v1())
	orig := leerFichero(t, ruta)
	vViejo := tamCabecera + tamanoSyncsafe(orig[6:10])
	antes, _ := os.Stat(ruta)
	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	e.FijarTexto("TALB", "X")
	if err := Escribir(ruta, e); err != nil {
		t.Fatalf("Escribir en el sitio devolvió error: %v", err)
	}
	despues, _ := os.Stat(ruta)
	if despues.Size() != antes.Size() {
		t.Fatalf("el fichero cambió de tamaño: %d → %d", antes.Size(), despues.Size())
	}
	if hayTemporal(ruta) {
		t.Fatalf("quedó el temporal tras una escritura en el sitio")
	}
	nuevo := leerFichero(t, ruta)
	if declarado := tamanoSyncsafe(nuevo[6:10]); declarado != vViejo-tamCabecera {
		t.Fatalf("tamaño declarado = %d, se esperaba %d", declarado, vViejo-tamCabecera)
	}
	if !bytes.Equal(nuevo[vViejo:], orig[vViejo:]) {
		t.Fatalf("los bytes tras la etiqueta cambiaron en la escritura en el sitio")
	}
	e2, _ := Leer(ruta)
	if got := e2.Texto("TALB"); got != "X" {
		t.Fatalf("Texto(TALB) = %q, se esperaba %q", got, "X")
	}

	// No cabe: reescritura atómica, crece con 4.096 bytes de relleno y el resto
	// (audio + ID3v1) queda idéntico.
	rutaB := fichero(t, etiqueta(4, 0, marco(4, "TIT2", 0, textoUTF8("Viejo"))), audio(), id3v1())
	origB := leerFichero(t, rutaB)
	vViejoB := tamCabecera + tamanoSyncsafe(origB[6:10])
	eB, err := Leer(rutaB)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	eB.FijarTexto("TALB", "Un valor que no cabe en la etiqueta vieja")
	if err := Escribir(rutaB, eB); err != nil {
		t.Fatalf("Escribir atómico devolvió error: %v", err)
	}
	if hayTemporal(rutaB) {
		t.Fatalf("quedó el temporal tras la reescritura")
	}
	nuevoB := leerFichero(t, rutaB)
	if len(nuevoB) <= len(origB) {
		t.Fatalf("el fichero no creció: %d → %d", len(origB), len(nuevoB))
	}
	declaradoB := tamanoSyncsafe(nuevoB[6:10])
	inicioAudio := tamCabecera + declaradoB
	if !bytes.Equal(nuevoB[inicioAudio:], origB[vViejoB:]) {
		t.Fatalf("los bytes tras la etiqueta cambiaron")
	}
	for _, b := range nuevoB[inicioAudio-RellenoAlReescribir : inicioAudio] {
		if b != 0 {
			t.Fatalf("el relleno no son ceros")
		}
	}
}

func TestSinEtiqueta(t *testing.T) {
	a := audio()
	ruta := fichero(t, a)
	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if e.Version != 0 {
		t.Fatalf("Version = %d, se esperaba 0", e.Version)
	}

	e.FijarTexto("TIT2", "Hola")
	if err := Escribir(ruta, e); err != nil {
		t.Fatalf("Escribir devolvió error: %v", err)
	}
	datos := leerFichero(t, ruta)
	if string(datos[:3]) != "ID3" {
		t.Fatalf("no se antepuso la etiqueta")
	}
	declarado := tamanoSyncsafe(datos[6:10])
	if !bytes.Equal(datos[tamCabecera+declarado:], a) {
		t.Fatalf("el audio no quedó idéntico")
	}
	e2, _ := Leer(ruta)
	if got := e2.Texto("TIT2"); got != "Hola" {
		t.Fatalf("Texto(TIT2) = %q, se esperaba %q", got, "Hola")
	}
}

func TestFrameComprimido(t *testing.T) {
	// v2.3 con compresión en las banderas de formato.
	cuerpo := marco(3, "TIT2", 0, textoUTF8("Bueno"))
	cuerpo = append(cuerpo, marco(3, "PRIV", 0x0080, []byte("comprimido"))...)
	ruta := fichero(t, etiqueta(3, 0, cuerpo), audio())
	antes := leerFichero(t, ruta)
	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer con frame comprimido devolvió error: %v", err)
	}
	e.FijarTexto("TIT2", "Otro")
	if err := Escribir(ruta, e); !errors.Is(err, ErrFrameCifrado) {
		t.Fatalf("Escribir devolvió %v, se esperaba ErrFrameCifrado", err)
	}
	if !bytes.Equal(antes, leerFichero(t, ruta)) {
		t.Fatalf("el fichero cambió tras ErrFrameCifrado")
	}

	// v2.4 con la bandera de compresión de v2.4.
	ruta24 := fichero(t, etiqueta(4, 0, marco(4, "PRIV", 0x0008, []byte("comprimido"))), audio())
	e24, err := Leer(ruta24)
	if err != nil {
		t.Fatalf("Leer v2.4 devolvió error: %v", err)
	}
	if err := Escribir(ruta24, e24); !errors.Is(err, ErrFrameCifrado) {
		t.Fatalf("Escribir v2.4 devolvió %v, se esperaba ErrFrameCifrado", err)
	}

	// Cifrado: v2.4 con la bandera 0x0004.
	rutaCif24 := fichero(t, etiqueta(4, 0, marco(4, "PRIV", 0x0004, []byte("cifrado"))), audio())
	antes24 := leerFichero(t, rutaCif24)
	eCif24, err := Leer(rutaCif24)
	if err != nil {
		t.Fatalf("Leer v2.4 cifrado devolvió error: %v", err)
	}
	if err := Escribir(rutaCif24, eCif24); !errors.Is(err, ErrFrameCifrado) {
		t.Fatalf("Escribir v2.4 cifrado devolvió %v, se esperaba ErrFrameCifrado", err)
	}
	if !bytes.Equal(antes24, leerFichero(t, rutaCif24)) {
		t.Fatalf("el fichero cambió tras ErrFrameCifrado (v2.4)")
	}

	// Cifrado: v2.3 con la bandera 0x0040.
	rutaCif23 := fichero(t, etiqueta(3, 0, marco(3, "PRIV", 0x0040, []byte("cifrado"))), audio())
	antes23 := leerFichero(t, rutaCif23)
	eCif23, err := Leer(rutaCif23)
	if err != nil {
		t.Fatalf("Leer v2.3 cifrado devolvió error: %v", err)
	}
	if err := Escribir(rutaCif23, eCif23); !errors.Is(err, ErrFrameCifrado) {
		t.Fatalf("Escribir v2.3 cifrado devolvió %v, se esperaba ErrFrameCifrado", err)
	}
	if !bytes.Equal(antes23, leerFichero(t, rutaCif23)) {
		t.Fatalf("el fichero cambió tras ErrFrameCifrado (v2.3)")
	}
}

func TestErroresDeLectura(t *testing.T) {
	// Versión 2 no admitida.
	rutaV2 := fichero(t, etiqueta(2, 0, textoUTF8("Uno")), audio())
	origV2 := leerFichero(t, rutaV2)
	if _, err := Leer(rutaV2); !errors.Is(err, ErrVersion) {
		t.Fatalf("Leer versión 2 devolvió %v, se esperaba ErrVersion", err)
	}
	if !bytes.Equal(origV2, leerFichero(t, rutaV2)) {
		t.Fatalf("el fichero de versión 2 cambió")
	}

	// Frame cuyo tamaño se sale del cuerpo.
	frame := append([]byte("TIT2"), escribirSyncsafe(1000)...)
	frame = append(frame, 0, 0)
	cuerpo := append(frame, []byte("poco")...)
	rutaFrame := fichero(t, etiqueta(4, 0, cuerpo), audio())
	origFrame := leerFichero(t, rutaFrame)
	if _, err := Leer(rutaFrame); !errors.Is(err, ErrCorrupta) {
		t.Fatalf("Leer con frame que se sale devolvió %v, se esperaba ErrCorrupta", err)
	}
	if !bytes.Equal(origFrame, leerFichero(t, rutaFrame)) {
		t.Fatalf("el fichero con frame que se sale cambió")
	}

	// Tamaño de cuerpo declarado mayor que el fichero.
	rutaFalso := fichero(t, []byte{'I', 'D', '3', 4, 0, 0}, escribirSyncsafe(100), []byte("poco"))
	origFalso := leerFichero(t, rutaFalso)
	if _, err := Leer(rutaFalso); !errors.Is(err, ErrCorrupta) {
		t.Fatalf("Leer con tamaño falso devolvió %v, se esperaba ErrCorrupta", err)
	}
	if !bytes.Equal(origFalso, leerFichero(t, rutaFalso)) {
		t.Fatalf("el fichero con tamaño falso cambió")
	}

	// Cabecera ID3 de menos de 10 bytes.
	rutaCorta := fichero(t, []byte("ID3"))
	origCorta := leerFichero(t, rutaCorta)
	if _, err := Leer(rutaCorta); !errors.Is(err, ErrCorrupta) {
		t.Fatalf("Leer con ID3 corta devolvió %v, se esperaba ErrCorrupta", err)
	}
	if !bytes.Equal(origCorta, leerFichero(t, rutaCorta)) {
		t.Fatalf("el fichero con ID3 corta cambió")
	}

	// Escribir sobre un fichero con etiqueta v2.2 da ErrVersion.
	ruta22 := fichero(t, etiqueta(2, 0, nil), audio())
	if err := Escribir(ruta22, Etiqueta{}); !errors.Is(err, ErrVersion) {
		t.Fatalf("Escribir sobre v2.2 devolvió %v, se esperaba ErrVersion", err)
	}
}

// TestIDDeFrameInvalido comprueba que Escribir rechaza identificadores de frame
// que no son 4 caracteres [A-Z0-9].
func TestIDDeFrameInvalido(t *testing.T) {
	ruta := fichero(t, audio())
	for _, id := range []string{"TIT", "tit2", "TI 2", "TI-2"} {
		if err := Escribir(ruta, Etiqueta{Frames: []Frame{{ID: id, Datos: textoUTF8("x")}}}); err == nil {
			t.Fatalf("Escribir con id %q no devolvió error", id)
		}
	}
}

func TestEmoji(t *testing.T) {
	valor := "Canción 🎵🎸 ñ"
	ruta := fichero(t, audio())
	e, _ := Leer(ruta)
	e.FijarTexto("TIT2", valor)
	if err := Escribir(ruta, e); err != nil {
		t.Fatalf("Escribir devolvió error: %v", err)
	}
	e2, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if got := e2.Texto("TIT2"); got != valor {
		t.Fatalf("ida y vuelta con emoji: %q, se esperaba %q", got, valor)
	}
}

// Aunque la etiqueta quepa en el hueco, el fichero se sustituye entero: un
// corte a mitad de escritura nunca deja el original a medias.
func TestEscribirConHuecoSustituyeElFichero(t *testing.T) {
	base := marco(4, "TIT2", 0, textoUTF8("Viejo"))
	cuerpo := append(append([]byte{}, base...), make([]byte, 4096-len(base))...)
	ruta := fichero(t, etiqueta(4, 0, cuerpo), audio(), id3v1())
	antes, err := os.Stat(ruta)
	if err != nil {
		t.Fatal(err)
	}
	os.SameFile(antes, antes) // en Windows el identificador se lee aquí, no en Stat
	e, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	e.FijarTexto("TALB", "X")
	if err := Escribir(ruta, e); err != nil {
		t.Fatalf("Escribir devolvió error: %v", err)
	}
	despues, err := os.Stat(ruta)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(antes, despues) {
		t.Error("se escribió sobre el fichero abierto")
	}
	if antes.Size() != despues.Size() {
		t.Errorf("cambió el tamaño: %d → %d", antes.Size(), despues.Size())
	}
}

// Las fechas repartidas de v2.3 se funden en un solo TDRC.
func TestFechasV23SeFundenEnTDRC(t *testing.T) {
	pruebas := []struct {
		nombre string
		frames [][2]string
		quiero string
	}{
		{"año, día y hora", [][2]string{{"TYER", "1979"}, {"TDAT", "0105"}, {"TIME", "1230"}}, "1979-05-01T12:30"},
		{"año y día", [][2]string{{"TYER", "1979"}, {"TDAT", "3112"}}, "1979-12-31"},
		{"el día va antes que el año", [][2]string{{"TDAT", "0105"}, {"TYER", "1979"}}, "1979-05-01"},
		{"solo el año", [][2]string{{"TYER", "1979"}}, "1979"},
		{"hora sin día", [][2]string{{"TYER", "1979"}, {"TIME", "1230"}}, "1979"},
		{"día de relleno", [][2]string{{"TYER", "1979"}, {"TDAT", "0000"}}, "1979"},
		{"hora imposible", [][2]string{{"TYER", "1979"}, {"TDAT", "0105"}, {"TIME", "2561"}}, "1979-05-01"},
		{"día sin año", [][2]string{{"TDAT", "0105"}}, ""},
		{"TRDA sin año", [][2]string{{"TRDA", "1979-05"}}, "1979-05"},
		{"TRDA completa al año", [][2]string{{"TYER", "1979"}, {"TRDA", "1979-05-01"}}, "1979-05-01"},
		{"TRDA de otro año", [][2]string{{"TYER", "1979"}, {"TRDA", "1980-05-01"}}, "1979"},
		{"TRDA de texto libre", [][2]string{{"TRDA", "4th-7th June"}}, ""},
		{"TDRC manda", [][2]string{{"TDRC", "2001"}, {"TYER", "1979"}, {"TDAT", "0105"}}, "2001"},
	}
	for _, p := range pruebas {
		t.Run(p.nombre, func(t *testing.T) {
			var cuerpo []byte
			for _, f := range p.frames {
				cuerpo = append(cuerpo, marco(3, f[0], 0, textoUTF8(f[1]))...)
			}
			e, err := Leer(fichero(t, etiqueta(3, 0, cuerpo), audio()))
			if err != nil {
				t.Fatalf("Leer devolvió error: %v", err)
			}
			if got := e.Texto("TDRC"); got != p.quiero {
				t.Errorf("Texto(TDRC) = %q, quería %q", got, p.quiero)
			}
			for _, viejo := range []string{"TYER", "TDAT", "TIME", "TRDA"} {
				if got := e.Texto(viejo); got != "" {
					t.Errorf("sigue %s = %q", viejo, got)
				}
			}
		})
	}
}
