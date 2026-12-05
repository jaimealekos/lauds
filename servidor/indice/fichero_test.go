package indice

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRutaFichero comprueba el nombre del fichero del índice.
func TestRutaFichero(t *testing.T) {
	a, _ := almacenDePrueba(t)
	p := plexFalso(t)
	obtenida := a.rutaFichero(p.servidor, 12, "")
	esperada := filepath.Join(a.carpeta, "index-m1-12.json.gz")
	if obtenida != esperada {
		t.Errorf("rutaFichero = %q, se esperaba %q", obtenida, esperada)
	}
}

// TestFicheroEnDisco: un índice escrito a mano se sirve tal cual, sin tocar
// Plex, y la entrada recuerda su builtAt y su totalSize con revisadoEn 0.
func TestFicheroEnDisco(t *testing.T) {
	p := plexFalso(t)
	carpeta := t.TempDir()
	texto := fmt.Sprintf(
		`{"server":{"name":"Servidor","machineId":"m1"},"section":{"id":1,"title":"Música","locations":["/m"]},"builtAt":%d,"totalSize":3,"tracks":[{"k":1,"t":"x"}],"albums":{},"artists":{}}`,
		T0-1000)
	gzFichero := comprimido(t, texto)
	if err := os.WriteFile(filepath.Join(carpeta, "index-m1-1.json.gz"), gzFichero, 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero: %v", err)
	}

	a, r := almacenEn(t, carpeta)
	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if !bytes.Equal(publicado.GZ, gzFichero) {
		t.Error("los bytes servidos no son los del fichero")
	}
	if publicado.ETag != etagDe(gzFichero) {
		t.Errorf("ETag = %q, se esperaba el del fichero", publicado.ETag)
	}
	if len(p.peticiones()) != 0 {
		t.Errorf("se pidió algo a Plex: %q", p.peticiones())
	}

	a.mu.Lock()
	e := a.entradas[clavePrueba()]
	a.mu.Unlock()
	if e == nil {
		t.Fatal("no quedó entrada en la caché")
	}
	if e.construidoEn != T0-1000 || e.totalSize != 3 || e.revisadoEn != 0 {
		t.Errorf("entrada = {builtAt %d, totalSize %d, revisadoEn %d}, se esperaba {%d, 3, 0}",
			e.construidoEn, e.totalSize, e.revisadoEn, T0-1000)
	}

	// Pasado el TTL desde builtAt, la revisión hace la consulta barata.
	p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":3}}`)
	r.avanzar(TTL.Milliseconds())
	nPeticiones := len(p.peticiones())
	if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	nuevas := p.peticiones()[nPeticiones:]
	if len(nuevas) != 1 || nuevas[0] != rutaRevision {
		t.Errorf("peticiones tras el TTL = %q, se esperaba solo la consulta barata", nuevas)
	}
}

// TestCargarDeDiscoAusente: un fichero que no existe devuelve nil sin
// registrar nada, y dos cargas seguidas dan el mismo puntero.
func TestCargarDeDiscoAusente(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	salida := registro(t)
	if e := a.cargarDeDisco(p.servidor, 1, ""); e != nil {
		t.Fatalf("cargarDeDisco de un fichero ausente = %v, se esperaba nil", e)
	}
	if salida.Len() != 0 {
		t.Errorf("se registró algo: %q", salida.String())
	}

	if err := os.WriteFile(a.rutaFichero(p.servidor, 1, ""), comprimido(t, `{"builtAt":1,"totalSize":1,"tracks":[]}`), 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero: %v", err)
	}
	primera := a.cargarDeDisco(p.servidor, 1, "")
	segunda := a.cargarDeDisco(p.servidor, 1, "")
	if primera == nil || primera != segunda {
		t.Errorf("cargarDeDisco dos veces: %p y %p, se esperaba el mismo puntero", primera, segunda)
	}
}

// TestFicherosRotos: un fichero que no es un índice válido devuelve nil, se
// registra una vez y el Obtener siguiente construye y deja el fichero bueno.
func TestFicherosRotos(t *testing.T) {
	casos := []struct {
		nombre string
		datos  []byte
	}{
		{"no es gzip", []byte("no soy gzip")},
		{"gzip de []", comprimido(t, "[]")},
		{"gzip incompleto", comprimido(t, `   {"builtAt":1`)},
		{"gzip con cola", comprimido(t, `{"builtAt":1}x`)},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			p.paginas("10", pagina(1, `{"ratingKey":"1","title":"x"}`))
			p.paginas("9", sinTotal(0))
			p.paginas("8", sinTotal(0))
			carpeta := t.TempDir()
			ruta := filepath.Join(carpeta, "index-m1-1.json.gz")
			if err := os.WriteFile(ruta, caso.datos, 0600); err != nil {
				t.Fatalf("no se pudo escribir el fichero: %v", err)
			}
			a, _ := almacenEn(t, carpeta)
			salida := registro(t)
			if e := a.cargarDeDisco(p.servidor, 1, ""); e != nil {
				t.Fatalf("cargarDeDisco = %v, se esperaba nil", e)
			}
			linea := "[index] no se pudo leer " + ruta + ": "
			if n := strings.Count(salida.String(), linea); n != 1 {
				t.Errorf("líneas de lectura fallida = %d, se esperaba 1 (%q)", n, salida.String())
			}

			publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
			if err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			enDisco, err := os.ReadFile(ruta)
			if err != nil {
				t.Fatalf("no se pudo leer el fichero reconstruido: %v", err)
			}
			if !bytes.Equal(enDisco, publicado.GZ) {
				t.Error("el fichero no quedó con los bytes publicados")
			}
		})
	}

	if _, _, _, err := leerCabecera(comprimido(t, "[]")); err == nil || err.Error() != "el índice no es un objeto JSON" {
		t.Errorf("error de leerCabecera([]) = %v, se esperaba «el índice no es un objeto JSON»", err)
	}

	// El gzip de un objeto sí se carga, con builtAt de texto y totalSize null.
	construidoEn, total, seccion, err := leerCabecera(comprimido(t, `   {"builtAt":"5","totalSize":null}`))
	if err != nil {
		t.Fatalf("leerCabecera devolvió error: %v", err)
	}
	if construidoEn != 5 || total != 0 {
		t.Errorf("leerCabecera = (%d, %d), se esperaba (5, 0)", construidoEn, total)
	}
	if seccion.ID != 0 || seccion.Titulo != "" || seccion.Ubicaciones != nil {
		t.Errorf("sección sin datos = %+v, se esperaba vacía", seccion)
	}
}

// TestFallosAlEscribir: si la carpeta de datos no existe, el índice vale en
// memoria y los fallos de escritura solo se registran.
func TestFallosAlEscribir(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(1, `{"ratingKey":"101","title":"x"}`))
	p.paginas("9", sinTotal(0))
	p.paginas("8", sinTotal(0))
	carpeta := filepath.Join(t.TempDir(), "no-existe")
	a, _ := almacenEn(t, carpeta)
	salida := registro(t)

	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if len(publicado.GZ) == 0 {
		t.Fatal("Obtener no publicó nada")
	}
	if !strings.Contains(salida.String(), "[index] no se pudo guardar en disco el índice: ") {
		t.Errorf("falta el registro de escritura fallida: %q", salida.String())
	}

	nota := 8.0
	a.ApuntarNota(p.servidor, 101, &nota)
	a.esperarFondo()
	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener tras el parche devolvió error: %v", err)
	}
	pistas, ok := cargaDe(t, despues.GZ)["tracks"].([]any)
	if !ok || len(pistas) != 1 {
		t.Fatalf("pistas del índice parcheado = %v", despues)
	}
	if notaPista, _ := pistas[0].(map[string]any)["r"].(float64); notaPista != 8 {
		t.Errorf("la nota en memoria es %v, se esperaba 8", notaPista)
	}
	if !strings.Contains(salida.String(), "[index] no se pudo guardar en disco el índice parcheado: ") {
		t.Errorf("falta el registro del parche sin disco: %q", salida.String())
	}
}
