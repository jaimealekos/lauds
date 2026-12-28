package feed_test

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/podcasts/feed"
)

// leerTestdata carga un feed de ejemplo de testdata.
func leerTestdata(t *testing.T, nombre string) []byte {
	t.Helper()
	datos, err := os.ReadFile(filepath.Join("testdata", nombre))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/%s: %v", nombre, err)
	}
	return datos
}

// parsearTestdata lee un feed de testdata y falla si hay error.
func parsearTestdata(t *testing.T, nombre, url string) feed.Canal {
	t.Helper()
	canal, err := feed.Leer(strings.NewReader(string(leerTestdata(t, nombre))), url)
	if err != nil {
		t.Fatalf("Leer(%s) devolvió error: %v", nombre, err)
	}
	return canal
}

// idEsperado reproduce el id de la arquitectura para comprobarlo aparte.
func idEsperado(partes ...string) string {
	suma := sha1.Sum([]byte(strings.Join(partes, "")))
	return hex.EncodeToString(suma[:8])
}

// TestApple cubre un feed de estilo Apple con itunes y content: campos del
// canal, duración hh:mm:ss, notas de content:encoded, temporada y número, y que
// el episodio sin enclosure se descarta.
func TestApple(t *testing.T) {
	const url = "https://radio.example.com/feed.xml"
	canal := parsearTestdata(t, "apple.xml", url)

	if canal.ID != idEsperado(url) {
		t.Errorf("ID = %q, se esperaba %q", canal.ID, idEsperado(url))
	}
	if canal.Titulo != "Historia de la Radio" {
		t.Errorf("Titulo = %q", canal.Titulo)
	}
	if canal.Autor != "Marta Ruiz" {
		t.Errorf("Autor = %q, se esperaba Marta Ruiz", canal.Autor)
	}
	if !strings.Contains(canal.Descripcion, "por la radio") {
		t.Errorf("Descripcion = %q", canal.Descripcion)
	}
	if canal.Web != "https://radio.example.com" {
		t.Errorf("Web = %q", canal.Web)
	}
	if canal.Portada != "https://radio.example.com/portada.jpg" {
		t.Errorf("Portada = %q", canal.Portada)
	}
	if len(canal.Episodios) != 2 {
		t.Fatalf("episodios = %d, se esperaban 2 (el item sin enclosure se descarta)", len(canal.Episodios))
	}

	primero := canal.Episodios[0]
	if primero.ID != idEsperado(canal.ID, "apple-ep-1") {
		t.Errorf("ID del episodio = %q", primero.ID)
	}
	if primero.Podcast != canal.ID || primero.GUID != "apple-ep-1" {
		t.Errorf("podcast/guid = %q/%q", primero.Podcast, primero.GUID)
	}
	if primero.Titulo != "01 - Los primeros años" {
		t.Errorf("Titulo = %q", primero.Titulo)
	}
	fecha, err := time.Parse(time.RFC1123Z, "Tue, 01 Oct 2024 10:00:00 +0000")
	if err != nil {
		t.Fatal(err)
	}
	if primero.Fecha != fecha.Unix() {
		t.Errorf("Fecha = %d, se esperaba %d", primero.Fecha, fecha.Unix())
	}
	if primero.Duracion != 3723 {
		t.Errorf("Duracion = %d, se esperaba 3723", primero.Duracion)
	}
	if primero.Audio != "https://cdn.example.com/radio/01.mp3" || primero.Tipo != "audio/mpeg" {
		t.Errorf("audio/tipo = %q/%q", primero.Audio, primero.Tipo)
	}
	if primero.Bytes != 12345678 {
		t.Errorf("Bytes = %d", primero.Bytes)
	}
	if !strings.Contains(primero.Notas, "<p>Hablamos de los primeros") {
		t.Errorf("Notas = %q, se esperaba el content:encoded", primero.Notas)
	}
	if primero.Enlace != "https://radio.example.com/01" || primero.Imagen != "https://cdn.example.com/radio/01.jpg" {
		t.Errorf("enlace/imagen = %q/%q", primero.Enlace, primero.Imagen)
	}
	if primero.Temporada != 1 || primero.Numero != 1 {
		t.Errorf("temporada/número = %d/%d", primero.Temporada, primero.Numero)
	}

	// Sin content:encoded, las notas son la description; fecha sin día de la
	// semana y duración mm:ss.
	segundo := canal.Episodios[1]
	fecha2, err := time.Parse("2 Jan 2006 15:04:05 -0700", "2 Oct 2024 10:00:00 +0000")
	if err != nil {
		t.Fatal(err)
	}
	if segundo.Fecha != fecha2.Unix() {
		t.Errorf("fecha del segundo = %d, se esperaba %d", segundo.Fecha, fecha2.Unix())
	}
	if segundo.Duracion != 2730 {
		t.Errorf("duración del segundo = %d, se esperaba 2730", segundo.Duracion)
	}
	if segundo.Notas != "Segundo episodio & la banda sonora." {
		t.Errorf("notas del segundo = %q", segundo.Notas)
	}
}

// TestIvoox cubre el autor de managingEditor cuando no hay itunes:author, la
// portada de image/url, el id por la URL del audio cuando no hay guid y el
// length no numérico (0).
func TestIvoox(t *testing.T) {
	canal := parsearTestdata(t, "ivoox.xml", "https://ivoox.example.com/noches/feed")

	if canal.Autor != "ciencia@example.com (Luis Vera)" {
		t.Errorf("Autor = %q, se esperaba el managingEditor", canal.Autor)
	}
	if canal.Portada != "https://ivoox.example.com/noches.jpg" {
		t.Errorf("Portada = %q, se esperaba image/url", canal.Portada)
	}
	if len(canal.Episodios) != 2 {
		t.Fatalf("episodios = %d, se esperaban 2", len(canal.Episodios))
	}
	if canal.Episodios[0].Duracion != 1930 {
		t.Errorf("duración mm:ss = %d, se esperaba 1930", canal.Episodios[0].Duracion)
	}

	sinGUID := canal.Episodios[1]
	if sinGUID.GUID != "" {
		t.Errorf("GUID = %q, se esperaba vacío", sinGUID.GUID)
	}
	esperado := idEsperado(canal.ID, sinGUID.Audio)
	if sinGUID.ID != esperado {
		t.Errorf("ID sin guid = %q, se esperaba el del audio %q", sinGUID.ID, esperado)
	}
	if sinGUID.Fecha != 0 {
		t.Errorf("Fecha = %d, se esperaba 0", sinGUID.Fecha)
	}
	if sinGUID.Bytes != 0 {
		t.Errorf("Bytes = %d, se esperaba 0 con length no numérico", sinGUID.Bytes)
	}
}

// TestCapitulos cubre podcast:chapters y la preferencia de transcripción:
// application/json por delante de text/vtt y de x-subrip, y los tipos
// desconocidos ignorados.
func TestCapitulos(t *testing.T) {
	canal := parsearTestdata(t, "capitulos.xml", "https://cap.example.com/feed")

	if len(canal.Episodios) != 1 {
		t.Fatalf("episodios = %d, se esperaba 1", len(canal.Episodios))
	}
	episodio := canal.Episodios[0]
	if episodio.Capitulos != "https://cap.example.com/1.chapters.json" {
		t.Errorf("Capitulos = %q", episodio.Capitulos)
	}
	if episodio.Transcripcion == nil {
		t.Fatal("Transcripcion = nil, se esperaba application/json")
	}
	if episodio.Transcripcion.URL != "https://cap.example.com/1.json" || episodio.Transcripcion.Tipo != "application/json" {
		t.Errorf("Transcripcion = %+v", *episodio.Transcripcion)
	}
	if episodio.Duracion != 3600 {
		t.Errorf("Duracion = %d, se esperaba 3600", episodio.Duracion)
	}
}

// TestISO cubre la conversión desde ISO-8859-1 y que un episodio sin fecha
// queda con fecha 0.
func TestISO(t *testing.T) {
	canal := parsearTestdata(t, "iso.xml", "https://iso.example.com/feed")

	if canal.Titulo != "Cañón Sonoro" {
		t.Errorf("Titulo = %q, se esperaba Cañón Sonoro", canal.Titulo)
	}
	if canal.Autor != "Jesús Ibáñez" {
		t.Errorf("Autor = %q, se esperaba Jesús Ibáñez", canal.Autor)
	}
	if !strings.Contains(canal.Descripcion, "grabado en España") {
		t.Errorf("Descripcion = %q", canal.Descripcion)
	}
	if len(canal.Episodios) != 1 {
		t.Fatalf("episodios = %d, se esperaba 1", len(canal.Episodios))
	}
	if canal.Episodios[0].Fecha != 0 {
		t.Errorf("Fecha = %d, se esperaba 0", canal.Episodios[0].Fecha)
	}
	if canal.Episodios[0].Duracion != 125 {
		t.Errorf("Duracion = %d, se esperaba 125", canal.Episodios[0].Duracion)
	}
}

// TestEntidadesHTMLSueltas cubre que &nbsp; y &laquo;/&raquo; se descodifican.
func TestEntidadesHTMLSueltas(t *testing.T) {
	canal := parsearTestdata(t, "apple.xml", "https://radio.example.com/feed.xml")
	if !strings.Contains(canal.Descripcion, "\u00a0") {
		t.Errorf("Descripcion = %q, se esperaba un espacio duro", canal.Descripcion)
	}
	if !strings.Contains(canal.Descripcion, "«de siempre»") {
		t.Errorf("Descripcion = %q, se esperaban las comillas angulares", canal.Descripcion)
	}
}

// TestAmpersandSuelto cubre un `&` que no forma ninguna entidad: se escapa y el
// feed se puede leer.
func TestAmpersandSuelto(t *testing.T) {
	const documento = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>Rock & Roll</title>
    <description>Raro & curioso</description>
    <item>
      <title>Uno</title>
      <enclosure url="https://x.example/1.mp3" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if canal.Titulo != "Rock & Roll" || canal.Descripcion != "Raro & curioso" {
		t.Errorf("título/descripción = %q/%q", canal.Titulo, canal.Descripcion)
	}
}

// TestEntidadesEnCDATA cubre los títulos de esRadio («La noche de Cuesta»), que
// meten entidades HTML dentro de un CDATA, y una entidad escapada dos veces.
func TestEntidadesEnCDATA(t *testing.T) {
	const documento = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title><![CDATA[Tom &amp; Jerry]]></title>
    <item>
      <title><![CDATA[&quot;Esta vez&quot;: el &#039;no&#039; de Sánchez]]></title>
      <enclosure url="https://x.example/1.mp3" type="audio/mpeg"/>
    </item>
    <item>
      <title>Doble &amp;amp;quot;escape&amp;amp;quot; &amp; AT&amp;T</title>
      <enclosure url="https://x.example/2.mp3" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if canal.Titulo != "Tom & Jerry" {
		t.Errorf("título del canal = %q", canal.Titulo)
	}
	if got := canal.Episodios[0].Titulo; got != `"Esta vez": el 'no' de Sánchez` {
		t.Errorf("título 1 = %q", got)
	}
	if got := canal.Episodios[1].Titulo; got != `Doble "escape" & AT&T` {
		t.Errorf("título 2 = %q", got)
	}
}

// TestDuracionFormatos cubre las tres formas de itunes:duration.
func TestDuracionFormatos(t *testing.T) {
	casos := map[string]int{"90": 90, "01:30": 90, "00:01:30": 90, "1:02:03": 3723, "": 0, "malo": 0}
	for duracion, esperado := range casos {
		documento := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><title>x</title>
<item><title>x</title><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/><itunes:duration>` + duracion + `</itunes:duration></item>
</channel></rss>`
		canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
		if err != nil {
			t.Fatalf("duración %q: %v", duracion, err)
		}
		if canal.Episodios[0].Duracion != esperado {
			t.Errorf("duración %q = %d, se esperaba %d", duracion, canal.Episodios[0].Duracion, esperado)
		}
	}
}

// TestFechasSinDiaDeLaSemana cubre pubDate con y sin día de la semana y una
// fecha inválida (0).
func TestFechasSinDiaDeLaSemana(t *testing.T) {
	casos := []struct {
		fecha    string
		esperado int64
	}{
		{"Mon, 07 Oct 2024 12:00:00 GMT", 1728302400},
		{"07 Oct 2024 12:00:00 GMT", 1728302400},
		{"Mon, 07 Oct 2024 12:00:00 +0000", 1728302400},
		{"2024-10-07T12:00:00Z", 1728302400},
		{"no es fecha", 0},
	}
	for _, caso := range casos {
		documento := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><title>x</title>
<item><title>x</title><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/><pubDate>` + caso.fecha + `</pubDate></item>
</channel></rss>`
		canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
		if err != nil {
			t.Fatalf("fecha %q: %v", caso.fecha, err)
		}
		if canal.Episodios[0].Fecha != caso.esperado {
			t.Errorf("fecha %q = %d, se esperaba %d", caso.fecha, canal.Episodios[0].Fecha, caso.esperado)
		}
	}
}

// TestFeedSinEpisodios cubre un canal sin items: devuelve una lista vacía, no
// nil, y un canal vacío no es error.
func TestFeedSinEpisodios(t *testing.T) {
	const documento = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Vacío</title></channel></rss>`
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if canal.Episodios == nil || len(canal.Episodios) != 0 {
		t.Errorf("Episodios = %v, se esperaba lista vacía", canal.Episodios)
	}
}

// TestFeedNoXML cubre que un contenido que no es RSS da error en castellano.
func TestFeedNoXML(t *testing.T) {
	if _, err := feed.Leer(strings.NewReader("esto no es un feed"), "https://x.example/feed"); err == nil {
		t.Fatal("se esperaba error")
	}
}

// rellenoInfinito genera bytes 'a' sin fin, para las pruebas de tope.
type rellenoInfinito struct{}

func (rellenoInfinito) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

// TestEntidadDesconocida cubre una entidad XML que no conocemos: debe salir
// literal `&foo;`, sin perder el texto.
func TestEntidadDesconocida(t *testing.T) {
	const documento = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>x</title>
<description>Texto &foo; raro &amp; más</description>
<item><title>x</title><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/></item>
</channel></rss>`
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if canal.Descripcion != "Texto &foo; raro & más" {
		t.Errorf("Descripcion = %q, se esperaba la entidad literal", canal.Descripcion)
	}
}

// TestTemporadaNoNumerica cubre que un itunes:season/episode de texto no tumba
// el feed y queda en 0.
func TestTemporadaNoNumerica(t *testing.T) {
	const documento = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
<channel><title>x</title>
<item><title>x</title><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/>
<itunes:season>Temporada 2</itunes:season><itunes:episode>Especial</itunes:episode></item>
</channel></rss>`
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if len(canal.Episodios) != 1 {
		t.Fatalf("episodios = %d, se esperaba 1", len(canal.Episodios))
	}
	if canal.Episodios[0].Temporada != 0 || canal.Episodios[0].Numero != 0 {
		t.Errorf("temporada/número = %d/%d, se esperaban 0/0", canal.Episodios[0].Temporada, canal.Episodios[0].Numero)
	}
}

// TestPaginaHTML cubre que un documento sin canal RSS da error explícito.
func TestPaginaHTML(t *testing.T) {
	const pagina = `<!DOCTYPE html><html><head><title>Una web</title></head><body>Hola</body></html>`
	if _, err := feed.Leer(strings.NewReader(pagina), "https://x.example/pagina"); err == nil {
		t.Fatal("se esperaba error por no ser un feed")
	}
}

// TestEnclosureNoAudio cubre que un PDF o un vídeo se descartan, y que un
// enclosure sin tipo se acepta si la URL tiene extensión de audio.
func TestEnclosureNoAudio(t *testing.T) {
	const documento = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>x</title>
<item><title>pdf</title><enclosure url="https://x.example/a.pdf" type="application/pdf"/></item>
<item><title>vídeo</title><enclosure url="https://x.example/b.mp4" type="video/mp4"/></item>
<item><title>sin tipo</title><enclosure url="https://x.example/c.mp3"/></item>
<item><title>audio</title><enclosure url="https://x.example/d.m4a" type="audio/mp4"/></item>
</channel></rss>`
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if len(canal.Episodios) != 2 {
		t.Fatalf("episodios = %d, se esperaban 2 (solo los de audio)", len(canal.Episodios))
	}
	if canal.Episodios[0].Titulo != "sin tipo" || canal.Episodios[1].Titulo != "audio" {
		t.Errorf("episodios = %q/%q", canal.Episodios[0].Titulo, canal.Episodios[1].Titulo)
	}
}

// TestTopeFeed cubre que un contenido que pasa de 20 MB da error explícito.
func TestTopeFeed(t *testing.T) {
	_, err := feed.Leer(rellenoInfinito{}, "https://x.example/feed")
	if err == nil || !strings.Contains(err.Error(), "pasa de 20 MB") {
		t.Fatalf("err = %v, se esperaba el error del tope de 20 MB", err)
	}
}

// TestZonasHorarias cubre abreviaturas conocidas y una desconocida (fecha 0).
func TestZonasHorarias(t *testing.T) {
	casos := []struct {
		fecha    string
		esperado int64
	}{
		{"Mon, 07 Oct 2024 12:00:00 CEST", time.Date(2024, 10, 7, 12, 0, 0, 0, time.FixedZone("CEST", 7200)).Unix()},
		{"Mon, 07 Oct 2024 12:00:00 PDT", time.Date(2024, 10, 7, 12, 0, 0, 0, time.FixedZone("PDT", -7*3600)).Unix()},
		{"Mon, 07 Oct 2024 12:00:00 XYZ", 0},
	}
	for _, caso := range casos {
		documento := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>x</title>
<item><title>x</title><enclosure url="https://x.example/1.mp3" type="audio/mpeg"/><pubDate>` + caso.fecha + `</pubDate></item>
</channel></rss>`
		canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
		if err != nil {
			t.Fatalf("fecha %q: %v", caso.fecha, err)
		}
		if canal.Episodios[0].Fecha != caso.esperado {
			t.Errorf("fecha %q = %d, se esperaba %d", caso.fecha, canal.Episodios[0].Fecha, caso.esperado)
		}
	}
}

// TestWindows1252 cubre la conversión desde Windows-1252: comillas tipográficas
// y euro (bytes que ISO-8859-1 dibujaría como control).
func TestWindows1252(t *testing.T) {
	documento := "<?xml version=\"1.0\" encoding=\"windows-1252\"?>\n" +
		"<rss version=\"2.0\"><channel><title>\x93Caf\xe9\x94</title>" +
		"<item><title>x</title><enclosure url=\"https://x.example/1.mp3\" type=\"audio/mpeg\"/></item>" +
		"</channel></rss>"
	canal, err := feed.Leer(strings.NewReader(documento), "https://x.example/feed")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if canal.Titulo != "\u201cCaf\u00e9\u201d" {
		t.Errorf("Titulo = %q, se esperaba con comillas tipográficas", canal.Titulo)
	}
}

// TestIDDeFeedEstable comprueba que el id no cambia mientras no cambie la URL.
func TestIDDeFeedEstable(t *testing.T) {
	const url = "https://x.example/feed"
	if feed.IDDeFeed(url) != feed.IDDeFeed("  "+url+"  ") {
		t.Errorf("el id debería ignorar los espacios de los extremos")
	}
	if feed.IDDeFeed(url) == feed.IDDeFeed(url+"/2") {
		t.Errorf("dos feeds distintos no pueden compartir id")
	}
}
