// Rutas de la biblioteca: el índice y su estado, el escaneo de Plex, la
// valoración de una pista y la edición de metadatos.
//
// Porta de server/server.js las cuatro rutas de /api/library (780-894), el
// PUT /api/rate/:key (1134-1157) y la edición de metadatos (1407-1435), con los
// mismos mensajes, códigos de estado y peticiones a Plex que el servidor Node.
// El índice comprimido y su caché los pone el paquete indice; aquí solo se
// sirven.
package biblioteca

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoSecciones es el timeoutMs de /library/sections y del escaneo.
	plazoSecciones = 10 * time.Second
	// plazoConteo es el timeoutMs de la consulta del número de pistas.
	plazoConteo = 10 * time.Second
	// rutaConteo es la consulta barata que solo pide el total de pistas de
	// una sección: type=10 son las pistas y Size=0 no trae ninguna.
	rutaConteo = "/all?type=10&X-Plex-Container-Start=0&X-Plex-Container-Size=0"
)

// Rutas atiende las rutas de la biblioteca: el índice y su estado, el escaneo
// de Plex, la valoración de una pista y la edición de metadatos (server.js
// 780-894, 1134-1157 y 1407-1435). Los tres campos son obligatorios.
type Rutas struct {
	Plex     *plex.Cliente     // los servidores Plex
	Sesiones *sesiones.Almacen // sesiones del navegador (cookie gbsid)
	Indice   *indice.Almacen   // índices de biblioteca y notas recientes

	// reindex lo crea Registrar; agrupa las reconstrucciones aplazadas.
	reindex *programador

	// intervaloRefresco y topeRefresco los fija Registrar con sus constantes;
	// las pruebas del refresco de metadatos los acortan.
	intervaloRefresco time.Duration
	topeRefresco      time.Duration
}

// respuestaOK es el {ok:true} de las tres mutaciones sencillas.
type respuestaOK struct {
	OK bool `json:"ok"`
}

// respuestaEscaneo es el cuerpo de GET /api/library/scan.
type respuestaEscaneo struct {
	Escaneando  bool   `json:"escaneando"`
	EscaneadoEn *int64 `json:"escaneadoEn"` // segundos unix; nil sale null
	Pistas      *int64 `json:"pistas"`      // nil sale null
}

// Registrar crea el programador de reindexados y añade las nueve rutas al
// enrutador, en el orden de server.js.
func (b *Rutas) Registrar(e *web.Enrutador) {
	b.reindex = nuevoProgramador(b.Plex, b.Indice)
	b.intervaloRefresco = intervaloRefresco
	b.topeRefresco = topeRefresco
	e.Registrar("GET", "/api/library/index", b.indiceDeSeccion)
	e.Registrar("GET", "/api/library/status", b.estadoDelIndice)
	e.Registrar("GET", "/api/library/version", b.versionDelIndice)
	e.Registrar("POST", "/api/library/scan", b.escanear)
	e.Registrar("GET", "/api/library/scan", b.estadoDelEscaneo)
	e.Registrar("PUT", "/api/rate/:key", b.valorar)
	e.Registrar("PUT", "/api/meta/:key", b.editar)
	e.Registrar("POST", "/api/meta/batch", b.editarTanda)
	e.Registrar("POST", "/api/meta/:key/refresh", b.refrescar)
}

// Reindexar avisa de que el índice de esa sección quedó viejo tras escribir en
// Plex desde fuera de este paquete: programa la misma reconstrucción aplazada
// que las ediciones de metadatos, agrupada por servidor y sección. main se lo
// pasa a servidor-apuntes como valor de método, siempre después de Registrar,
// que es quien crea el programador.
func (b *Rutas) Reindexar(srv plex.Servidor, seccionID int64) {
	b.reindex.programar(srv, seccionID)
}

// indiceDeSeccion equivale a GET /api/library/index (server.js 780-812).
func (b *Rutas) indiceDeSeccion(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	seccionID, err := seccionDe(r.URL.RawQuery)
	if err != nil {
		return err
	}
	refrescar := parametro(r.URL.RawQuery, "refresh") == "1"

	seccion, err := seccionEntera(r.Context(), b.Plex, servidor, seccionID)
	if err != nil {
		return err
	}
	publicado, err := b.Indice.Obtener(r.Context(), servidor, seccion, refrescar)
	if err != nil {
		return err
	}

	if r.Header.Get("If-None-Match") == publicado.ETag {
		web.Enviar(w, 304, nil, map[string]string{"ETag": publicado.ETag})
		return nil
	}
	web.Enviar(w, 200, publicado.GZ, map[string]string{
		"Content-Type":     "application/json; charset=utf-8",
		"Content-Encoding": "gzip",
		"ETag":             publicado.ETag,
		"Cache-Control":    "no-cache",
	})
	return nil
}

// estadoDelIndice equivale a GET /api/library/status (server.js 813-825). No
// habla con Plex ni toca el disco: el navegador la sondea cada 700 ms.
func (b *Rutas) estadoDelIndice(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	seccionID, _ := js.Entero(parametro(r.URL.RawQuery, "section"))
	web.EnviarJSON(w, 200, b.Indice.Estado(servidor, seccionID), nil)
	return nil
}

// versionDelIndice es GET /api/library/version: la marca de la última
// reconstrucción. Hace la comprobación barata de caducidad (limitada por el
// TTL) y, si el índice está viejo, lanza la reconstrucción en segundo plano
// sin esperarla; el navegador verá el builtAt nuevo en la consulta siguiente.
func (b *Rutas) versionDelIndice(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	seccionID, _ := js.Entero(parametro(r.URL.RawQuery, "section"))
	web.EnviarJSON(w, 200, b.Indice.Version(r.Context(), servidor, seccionID), nil)
	return nil
}

// escanear equivale a POST /api/library/scan (server.js 826-844): da a Plex la
// orden de escanear la sección y confirma, sin esperar a que termine.
func (b *Rutas) escanear(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	seccionID, err := seccionDe(r.URL.RawQuery)
	if err != nil {
		return err
	}

	var descartado json.RawMessage
	err = b.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/sections/"+strconv.FormatInt(seccionID, 10)+"/refresh",
		plex.Opciones{Token: servidor.Token, Metodo: "GET", Plazo: plazoSecciones},
		&descartado)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// estadoDelEscaneo equivale a GET /api/library/scan (server.js 846-894).
func (b *Rutas) estadoDelEscaneo(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	seccionID, err := seccionDe(r.URL.RawQuery)
	if err != nil {
		return err
	}

	secciones, err := pedirSecciones(r.Context(), b.Plex, servidor)
	if err != nil {
		return err
	}
	d, hay := buscarSeccion(secciones, seccionID)
	if !hay {
		return fallo.Nuevo(404, "Sección no encontrada")
	}

	// La consulta del número de pistas cuesta y se traga sus fallos: el
	// cliente lee null como «no se sabe» y entonces no espera.
	var pistas *int64
	var conteo modelo.Respuesta
	err = b.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/sections/"+strconv.FormatInt(seccionID, 10)+rutaConteo,
		plex.Opciones{Token: servidor.Token, Plazo: plazoConteo}, &conteo)
	if err == nil {
		mc := conteo.MediaContainer
		if mc.TotalSize.Presente() {
			n := mc.TotalSize.Entero()
			pistas = &n
		} else if mc.Size.Presente() {
			n := mc.Size.Entero()
			pistas = &n
		}
	}

	web.EnviarJSON(w, 200, respuestaEscaneo{
		Escaneando:  escaneandoDe(d.Refreshing),
		EscaneadoEn: segundosDeCrudo(d.ScannedAt),
		Pistas:      pistas,
	}, nil)
	return nil
}

// escaneandoDe es la lista blanca de Node: los bytes de refreshing son
// exactamente true, 1, "1" o "true". El campo ausente, false, 0 y "0" dan
// false, que es el caso normal y el que más veces se lee.
func escaneandoDe(crudo json.RawMessage) bool {
	s := string(crudo)
	return s == "true" || s == "1" || s == `"1"` || s == `"true"`
}

// segundosDeCrudo es `scannedAt ? parseInt(scannedAt, 10) : null`: un valor
// falsy da nil, un texto se lee tal cual o desde la cadena, y lo que no sea un
// entero da nil (el NaN que JSON.stringify escribe null).
func segundosDeCrudo(crudo json.RawMessage) *int64 {
	if !veraz(crudo) {
		return nil
	}
	var texto string
	if crudo[0] == '"' {
		var s string
		if err := json.Unmarshal(crudo, &s); err != nil {
			return nil
		}
		texto = s
	} else {
		texto = string(crudo)
	}
	n, ok := js.Entero(texto)
	if !ok {
		return nil
	}
	return &n
}
