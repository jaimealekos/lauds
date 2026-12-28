package indice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pistasN devuelve n elementos de metadatos de pista.
func pistasN(n int) []string {
	ms := make([]string, n)
	for i := range ms {
		ms[i] = pistaJSON(int64(i + 1))
	}
	return ms
}

// construirIndice deja un índice de total pistas construido en T0.
func construirIndice(t *testing.T, a *Almacen, p *plexDePrueba, total int) Publicado {
	t.Helper()
	p.paginas("10", pagina(total, pistasN(total)...))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener al construir el índice devolvió error: %v", err)
	}
	return publicado
}

// TestTTL: dentro del TTL no se pregunta a Plex; después, solo la consulta
// barata, y no otra vez hasta pasar otro TTL.
func TestTTL(t *testing.T) {
	p := plexFalso(t)
	a, r := almacenDePrueba(t)
	publicado := construirIndice(t, a, p, 3)
	base := len(p.peticiones())

	r.avanzar(TTL.Milliseconds() - 1)
	cercano, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if cercano.ETag != publicado.ETag {
		t.Error("el ETag cambió dentro del TTL")
	}
	if len(p.peticiones()) != base {
		t.Error("se pidió a Plex dentro del TTL")
	}

	r.avanzar(1)
	p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":3}}`)
	justo, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if justo.ETag != publicado.ETag {
		t.Error("el ETag cambió al revisar")
	}
	nuevas := p.peticiones()[base:]
	if len(nuevas) != 1 || nuevas[0] != rutaRevision {
		t.Errorf("peticiones tras el TTL = %q, se esperaba solo la consulta barata", nuevas)
	}

	// La revisión sin cambios renueva revisadoEn.
	sinCambios, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if sinCambios.ETag != publicado.ETag {
		t.Error("el ETag cambió en la segunda revisión")
	}
	if len(p.peticiones()) != base+1 {
		t.Error("se volvió a preguntar sin pasar otro TTL")
	}

	r.avanzar(TTL.Milliseconds() - 1)
	if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if len(p.peticiones()) != base+1 {
		t.Error("se preguntó antes de cumplirse otro TTL")
	}
	p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":3}}`)
	r.avanzar(1)
	if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if len(p.peticiones()) != base+2 {
		t.Error("no se preguntó al cumplirse el TTL")
	}
}

// TestVersionReconstruyeAlAparecerUnDisco: la ruta barata de versión no se
// limita a leer la caché; si Plex dice que el índice está viejo (un disco
// nuevo cambia el total), lanza la reconstrucción y la siguiente consulta ya
// trae otro builtAt.
func TestVersionReconstruyeAlAparecerUnDisco(t *testing.T) {
	p := plexFalso(t)
	a, r := almacenDePrueba(t)
	construirIndice(t, a, p, 3)

	primera := a.Version(context.Background(), p.servidor, 1).ConstruidoEn
	if primera == nil {
		t.Fatal("la versión inicial no trae builtAt")
	}

	// Pasado el TTL, Plex contesta que ahora hay 4 pistas: la consulta barata
	// detecta el cambio y deja lista la reconstrucción.
	r.avanzar(TTL.Milliseconds())
	p.paginas("10", pagina(4, pistasN(4)...))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":4}}`)
	a.Version(context.Background(), p.servidor, 1)
	a.esperarFondo()

	segunda := a.Version(context.Background(), p.servidor, 1).ConstruidoEn
	if segunda == nil || *segunda == *primera {
		t.Errorf("builtAt = %v tras reconstruir; se esperaba distinto de %d", segunda, *primera)
	}
}

// TestVersionUnaRevisionPorTTL: varias consultas seguidas de versión hacen una
// sola comprobación barata a Plex dentro del TTL.
func TestVersionUnaRevisionPorTTL(t *testing.T) {
	p := plexFalso(t)
	a, r := almacenDePrueba(t)
	construirIndice(t, a, p, 3)
	r.avanzar(TTL.Milliseconds())
	p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":3}}`)

	antes := len(p.peticiones())
	for i := 0; i < 5; i++ {
		if v := a.Version(context.Background(), p.servidor, 1); v.ConstruidoEn == nil {
			t.Fatal("la versión no trae builtAt")
		}
	}
	nuevas := p.peticiones()[antes:]
	if len(nuevas) != 1 || nuevas[0] != rutaRevision {
		t.Errorf("peticiones = %q, se esperaba una sola comprobación barata", nuevas)
	}
}

// TestSenalesRevision: cada señal de la consulta barata que caduca el índice.
func TestSenalesRevision(t *testing.T) {
	casos := []struct {
		nombre      string
		senal       string
		extra       int64
		reconstruye bool
	}{
		{
			nombre:      "cambió el total",
			senal:       `{"MediaContainer":{"size":1,"totalSize":4}}`,
			reconstruye: true,
		},
		{
			nombre:      "totalSize ausente",
			senal:       `{"MediaContainer":{"size":1}}`,
			reconstruye: true,
		},
		{
			nombre:      "nota posterior",
			senal:       `{"MediaContainer":{"size":1,"totalSize":3,"Metadata":[{"lastRatedAt":1700000001}]}}`,
			reconstruye: true,
		},
		{
			nombre:      "nota igual no caduca",
			senal:       `{"MediaContainer":{"size":1,"totalSize":3,"Metadata":[{"lastRatedAt":1700000000}]}}`,
			reconstruye: false,
		},
		{
			nombre:      "misma nota con 24 horas",
			senal:       `{"MediaContainer":{"size":1,"totalSize":3,"Metadata":[{"lastRatedAt":1700000000}]}}`,
			extra:       EdadMaxima.Milliseconds() - TTL.Milliseconds(),
			reconstruye: false,
		},
		{
			nombre:      "misma nota pasadas 24 horas",
			senal:       `{"MediaContainer":{"size":1,"totalSize":3,"Metadata":[{"lastRatedAt":1700000000}]}}`,
			extra:       EdadMaxima.Milliseconds() - TTL.Milliseconds() + 1,
			reconstruye: true,
		},
		{
			nombre:      "sin Metadata ni nota",
			senal:       `{"MediaContainer":{"size":0,"totalSize":3}}`,
			reconstruye: false,
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			a, r := almacenDePrueba(t)
			construirIndice(t, a, p, 3)
			r.avanzar(TTL.Milliseconds())
			if caso.extra != 0 {
				r.avanzar(caso.extra)
			}
			p.responder("10", 200, caso.senal)
			antes := len(p.peticiones())

			if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			a.esperarFondo()
			nuevas := p.peticiones()[antes:]
			if !caso.reconstruye {
				if len(nuevas) != 1 || nuevas[0] != rutaRevision {
					t.Errorf("peticiones = %q, no se esperaba reconstruir", nuevas)
				}
				return
			}
			if len(nuevas) <= 1 {
				t.Errorf("peticiones = %q, se esperaba una reconstrucción", nuevas)
			}
		})
	}
}

// TestTiposRevision: valores de un tipo inesperado en la consulta barata.
func TestTiposRevision(t *testing.T) {
	casos := []struct {
		nombre      string
		senal       string
		reconstruye bool
	}{
		{"totalSize de texto", `{"MediaContainer":{"size":1,"totalSize":"3"}}`, false},
		{"totalSize null", `{"MediaContainer":{"size":1,"totalSize":null}}`, true},
		{"totalSize basura", `{"MediaContainer":{"size":1,"totalSize":"tres"}}`, true},
		{"lastRatedAt de texto", `{"MediaContainer":{"size":1,"totalSize":3,"Metadata":[{"lastRatedAt":"1700000001"}]}}`, true},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			a, r := almacenDePrueba(t)
			construirIndice(t, a, p, 3)
			r.avanzar(TTL.Milliseconds())
			p.responder("10", 200, caso.senal)
			antes := len(p.peticiones())

			if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			a.esperarFondo()
			nuevas := p.peticiones()[antes:]
			if caso.reconstruye && len(nuevas) <= 1 {
				t.Errorf("peticiones = %q, se esperaba reconstruir", nuevas)
			}
			if !caso.reconstruye && len(nuevas) != 1 {
				t.Errorf("peticiones = %q, no se esperaba reconstruir", nuevas)
			}
		})
	}
}

// TestFallosRevision: un fallo de la consulta barata no toca la caché ni
// impide reintentarla.
func TestFallosRevision(t *testing.T) {
	t.Run("500", func(t *testing.T) {
		p := plexFalso(t)
		a, r := almacenDePrueba(t)
		publicado := construirIndice(t, a, p, 3)
		r.avanzar(TTL.Milliseconds())
		p.responder("10", 500, "no")
		antes := len(p.peticiones())
		salida := registro(t)

		obtenido, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if obtenido.ETag != publicado.ETag {
			t.Error("no se sirvió el índice cacheado")
		}
		if nuevas := p.peticiones()[antes:]; len(nuevas) != 1 || nuevas[0] != rutaRevision {
			t.Errorf("peticiones = %q, se esperaba solo la consulta barata", nuevas)
		}
		if strings.Contains(salida.String(), "[index]") {
			t.Errorf("se registró una línea [index]: %q", salida.String())
		}
		a.mu.Lock()
		revisadoEn := a.entradas[clavePrueba()].revisadoEn
		a.mu.Unlock()
		if revisadoEn != T0 {
			t.Errorf("revisadoEn = %d, se esperaba %d", revisadoEn, T0)
		}

		// El intento siguiente vuelve a hacer la consulta barata.
		p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":3}}`)
		if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
			t.Fatalf("el Obtener siguiente devolvió error: %v", err)
		}
		if len(p.peticiones()) != antes+2 {
			t.Error("el Obtener siguiente no repitió la consulta barata")
		}
	})

	t.Run("no JSON", func(t *testing.T) {
		p := plexFalso(t)
		a, r := almacenDePrueba(t)
		construirIndice(t, a, p, 3)
		r.avanzar(TTL.Milliseconds())
		p.responder("10", 200, "<html>")
		antes := len(p.peticiones())
		salida := registro(t)

		obtenido, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if len(obtenido.GZ) == 0 {
			t.Error("no se sirvió el índice cacheado")
		}
		if nuevas := p.peticiones()[antes:]; len(nuevas) != 1 || nuevas[0] != rutaRevision {
			t.Errorf("peticiones = %q, se esperaba solo la consulta barata", nuevas)
		}
		if strings.Contains(salida.String(), "[index]") {
			t.Errorf("se registró una línea [index]: %q", salida.String())
		}
	})

	t.Run("servidor cerrado", func(t *testing.T) {
		p := plexFalso(t)
		a, r := almacenDePrueba(t)
		publicado := construirIndice(t, a, p, 3)
		r.avanzar(TTL.Milliseconds())
		p.srv.Close()
		antes := len(p.peticiones())
		salida := registro(t)

		obtenido, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if obtenido.ETag != publicado.ETag {
			t.Error("no se sirvió el índice cacheado")
		}
		if len(p.peticiones()) != antes {
			t.Error("se registró una petición con el servidor cerrado")
		}
		if strings.Contains(salida.String(), "[index]") {
			t.Errorf("se registró una línea [index]: %q", salida.String())
		}
		a.mu.Lock()
		revisadoEn := a.entradas[clavePrueba()].revisadoEn
		a.mu.Unlock()
		if revisadoEn != T0 {
			t.Errorf("revisadoEn = %d, se esperaba %d", revisadoEn, T0)
		}
	})
}

// TestServirViejoMientrasSeReconstruye: la petición no espera a la
// reconstrucción.
func TestServirViejoMientrasSeReconstruye(t *testing.T) {
	p := plexFalso(t)
	a, r := almacenDePrueba(t)
	publicado := construirIndice(t, a, p, 3)
	r.avanzar(TTL.Milliseconds())

	p.responder("10", 200, `{"MediaContainer":{"size":1,"totalSize":4}}`)
	paginasPistas := len(peticionesDe(p, "10"))
	// La siguiente petición de type=10 es la consulta barata; la de después,
	// la primera página de la reconstrucción.
	p.parar("10", paginasPistas+2)

	inicio := time.Now()
	viejo, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if time.Since(inicio) > 100*time.Millisecond {
		t.Errorf("Obtener tardó %v, se esperaba que no esperara a reconstruir", time.Since(inicio))
	}
	if viejo.ETag != publicado.ETag {
		t.Error("no se sirvió el ETag viejo")
	}
	estado := a.Estado(p.servidor, 1)
	if !estado.Construyendo {
		t.Error("Estado.Construyendo = false, se esperaba true")
	}
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0 {
		t.Errorf("Estado.ConstruidoEn = %v, se esperaba el viejo %d", estado.ConstruidoEn, T0)
	}

	p.soltar("10")
	a.esperarFondo()
	estado = a.Estado(p.servidor, 1)
	if estado.Construyendo {
		t.Error("Estado.Construyendo = true tras terminar")
	}
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0+TTL.Milliseconds() {
		t.Errorf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0+TTL.Milliseconds())
	}
	nuevo, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if nuevo.ETag == publicado.ETag {
		t.Error("el ETag no cambió tras reconstruir")
	}
}

// TestFicheroConBuiltAtCero: un índice con builtAt 0 caduca sin preguntar.
func TestFicheroConBuiltAtCero(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(1, pistaJSON(1)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	carpeta := t.TempDir()
	gzFichero := comprimido(t,
		`{"server":{"name":"Servidor","machineId":"m1"},"section":{"id":1,"title":"Música","locations":["/m"]},"builtAt":0,"totalSize":0,"tracks":[],"albums":{},"artists":{}}`)
	if err := os.WriteFile(filepath.Join(carpeta, "index-m1-1.json.gz"), gzFichero, 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero: %v", err)
	}
	a, _ := almacenEn(t, carpeta)

	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if publicado.ETag != etagDe(gzFichero) {
		t.Error("no se sirvió el ETag del fichero")
	}
	a.esperarFondo()
	for _, ruta := range p.peticiones() {
		if ruta == rutaRevision {
			t.Error("se hizo la consulta barata con builtAt 0")
		}
	}
	if len(peticionesDe(p, "10")) == 0 {
		t.Error("no se pidió ninguna página de pistas")
	}
}
