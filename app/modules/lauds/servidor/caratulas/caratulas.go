// Búsqueda de carátulas por internet, compartida por Procesar y Edición
// (tarea 102).
//
// Ofrece candidatas de Cover Art Archive (a través del cliente de MusicBrainz),
// de la búsqueda pública de iTunes y de la de Deezer, las tres en paralelo y
// con su plazo; sirve las imágenes de iTunes y Deezer por sendos proxies que
// solo admiten sus CDN (*.mzstatic.com y *.dzcdn.net): nada de SSRF. Cada fuente
// que falla deja un aviso y un vacío por fallo es un 502, no un 200 sin
// candidatas. Vive aquí desde la tarea 102, cuando la búsqueda salió del módulo
// Soulseek para que Edición también la use con Soulseek apagado.
package caratulas

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // registra los formatos para image.DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// BaseItunes es la búsqueda pública de iTunes: sin clave y con buena
	// cobertura de reediciones.
	BaseItunes = "https://itunes.apple.com/search"
	// BaseDeezer es la búsqueda pública de Deezer: sin clave y con portadas de
	// 1000×1000.
	BaseDeezer = "https://api.deezer.com/search/album"
	// PlazoCaratulas es el tope de la búsqueda entera y, como las tres fuentes
	// van en paralelo bajo el mismo contexto, el de cada fuente: es el plazo
	// que manda. El cliente HTTP de las carátulas no lleva un timeout más corto
	// que este (lleva el mismo), para que el reintento de una imagen no se
	// quede sin margen.
	PlazoCaratulas = 20 * time.Second
	// limiteItunes son los resultados que se piden a iTunes.
	limiteItunes = 5
	// limiteDeezer son los resultados que se piden a Deezer.
	limiteDeezer = 5
	// maxCandidatasMB son los discos de MusicBrainz que se prueban.
	maxCandidatasMB = 3
	// tamanoMiniaturaMB es la talla de la miniatura de Cover Art Archive.
	tamanoMiniaturaMB = 500
	// tamanoPortadaMB es la talla que se pide a Cover Art Archive.
	tamanoPortadaMB = 1200
	// topeCuerpoItunes es lo máximo que se acepta de la respuesta JSON.
	topeCuerpoItunes = 2 << 20
	// topeCuerpoDeezer es lo máximo que se acepta de la respuesta JSON.
	topeCuerpoDeezer = 2 << 20
	// topeImagenCaratula es lo máximo que se acepta de una imagen.
	topeImagenCaratula = 20 << 20
	// tamanoItunes es la talla grande a la que se reescribe artworkUrl100.
	tamanoItunes = "1400x1400bb.jpg"
	// vidaCacheItunes es lo que vale una búsqueda de iTunes guardada.
	vidaCacheItunes = 7 * 24 * time.Hour
	// carpetaCacheItunes es la subcarpeta de la caché de iTunes.
	carpetaCacheItunes = "itunes"
	// vidaCacheDeezer es lo que vale una búsqueda de Deezer guardada.
	vidaCacheDeezer = 7 * 24 * time.Hour
	// carpetaCacheDeezer es la subcarpeta de la caché de Deezer.
	carpetaCacheDeezer = "deezer"
	// carpetaCaratulas es la subcarpeta de DATA_DIR de este paquete.
	carpetaCaratulas = "caratulas"
	// prefijoCaratulaMB es lo único con lo que puede empezar una carátula de
	// MusicBrainz: el mismo que sirve el módulo de MusicBrainz.
	prefijoCaratulaMB = "/api/musicbrainz/caratula/"
)

// Textos fijos de los errores (los traduce public/js/errores-servidor.js).
const (
	mensajeApagado          = "La búsqueda de carátulas por internet necesita Soulseek o Edición activos: actívalos en Ajustes › Sonido › Módulos"
	mensajeBusquedaVacia    = "La búsqueda está vacía: escribe artista o disco"
	mensajeCaratulaInvalida = "Carátula no válida"
	// mensajeItunesFallo es el 502 de una imagen de iTunes que no llega.
	mensajeItunesFallo = "No se pudo descargar la carátula de iTunes"
	// mensajeDeezerFallo es el 502 de una imagen de Deezer que no llega.
	mensajeDeezerFallo = "No se pudo descargar la carátula de Deezer"
)

// Motivos con los que una fuente de carátulas puede fallar; van dentro de los
// avisos «fuente: motivo» que ve el navegador.
const (
	motivoPlazo         = "se agotó el plazo"
	motivoSinRespuesta  = "no respondió"
	motivoPortadaFuente = "no se pudo bajar la portada"
)

// errSinPortadaFuente es el fallo de una fuente que respondió pero cuya(s)
// imagen(es) no se pudieron bajar.
var errSinPortadaFuente = errors.New(motivoPortadaFuente)

// reRGMBID es la forma de un release group de MusicBrainz.
var reRGMBID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// reItunes casa el sufijo de talla de una URL de artwork de iTunes.
var reItunes = regexp.MustCompile(`/\d+x\d+(bb)?\.(jpg|png)$`)

// reItunesURL casa una URL segura del CDN de iTunes.
var reItunesURL = regexp.MustCompile(`^https://[^/]*\.mzstatic\.com/`)

// CandidataCaratula es una carátula que ofrece la búsqueda por internet. Las
// de MusicBrainz traen RGMBID; las de iTunes y Deezer, la URL grande en `URL`.
// Miniatura es la dirección que puede pintar el navegador.
type CandidataCaratula struct {
	Origen    string `json:"origen"` // musicbrainz|itunes|deezer
	RGMBID    string `json:"rgmbid,omitempty"`
	URL       string `json:"url,omitempty"`
	Miniatura string `json:"miniatura"`
	Ancho     int    `json:"ancho"`
	Alto      int    `json:"alto"`
	KiB       int    `json:"kib"`
}

// RespuestaCaratulas es la respuesta de la búsqueda por internet: las
// candidatas y un aviso «fuente: motivo» por cada fuente que falló. Los dos
// campos van siempre, aunque estén vacíos.
type RespuestaCaratulas struct {
	Candidatas []CandidataCaratula `json:"candidatas"`
	Avisos     []string            `json:"avisos"`
}

// Eleccion es la carátula elegida a mano que se quiere bajar: de MusicBrainz
// (RGMBID) o de iTunes y Deezer (URL).
type Eleccion struct {
	Origen string
	RGMBID string
	URL    string
}

// resultadoItunes es lo que se toma de cada resultado de iTunes.
type resultadoItunes struct {
	ArtworkURL100 string `json:"artworkUrl100"`
}

// resultadoDeezer es lo que se toma de cada resultado de Deezer.
type resultadoDeezer struct {
	CoverXL string `json:"cover_xl"`
	Titulo  string `json:"title"`
	Artista struct {
		Nombre string `json:"name"`
	} `json:"artist"`
}

// cacheItunes es lo que se guarda de una búsqueda de iTunes.
type cacheItunes struct {
	H          int64             `json:"h"`
	Resultados []resultadoItunes `json:"resultados"`
}

// cacheDeezer es lo que se guarda de una búsqueda de Deezer.
type cacheDeezer struct {
	H          int64             `json:"h"`
	Resultados []resultadoDeezer `json:"resultados"`
}

// fuenteCaratula es una fuente remota de carátulas: su nombre, para el aviso,
// y su búsqueda.
type fuenteCaratula struct {
	nombre string
	buscar func(context.Context) ([]CandidataCaratula, error)
}

// resultadoFuente es lo que deja una fuente al terminar en paralelo.
type resultadoFuente struct {
	candidatas []CandidataCaratula
	err        error
}

// catalogoMB es lo que se usa de *musicbrainz.Cliente: buscar ediciones y
// bajar su portada.
type catalogoMB interface {
	BuscarEdiciones(ctx context.Context, artista, titulo string) ([]musicbrainz.EdicionMB, error)
	Portada(ctx context.Context, rgmbid string, tamano int) ([]byte, string, error)
}

// Dependencias son las piezas que Nuevo necesita.
type Dependencias struct {
	CarpetaDatos string // DATA_DIR; este paquete usa DATA_DIR/caratulas
	MusicBrainz  *musicbrainz.Cliente
	Sesiones     *sesiones.Almacen
	Ajustes      func() ajustes.Ajustes
}

// Rutas atiende la API de carátulas por internet y sabe bajar la elegida.
type Rutas struct {
	sesiones *sesiones.Almacen
	ajustes  func() ajustes.Ajustes
	carpeta  string

	catalogo catalogoMB

	// itunesBase es la búsqueda pública de iTunes, deezerBase la de Deezer y
	// httpCliente el transporte de ambas; inyectables en pruebas.
	itunesBase     string
	deezerBase     string
	httpCliente    *http.Client
	plazoCaratulas time.Duration
	ahora          func() time.Time
}

// Nuevo monta las rutas sobre DATA_DIR/caratulas. Las cachés viven en
// DATA_DIR/caratulas/itunes y DATA_DIR/caratulas/deezer; se crean al guardar
// la primera búsqueda.
func Nuevo(d Dependencias) *Rutas {
	r := &Rutas{
		sesiones:       d.Sesiones,
		ajustes:        d.Ajustes,
		carpeta:        filepath.Join(d.CarpetaDatos, carpetaCaratulas),
		itunesBase:     BaseItunes,
		deezerBase:     BaseDeezer,
		httpCliente:    &http.Client{Timeout: PlazoCaratulas, CheckRedirect: permitirRedireccion},
		plazoCaratulas: PlazoCaratulas,
		ahora:          time.Now,
	}
	if d.MusicBrainz != nil {
		r.catalogo = d.MusicBrainz
	}
	return r
}

// Registrar añade las rutas de carátulas por internet al enrutador.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/caratulas", r.caratulasRuta)
	e.Registrar(http.MethodGet, "/api/caratulas/itunes", r.caratulaItunesRuta)
	e.Registrar(http.MethodGet, "/api/caratulas/deezer", r.caratulaDeezerRuta)
}

// comprobarAcceso exige sesión con servidor Plex y Soulseek o Edición activos.
func (r *Rutas) comprobarAcceso(req *http.Request) error {
	if _, err := r.sesiones.Servidor(req); err != nil {
		return err
	}
	aj := r.ajustes()
	if !aj.SoulseekActivo && !aj.EdicionActivo {
		return fallo.Nuevo(http.StatusConflict, mensajeApagado)
	}
	return nil
}

// Bajar resuelve la carátula elegida a mano a sus datos: valida el origen y la
// URL contra su CDN y baja la imagen de 1200 px de Cover Art Archive o la
// grande de iTunes o Deezer.
func (r *Rutas) Bajar(ctx context.Context, c Eleccion) ([]byte, string, error) {
	switch c.Origen {
	case "musicbrainz":
		if r.catalogo == nil || !reRGMBID.MatchString(c.RGMBID) {
			return nil, "", fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
		}
		return r.portadaDeEdicion(ctx, c.RGMBID)
	case "itunes":
		if !URLItunesValida(c.URL) {
			return nil, "", fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
		}
		return r.bajarImagen(ctx, c.URL, mensajeItunesFallo)
	case "deezer":
		if !URLDeezerValida(c.URL) {
			return nil, "", fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
		}
		return r.bajarImagen(ctx, c.URL, mensajeDeezerFallo)
	default:
		return nil, "", fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
}

// caratulasRuta atiende GET /api/caratulas?artista=&disco=.
func (r *Rutas) caratulasRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobarAcceso(req); err != nil {
		return err
	}
	artista := strings.TrimSpace(req.URL.Query().Get("artista"))
	disco := strings.TrimSpace(req.URL.Query().Get("disco"))
	if artista == "" && disco == "" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeBusquedaVacia)
	}
	// Las tres fuentes van a la vez y con un tope común: la respuesta no tarda
	// más de PlazoCaratulas aunque una se atranque.
	ctx, cancelar := context.WithTimeout(req.Context(), r.plazoDeCaratulas())
	defer cancelar()
	candidatas, avisos := buscarFuentes(ctx, []fuenteCaratula{
		{"MusicBrainz", func(ctx context.Context) ([]CandidataCaratula, error) {
			return r.candidatasMusicBrainz(ctx, artista, disco)
		}},
		{"iTunes", func(ctx context.Context) ([]CandidataCaratula, error) {
			return r.candidatasItunes(ctx, artista, disco)
		}},
		{"Deezer", func(ctx context.Context) ([]CandidataCaratula, error) {
			return r.candidatasDeezer(ctx, artista, disco)
		}},
	})
	// Sin candidatas y con alguna fuente caída, es un 502 con el motivo; nunca
	// un 200 vacío que se confunda con «no se encontró ninguna».
	if len(candidatas) == 0 && len(avisos) > 0 {
		return fallo.Nuevo(http.StatusBadGateway, strings.Join(avisos, "; "))
	}
	web.EnviarJSON(w, http.StatusOK, RespuestaCaratulas{Candidatas: candidatas, Avisos: avisos}, nil)
	return nil
}

// buscarFuentes lanza las fuentes en paralelo y junta sus candidatas
// deduplicadas con un aviso «fuente: motivo» por cada una que falló. Todas
// comparten el contexto, que ya trae el plazo de la búsqueda. Nunca devuelve
// slices nil.
func buscarFuentes(ctx context.Context, fuentes []fuenteCaratula) ([]CandidataCaratula, []string) {
	resultados := make([]resultadoFuente, len(fuentes))
	var espera sync.WaitGroup
	for i, fuente := range fuentes {
		espera.Add(1)
		go func(i int, fuente fuenteCaratula) {
			defer espera.Done()
			resultados[i].candidatas, resultados[i].err = fuente.buscar(ctx)
		}(i, fuente)
	}
	espera.Wait()
	candidatas := make([]CandidataCaratula, 0)
	avisos := make([]string, 0)
	for i, fuente := range fuentes {
		if resultados[i].err != nil {
			avisos = append(avisos, fuente.nombre+": "+motivoFuente(resultados[i].err))
			continue
		}
		candidatas = append(candidatas, resultados[i].candidatas...)
	}
	return deduplicarCandidatas(candidatas), avisos
}

// motivoFuente resume por qué falló una fuente, para el aviso.
func motivoFuente(err error) string {
	switch {
	case errors.Is(err, errSinPortadaFuente):
		return motivoPortadaFuente
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return motivoPlazo
	default:
		return motivoSinRespuesta
	}
}

// plazoDeCaratulas es el tope de la búsqueda, con su valor por defecto.
func (r *Rutas) plazoDeCaratulas() time.Duration {
	if r.plazoCaratulas > 0 {
		return r.plazoCaratulas
	}
	return PlazoCaratulas
}

// caratulaItunesRuta atiende GET /api/caratulas/itunes?url=: un proxy de la
// CDN de iTunes. Solo admite https de *.mzstatic.com.
func (r *Rutas) caratulaItunesRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobarAcceso(req); err != nil {
		return err
	}
	texto := req.URL.Query().Get("url")
	if !URLItunesValida(texto) {
		return fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
	datos, tipo, err := r.bajarImagen(req.Context(), texto, mensajeItunesFallo)
	if err != nil {
		return err
	}
	web.Enviar(w, http.StatusOK, datos, map[string]string{
		"Content-Type":  tipo,
		"Cache-Control": "private, max-age=31536000, immutable",
	})
	return nil
}

// caratulaDeezerRuta atiende GET /api/caratulas/deezer?url=: un proxy de la
// CDN de Deezer. Solo admite https de *.dzcdn.net.
func (r *Rutas) caratulaDeezerRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobarAcceso(req); err != nil {
		return err
	}
	texto := req.URL.Query().Get("url")
	if !URLDeezerValida(texto) {
		return fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
	datos, tipo, err := r.bajarImagen(req.Context(), texto, mensajeDeezerFallo)
	if err != nil {
		return err
	}
	web.Enviar(w, http.StatusOK, datos, map[string]string{
		"Content-Type":  tipo,
		"Cache-Control": "private, max-age=31536000, immutable",
	})
	return nil
}

// candidatasMusicBrainz busca ediciones por artista y disco y prueba a bajar
// su portada de Cover Art Archive (1200 y, si no, 500). Un fallo de un disco
// no descarta los demás; el de la búsqueda sí se propaga. Si probó alguna
// edición y no pudo bajar ninguna portada, la fuente falla.
func (r *Rutas) candidatasMusicBrainz(ctx context.Context, artista, disco string) ([]CandidataCaratula, error) {
	if r.catalogo == nil {
		return nil, nil
	}
	ediciones, err := r.catalogo.BuscarEdiciones(ctx, artista, disco)
	if err != nil {
		log.Printf("caratulas: no se pudieron buscar carátulas en MusicBrainz: %v", err)
		return nil, err
	}
	vistos := map[string]bool{}
	salida := make([]CandidataCaratula, 0, maxCandidatasMB)
	intentadas := 0
	for _, e := range ediciones {
		if e.RGMBID == "" || vistos[e.RGMBID] {
			continue
		}
		vistos[e.RGMBID] = true
		datos, err := conReintento(ctx, func(ctx context.Context) ([]byte, error) {
			d, _, err := r.portadaDeEdicion(ctx, e.RGMBID)
			return d, err
		})
		if errors.Is(err, musicbrainz.ErrSinPortada) {
			// Esa edición no tiene portada en Cover Art Archive: no es un fallo
			// de la fuente.
			continue
		}
		intentadas++
		if err != nil || len(datos) == 0 {
			continue
		}
		ancho, alto := MedirCaratula(datos)
		salida = append(salida, CandidataCaratula{
			Origen:    "musicbrainz",
			RGMBID:    e.RGMBID,
			Miniatura: prefijoCaratulaMB + e.RGMBID + "?t=" + strconv.Itoa(tamanoMiniaturaMB),
			Ancho:     ancho,
			Alto:      alto,
			KiB:       len(datos) >> 10,
		})
		if len(salida) == maxCandidatasMB {
			break
		}
	}
	if intentadas > 0 && len(salida) == 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errSinPortadaFuente
	}
	return salida, nil
}

// candidatasItunes busca en iTunes y mide cada portada (la URL grande).
func (r *Rutas) candidatasItunes(ctx context.Context, artista, disco string) ([]CandidataCaratula, error) {
	term := strings.TrimSpace(strings.TrimSpace(artista) + " " + strings.TrimSpace(disco))
	if term == "" {
		return nil, nil
	}
	resultados, err := r.buscarItunes(ctx, term)
	if err != nil {
		log.Printf("caratulas: no se pudieron buscar carátulas en iTunes: %v", err)
		return nil, err
	}
	urls := make([]string, 0, len(resultados))
	for _, res := range resultados {
		if res.ArtworkURL100 == "" {
			continue
		}
		grande := reescribirItunes(res.ArtworkURL100)
		if !URLItunesValida(grande) {
			continue
		}
		urls = append(urls, grande)
	}
	return r.medirCandidatas(ctx, "itunes", "/api/caratulas/itunes?url=", urls, r.bajarItunes)
}

// candidatasDeezer busca en Deezer por artista y disco y, si no da nada, por
// el texto suelto; mide cada portada cover_xl.
func (r *Rutas) candidatasDeezer(ctx context.Context, artista, disco string) ([]CandidataCaratula, error) {
	term := consultaDeezer(artista, disco)
	if strings.TrimSpace(term) == "" {
		return nil, nil
	}
	resultados, err := r.buscarDeezer(ctx, term)
	if err != nil {
		log.Printf("caratulas: no se pudieron buscar carátulas en Deezer: %v", err)
		return nil, err
	}
	if len(resultados) == 0 {
		if respaldo := strings.TrimSpace(strings.TrimSpace(artista) + " " + strings.TrimSpace(disco)); respaldo != "" && respaldo != term {
			resultados, err = r.buscarDeezer(ctx, respaldo)
			if err != nil {
				log.Printf("caratulas: no se pudieron buscar carátulas en Deezer: %v", err)
				return nil, err
			}
		}
	}
	urls := make([]string, 0, len(resultados))
	for _, res := range resultados {
		if res.CoverXL == "" || !URLDeezerValida(res.CoverXL) {
			continue
		}
		urls = append(urls, res.CoverXL)
	}
	return r.medirCandidatas(ctx, "deezer", "/api/caratulas/deezer?url=", urls, r.bajarDeezer)
}

// medirCandidatas mide las portadas de una fuente y arma sus candidatas. Las
// imágenes que fallan tras el reintento se saltan; si ninguna se pudo bajar
// habiendo direcciones válidas, la fuente falla.
func (r *Rutas) medirCandidatas(ctx context.Context, origen, rutaProxy string, urls []string, bajar func(context.Context, string) ([]byte, error)) ([]CandidataCaratula, error) {
	salida := make([]CandidataCaratula, 0, len(urls))
	for _, u := range urls {
		datos, err := conReintento(ctx, func(ctx context.Context) ([]byte, error) {
			return bajar(ctx, u)
		})
		if err != nil || len(datos) == 0 {
			continue
		}
		ancho, alto := MedirCaratula(datos)
		salida = append(salida, CandidataCaratula{
			Origen:    origen,
			URL:       u,
			Miniatura: rutaProxy + url.QueryEscape(u),
			Ancho:     ancho,
			Alto:      alto,
			KiB:       len(datos) >> 10,
		})
	}
	if len(urls) > 0 && len(salida) == 0 {
		// Si el plazo se agotó a mitad, el motivo es el plazo, no la portada.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errSinPortadaFuente
	}
	return salida, nil
}

// conReintento baja unos datos y, si fallan, lo intenta una vez más; con el
// contexto ya terminado no reintenta, ni reintenta un «esa portada no existe»
// (ErrSinPortada), que no es un fallo pasajero.
func conReintento(ctx context.Context, bajar func(context.Context) ([]byte, error)) ([]byte, error) {
	datos, err := bajar(ctx)
	if err == nil || ctx.Err() != nil || errors.Is(err, musicbrainz.ErrSinPortada) {
		return datos, err
	}
	return bajar(ctx)
}

// consultaDeezer arma la consulta de Deezer: artista y álbum entrecomillados;
// el que falte no se pone.
func consultaDeezer(artista, disco string) string {
	partes := make([]string, 0, 2)
	if artista != "" {
		partes = append(partes, `artist:"`+artista+`"`)
	}
	if disco != "" {
		partes = append(partes, `album:"`+disco+`"`)
	}
	return strings.Join(partes, " ")
}

// buscarItunes pide la búsqueda pública de iTunes, sirviendo la copia guardada
// si todavía vale.
func (r *Rutas) buscarItunes(ctx context.Context, term string) ([]resultadoItunes, error) {
	if resultados, hay := r.leerCacheItunes(term); hay {
		return resultados, nil
	}
	u, err := url.Parse(r.itunesBase)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("term", term)
	q.Set("entity", "album")
	q.Set("limit", strconv.Itoa(limiteItunes))
	u.RawQuery = q.Encode()

	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	respuesta, err := r.clienteHTTP().Do(peticion)
	if err != nil {
		return nil, err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode >= 400 {
		io.Copy(io.Discard, respuesta.Body)
		return nil, fmt.Errorf("iTunes respondió %d", respuesta.StatusCode)
	}
	cuerpo, err := io.ReadAll(io.LimitReader(respuesta.Body, topeCuerpoItunes+1))
	if err != nil {
		return nil, err
	}
	if len(cuerpo) > topeCuerpoItunes {
		return nil, fmt.Errorf("iTunes respondió más de %d MiB", topeCuerpoItunes>>20)
	}
	var sobre struct {
		Results []resultadoItunes `json:"results"`
	}
	if err := json.Unmarshal(cuerpo, &sobre); err != nil {
		return nil, err
	}
	if sobre.Results == nil {
		sobre.Results = []resultadoItunes{}
	}
	// Las búsquedas sin resultados no se guardan: un «no hay nada» de hoy no
	// puede tapar el hallazgo de mañana.
	if len(sobre.Results) > 0 {
		r.guardarCacheItunes(term, sobre.Results)
	}
	return sobre.Results, nil
}

// buscarDeezer pide la búsqueda pública de Deezer, sirviendo la copia guardada
// si todavía vale.
func (r *Rutas) buscarDeezer(ctx context.Context, term string) ([]resultadoDeezer, error) {
	if resultados, hay := r.leerCacheDeezer(term); hay {
		return resultados, nil
	}
	u, err := url.Parse(r.deezerBase)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", term)
	q.Set("limit", strconv.Itoa(limiteDeezer))
	u.RawQuery = q.Encode()

	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	respuesta, err := r.clienteHTTP().Do(peticion)
	if err != nil {
		return nil, err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode >= 400 {
		io.Copy(io.Discard, respuesta.Body)
		return nil, fmt.Errorf("Deezer respondió %d", respuesta.StatusCode)
	}
	cuerpo, err := io.ReadAll(io.LimitReader(respuesta.Body, topeCuerpoDeezer+1))
	if err != nil {
		return nil, err
	}
	if len(cuerpo) > topeCuerpoDeezer {
		return nil, fmt.Errorf("Deezer respondió más de %d MiB", topeCuerpoDeezer>>20)
	}
	var sobre struct {
		Data  []resultadoDeezer `json:"data"`
		Error *struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(cuerpo, &sobre); err != nil {
		return nil, err
	}
	if sobre.Error != nil {
		return nil, fmt.Errorf("Deezer respondió %d: %s", sobre.Error.Code, sobre.Error.Message)
	}
	if sobre.Data == nil {
		sobre.Data = []resultadoDeezer{}
	}
	if len(sobre.Data) > 0 {
		r.guardarCacheDeezer(term, sobre.Data)
	}
	return sobre.Data, nil
}

// bajarItunes baja una imagen del CDN de iTunes, validando el host.
func (r *Rutas) bajarItunes(ctx context.Context, texto string) ([]byte, error) {
	if !URLItunesValida(texto) {
		return nil, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
	datos, _, err := r.bajarImagen(ctx, texto, mensajeItunesFallo)
	return datos, err
}

// bajarDeezer baja una imagen del CDN de Deezer, validando el host.
func (r *Rutas) bajarDeezer(ctx context.Context, texto string) ([]byte, error) {
	if !URLDeezerValida(texto) {
		return nil, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
	datos, _, err := r.bajarImagen(ctx, texto, mensajeDeezerFallo)
	return datos, err
}

// bajarImagen baja una imagen por HTTP con el cliente del servidor. El mensaje
// de fallo lo pone la fuente que la pidió (iTunes o Deezer).
func (r *Rutas) bajarImagen(ctx context.Context, texto, mensajeFallo string) ([]byte, string, error) {
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, texto, nil)
	if err != nil {
		return nil, "", fallo.Nuevo(http.StatusBadGateway, mensajeFallo)
	}
	respuesta, err := r.clienteHTTP().Do(peticion)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", fallo.Nuevo(http.StatusBadGateway, mensajeFallo)
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode >= 400 {
		io.Copy(io.Discard, respuesta.Body)
		return nil, "", fallo.Nuevo(http.StatusBadGateway, mensajeFallo)
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, topeImagenCaratula+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", fallo.Nuevo(http.StatusBadGateway, mensajeFallo)
	}
	if len(datos) > topeImagenCaratula {
		return nil, "", fallo.Nuevo(http.StatusBadGateway, mensajeFallo)
	}
	tipo := respuesta.Header.Get("Content-Type")
	if tipo == "" {
		tipo = http.DetectContentType(datos)
	}
	return datos, tipo, nil
}

// portadaDeEdicion baja la portada de una edición de Cover Art Archive al
// tamaño grande y, si esa talla no está, a la de miniatura.
func (r *Rutas) portadaDeEdicion(ctx context.Context, rgmbid string) ([]byte, string, error) {
	datos, tipo, err := r.catalogo.Portada(ctx, rgmbid, tamanoPortadaMB)
	if err != nil {
		datos, tipo, err = r.catalogo.Portada(ctx, rgmbid, tamanoMiniaturaMB)
	}
	return datos, tipo, err
}

// clienteHTTP es el transporte de las peticiones a iTunes y Deezer.
func (r *Rutas) clienteHTTP() *http.Client {
	if r.httpCliente != nil {
		return r.httpCliente
	}
	return http.DefaultClient
}

// maxSaltosCaratulas es el tope de redirecciones que sigue el cliente de
// carátulas.
const maxSaltosCaratulas = 5

// permitirRedireccion solo deja seguir redirecciones dentro de los hosts que
// sirven carátulas (la CDN de iTunes y Cover Art Archive, que manda a
// archive.org) y como mucho maxSaltosCaratulas saltos: nada de SSRF.
func permitirRedireccion(req *http.Request, via []*http.Request) error {
	if len(via) >= maxSaltosCaratulas {
		return fmt.Errorf("se pasó de %d redirecciones", maxSaltosCaratulas)
	}
	if !hostCaratulas(req.URL.Hostname()) {
		return fmt.Errorf("redirección a un host no permitido: %s", req.URL.Hostname())
	}
	return nil
}

// hostCaratulas dice si un host es de los que sirven carátulas.
func hostCaratulas(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return esDominioDe(host, "mzstatic.com") ||
		esDominioDe(host, "dzcdn.net") ||
		esDominioDe(host, "coverartarchive.org") ||
		esDominioDe(host, "archive.org")
}

// esDominioDe dice si host es el dominio o un subdominio suyo.
func esDominioDe(host, dominio string) bool {
	return host == dominio || strings.HasSuffix(host, "."+dominio)
}

// MedirCaratula devuelve el ancho y el alto de una imagen; 0, 0 si no se puede.
func MedirCaratula(datos []byte) (ancho, alto int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(datos))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// deduplicarCandidatas quita las imágenes repetidas por tamaño y peso, como
// hace la búsqueda del reproductor de referencia.
func deduplicarCandidatas(lista []CandidataCaratula) []CandidataCaratula {
	vistas := map[string]bool{}
	salida := make([]CandidataCaratula, 0, len(lista))
	for _, c := range lista {
		clave := fmt.Sprintf("%d:%d:%d", c.Ancho, c.Alto, c.KiB>>2)
		if vistas[clave] {
			continue
		}
		vistas[clave] = true
		salida = append(salida, c)
	}
	return salida
}

// reescribirItunes cambia el sufijo de talla de una URL de artwork de iTunes
// por la talla grande que sirve.
func reescribirItunes(art string) string {
	return reItunes.ReplaceAllString(art, "/"+tamanoItunes)
}

// URLItunesValida dice si una URL es https de la CDN de iTunes. Rechaza
// cualquier otro host: nada de SSRF. La usa también Soulseek para validar la
// carátula elegida a mano antes de guardarla.
func URLItunesValida(texto string) bool {
	if !reItunesURL.MatchString(texto) {
		return false
	}
	u, err := url.Parse(texto)
	return err == nil && u.Scheme == "https" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".mzstatic.com")
}

// URLDeezerValida dice si una URL es https de la CDN de Deezer. Rechaza
// cualquier otro host: nada de SSRF. La usa también Soulseek para validar la
// carátula elegida a mano antes de guardarla.
func URLDeezerValida(texto string) bool {
	u, err := url.Parse(texto)
	return err == nil && u.Scheme == "https" && esDominioDe(strings.ToLower(u.Hostname()), "dzcdn.net")
}

// leerCacheItunes devuelve la búsqueda guardada de un término, si vale y trae
// resultados (las vacías no se guardan, y una vieja se ignora).
func (r *Rutas) leerCacheItunes(term string) ([]resultadoItunes, bool) {
	if r.carpeta == "" {
		return nil, false
	}
	var entrada cacheItunes
	if err := disco.LeerJSON(r.rutaCacheItunes(term), &entrada); err != nil {
		return nil, false
	}
	if r.ahora().Sub(time.Unix(entrada.H, 0)) >= vidaCacheItunes {
		return nil, false
	}
	if len(entrada.Resultados) == 0 {
		return nil, false
	}
	return entrada.Resultados, true
}

// guardarCacheItunes apunta la búsqueda de un término.
func (r *Rutas) guardarCacheItunes(term string, resultados []resultadoItunes) {
	if r.carpeta == "" {
		return
	}
	if err := os.MkdirAll(filepath.Join(r.carpeta, carpetaCacheItunes), 0o755); err != nil {
		log.Printf("caratulas: no se pudo crear la caché de iTunes: %v", err)
		return
	}
	entrada := cacheItunes{H: r.ahora().Unix(), Resultados: resultados}
	datos, err := json.Marshal(entrada)
	if err != nil {
		log.Printf("caratulas: no se pudo preparar la caché de iTunes: %v", err)
		return
	}
	if err := disco.EscribirAtomico(r.rutaCacheItunes(term), datos); err != nil {
		log.Printf("caratulas: no se pudo guardar la caché de iTunes: %v", err)
	}
}

// rutaCacheItunes es la ruta del fichero de una búsqueda de iTunes.
func (r *Rutas) rutaCacheItunes(term string) string {
	suma := sha1.Sum([]byte(term))
	return filepath.Join(r.carpeta, carpetaCacheItunes, hex.EncodeToString(suma[:])+".json")
}

// leerCacheDeezer devuelve la búsqueda guardada de un término, si vale y trae
// resultados.
func (r *Rutas) leerCacheDeezer(term string) ([]resultadoDeezer, bool) {
	if r.carpeta == "" {
		return nil, false
	}
	var entrada cacheDeezer
	if err := disco.LeerJSON(r.rutaCacheDeezer(term), &entrada); err != nil {
		return nil, false
	}
	if r.ahora().Sub(time.Unix(entrada.H, 0)) >= vidaCacheDeezer {
		return nil, false
	}
	if len(entrada.Resultados) == 0 {
		return nil, false
	}
	return entrada.Resultados, true
}

// guardarCacheDeezer apunta la búsqueda de un término.
func (r *Rutas) guardarCacheDeezer(term string, resultados []resultadoDeezer) {
	if r.carpeta == "" {
		return
	}
	if err := os.MkdirAll(filepath.Join(r.carpeta, carpetaCacheDeezer), 0o755); err != nil {
		log.Printf("caratulas: no se pudo crear la caché de Deezer: %v", err)
		return
	}
	entrada := cacheDeezer{H: r.ahora().Unix(), Resultados: resultados}
	datos, err := json.Marshal(entrada)
	if err != nil {
		log.Printf("caratulas: no se pudo preparar la caché de Deezer: %v", err)
		return
	}
	if err := disco.EscribirAtomico(r.rutaCacheDeezer(term), datos); err != nil {
		log.Printf("caratulas: no se pudo guardar la caché de Deezer: %v", err)
	}
}

// rutaCacheDeezer es la ruta del fichero de una búsqueda de Deezer.
func (r *Rutas) rutaCacheDeezer(term string) string {
	suma := sha1.Sum([]byte(term))
	return filepath.Join(r.carpeta, carpetaCacheDeezer, hex.EncodeToString(suma[:])+".json")
}
