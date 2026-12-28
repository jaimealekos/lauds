package indice

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/modelo"
)

// conNota devuelve el puntero a una copia de x.
func conNota(x float64) *float64 {
	return &x
}

// construirConPistas deja un índice con las pistas dadas y lo publica.
func construirConPistas(t *testing.T, a *Almacen, p *plexDePrueba, pistas ...string) Publicado {
	t.Helper()
	p.paginas("10", pagina(len(pistas), pistas...))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener al construir el índice devolvió error: %v", err)
	}
	return publicado
}

// pistaDe devuelve la pista clave de un índice ya analizado.
func pistaDe(t *testing.T, carga map[string]any, clave int64) map[string]any {
	t.Helper()
	pistas, ok := carga["tracks"].([]any)
	if !ok {
		t.Fatalf("el índice no trae pistas: %v", carga["tracks"])
	}
	for _, p := range pistas {
		m, ok := p.(map[string]any)
		if ok && m["k"] == float64(clave) {
			return m
		}
	}
	t.Fatalf("no está la pista %d en %v", clave, pistas)
	return nil
}

// TestApuntarNotaParchea: una nota puesta desde lauds se aplica a la caché sin
// reconstruir y sin tocar builtAt, el total ni los mapas.
func TestApuntarNotaParchea(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	publicado := construirConPistas(t, a, p,
		`{"ratingKey":"101","title":"p101"}`,
		`{"ratingKey":"102","title":"p102","userRating":4,"lastRatedAt":1690000000}`)
	antes := cargaDe(t, publicado.GZ)
	peticionesAntes := len(p.peticiones())

	a.ApuntarNota(p.servidor, 101, conNota(8))
	a.esperarFondo()

	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	carga := cargaDe(t, despues.GZ)
	p101 := pistaDe(t, carga, 101)
	if p101["r"] != float64(8) || p101["rt"] != float64(1700000000) {
		t.Errorf("pista 101 = %v, se esperaba r 8 y rt %d", p101, T0/1000)
	}
	p102 := pistaDe(t, carga, 102)
	if p102["r"] != float64(4) || p102["rt"] != float64(1690000000) {
		t.Errorf("pista 102 = %v, se esperaba sin cambios", p102)
	}
	for _, clave := range []string{"builtAt", "totalSize", "albums", "artists"} {
		if fmt.Sprint(carga[clave]) != fmt.Sprint(antes[clave]) {
			t.Errorf("%s cambió: %v, antes %v", clave, carga[clave], antes[clave])
		}
	}
	if despues.ETag == publicado.ETag {
		t.Error("el ETag no cambió al parchear")
	}
	estado := a.Estado(p.servidor, 1)
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0 {
		t.Errorf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0)
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("el parche pidió algo a Plex")
	}
	enDisco, err := os.ReadFile(a.rutaFichero(p.servidor, 1, ""))
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if !bytes.Equal(enDisco, despues.GZ) {
		t.Error("el fichero no tiene los bytes nuevos")
	}
}

// TestApuntarNotaConservaElApunte: el parche reescribe el payload entero de
// pistas desde modelo.Pista, así que el apunte tiene que estar en el campo Ap
// para sobrevivir; si no, se perdería en silencio.
func TestApuntarNotaConservaElApunte(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	publicado := construirConPistas(t, a, p,
		`{"ratingKey":"101","title":"p101","summary":"apunte de la pista 101"}`,
		`{"ratingKey":"102","title":"p102"}`)
	if ap := pistaDe(t, cargaDe(t, publicado.GZ), 101)["ap"]; ap != "apunte de la pista 101" {
		t.Fatalf("el índice inicial no trae el apunte: %v", ap)
	}

	a.ApuntarNota(p.servidor, 101, conNota(8))
	a.esperarFondo()

	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	p101 := pistaDe(t, cargaDe(t, despues.GZ), 101)
	if p101["r"] != float64(8) {
		t.Errorf("la nota no se aplicó: %v", p101)
	}
	if ap := p101["ap"]; ap != "apunte de la pista 101" {
		t.Errorf("el apunte se perdió al parchear: %v", p101)
	}
}

// TestApuntarNotaCasos: quitar la nota, una clave que no está y el copiado del
// puntero.
func TestApuntarNotaCasos(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	construirConPistas(t, a, p,
		`{"ratingKey":"101","title":"p101"}`,
		`{"ratingKey":"102","title":"p102","userRating":4,"lastRatedAt":1690000000}`)

	a.ApuntarNota(p.servidor, 102, nil)
	a.esperarFondo()
	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	p102 := pistaDe(t, cargaDe(t, publicado.GZ), 102)
	if _, hay := p102["r"]; hay {
		t.Errorf("la pista 102 conserva la nota: %v", p102)
	}
	if p102["rt"] != float64(1690000000) {
		t.Errorf("la pista 102 perdió su rt: %v", p102)
	}

	gzAntes := append([]byte(nil), publicado.GZ...)
	etagAntes := publicado.ETag
	a.ApuntarNota(p.servidor, 999, conNota(5))
	a.esperarFondo()
	sinCambios, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if !bytes.Equal(sinCambios.GZ, gzAntes) || sinCambios.ETag != etagAntes {
		t.Error("una clave que no está en el índice cambió la caché")
	}

	nota := 3.0
	a.ApuntarNota(p.servidor, 101, &nota)
	nota = 9
	a.esperarFondo()
	conCopia, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if r := pistaDe(t, cargaDe(t, conCopia.GZ), 101)["r"]; r != float64(3) {
		t.Errorf("la nota copiada = %v, se esperaba 3", r)
	}
}

// TestUnParcheALaVez: los parches de una misma entrada se encadenan sin
// perder ninguna nota.
func TestUnParcheALaVez(t *testing.T) {
	t.Run("pendiente", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		construirConPistas(t, a, p,
			`{"ratingKey":"101","title":"p101"}`,
			`{"ratingKey":"102","title":"p102"}`)
		k := clavePrueba()

		a.escritura.Lock()
		a.ApuntarNota(p.servidor, 101, conNota(8))
		a.mu.Lock()
		parcheando := a.entradas[k].parcheando
		a.mu.Unlock()
		if !parcheando {
			t.Error("no quedó un parche en marcha")
		}
		a.ApuntarNota(p.servidor, 102, conNota(6))
		a.mu.Lock()
		parcheando = a.entradas[k].parcheando
		a.mu.Unlock()
		if !parcheando {
			t.Error("el segundo ApuntarNota terminó el parche en marcha")
		}
		a.escritura.Unlock()
		a.esperarFondo()

		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		carga := cargaDe(t, publicado.GZ)
		if pistaDe(t, carga, 101)["r"] != float64(8) || pistaDe(t, carga, 102)["r"] != float64(6) {
			t.Error("no están las dos notas en el índice")
		}
		a.mu.Lock()
		parcheando = a.entradas[k].parcheando
		pendiente := a.entradas[k].parchePendiente
		a.mu.Unlock()
		if parcheando || pendiente {
			t.Errorf("quedó estado de parche: parcheando %v, pendiente %v", parcheando, pendiente)
		}
	})

	t.Run("doscientas notas", func(t *testing.T) {
		p := plexFalso(t)
		a, _ := almacenDePrueba(t)
		construirConPistas(t, a, p, pistasN(200)...)
		k := clavePrueba()

		var grupo sync.WaitGroup
		for g := 0; g < 8; g++ {
			grupo.Add(1)
			go func(g int) {
				defer grupo.Done()
				for i := 0; i < 25; i++ {
					clave := int64(g*25 + i + 1)
					a.ApuntarNota(p.servidor, clave, conNota(float64(clave%10)+1))
				}
			}(g)
		}
		grupo.Wait()
		a.esperarFondo()

		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		carga := cargaDe(t, publicado.GZ)
		conNotaPuestas := 0
		for _, pista := range carga["tracks"].([]any) {
			if _, hay := pista.(map[string]any)["r"]; hay {
				conNotaPuestas++
			}
		}
		if conNotaPuestas != 200 {
			t.Errorf("pistas con nota = %d, se esperaban 200", conNotaPuestas)
		}
		enDisco, err := os.ReadFile(a.rutaFichero(p.servidor, 1, ""))
		if err != nil {
			t.Fatalf("no se pudo leer el fichero: %v", err)
		}
		if !bytes.Equal(enDisco, publicado.GZ) {
			t.Error("el fichero no coincide con el índice")
		}
		a.mu.Lock()
		parcheando := a.entradas[k].parcheando
		pendiente := a.entradas[k].parchePendiente
		a.mu.Unlock()
		if parcheando || pendiente {
			t.Errorf("quedó estado de parche: parcheando %v, pendiente %v", parcheando, pendiente)
		}
	})
}

// TestNotaDuranteConstruccion: la nota que llega mientras se construye acaba
// en el índice publicado.
func TestNotaDuranteConstruccion(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)

	p.paginas("10", pagina(1, `{"ratingKey":"101","title":"p101"}`))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	p.parar("10", 2)
	ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 2 })

	a.ApuntarNota(p.servidor, 101, conNota(8))
	p.soltar("10")
	if r := <-ch; r.err != nil {
		t.Fatalf("Obtener devolvió error: %v", r.err)
	}
	a.esperarFondo()

	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if r := pistaDe(t, cargaDe(t, publicado.GZ), 101)["r"]; r != float64(8) {
		t.Errorf("la nota durante la construcción = %v, se esperaba 8", r)
	}
}

// TestNotaViejaSePoda: una nota anterior al arranque no se aplica y se poda.
func TestNotaViejaSePoda(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.mu.Lock()
	a.notasDe("m1")[101] = modelo.NotaReciente{Nota: conNota(5), En: T0 - 1}
	a.mu.Unlock()

	publicado := construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)
	if _, hay := pistaDe(t, cargaDe(t, publicado.GZ), 101)["r"]; hay {
		t.Error("se aplicó una nota anterior al arranque")
	}
	a.mu.Lock()
	_, existe := a.notas["m1"][101]
	a.mu.Unlock()
	if existe {
		t.Error("la nota vieja no se podó")
	}
}

// TestNotaEnConstruccionQueFalla: el fallo de construcción parchea la caché
// vieja con la nota.
func TestNotaEnConstruccionQueFalla(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	publicado := construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)

	p.paginas("10", pagina(1, `{"ratingKey":"101","title":"p101"}`))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	p.parar("10", 2)
	salida := registro(t)
	ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 2 })

	a.ApuntarNota(p.servidor, 101, conNota(8))
	p.responder("10", 500, "no")
	p.soltar("10")
	if r := <-ch; r.err == nil {
		t.Fatal("Obtener no devolvió error")
	} else if _, ok := r.err.(*fallo.Error); !ok {
		t.Fatalf("error = %v, se esperaba *fallo.Error", r.err)
	}
	a.esperarFondo()

	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if despues.ETag == publicado.ETag {
		t.Error("el ETag no cambió tras el parche del fallo")
	}
	carga := cargaDe(t, despues.GZ)
	if carga["builtAt"] != float64(T0) {
		t.Errorf("builtAt = %v, se esperaba %d", carga["builtAt"], T0)
	}
	if r := pistaDe(t, carga, 101)["r"]; r != float64(8) {
		t.Errorf("la nota en la caché vieja = %v, se esperaba 8", r)
	}
	estado := a.Estado(p.servidor, 1)
	if estado.Construyendo || estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0 {
		t.Errorf("Estado = %+v, se esperaba sin construcción y con builtAt %d", estado, T0)
	}
	if !strings.Contains(salida.String(), "[index] fallo construyendo índice: ") {
		t.Errorf("falta el registro del fallo: %q", salida.String())
	}
	if strings.Contains(salida.String(), "fallo parcheando notas") {
		t.Errorf("el parche del fallo registró un error: %q", salida.String())
	}
}

// TestGuardasParchearUnaVez: los motivos para no publicar, y la publicación
// cuando todo está en regla.
func TestGuardasParchearUnaVez(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)
	k := clavePrueba()
	ruta := a.rutaFichero(p.servidor, 1, "")

	a.mu.Lock()
	e := a.entradas[k]
	a.notasDe("m1")[101] = modelo.NotaReciente{Nota: conNota(8), En: T0}
	base := e.gz
	etagAntes := e.etag
	construidoAntes := e.construidoEn
	revisadoAntes := e.revisadoEn
	a.mu.Unlock()
	discoAntes, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}

	// (a) hay una construcción en marcha.
	a.mu.Lock()
	e.construccion = &construccion{hecha: make(chan struct{})}
	a.mu.Unlock()
	if err := a.parchearUnaVez(p.servidor, k, e); err != nil {
		t.Fatalf("parchearUnaVez con construcción devolvió error: %v", err)
	}
	a.mu.Lock()
	e.construccion = nil
	a.mu.Unlock()
	// (b) la entrada de la caché es otra.
	otra := &entrada{gz: []byte("otra"), etag: `"otra"`}
	a.mu.Lock()
	a.entradas[k] = otra
	a.mu.Unlock()
	if err := a.parchearUnaVez(p.servidor, k, e); err != nil {
		t.Fatalf("parchearUnaVez con otra entrada devolvió error: %v", err)
	}
	a.mu.Lock()
	a.entradas[k] = e
	a.mu.Unlock()

	a.mu.Lock()
	sinCambios := bytes.Equal(e.gz, base) && e.etag == etagAntes
	a.mu.Unlock()
	discoDespues, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if !sinCambios || !bytes.Equal(discoDespues, discoAntes) {
		t.Error("una guarda publicó algo")
	}

	// Todo en regla: publica.
	if err := a.parchearUnaVez(p.servidor, k, e); err != nil {
		t.Fatalf("parchearUnaVez correcto devolvió error: %v", err)
	}
	a.mu.Lock()
	gzNuevo := e.gz
	construidoDespues := e.construidoEn
	revisadoDespues := e.revisadoEn
	a.mu.Unlock()
	if bytes.Equal(gzNuevo, base) {
		t.Error("no se publicó: el gz sigue igual")
	}
	if construidoDespues != construidoAntes || revisadoDespues != revisadoAntes {
		t.Error("el parche tocó builtAt o revisadoAt")
	}
	enDisco, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if !bytes.Equal(enDisco, gzNuevo) {
		t.Error("el fichero no tiene los bytes publicados")
	}
	if carga := cargaDe(t, gzNuevo); carga["builtAt"] != float64(T0) {
		t.Errorf("builtAt del JSON = %v, se esperaba %d", carga["builtAt"], T0)
	}
}

// TestConcurrencia: muchas gorrutinas alternando Obtener, Estado, ApuntarNota
// y Reconstruir sobre dos secciones, sin pánicos ni bloqueos.
func TestConcurrencia(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(1, pistaJSON(1)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	a, _ := almacenDePrueba(t)
	secciones := []Seccion{
		{ID: 1, Titulo: "Música", Ubicaciones: []string{"/m"}},
		{ID: 2, Titulo: "Otra", Ubicaciones: []string{"/o"}},
	}

	var grupo sync.WaitGroup
	for g := 0; g < 16; g++ {
		grupo.Add(1)
		go func(g int) {
			defer grupo.Done()
			for i := 0; i < 50; i++ {
				seccion := secciones[(g+i)%len(secciones)]
				switch i % 4 {
				case 0:
					if _, err := a.Obtener(context.Background(), p.servidor, seccion, i%8 == 0); err != nil {
						t.Errorf("Obtener devolvió error: %v", err)
						return
					}
				case 1:
					a.Estado(p.servidor, seccion.ID)
				case 2:
					a.ApuntarNota(p.servidor, int64(i+1), conNota(float64(i%10)))
				case 3:
					if err := a.Reconstruir(context.Background(), p.servidor, seccion); err != nil {
						t.Errorf("Reconstruir devolvió error: %v", err)
						return
					}
				}
			}
		}(g)
	}
	grupo.Wait()
	a.esperarFondo()
}

// TestParchesQueFallan: un índice que no se puede analizar deja la caché como
// estaba; el que sí se puede conserva el resto del JSON.
func TestParchesQueFallan(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	k := clavePrueba()

	if err := a.parchearUnaVez(p.servidor, k, &entrada{base: []byte("no soy gzip")}); err == nil {
		t.Error("parchearUnaVez con bytes que no son gzip no falló")
	}
	roto := comprimido(t, `{"tracks":[{"k":1,"d":"120"}]}`)
	if err := a.parchearUnaVez(p.servidor, k, &entrada{base: roto}); err == nil {
		t.Error("parchearUnaVez con una duración de texto no falló")
	}

	e := &entrada{base: roto, gz: roto, etag: etagDe(roto), construidoEn: T0, revisadoEn: T0, totalSize: 1, parcheando: true}
	a.mu.Lock()
	a.entradas[k] = e
	a.notasDe("m1")[1] = modelo.NotaReciente{Nota: conNota(5), En: T0}
	a.mu.Unlock()
	ruta := a.rutaFichero(p.servidor, 1, "")
	salida := registro(t)

	a.fondo.Add(1)
	a.parchear(p.servidor, k, e)
	if n := strings.Count(salida.String(), "[index] fallo parcheando la caché: "); n != 1 {
		t.Errorf("líneas de fallo parcheando = %d, se esperaba 1 (%q)", n, salida.String())
	}
	a.mu.Lock()
	sinTocar := bytes.Equal(e.gz, roto) && e.etag == etagDe(roto) && !e.parcheando
	a.mu.Unlock()
	if !sinTocar {
		t.Error("el parche fallido tocó la entrada")
	}
	if _, err := os.Stat(ruta); !os.IsNotExist(err) {
		t.Errorf("el parche fallido escribió el fichero: %v", err)
	}

	// Un índice con claves que faltan sí se parchea y las conserva.
	sencillo := comprimido(t, `{"builtAt":5,"tracks":[{"k":1}],"albums":null}`)
	e2 := &entrada{base: sencillo, gz: sencillo, etag: etagDe(sencillo), construidoEn: T0, revisadoEn: T0, totalSize: 1, parcheando: true}
	a.mu.Lock()
	a.entradas[k] = e2
	a.mu.Unlock()
	a.fondo.Add(1)
	a.parchear(p.servidor, k, e2)

	a.mu.Lock()
	gzFinal := e2.gz
	a.mu.Unlock()
	if bytes.Equal(gzFinal, sencillo) {
		t.Fatal("el parche no publicó nada")
	}
	carga := cargaDe(t, gzFinal)
	if carga["builtAt"] != float64(5) {
		t.Errorf("builtAt = %v, se esperaba 5", carga["builtAt"])
	}
	if v, hay := carga["albums"]; !hay || v != nil {
		t.Errorf("albums = %v (presente %v), se esperaba null", v, hay)
	}
	for _, clave := range []string{"server", "section", "totalSize", "artists"} {
		if _, hay := carga[clave]; hay {
			t.Errorf("la clave %s no debería estar", clave)
		}
	}
}
