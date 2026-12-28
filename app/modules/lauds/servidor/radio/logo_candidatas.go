// Búsqueda de logos de internet para una emisora: reúne direcciones de la web,
// del catálogo, de Wikipedia y de Wikidata, las descarga y guarda las imágenes
// medidas en memoria para servirlas como miniaturas o ponerlas como logo.
package radio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/logos"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoCandidatas es el plazo total para reunir y descargar candidatas.
	plazoCandidatas = 15 * time.Second
	// vidaCandidatas es lo que sigue sirviendo una búsqueda guardada.
	vidaCandidatas = 10 * time.Minute
	// descargasParalelas es cuántas imágenes se bajan a la vez.
	descargasParalelas = 6
	// topeDirecciones es cuántas direcciones se prueban como mucho.
	topeDirecciones = 40
	// topeCandidatas es cuántas candidatas se devuelven y guardan.
	topeCandidatas = 16
	// limiteCatalogo es cuántas emisoras se piden al catálogo por variante.
	limiteCatalogo = 30
	// ladoMinimo es el lado mínimo de una candidata, salvo SVG.
	ladoMinimo = 32
	// segundosCacheCandidata es el max-age privado de una miniatura.
	segundosCacheCandidata = 600
	// mensajeBusquedaCaducada es el 404 de una búsqueda que ya no está.
	mensajeBusquedaCaducada = "Esa búsqueda ya caducó; vuelve a buscar"
	// mensajeCandidataNoEsta es el 404 de una candidata fuera de la búsqueda.
	mensajeCandidataNoEsta = "Esa candidata ya no está"
)

// busquedaLogos es una búsqueda de logos guardada en memoria.
type busquedaLogos struct {
	id    string
	logos []logos.Logo
	hasta time.Time
}

// candidataJSON es una candidata tal como sale en la respuesta.
type candidataJSON struct {
	N         int    `json:"n"`
	Origen    string `json:"origen"`
	URL       string `json:"url"`
	Ancho     int    `json:"ancho"`
	Alto      int    `json:"alto"`
	KiB       int    `json:"kib"`
	Miniatura string `json:"miniatura"`
}

// respuestaCandidatas es la respuesta de GET /api/radio/:id/logo/candidatas.
type respuestaCandidatas struct {
	Candidatas []candidataJSON `json:"candidatas"`
	Avisos     []string        `json:"avisos"`
	Busqueda   string          `json:"busqueda"`
}

// fuenteDirecciones es una fuente de URL de logos con su nombre para el aviso.
type fuenteDirecciones struct {
	nombre string
	buscar func(context.Context) ([]string, error)
}

// resultadoDirecciones es lo que deja una fuente al terminar en paralelo.
type resultadoDirecciones struct {
	direcciones []string
	err         error
}

// direccionLogo es una URL pendiente de descargar y la fuente que la propuso.
type direccionLogo struct {
	url    string
	origen string
}

// candidataMedida es una candidata ya descargada y medida.
type candidataMedida struct {
	url          string
	origen       string
	logo         logos.Logo
	coincidencia int
}

// logoCandidatas es GET /api/radio/:id/logo/candidatas.
func (r *Rutas) logoCandidatas(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, false); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	emisora, ok := r.emisoras.Obtener(id)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}

	ctx, cancelar := context.WithTimeout(req.Context(), plazoCandidatas)
	defer cancelar()

	wikipediaLista := make(chan resultadoWikipedia, 1)
	direcciones, avisos := reunirDirecciones(ctx, []fuenteDirecciones{
		{"web", func(ctx context.Context) ([]string, error) {
			return r.direccionesWeb(ctx, emisora.Favicon, emisora.Web), nil
		}},
		{"catalogo", func(ctx context.Context) ([]string, error) {
			return r.direccionesCatalogo(ctx, emisora.Nombre)
		}},
		{"wikipedia", func(ctx context.Context) ([]string, error) {
			resultado := r.buscarWikipedia(ctx, emisora.Nombre)
			wikipediaLista <- resultado
			return resultado.direcciones, resultado.err
		}},
		{"wikidata", func(ctx context.Context) ([]string, error) {
			return r.direccionesWikidata(ctx, emisora.Nombre, wikipediaLista)
		}},
	})

	medidas := r.medirCandidatas(ctx, direcciones, logos.VariantesNombre(emisora.Nombre))
	busqueda, err := nuevoIDBusqueda()
	if err != nil {
		return err
	}
	guardadas := make([]logos.Logo, len(medidas))
	for i, candidata := range medidas {
		guardadas[i] = candidata.logo
	}
	r.guardarBusqueda(id, busquedaLogos{
		id:    busqueda,
		logos: guardadas,
		hasta: time.Now().Add(vidaCandidatas),
	})

	candidatas := make([]candidataJSON, 0, len(medidas))
	for i, candidata := range medidas {
		candidatas = append(candidatas, candidataJSON{
			N:         i,
			Origen:    candidata.origen,
			URL:       candidata.url,
			Ancho:     candidata.logo.Ancho,
			Alto:      candidata.logo.Alto,
			KiB:       (len(candidata.logo.Datos) + 1023) >> 10,
			Miniatura: fmt.Sprintf("/api/radio/%s/logo/candidata/%d?b=%s", id, i, busqueda),
		})
	}
	web.EnviarJSON(w, http.StatusOK, respuestaCandidatas{
		Candidatas: candidatas,
		Avisos:     avisos,
		Busqueda:   busqueda,
	}, nil)
	return nil
}

// logoCandidata es GET /api/radio/:id/logo/candidata/:n?b=: sirve los bytes de
// una candidata guardada, con la misma CSP que el logo.
func (r *Rutas) logoCandidata(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, false); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	if _, ok := r.emisoras.Obtener(id); !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	n, err := strconv.Atoi(p["n"])
	if err != nil || n < 0 {
		return fallo.Nuevo(http.StatusNotFound, mensajeCandidataNoEsta)
	}
	busqueda, ok := r.busquedaDe(id, req.URL.Query().Get("b"))
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeBusquedaCaducada)
	}
	if n >= len(busqueda.logos) {
		return fallo.Nuevo(http.StatusNotFound, mensajeCandidataNoEsta)
	}
	candidata := busqueda.logos[n]
	web.Enviar(w, http.StatusOK, candidata.Datos, map[string]string{
		"Content-Type":            candidata.Tipo,
		"Cache-Control":           fmt.Sprintf("private, max-age=%d", segundosCacheCandidata),
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'",
		"X-Content-Type-Options":  "nosniff",
	})
	return nil
}

// resultadoWikipedia es lo que deja una búsqueda en Wikipedia: sus imágenes y
// las entidades que luego se consultan en Wikidata.
type resultadoWikipedia struct {
	direcciones []string
	entidades   []string
	err         error
}

// direccionesWeb reúne las direcciones de la web de la emisora y, si la URL
// tiene ruta o subdominio, también las de su raíz y las del dominio sin
// www./play./m.
func (r *Rutas) direccionesWeb(ctx context.Context, favicon, web string) []string {
	direcciones := r.busqueda.DireccionesDe(ctx, favicon, web)
	for _, raiz := range raicesWeb(web) {
		direcciones = append(direcciones, r.busqueda.DireccionesDe(ctx, "", raiz)...)
	}
	return direcciones
}

// raicesWeb devuelve la raíz del host y la del dominio sin www./play./m. Solo
// añade algo si la web tiene ruta o subdominio, y nunca repite la URL original.
func raicesWeb(web string) []string {
	u, err := url.Parse(strings.TrimSpace(web))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil
	}
	conRuta := u.Path != "" && u.Path != "/"
	conSubdominio := esSubdominio(u.Hostname())
	if !conRuta && !conSubdominio {
		return nil
	}

	candidatas := []string{u.Scheme + "://" + u.Host + "/"}
	host := u.Hostname()
	dominio := host
	for {
		i := strings.IndexByte(dominio, '.')
		if i <= 0 {
			break
		}
		prefijo := strings.ToLower(dominio[:i])
		if prefijo != "www" && prefijo != "play" && prefijo != "m" {
			break
		}
		dominio = dominio[i+1:]
	}
	if dominio != host {
		if puerto := u.Port(); puerto != "" {
			dominio = net.JoinHostPort(dominio, puerto)
		}
		candidatas = append(candidatas, u.Scheme+"://"+dominio+"/")
	}

	salida := make([]string, 0, len(candidatas))
	vistas := make(map[string]bool)
	original := u.String()
	if u.Path == "" {
		original = u.Scheme + "://" + u.Host + "/"
	}
	for _, candidata := range candidatas {
		if candidata == original || vistas[candidata] {
			continue
		}
		vistas[candidata] = true
		salida = append(salida, candidata)
	}
	return salida
}

// esSubdominio dice si el host tiene más etiquetas que un dominio normal. Las
// direcciones IP no cuentan como subdominio.
func esSubdominio(host string) bool {
	if net.ParseIP(host) != nil {
		return false
	}
	return strings.Count(host, ".") > 1
}

// direccionesCatalogo pide al catálogo emisoras con cada variante del nombre y
// se queda con sus favicons. Solo falla si no reunió ninguna y todas fallaron.
func (r *Rutas) direccionesCatalogo(ctx context.Context, nombre string) ([]string, error) {
	direcciones := make([]string, 0)
	var ultimo error
	for _, variante := range logos.VariantesNombre(nombre) {
		encontradas, err := r.catalogo.Buscar(ctx, catalogo.Consulta{Nombre: variante, Limite: limiteCatalogo})
		if err != nil {
			ultimo = err
			continue
		}
		for _, emisora := range encontradas {
			if favicon := strings.TrimSpace(emisora.Favicon); favicon != "" {
				direcciones = append(direcciones, favicon)
			}
		}
	}
	if len(direcciones) == 0 && ultimo != nil {
		return nil, ultimo
	}
	return direcciones, nil
}

// buscarWikipedia prueba las variantes del nombre y junta las imágenes y las
// entidades encontradas.
func (r *Rutas) buscarWikipedia(ctx context.Context, nombre string) resultadoWikipedia {
	var resultado resultadoWikipedia
	var direcciones, entidades []string
	var ultimo error
	for _, variante := range logos.VariantesNombre(nombre) {
		if ctx.Err() != nil {
			ultimo = ctx.Err()
			break
		}
		encontradas, ids, err := r.wikipedia.Logos(ctx, variante)
		if err != nil {
			ultimo = err
			continue
		}
		direcciones = append(direcciones, encontradas...)
		entidades = append(entidades, ids...)
	}
	resultado.direcciones = logos.JuntarSinRepetidos(direcciones)
	resultado.entidades = logos.JuntarSinRepetidos(entidades)
	if len(resultado.direcciones) == 0 && len(resultado.entidades) == 0 && ultimo != nil {
		resultado.err = ultimo
	}
	return resultado
}

// resultadoWikidata es lo que deja la búsqueda propia de Wikidata.
type resultadoWikidata struct {
	direcciones []string
	err         error
}

// direccionesWikidata lanza la búsqueda propia en paralelo, espera las
// entidades de Wikipedia sin pasarse del contexto y junta los P154 de ambas.
// Solo falla si no reunió nada y algo falló.
func (r *Rutas) direccionesWikidata(ctx context.Context, nombre string, wikipediaLista <-chan resultadoWikipedia) ([]string, error) {
	propias := make(chan resultadoWikidata, 1)
	go func() {
		direcciones, err := r.wikidata.Logos(ctx, nombre)
		propias <- resultadoWikidata{direcciones: direcciones, err: err}
	}()

	var entidades []string
	select {
	case resultado := <-wikipediaLista:
		entidades = resultado.entidades
	case <-ctx.Done():
	}

	var deEntidades []string
	var errEntidades error
	if len(entidades) > 0 {
		deEntidades, errEntidades = r.wikidata.LogosDeEntidades(ctx, entidades)
	}
	resultadoPropias := <-propias

	direcciones := make([]string, 0, len(deEntidades)+len(resultadoPropias.direcciones))
	direcciones = append(direcciones, deEntidades...)
	direcciones = append(direcciones, resultadoPropias.direcciones...)
	var ultimo error
	if errEntidades != nil {
		ultimo = errEntidades
	}
	if resultadoPropias.err != nil {
		ultimo = resultadoPropias.err
	}
	if len(direcciones) == 0 && ultimo != nil {
		return nil, ultimo
	}
	return direcciones, nil
}

// reunirDirecciones lanza las fuentes en paralelo y reparte sus URL por turnos
// (una de cada fuente por vuelta) hasta el tope. Cada fuente caída deja un
// aviso y una fuente con muchas URL no deja sin sitio a las demás.
func reunirDirecciones(ctx context.Context, fuentes []fuenteDirecciones) ([]direccionLogo, []string) {
	resultados := make([]resultadoDirecciones, len(fuentes))
	var espera sync.WaitGroup
	for i, fuente := range fuentes {
		espera.Add(1)
		go func(i int, fuente fuenteDirecciones) {
			defer espera.Done()
			resultados[i].direcciones, resultados[i].err = fuente.buscar(ctx)
		}(i, fuente)
	}
	espera.Wait()

	avisos := make([]string, 0)
	for i, fuente := range fuentes {
		if resultados[i].err != nil {
			avisos = append(avisos, fuente.nombre+": "+motivoLogos(resultados[i].err))
		}
	}

	direcciones := make([]direccionLogo, 0, topeDirecciones)
	vistas := make(map[string]bool)
	for vuelta := 0; len(direcciones) < topeDirecciones; vuelta++ {
		avanzado := false
		for i, fuente := range fuentes {
			if resultados[i].err != nil || vuelta >= len(resultados[i].direcciones) {
				continue
			}
			avanzado = true
			direccion := strings.TrimSpace(resultados[i].direcciones[vuelta])
			if direccion == "" || vistas[direccion] {
				continue
			}
			vistas[direccion] = true
			direcciones = append(direcciones, direccionLogo{url: direccion, origen: fuente.nombre})
			if len(direcciones) == topeDirecciones {
				break
			}
		}
		if !avanzado {
			break
		}
	}
	return direcciones, avisos
}

// motivoLogos resume el fallo de una fuente para el aviso.
func motivoLogos(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "se agotó el plazo"
	}
	return err.Error()
}

// medirCandidatas descarga las direcciones como mucho de seis en seis,
// descarta las fotos JPEG de Wikipedia y las imágenes menores de 32x32 (salvo
// SVG), quita las repetidas por contenido (gana la primera), pone delante las
// que llevan el nombre en el fichero, ordena por nota dentro de cada grupo y
// deja las dieciséis mejores.
func (r *Rutas) medirCandidatas(ctx context.Context, direcciones []direccionLogo, variantes []string) []candidataMedida {
	medidas := make([]logos.Logo, len(direcciones))
	validas := make([]bool, len(direcciones))
	turno := make(chan struct{}, descargasParalelas)
	var espera sync.WaitGroup
	for i, direccion := range direcciones {
		espera.Add(1)
		go func(i int, direccion direccionLogo) {
			defer espera.Done()
			select {
			case turno <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-turno }()
			logo, err := r.busqueda.Descargar(ctx, direccion.url)
			if err != nil {
				return
			}
			medidas[i], validas[i] = logo, true
		}(i, direccion)
	}
	espera.Wait()

	salida := make([]candidataMedida, 0, len(direcciones))
	vistos := make(map[[sha256.Size]byte]bool)
	for i, direccion := range direcciones {
		if !validas[i] {
			continue
		}
		if direccion.origen == "wikipedia" && medidas[i].Tipo == "image/jpeg" {
			continue
		}
		if medidas[i].Tipo != "image/svg+xml" && (medidas[i].Ancho < ladoMinimo || medidas[i].Alto < ladoMinimo) {
			continue
		}
		suma := sha256.Sum256(medidas[i].Datos)
		if vistos[suma] {
			continue
		}
		vistos[suma] = true
		salida = append(salida, candidataMedida{
			url:          direccion.url,
			origen:       direccion.origen,
			logo:         medidas[i],
			coincidencia: logos.CoincideNombre(direccion.url, variantes),
		})
	}
	sort.SliceStable(salida, func(i, j int) bool {
		if salida[i].coincidencia != salida[j].coincidencia {
			return salida[i].coincidencia > salida[j].coincidencia
		}
		return logos.Nota(salida[i].logo) > logos.Nota(salida[j].logo)
	})
	if len(salida) > topeCandidatas {
		salida = salida[:topeCandidatas]
	}
	return salida
}

// nuevoIDBusqueda genera un identificador aleatorio para una búsqueda.
func nuevoIDBusqueda() (string, error) {
	var crudo [12]byte
	if _, err := rand.Read(crudo[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(crudo[:]), nil
}

// guardarBusqueda sustituye la búsqueda guardada de una emisora. Antes barre
// las caducadas y no guarda nada si la emisora ya no está: una búsqueda en
// vuelo no debe dejar una entrada huérfana después de quitarla.
func (r *Rutas) guardarBusqueda(id string, busqueda busquedaLogos) {
	r.candidatasMu.Lock()
	defer r.candidatasMu.Unlock()

	ahora := time.Now()
	for clave, entrada := range r.candidatas {
		if !ahora.Before(entrada.hasta) {
			delete(r.candidatas, clave)
		}
	}
	if _, ok := r.emisoras.Obtener(id); !ok {
		delete(r.candidatas, id)
		return
	}
	r.candidatas[id] = busqueda
}

// busquedaDe devuelve la búsqueda indicada si existe, no ha caducado y es la
// de esa emisora. Una caducada se borra al pasar.
func (r *Rutas) busquedaDe(id, busqueda string) (busquedaLogos, bool) {
	r.candidatasMu.Lock()
	defer r.candidatasMu.Unlock()
	entrada, ok := r.candidatas[id]
	if !ok || busqueda == "" || entrada.id != busqueda {
		return busquedaLogos{}, false
	}
	if !time.Now().Before(entrada.hasta) {
		delete(r.candidatas, id)
		return busquedaLogos{}, false
	}
	return entrada, true
}

// olvidarCandidatas borra la búsqueda guardada de una emisora.
func (r *Rutas) olvidarCandidatas(id string) {
	r.candidatasMu.Lock()
	defer r.candidatasMu.Unlock()
	delete(r.candidatas, id)
}

// candidataElegida saca el logo guardado de una candidata, sin descargarlo.
func (r *Rutas) candidataElegida(id, busqueda string, n int) (logos.Logo, error) {
	entrada, ok := r.busquedaDe(id, busqueda)
	if !ok {
		return logos.Logo{}, fallo.Nuevo(http.StatusNotFound, mensajeBusquedaCaducada)
	}
	if n < 0 || n >= len(entrada.logos) {
		return logos.Logo{}, fallo.Nuevo(http.StatusNotFound, mensajeCandidataNoEsta)
	}
	return entrada.logos[n], nil
}
