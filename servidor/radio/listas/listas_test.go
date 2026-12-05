package listas

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// leerTestdata carga un fichero de testdata.
func leerTestdata(t *testing.T, nombre string) []byte {
	t.Helper()
	datos, err := os.ReadFile(filepath.Join("testdata", nombre))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/%s: %v", nombre, err)
	}
	return datos
}

// comprobarEntradas compara la lista obtenida con la esperada.
func comprobarEntradas(t *testing.T, obtenidas, esperadas []Entrada) {
	t.Helper()
	if len(obtenidas) != len(esperadas) {
		t.Fatalf("se obtuvieron %d entradas, se esperaban %d: %+v", len(obtenidas), len(esperadas), obtenidas)
	}
	for i := range esperadas {
		if obtenidas[i] != esperadas[i] {
			t.Errorf("entrada %d = %+v, se esperaba %+v", i, obtenidas[i], esperadas[i])
		}
	}
}

// TestLeerM3UExtendido cubre el .m3u de testdata con tvg-logo, group-title,
// #EXTIMG y #EXTGRP.
func TestLeerM3UExtendido(t *testing.T) {
	entradas, err := Leer(leerTestdata(t, "extendida.m3u"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{Nombre: "Radio Uno", URL: "http://streams.test/uno", Logo: "http://logos.test/uno.png", Carpeta: "Jazz"},
		{Nombre: "Radio Dos", URL: "https://streams.test/dos", Carpeta: "Clásica"},
		{Nombre: "Radio Tres", URL: "http://streams.test/tres", Logo: "http://logos.test/tres.png", Carpeta: "Rock"},
	})
}

// TestLeerM3USimple cubre una lista de solo URL: nombre vacío.
func TestLeerM3USimple(t *testing.T) {
	entradas, err := Leer([]byte("#EXTM3U\nhttp://uno.test/a\nhttps://dos.test/b\n"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{URL: "http://uno.test/a"},
		{URL: "https://dos.test/b"},
	})
}

// TestLeerM3UEsquemaMayusculas reconoce el esquema sin distinguir mayúsculas.
func TestLeerM3UEsquemaMayusculas(t *testing.T) {
	entradas, err := Leer([]byte("HTTP://uno.test/a\nHtTpS://dos.test/b\n"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{URL: "HTTP://uno.test/a"},
		{URL: "HtTpS://dos.test/b"},
	})
}

// TestLeerM3UComaEnNombre comprueba que el nombre llega hasta el final aunque
// contenga comas.
func TestLeerM3UComaEnNombre(t *testing.T) {
	entradas, err := Leer([]byte(`#EXTINF:-1,Nombre, con, comas` + "\nhttp://uno.test/a\n"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{{Nombre: "Nombre, con, comas", URL: "http://uno.test/a"}})
}

// TestLeerM3UAtributoTrasMayusculasUnicode cubre el caso que reventaba al
// indexar el texto original con posiciones de strings.ToLower: «Ⱥ» pasa de 2 a
// 3 bytes al bajar a minúsculas, así que los índices de «tvg-logo=» quedaban
// fuera del texto original.
func TestLeerM3UAtributoTrasMayusculasUnicode(t *testing.T) {
	datos := []byte("#EXTINF:-1" + strings.Repeat("Ⱥ", 16) +
		` tvg-logo="http://logos.test/a.png",Radio` + "\nhttp://uno.test/a\n")
	entradas, err := Leer(datos)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{Nombre: "Radio", URL: "http://uno.test/a", Logo: "http://logos.test/a.png"},
	})
}

// TestLeerPLSOrden cubre el .pls de testdata: File2 antes que File1.
func TestLeerPLSOrden(t *testing.T) {
	entradas, err := Leer(leerTestdata(t, "emisoras.pls"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{Nombre: "Radio Uno", URL: "http://streams.test/uno"},
		{Nombre: "Radio Dos", URL: "https://streams.test/dos"},
	})
}

// TestLeerPLSCaseInsensitive reconoce [Playlist] con mayúsculas mezcladas.
func TestLeerPLSCaseInsensitive(t *testing.T) {
	entradas, err := Leer([]byte("[PlayList]\nFile1=http://uno.test/a\nTitle1=Uno\n"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{{Nombre: "Uno", URL: "http://uno.test/a"}})
}

// TestLeerOPMLCarpetas cubre el OPML de testdata con carpetas anidadas.
func TestLeerOPMLCarpetas(t *testing.T) {
	entradas, err := Leer(leerTestdata(t, "carpetas.opml"))
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{Nombre: "Radio Suelta", URL: "http://streams.test/suelta"},
		{Nombre: "Jazz Uno", URL: "http://streams.test/jazz1", Logo: "http://logos.test/jazz1.png", Carpeta: "Jazz"},
		{Nombre: "Jazz Dos", URL: "https://streams.test/jazz2", Carpeta: "Jazz"},
		{Nombre: "Rock Clásico", URL: "http://streams.test/rock", Carpeta: "Clásico"},
	})
}

// TestLeerOPMLAtributosAlternativos cubre url minúscula, title e icon, y el
// nombre de la carpeta heredado.
func TestLeerOPMLAtributosAlternativos(t *testing.T) {
	datos := []byte(`<opml version="2.0"><body><outline text="Carpeta">` +
		`<outline url="http://uno.test" title="Uno" icon="http://logos.test/uno.png"/>` +
		`</outline></body></opml>`)
	entradas, err := Leer(datos)
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{
		{Nombre: "Uno", URL: "http://uno.test", Logo: "http://logos.test/uno.png", Carpeta: "Carpeta"},
	})
}

// TestErrVacia cubre textos sin ninguna URL válida; URLs devuelve nil.
func TestErrVacia(t *testing.T) {
	casos := []string{
		"",
		"   \n  ",
		"ftp://uno.test/x\n",
		"#EXTM3U\nftp://uno.test/x\n",
		"[playlist]\nFile1=ftp://uno.test/x\n",
	}
	for _, texto := range casos {
		entradas, err := Leer([]byte(texto))
		if !errors.Is(err, ErrVacia) {
			t.Errorf("Leer(%q) err = %v, se esperaba ErrVacia", texto, err)
		}
		if entradas != nil {
			t.Errorf("Leer(%q) devolvió %+v, se esperaba nil", texto, entradas)
		}
		if urls := URLs([]byte(texto)); urls != nil {
			t.Errorf("URLs(%q) = %v, se esperaba nil", texto, urls)
		}
	}
}

// TestBOMyCRLF comprueba que el BOM y los finales CRLF no afectan.
func TestBOMyCRLF(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}

	m3u := append(append([]byte{}, bom...), []byte("#EXTM3U\r\n#EXTINF:-1,Nombre\r\nhttp://uno.test/a\r\n")...)
	entradas, err := Leer(m3u)
	if err != nil {
		t.Fatalf("Leer(m3u) devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{{Nombre: "Nombre", URL: "http://uno.test/a"}})

	pls := append(append([]byte{}, bom...), []byte("[playlist]\r\nFile1=http://uno.test/a\r\nTitle1=Uno\r\n")...)
	entradas, err = Leer(pls)
	if err != nil {
		t.Fatalf("Leer(pls) devolvió error: %v", err)
	}
	comprobarEntradas(t, entradas, []Entrada{{Nombre: "Uno", URL: "http://uno.test/a"}})
}

// TestURLs devuelve las URL en orden.
func TestURLs(t *testing.T) {
	urls := URLs([]byte("#EXTM3U\n#EXTINF:-1,Uno\nhttp://uno.test/a\nhttps://dos.test/b\n"))
	esperadas := []string{"http://uno.test/a", "https://dos.test/b"}
	if len(urls) != len(esperadas) {
		t.Fatalf("URLs = %v, se esperaba %v", urls, esperadas)
	}
	for i := range esperadas {
		if urls[i] != esperadas[i] {
			t.Errorf("URLs[%d] = %q, se esperaba %q", i, urls[i], esperadas[i])
		}
	}
}

// TestOPMLRoto exige el error con el prefijo indicado.
func TestOPMLRoto(t *testing.T) {
	_, err := Leer([]byte(`<opml><body><outline text="x"></body></opml>`))
	if err == nil {
		t.Fatal("se esperaba error")
	}
	if !strings.HasPrefix(err.Error(), "El OPML no es XML válido: ") {
		t.Errorf("err = %q, se esperaba el prefijo %q", err.Error(), "El OPML no es XML válido: ")
	}
}

// TestIdaYVuelta escribe y vuelve a leer los tres formatos con nombres que
// llevan &, <, comillas y tildes. El orden es el canónico del OPML.
func TestIdaYVuelta(t *testing.T) {
	entradas := []Entrada{
		{Nombre: `Suelta & <ñ> "x"`, URL: "http://suelta.test/a"},
		{Nombre: `Jazz "uno" & <2>`, URL: "http://jazz.test/uno", Logo: "http://logos.test/jazz.png", Carpeta: "Jazz"},
		{Nombre: "Jazz dos", URL: "https://jazz.test/dos", Carpeta: "Jazz"},
		{Nombre: "Rock ñ", URL: "http://rock.test/a", Carpeta: "Rock"},
	}

	t.Run("m3u", func(t *testing.T) {
		obtenidas, err := Leer(EscribirM3U(entradas))
		if err != nil {
			t.Fatalf("Leer devolvió error: %v", err)
		}
		comprobarEntradas(t, obtenidas, entradas)
	})

	t.Run("pls", func(t *testing.T) {
		// El .pls no guarda logo ni carpeta: solo sobreviven nombre y URL.
		soloNombreYURL := make([]Entrada, 0, len(entradas))
		for _, entrada := range entradas {
			soloNombreYURL = append(soloNombreYURL, Entrada{Nombre: entrada.Nombre, URL: entrada.URL})
		}
		obtenidas, err := Leer(EscribirPLS(entradas))
		if err != nil {
			t.Fatalf("Leer devolvió error: %v", err)
		}
		comprobarEntradas(t, obtenidas, soloNombreYURL)
	})

	t.Run("opml", func(t *testing.T) {
		obtenidas, err := Leer(EscribirOPML(entradas, `Mis & <radios>`))
		if err != nil {
			t.Fatalf("Leer devolvió error: %v", err)
		}
		comprobarEntradas(t, obtenidas, entradas)
	})
}

// TestEscrituraSinSaltos: los saltos de línea de los campos no rompen las
// líneas del M3U ni del PLS.
func TestEscrituraSinSaltos(t *testing.T) {
	entrada := Entrada{
		Nombre:  "Uno\nDos",
		URL:     "http://uno.test/a\r\n",
		Carpeta: "Ja\nzz",
		Logo:    "http://l/x.png\n",
	}

	m3u := string(EscribirM3U([]Entrada{entrada}))
	if strings.Contains(m3u, "Uno\nDos") || strings.Contains(m3u, "Ja\nzz") {
		t.Fatalf("el M3U conserva saltos: %q", m3u)
	}
	if _, err := Leer([]byte(m3u)); err != nil {
		t.Fatalf("Leer del M3U generado: %v", err)
	}

	pls := string(EscribirPLS([]Entrada{entrada}))
	if strings.Contains(pls, "Uno\nDos") || strings.Contains(pls, "http://uno.test/a\r") {
		t.Fatalf("el PLS conserva saltos: %q", pls)
	}
	if _, err := Leer([]byte(pls)); err != nil {
		t.Fatalf("Leer del PLS generado: %v", err)
	}
}

// TestEscribirM3U comprueba el formato exacto y la sustitución de comillas.
func TestEscribirM3U(t *testing.T) {
	obtenido := string(EscribirM3U([]Entrada{
		{Nombre: "Uno", URL: "http://uno.test/a", Logo: `http://l/"a".png`, Carpeta: `Jazz "vivo"`},
		{Nombre: "", URL: "https://dos.test/b"},
	}))
	esperado := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-logo=\"http://l/'a'.png\" group-title=\"Jazz 'vivo'\",Uno\n" +
		"http://uno.test/a\n" +
		"#EXTINF:-1,\n" +
		"https://dos.test/b\n"
	if obtenido != esperado {
		t.Errorf("EscribirM3U = %q, se esperaba %q", obtenido, esperado)
	}
}

// TestEscribirPLS comprueba el formato exacto.
func TestEscribirPLS(t *testing.T) {
	obtenido := string(EscribirPLS([]Entrada{
		{Nombre: "Uno", URL: "http://uno.test/a"},
		{Nombre: "Dos", URL: "https://dos.test/b"},
	}))
	esperado := "[playlist]\n" +
		"File1=http://uno.test/a\nTitle1=Uno\nLength1=-1\n" +
		"File2=https://dos.test/b\nTitle2=Dos\nLength2=-1\n" +
		"NumberOfEntries=2\nVersion=2\n"
	if obtenido != esperado {
		t.Errorf("EscribirPLS = %q, se esperaba %q", obtenido, esperado)
	}
}

// TestEscribirOPML comprueba el formato exacto, el escapado y el agrupado.
func TestEscribirOPML(t *testing.T) {
	obtenido := string(EscribirOPML([]Entrada{
		{Nombre: `Suelta & <ñ>`, URL: "http://suelta.test/a"},
		{Nombre: `Jazz "uno"`, URL: "http://jazz.test/uno", Logo: "http://logos.test/jazz.png", Carpeta: `Jazz & "x"`},
	}, `Mis & <radios>`))
	esperado := `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<opml version="2.0"><head><title>Mis &amp; &lt;radios&gt;</title></head><body>` +
		`<outline type="audio" text="Suelta &amp; &lt;ñ&gt;" URL="http://suelta.test/a"/>` +
		`<outline text="Jazz &amp; &#34;x&#34;">` +
		`<outline type="audio" text="Jazz &#34;uno&#34;" URL="http://jazz.test/uno" image="http://logos.test/jazz.png"/>` +
		`</outline></body></opml>`
	if obtenido != esperado {
		t.Errorf("EscribirOPML = %q, se esperaba %q", obtenido, esperado)
	}
}
