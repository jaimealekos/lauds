package indice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// pistaJSON es un elemento de metadatos de pista mínimo.
func pistaJSON(clave int64) string {
	return fmt.Sprintf(`{"ratingKey":"%d","title":"p%d"}`, clave, clave)
}

// albumJSON es un elemento de metadatos de álbum mínimo.
func albumJSON(clave int64) string {
	return fmt.Sprintf(`{"ratingKey":"%d","title":"a%d"}`, clave, clave)
}

// artistaJSON es un elemento de metadatos de artista mínimo.
func artistaJSON(clave int64) string {
	return fmt.Sprintf(`{"ratingKey":"%d","title":"ar%d"}`, clave, clave)
}

// resultadoObtener es lo que devuelve un Obtener lanzado en otra gorrutina.
type resultadoObtener struct {
	publicado Publicado
	err       error
}

// obtenerEnFondo lanza Obtener en otra gorrutina y devuelve el canal por el
// que llega el resultado.
func obtenerEnFondo(a *Almacen, servidor plex.Servidor, seccion Seccion, refrescar bool) <-chan resultadoObtener {
	ch := make(chan resultadoObtener, 1)
	go func() {
		publicado, err := a.Obtener(context.Background(), servidor, seccion, refrescar)
		ch <- resultadoObtener{publicado, err}
	}()
	return ch
}

// peticionesDe devuelve las peticiones apuntadas cuyo type es el dado.
func peticionesDe(p *plexDePrueba, tipo string) []string {
	marca := "type=" + tipo + "&"
	var encontradas []string
	for _, ruta := range p.peticiones() {
		if strings.Contains(ruta, marca) {
			encontradas = append(encontradas, ruta)
		}
	}
	return encontradas
}

// TestPaginacion comprueba las páginas pedidas y el total resultante.
func TestPaginacion(t *testing.T) {
	t.Run("cinco pistas en tres páginas", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10",
			pagina(5, pistaJSON(1), pistaJSON(2)),
			pagina(5, pistaJSON(3), pistaJSON(4)),
			pagina(5, pistaJSON(5)))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(0))
		a, _ := almacenDePrueba(t)

		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if total := cargaDe(t, publicado.GZ)["totalSize"]; total != float64(5) {
			t.Errorf("totalSize = %v, se esperaba 5", total)
		}
		esperadas := []string{
			"/library/sections/1/all?type=10&X-Plex-Container-Start=0&X-Plex-Container-Size=1000",
			"/library/sections/1/all?type=10&X-Plex-Container-Start=2&X-Plex-Container-Size=1000",
			"/library/sections/1/all?type=10&X-Plex-Container-Start=4&X-Plex-Container-Size=1000",
			"/library/sections/1/all?type=9&X-Plex-Container-Start=0&X-Plex-Container-Size=1000",
			"/library/sections/1/all?type=8&X-Plex-Container-Start=0&X-Plex-Container-Size=1000",
		}
		if obtenidas := p.peticiones(); !reflect.DeepEqual(obtenidas, esperadas) {
			t.Errorf("peticiones = %q, se esperaban %q", obtenidas, esperadas)
		}
	})

	t.Run("totalSize con una página vacía después", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(10, pistaJSON(1), pistaJSON(2)), pagina(10))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(0))
		a, _ := almacenDePrueba(t)

		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if total := cargaDe(t, publicado.GZ)["totalSize"]; total != float64(10) {
			t.Errorf("totalSize = %v, se esperaba 10", total)
		}
		if n := len(p.peticiones()); n != 4 {
			t.Errorf("peticiones = %d, se esperaban 4 (dos de pistas, álbumes y artistas)", n)
		}
	})

	t.Run("totalSize ausente con size", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", sinTotal(2, pistaJSON(1), pistaJSON(2)))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(0))
		a, _ := almacenDePrueba(t)

		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		if total := cargaDe(t, publicado.GZ)["totalSize"]; total != float64(2) {
			t.Errorf("totalSize = %v, se esperaba 2", total)
		}
	})
}

// TestProgreso: el avance se ve con Estado mientras la construcción espera una
// página.
func TestProgreso(t *testing.T) {
	casos := []struct {
		nombre     string
		preparar   func(p *plexDePrueba)
		parado     string
		esProgreso Progreso
	}{
		{
			nombre: "pistas",
			preparar: func(p *plexDePrueba) {
				p.paginas("10", pagina(5, pistaJSON(1), pistaJSON(2)), pagina(5, pistaJSON(3), pistaJSON(4)))
			},
			parado:     "10",
			esProgreso: Progreso{Hechas: 2, Total: 5, Fase: "tracks"},
		},
		{
			nombre: "álbumes",
			preparar: func(p *plexDePrueba) {
				p.paginas("10", pagina(0))
				p.paginas("9", pagina(3, albumJSON(1), albumJSON(2)), pagina(3, albumJSON(3)))
			},
			parado:     "9",
			esProgreso: Progreso{Hechas: 2, Total: 3, Fase: "albums"},
		},
		{
			nombre: "artistas",
			preparar: func(p *plexDePrueba) {
				p.paginas("10", pagina(0))
				p.paginas("9", pagina(0))
				p.paginas("8", pagina(3, artistaJSON(1), artistaJSON(2)), pagina(3, artistaJSON(3)))
			},
			parado:     "8",
			esProgreso: Progreso{Hechas: 2, Total: 3, Fase: "albums"},
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			caso.preparar(p)
			p.parar(caso.parado, 2)
			a, _ := almacenDePrueba(t)
			ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), false)
			esperarA(t, func() bool {
				return len(peticionesDe(p, caso.parado)) >= 2
			})

			estado := a.Estado(p.servidor, 1)
			if !estado.Construyendo {
				t.Error("Estado.Construyendo = false, se esperaba true")
			}
			if estado.Progreso == nil || *estado.Progreso != caso.esProgreso {
				t.Errorf("Estado.Progreso = %+v, se esperaba %+v", estado.Progreso, caso.esProgreso)
			}
			p.soltar(caso.parado)
			if r := <-ch; r.err != nil {
				t.Fatalf("Obtener devolvió error: %v", r.err)
			}
		})
	}

	t.Run("min inicio y total", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(1, pistaJSON(1), pistaJSON(2)))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(0))
		p.parar("9", 1)
		a, _ := almacenDePrueba(t)
		ch := obtenerEnFondo(a, p.servidor, seccionPrueba(), false)
		esperarA(t, func() bool { return len(peticionesDe(p, "9")) >= 1 })

		estado := a.Estado(p.servidor, 1)
		esperado := Progreso{Hechas: 1, Total: 1, Fase: "tracks"}
		if estado.Progreso == nil || *estado.Progreso != esperado {
			t.Errorf("Estado.Progreso = %+v, se esperaba %+v", estado.Progreso, esperado)
		}
		p.soltar("9")
		if r := <-ch; r.err != nil {
			t.Fatalf("Obtener devolvió error: %v", r.err)
		}
	})
}

// TestFallosConstruccion: los errores de Plex llegan a quien espera, con su
// registro, y la caché y el disco quedan como estaban.
func TestFallosConstruccion(t *testing.T) {
	casos := []struct {
		nombre     string
		estado     int
		cuerpo     string
		estadoHTTP int
		mensaje    string
	}{
		{"500", 500, "no", 500, "Plex 500 en /library/sections/1/all"},
		{"no JSON", 200, "<html>", 502, "Respuesta de Plex no es JSON"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := plexFalso(t)
			p.responder("10", caso.estado, caso.cuerpo)
			a, _ := almacenDePrueba(t)
			salida := registro(t)

			_, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
			var falloPlex *fallo.Error
			if !errors.As(err, &falloPlex) {
				t.Fatalf("error = %v, se esperaba *fallo.Error", err)
			}
			if falloPlex.Estado != caso.estadoHTTP || falloPlex.Mensaje != caso.mensaje {
				t.Errorf("error = (%d, %q), se esperaba (%d, %q)",
					falloPlex.Estado, falloPlex.Mensaje, caso.estadoHTTP, caso.mensaje)
			}
			linea := "[index] fallo construyendo índice: " + caso.mensaje
			if !strings.Contains(salida.String(), linea) {
				t.Errorf("falta el registro %q: %q", linea, salida.String())
			}
			if strings.Contains(salida.String(), "TOKEN-SECRETO") {
				t.Errorf("el registro lleva el token: %q", salida.String())
			}

			estado := a.Estado(p.servidor, 1)
			datos, err := json.Marshal(estado)
			if err != nil {
				t.Fatalf("json.Marshal falló: %v", err)
			}
			if string(datos) != `{"building":false,"progress":null,"builtAt":null}` {
				t.Errorf("Estado = %s", datos)
			}
			entradas, err := os.ReadDir(a.carpeta)
			if err != nil {
				t.Fatalf("no se pudo leer la carpeta: %v", err)
			}
			if len(entradas) != 0 {
				t.Errorf("la carpeta tiene %d ficheros, se esperaba vacía", len(entradas))
			}
		})
	}
}

// TestUnaSolaConstruccion: varias peticiones simultáneas comparten una única
// construcción.
// TestUnaSolaConstruccion: dos Obtener sin refrescar comparten la construcción
// en marcha; uno con refrescar NO se suma a ella (pudo empezar antes del
// cambio) y espera a la reconstrucción que encola.
func TestUnaSolaConstruccion(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(5, pistaJSON(1), pistaJSON(2)),
		pagina(5, pistaJSON(3), pistaJSON(4)), pagina(5, pistaJSON(5)))
	p.paginas("9", pagina(0), pagina(0))
	p.paginas("8", pagina(0), pagina(0))
	a, _ := almacenDePrueba(t)
	p.parar("10", 1)

	compartidos := []<-chan resultadoObtener{
		obtenerEnFondo(a, p.servidor, seccionPrueba(), false),
		obtenerEnFondo(a, p.servidor, seccionPrueba(), false),
	}
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 1 })

	refresco := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	// El refresco encola una reconstrucción en vez de sumarse a la que corre.
	esperarA(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		e := a.entradas[clavePrueba()]
		return e != nil && e.pendiente != nil
	})
	p.soltar("10")

	primeros := make([]resultadoObtener, len(compartidos))
	for i, ch := range compartidos {
		primeros[i] = <-ch
		if primeros[i].err != nil {
			t.Fatalf("Obtener compartido %d devolvió error: %v", i, primeros[i].err)
		}
	}
	if len(primeros[0].publicado.GZ) == 0 || len(primeros[1].publicado.GZ) == 0 {
		t.Error("un Obtener compartido devolvió un índice vacío")
	}

	tercero := <-refresco
	if tercero.err != nil {
		t.Fatalf("Obtener con refrescar devolvió error: %v", tercero.err)
	}
	if total := cargaDe(t, tercero.publicado.GZ)["totalSize"]; total != float64(0) {
		t.Errorf("el refresco devolvió el índice viejo (totalSize %v)", total)
	}
	// Una construcción compartida (3 páginas) y la reconstrucción del refresco
	// (1 página): 4 peticiones de type=10, no una sola de 3.
	if n := len(peticionesDe(p, "10")); n != 4 {
		t.Errorf("peticiones type=10 = %d, se esperaban 4 (la del refresco aparte)", n)
	}
}

// TestUnaSolaConstruccionFalla: si la construcción compartida falla, los dos
// Obtener sin refrescar reciben el mismo error; el refresco va a la
// reconstrucción pendiente y falla por su cuenta.
func TestUnaSolaConstruccionFalla(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	p.parar("10", 1)

	compartidos := []<-chan resultadoObtener{
		obtenerEnFondo(a, p.servidor, seccionPrueba(), false),
		obtenerEnFondo(a, p.servidor, seccionPrueba(), false),
	}
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 1 })
	refresco := obtenerEnFondo(a, p.servidor, seccionPrueba(), true)
	esperarA(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		e := a.entradas[clavePrueba()]
		return e != nil && e.pendiente != nil
	})

	// Una respuesta 500 para la petición parada y otra para la reconstrucción
	// pendiente: las dos construcciones fallan.
	p.responder("10", 500, "no")
	p.responder("10", 500, "no")
	p.soltar("10")

	primeros := make([]resultadoObtener, len(compartidos))
	for i, ch := range compartidos {
		primeros[i] = <-ch
		if primeros[i].err == nil {
			t.Fatalf("Obtener compartido %d no falló", i)
		}
	}
	if primeros[0].err != primeros[1].err {
		t.Errorf("los errores compartidos no son el mismo: %v, %v", primeros[0].err, primeros[1].err)
	}
	if (<-refresco).err == nil {
		t.Error("el Obtener con refrescar no falló")
	}
}

// TestRefrescarYReconstruir: refrescar y Reconstruir piden otra tanda entera y
// publican lo nuevo.
func TestRefrescarYReconstruir(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(1, pistaJSON(1)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	a, r := almacenDePrueba(t)
	primero, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener inicial devolvió error: %v", err)
	}

	p.paginas("10", pagina(2, pistaJSON(1), pistaJSON(2)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	segundo, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), true)
	if err != nil {
		t.Fatalf("Obtener con refrescar devolvió error: %v", err)
	}
	if segundo.ETag == primero.ETag {
		t.Error("el ETag no cambió tras refrescar")
	}
	if total := cargaDe(t, segundo.GZ)["totalSize"]; total != float64(2) {
		t.Errorf("totalSize tras refrescar = %v, se esperaba 2", total)
	}

	r.avanzar(1000)
	p.paginas("10", pagina(3, pistaJSON(1), pistaJSON(2), pistaJSON(3)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	if err := a.Reconstruir(context.Background(), p.servidor, seccionPrueba()); err != nil {
		t.Fatalf("Reconstruir devolvió error: %v", err)
	}
	tercero, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener tras Reconstruir devolvió error: %v", err)
	}
	carga := cargaDe(t, tercero.GZ)
	if carga["totalSize"] != float64(3) {
		t.Errorf("totalSize tras Reconstruir = %v, se esperaba 3", carga["totalSize"])
	}
	if carga["builtAt"] != float64(T0+1000) {
		t.Errorf("builtAt = %v, se esperaba %d", carga["builtAt"], T0+1000)
	}
	estado := a.Estado(p.servidor, 1)
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0+1000 {
		t.Errorf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0+1000)
	}
}

// TestReconstruirSinNadaEnMarcha: Reconstruir sin construcción en marcha
// construye de cero, una sola vez.
func TestReconstruirSinNadaEnMarcha(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(2, pistaJSON(1), pistaJSON(2)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	a, _ := almacenDePrueba(t)
	if _, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
		t.Fatalf("Obtener inicial devolvió error: %v", err)
	}

	p.paginas("10", pagina(3, pistaJSON(1), pistaJSON(2), pistaJSON(3)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	iniciales := len(peticionesDe(p, "10"))
	if err := a.Reconstruir(context.Background(), p.servidor, seccionPrueba()); err != nil {
		t.Fatalf("Reconstruir devolvió error: %v", err)
	}
	a.esperarFondo()
	if n := len(peticionesDe(p, "10")) - iniciales; n != 1 {
		t.Errorf("peticiones de pistas nuevas = %d, se esperaba una construcción", n)
	}
	tercero, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener tras Reconstruir devolvió error: %v", err)
	}
	if total := cargaDe(t, tercero.GZ)["totalSize"]; total != float64(3) {
		t.Errorf("totalSize tras Reconstruir = %v, se esperaba 3", total)
	}
}

// TestReconstruirAntirrebote: tres Reconstruir con una construcción en marcha
// no lanzan tres construcciones: se encola una sola y las tres esperan a que
// acabe. Así, como mucho hay dos construcciones en total.
func TestReconstruirAntirrebote(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(1, pistaJSON(1)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	a, _ := almacenDePrueba(t)

	// La construcción inicial se queda parada en su primer pedido de pistas.
	p.parar("10", 1)
	inicial := obtenerEnFondo(a, p.servidor, seccionPrueba(), false)
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 1 })

	var wg sync.WaitGroup
	resultados := make([]chan error, 3)
	for i := range resultados {
		resultados[i] = make(chan error, 1)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resultados[i] <- a.Reconstruir(context.Background(), p.servidor, seccionPrueba())
		}(i)
	}
	// Con la construcción parada, todas se suman a la misma reconstrucción.
	esperarA(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.entradas[clavePrueba()].pendiente != nil
	})
	time.Sleep(20 * time.Millisecond)

	p.soltar("10")
	if r := <-inicial; r.err != nil {
		t.Fatalf("Obtener inicial devolvió error: %v", r.err)
	}
	wg.Wait()
	for i, ch := range resultados {
		if err := <-ch; err != nil {
			t.Fatalf("Reconstruir %d devolvió error: %v", i, err)
		}
	}
	a.esperarFondo()

	if n := len(peticionesDe(p, "10")); n > 2 {
		t.Errorf("peticiones de pistas = %d, se esperaban como mucho dos construcciones", n)
	}
	a.mu.Lock()
	e := a.entradas[clavePrueba()]
	a.mu.Unlock()
	if e.construccion != nil || e.pendiente != nil {
		t.Errorf("quedó construcción en curso: %+v", e)
	}
}

// TestCancelacion: cancelar la espera no cancela la construcción.
func TestCancelacion(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10", pagina(1, pistaJSON(1)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	a, _ := almacenDePrueba(t)
	p.parar("10", 1)

	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan resultadoObtener, 1)
	go func() {
		publicado, err := a.Obtener(ctx, p.servidor, seccionPrueba(), false)
		ch <- resultadoObtener{publicado, err}
	}()
	esperarA(t, func() bool { return len(peticionesDe(p, "10")) >= 1 })

	inicio := time.Now()
	cancel()
	resultado := <-ch
	if resultado.err != context.Canceled {
		t.Fatalf("error = %v, se esperaba context.Canceled", resultado.err)
	}
	if time.Since(inicio) > 100*time.Millisecond {
		t.Errorf("Obtener tardó %v en volver tras cancelar", time.Since(inicio))
	}
	if len(resultado.publicado.GZ) != 0 {
		t.Error("Obtener cancelado devolvió un índice")
	}

	p.soltar("10")
	a.esperarFondo()
	estado := a.Estado(p.servidor, 1)
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0 {
		t.Errorf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0)
	}
	if _, err := os.Stat(a.rutaFichero(p.servidor, 1, "")); err != nil {
		t.Errorf("no se escribió el fichero: %v", err)
	}
	nPeticiones := len(p.peticiones())
	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener posterior devolvió error: %v", err)
	}
	if len(despues.GZ) == 0 {
		t.Error("el Obtener posterior no devolvió índice")
	}
	if len(p.peticiones()) != nPeticiones {
		t.Error("el Obtener posterior volvió a pedir a Plex")
	}
}

// TestComprimirYETag: el JSON comprimido es el de JSON.stringify y el ETag es
// el SHA-1 en base64url.
func TestComprimirYETag(t *testing.T) {
	gz, err := comprimir(carga{Pistas: []modelo.Pista{{Titulo: "a<b>&c"}}})
	if err != nil {
		t.Fatalf("comprimir devolvió error: %v", err)
	}
	if !strings.HasPrefix(string(gz), "\x1f\x8b") {
		t.Errorf("los bytes no empiezan por el magic de gzip: %q", gz[:2])
	}
	texto := descomprimido(t, gz)
	if strings.HasSuffix(texto, "\n") {
		t.Error("el JSON comprimido acaba en salto de línea")
	}
	if !strings.Contains(texto, `"t":"a<b>&c"`) {
		t.Errorf("el JSON no lleva el título literal: %s", texto)
	}

	if etag := etagDe(nil); etag != `"2jmj7l5rSw0yVb_vlWAYkK_YBwk"` {
		t.Errorf("etagDe(nil) = %s", etag)
	}
	if etagDe([]byte("a")) == etagDe([]byte("b")) {
		t.Error("dos contenidos distintos dieron el mismo ETag")
	}
}

// TestSeccionDeYEstado: la sección y el estado en memoria, con sus copias.
func TestSeccionDeYEstado(t *testing.T) {
	seccion := SeccionDe(7, modelo.Directorio{
		Title:    "Música",
		Location: []modelo.Ubicacion{{Path: "/a"}, {Path: "/b"}},
	})
	esperada := Seccion{ID: 7, Titulo: "Música", Ubicaciones: []string{"/a", "/b"}}
	if !reflect.DeepEqual(seccion, esperada) {
		t.Errorf("SeccionDe = %+v, se esperaba %+v", seccion, esperada)
	}

	vacia := SeccionDe(7, modelo.Directorio{})
	if vacia.Ubicaciones == nil || len(vacia.Ubicaciones) != 0 {
		t.Errorf("Ubicaciones de una sección sin carpetas = %#v", vacia.Ubicaciones)
	}
	datos, err := json.Marshal(vacia)
	if err != nil {
		t.Fatalf("json.Marshal falló: %v", err)
	}
	if string(datos) != `{"id":7,"title":"","locations":[]}` {
		t.Errorf("json.Marshal = %s", datos)
	}

	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	if estado := a.Estado(p.servidor, 1); !reflect.DeepEqual(estado, Estado{}) {
		t.Errorf("Estado sin índice = %+v, se esperaba vacío", estado)
	}

	// Un índice solo en el fichero no cuenta para Estado sin Obtener previo.
	if err := os.WriteFile(a.rutaFichero(p.servidor, 1, ""), comprimido(t, `{"builtAt":1,"totalSize":1,"tracks":[]}`), 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero: %v", err)
	}
	if estado := a.Estado(p.servidor, 1); !reflect.DeepEqual(estado, Estado{}) {
		t.Errorf("Estado de un índice solo en disco = %+v, se esperaba vacío", estado)
	}

	b, _ := almacenDePrueba(t)
	p.paginas("10", pagina(1, pistaJSON(1)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	if _, err := b.Obtener(context.Background(), p.servidor, seccionPrueba(), false); err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	estado := b.Estado(p.servidor, 1)
	if estado.Construyendo || estado.Progreso != nil {
		t.Errorf("Estado = %+v, se esperaba sin construcción", estado)
	}
	if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0 {
		t.Fatalf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0)
	}
	*estado.ConstruidoEn = 0
	otraVez := b.Estado(p.servidor, 1)
	if otraVez.ConstruidoEn == nil || *otraVez.ConstruidoEn != T0 {
		t.Error("el *int64 de Estado no es una copia")
	}

	// El *Progreso también se copia.
	b.mu.Lock()
	b.entradas[clavePrueba()].progreso = &Progreso{Hechas: 1, Total: 2, Fase: "tracks"}
	b.mu.Unlock()
	conProgreso := b.Estado(p.servidor, 1)
	if conProgreso.Progreso == nil {
		t.Fatal("Estado.Progreso = nil, se esperaba uno")
	}
	*conProgreso.Progreso = Progreso{}
	otraVez = b.Estado(p.servidor, 1)
	if otraVez.Progreso == nil || otraVez.Progreso.Hechas != 1 {
		t.Error("el *Progreso de Estado no es una copia")
	}
}

// TestApuntesEnElIndice: el apunte viaja en pistas, álbumes y artistas; en las
// fichas solo el bloque de arriba, nunca la reseña; y la guarda de álbumes
// cuenta el apunte como contenido.
func TestApuntesEnElIndice(t *testing.T) {
	// indiceDe construye el índice de las páginas ya cargadas y devuelve su
	// JSON analizado y su texto crudo.
	indiceDe := func(t *testing.T, p *plexDePrueba) (map[string]any, string) {
		t.Helper()
		a, _ := almacenDePrueba(t)
		publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		return cargaDe(t, publicado.GZ), descomprimido(t, publicado.GZ)
	}
	// ficha devuelve la entrada de albums o artists para esa clave.
	ficha := func(t *testing.T, carga map[string]any, clase, clave string) map[string]any {
		t.Helper()
		entradas, ok := carga[clase].(map[string]any)
		if !ok {
			t.Fatalf("%s no es un mapa: %T", clase, carga[clase])
		}
		entrada, ok := entradas[clave].(map[string]any)
		if !ok {
			t.Fatalf("%s[%s] no existe: %v", clase, clave, entradas)
		}
		return entrada
	}

	t.Run("álbum con reseña no lleva ap", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(0))
		p.paginas("9", pagina(1, `{"ratingKey":"2","title":"a2","summary":"reseña","year":1999}`))
		p.paginas("8", pagina(0))
		carga, _ := indiceDe(t, p)

		if album := ficha(t, carga, "albums", "2"); album["ap"] != nil {
			t.Errorf("el álbum lleva ap: %v", album)
		}
	})

	t.Run("álbum con apunte deja la reseña fuera", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(0))
		p.paginas("9", pagina(1, `{"ratingKey":"2","title":"a2","summary":"apunte\n\n--- lauds ---\n\nreseña"}`))
		p.paginas("8", pagina(0))
		carga, texto := indiceDe(t, p)

		if album := ficha(t, carga, "albums", "2"); album["ap"] != "apunte" {
			t.Errorf("ap = %v, se esperaba \"apunte\"", album["ap"])
		}
		if strings.Contains(texto, "reseña") {
			t.Errorf("la reseña viajó al payload: %s", texto)
		}
	})

	t.Run("artista con bio y con nota", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(0))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(2,
			`{"ratingKey":"3","title":"ar3","summary":"BIOGRAFIA_UNICA_AR3"}`,
			`{"ratingKey":"4","title":"ar4","summary":"nota\n\n--- lauds ---\n\nBIOGRAFIA_UNICA_AR4"}`))
		carga, texto := indiceDe(t, p)

		if artista := ficha(t, carga, "artists", "3"); artista["ap"] != nil {
			t.Errorf("el artista con bio lleva ap: %v", artista)
		}
		if artista := ficha(t, carga, "artists", "4"); artista["ap"] != "nota" {
			t.Errorf("ap = %v, se esperaba \"nota\"", artista["ap"])
		}
		if strings.Contains(texto, "BIOGRAFIA_UNICA_AR3") || strings.Contains(texto, "BIOGRAFIA_UNICA_AR4") {
			t.Errorf("la biografía viajó al payload: %s", texto)
		}
	})

	t.Run("pista con summary y sin él", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(2,
			`{"ratingKey":"5","title":"t5","summary":"solo esto"}`,
			`{"ratingKey":"6","title":"t6"}`))
		p.paginas("9", pagina(0))
		p.paginas("8", pagina(0))
		carga, _ := indiceDe(t, p)

		pistas, ok := carga["tracks"].([]any)
		if !ok || len(pistas) != 2 {
			t.Fatalf("tracks = %v, se esperaban 2", carga["tracks"])
		}
		primera, ok := pistas[0].(map[string]any)
		if !ok {
			t.Fatalf("la pista 5 no es un objeto: %v", pistas[0])
		}
		if primera["ap"] != "solo esto" {
			t.Errorf("ap = %v, se esperaba \"solo esto\"", primera["ap"])
		}
		segunda, ok := pistas[1].(map[string]any)
		if !ok {
			t.Fatalf("la pista 6 no es un objeto: %v", pistas[1])
		}
		if _, hay := segunda["ap"]; hay {
			t.Errorf("la pista sin summary lleva ap: %v", segunda)
		}
	})

	t.Run("la guarda de álbumes cuenta el apunte", func(t *testing.T) {
		p := plexFalso(t)
		p.paginas("10", pagina(0))
		p.paginas("9", pagina(2,
			`{"ratingKey":"7","title":"a7","summary":"apunte\n\n--- lauds ---\n\n"}`,
			`{"ratingKey":"8","title":"a8","summary":""}`))
		p.paginas("8", pagina(1, `{"ratingKey":"9","title":"ar9","summary":"apunte\n\n--- lauds ---\n\n"}`))
		carga, _ := indiceDe(t, p)

		if album := ficha(t, carga, "albums", "7"); album["ap"] != "apunte" {
			t.Errorf("ap = %v, se esperaba \"apunte\"", album["ap"])
		}
		albumes, ok := carga["albums"].(map[string]any)
		if !ok {
			t.Fatalf("albums no es un mapa: %v", carga["albums"])
		}
		if _, hay := albumes["8"]; hay {
			t.Errorf("el álbum vacío entró en albums: %v", albumes)
		}
		if artista := ficha(t, carga, "artists", "9"); artista["ap"] != "apunte" {
			t.Errorf("ap del artista = %v, se esperaba \"apunte\"", artista["ap"])
		}
	})
}
