package soulseek

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
)

// carpetasFalso es un par de pruebas: devuelve la lista programada o su error.
type carpetasFalso struct {
	carpetas []protocolo.Carpeta
	err      error
}

func (c carpetasFalso) FolderContents(context.Context, string, string) ([]protocolo.Carpeta, error) {
	return c.carpetas, c.err
}

// conCarpetas inyecta el par falso en el motor del entorno.
func (e *entorno) conCarpetas(c carpetasFalso) {
	e.t.Helper()
	e.rutas.mu.Lock()
	defer e.rutas.mu.Unlock()
	if e.rutas.motor == nil {
		e.t.Fatal("no hay motor donde inyectar el par")
	}
	e.rutas.motor.contenido = c
}

const carpetaPrueba = `@@abc\Pink Floyd\The Wall`

func rutaCarpeta(usuario, carpeta string) string {
	q := url.Values{"usuario": {usuario}, "carpeta": {carpeta}}
	return "/api/soulseek/carpetas?" + q.Encode()
}

func TestContenidoCarpetaDevuelveTodosLosFicheros(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.conCarpetas(carpetasFalso{carpetas: []protocolo.Carpeta{
		{Nombre: carpetaPrueba, Ficheros: []protocolo.Fichero{
			{Ruta: "01 - In the Flesh.flac", Tamano: 30 << 20, Atributos: protocolo.Atributos{Bits: 16, Muestreo: 44100}},
			{Ruta: "cover.jpg", Tamano: 200 << 10},
		}},
		{Nombre: carpetaPrueba + `\CD1`, Ficheros: []protocolo.Fichero{
			{Ruta: "02 - The Thin Ice.flac", Tamano: 28 << 20},
		}},
		// Fuera de la carpeta pedida: se ignora.
		{Nombre: `@@abc\Pink Floyd\Animals`, Ficheros: []protocolo.Fichero{
			{Ruta: "01 - Pigs.flac", Tamano: 40 << 20},
		}},
		// Carpeta hermana que comparte el prefijo «The Wall»: el filtro exige
		// el separador, así que «The Wall 2» también se ignora.
		{Nombre: `@@abc\Pink Floyd\The Wall 2`, Ficheros: []protocolo.Fichero{
			{Ruta: "01 - The Wall 2.flac", Tamano: 42 << 20},
		}},
	}})

	r := e.pedir(peticion{metodo: http.MethodGet, ruta: rutaCarpeta("ana", carpetaPrueba)})
	if r.estado != http.StatusOK {
		t.Fatalf("GET carpetas = %d %s", r.estado, r.cuerpo)
	}
	var cuerpo ContenidoCarpeta
	if err := json.Unmarshal(r.cuerpo, &cuerpo); err != nil {
		t.Fatal(err)
	}
	if cuerpo.Usuario != "ana" || cuerpo.Carpeta != carpetaPrueba {
		t.Errorf("cuerpo = %+v", cuerpo)
	}
	if len(cuerpo.Ficheros) != 3 {
		t.Fatalf("ficheros = %d, se esperaban 3: %+v", len(cuerpo.Ficheros), cuerpo.Ficheros)
	}
	if cuerpo.Ficheros[0].Nombre != "01 - In the Flesh.flac" ||
		cuerpo.Ficheros[0].Ruta != carpetaPrueba+`\01 - In the Flesh.flac` {
		t.Errorf("primer fichero = %+v", cuerpo.Ficheros[0])
	}
	if cuerpo.Ficheros[2].Ruta != carpetaPrueba+`\CD1\02 - The Thin Ice.flac` {
		t.Errorf("la subcarpeta no se incluyó: %+v", cuerpo.Ficheros[2])
	}
	if !strings.Contains(string(r.cuerpo), `"bits":16`) || !strings.Contains(string(r.cuerpo), `"muestreo":44100`) {
		t.Errorf("faltan los atributos de audio: %s", r.cuerpo)
	}
}

func TestContenidoCarpetaSinParametros(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/carpetas?usuario=ana"}).
		esperarError(t, http.StatusBadRequest, "Falta el usuario o la carpeta del par")
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/carpetas?carpeta=x"}).
		esperarError(t, http.StatusBadRequest, "Falta el usuario o la carpeta del par")
}

func TestContenidoCarpetaSinMotor(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.pedir(peticion{metodo: http.MethodGet, ruta: rutaCarpeta("ana", carpetaPrueba)}).
		esperarError(t, http.StatusConflict, "Soulseek no está conectado: pulsa «Conectar» o revisa la cuenta en Ajustes › Sonido › Módulos")
}

func TestContenidoCarpetaDistingueNoRespondeDeInalcanzable(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()

	// El par no mandó la lista: 504.
	e.conCarpetas(carpetasFalso{err: fmt.Errorf("%w: ana no mandó la lista de %s en 30 s",
		descargas.ErrSinRespuesta, carpetaPrueba)})
	e.pedir(peticion{metodo: http.MethodGet, ruta: rutaCarpeta("ana", carpetaPrueba)}).
		esperarError(t, http.StatusGatewayTimeout,
			"El par ana no mandó la lista de la carpeta a tiempo: vuelve a intentarlo")

	// No se pudo contactar con el par: 502 con el detalle, sin repetir prefijo.
	e.conCarpetas(carpetasFalso{err: fmt.Errorf("No se pudo pedir la carpeta a ana: usuario desconectado")})
	r := e.pedir(peticion{metodo: http.MethodGet, ruta: rutaCarpeta("ana", carpetaPrueba)})
	if r.estado != http.StatusBadGateway {
		t.Fatalf("estado = %d, se esperaba 502: %s", r.estado, r.cuerpo)
	}
	if got, _ := r.mapa(t)["error"].(string); got != "No se pudo pedir la carpeta a ana: usuario desconectado" {
		t.Errorf("error = %q", got)
	}

	// Un error que no nombra la operación sí lleva el prefijo con el usuario.
	e.conCarpetas(carpetasFalso{err: errors.New("tiempo agotado")})
	r = e.pedir(peticion{metodo: http.MethodGet, ruta: rutaCarpeta("ana", carpetaPrueba)})
	if got, _ := r.mapa(t)["error"].(string); got != "No se pudo contactar con ana: tiempo agotado" {
		t.Errorf("error = %q", got)
	}

	// El gestor de descargas está cerrado: 503.
	e.conCarpetas(carpetasFalso{err: descargas.ErrCerrado})
	e.pedir(peticion{metodo: http.MethodGet, ruta: rutaCarpeta("ana", carpetaPrueba)}).
		esperarError(t, http.StatusServiceUnavailable, mensajeCarpetaCerrada)
}

func TestSueltoDeUnaSolaPista(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	const id = "0123456789abcdef"
	e.inyectarBusqueda(busqueda.Instantanea{ID: id, Terminada: true,
		Resultados: []protocolo.Resultado{resultadoDe("ana", `@@a\Pink Floyd\The Wall`, "flac", 1)}})
	lista := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + id}).mapa(t)["fuentes"].([]any)
	fuente := lista[0].(map[string]any)["id"].(string)
	carpeta := lista[0].(map[string]any)["carpeta"].(string)
	pista := carpeta + `\01 pista.flac`

	// La pista tiene que estar dentro de la carpeta de la fuente.
	r := e.json(http.MethodPost, "/api/soulseek/trabajos", map[string]any{
		"busqueda": id, "fuente": fuente, "suelto": true, "fichero": `@@otra\carpeta\x.flac`,
	})
	r.esperarError(t, http.StatusBadRequest, "Esa pista no está en la carpeta de la fuente")

	r = e.json(http.MethodPost, "/api/soulseek/trabajos", map[string]any{
		"busqueda": id, "fuente": fuente, "suelto": true, "fichero": pista, "tamano": 30 << 20,
	})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST suelto de una pista = %d %s", r.estado, r.cuerpo)
	}
	datos, err := os.ReadFile(filepath.Join(e.dir, "datos", "soulseek", "trabajos.json"))
	if err != nil || !strings.Contains(string(datos), `"unFichero":true`) {
		t.Errorf("trabajos.json sin la marca de una sola pista (%v): %s", err, datos)
	}
}
