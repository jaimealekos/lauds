// Rutas de las emisoras de radio: la lista propia, el alta y la edición, el
// orden, las carpetas, la prueba de una URL, importar/exportar y los logos.
//
// Aquí vive también la cola de trabajos de segundo plano (búsqueda automática
// de logo y autocuración), con una sola gorrutina que arranca en Arrancar.
package radio

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/emisoras"
	"lauds/modules/lauds/servidor/radio/listas"
	"lauds/modules/lauds/servidor/radio/logos"
	"lauds/modules/lauds/servidor/radio/origen"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoProbarAlta es lo que se espera a que suene una emisora al probarla.
	plazoProbarAlta = 12 * time.Second
	// plazoCatalogoAlta acota las consultas al catálogo al dar de alta: si
	// Radio Browser no responde, el alta sigue sin esperar más.
	plazoCatalogoAlta = 4 * time.Second
	// topeImportar es el máximo del cuerpo crudo de una lista.
	topeImportar = 1 << 20
	// topeCola es el tamaño de la cola de trabajos de segundo plano. Cabe una
	// importación entera (MaxEmisoras) sin bloquear la respuesta.
	topeCola = 1024
	// segundosCacheLogo es el max-age privado con el que se sirve un logo.
	segundosCacheLogo = 86400
	// mensajeFaltaURL es el 400 del alta sin url ni uuid.
	mensajeFaltaURL = "Falta la URL de la emisora"
	// mensajeSinLogo es el 404 de una emisora (o un id) sin logo.
	mensajeSinLogo = "Esa emisora no tiene logo"
	// mensajeSinImagen es el 400 de un logo que no es una imagen admitida.
	mensajeSinImagen = "Eso no es una imagen admitida (PNG, JPEG, GIF, WebP, SVG o ICO)"
	// mensajeFormatoExportar es el 400 de un formato de exportación desconocido.
	mensajeFormatoExportar = "El formato tiene que ser m3u, pls u opml"
)

// registrarEmisoras añade la lista, las emisoras, el orden, las carpetas, la
// prueba, importar/exportar y los logos.
func (r *Rutas) registrarEmisoras(e *web.Enrutador) {
	e.Registrar("GET", "/api/radio", r.emisorasLista)
	e.Registrar("POST", "/api/radio/emisoras", r.emisorasAnadir)
	e.Registrar("PUT", "/api/radio/emisoras/:id", r.emisorasCambiar)
	e.Registrar("DELETE", "/api/radio/emisoras/:id", r.emisorasQuitar)
	e.Registrar("PUT", "/api/radio/orden", r.emisorasOrden)
	e.Registrar("PUT", "/api/radio/carpetas", r.emisorasCarpetas)
	e.Registrar("POST", "/api/radio/probar", r.emisorasProbar)
	e.Registrar("POST", "/api/radio/importar", r.emisorasImportar)
	e.Registrar("GET", "/api/radio/exportar", r.emisorasExportar)
	e.Registrar("GET", "/api/radio/:id/logo", r.logoVer)
	e.Registrar("PUT", "/api/radio/:id/logo", r.logoPoner)
	e.Registrar("DELETE", "/api/radio/:id/logo", r.logoQuitar)
	e.Registrar("GET", "/api/radio/:id/logo/candidatas", r.logoCandidatas)
	e.Registrar("GET", "/api/radio/:id/logo/candidata/:n", r.logoCandidata)
}

// emisorasLista es GET /api/radio: la lista entera (carpetas y emisoras).
func (r *Rutas) emisorasLista(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, r.emisoras.Leer(), nil)
	return nil
}

// cuerpoAlta es el cuerpo de POST /api/radio/emisoras. La url o el uuid son
// obligatorios; el resto rellena o pisa lo que traiga el catálogo.
type cuerpoAlta struct {
	Nombre  string `json:"nombre"`
	URL     string `json:"url"`
	UUID    string `json:"uuid"`
	Carpeta string `json:"carpeta"`
	Web     string `json:"web"`
	Pais    string `json:"pais"`
	Favicon string `json:"favicon"`
}

// emisorasAnadir es POST /api/radio/emisoras: prueba que suena y la añade.
func (r *Rutas) emisorasAnadir(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoAlta
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	ctx := req.Context()

	nueva := emisoras.Nueva{
		Nombre:  cuerpo.Nombre,
		URL:     cuerpo.URL,
		UUID:    cuerpo.UUID,
		Carpeta: cuerpo.Carpeta,
		Web:     cuerpo.Web,
		Pais:    cuerpo.Pais,
		Favicon: cuerpo.Favicon,
	}

	// Si el cliente manda url, manda ella: no se exige al catálogo. Con solo
	// uuid, se pide al catálogo con plazo corto y su fallo no impide el alta.
	if nueva.URL == "" && nueva.UUID != "" {
		ctxCatalogo, cancelar := context.WithTimeout(ctx, plazoCatalogoAlta)
		delCatalogo, err := r.catalogo.PorUUID(ctxCatalogo, nueva.UUID)
		cancelar()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("radio: el catálogo no respondió al alta de %s: %v", nueva.UUID, err)
		} else {
			rellenarDesdeCatalogo(&nueva, delCatalogo, true)
		}
	}
	if nueva.URL == "" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeFaltaURL)
	}
	// La repetición se comprueba antes de probar: no tiene sentido sondear una
	// URL que ya está en la lista.
	if existente, repetida := r.emisoras.BuscarPorURL(nueva.URL); repetida {
		return fallo.Nuevo(http.StatusConflict, fmt.Sprintf(emisoras.PlantillaRepetida, existente.Nombre))
	}

	sonda, err := r.probarURL(ctx, nueva.URL)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fallo.Nuevo(http.StatusUnprocessableEntity, "No suena: "+mensajeRed(err))
	}
	nueva.Codec = sonda.Codec
	nueva.Bitrate = sonda.Bitrate
	nueva.HLS = sonda.HLS

	if nueva.UUID == "" {
		// Sin uuid: se busca en el catálogo por URL para completar lo que falte,
		// con plazo corto y sin que su fallo impida añadir la emisora.
		ctxCatalogo, cancelar := context.WithTimeout(ctx, plazoCatalogoAlta)
		delCatalogo, ok, err := r.catalogo.PorURL(ctxCatalogo, nueva.URL)
		cancelar()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("radio: el catálogo no respondió al alta por URL: %v", err)
		} else if ok {
			rellenarDesdeCatalogo(&nueva, delCatalogo, false)
		}
	}
	if nueva.Nombre == "" {
		nueva.Nombre = sonda.Nombre
	}

	emisora, err := r.emisoras.Crear(nueva)
	if err != nil {
		return err
	}
	if emisora.UUID != "" {
		uuid := emisora.UUID
		go r.catalogo.Clic(context.WithoutCancel(ctx), uuid)
	}
	r.encolar(tareaCola{id: emisora.ID, logo: true})
	web.EnviarJSON(w, http.StatusCreated, emisora, nil)
	return nil
}

// rellenarDesdeCatalogo completa los huecos de una emisora nueva con los datos
// del catálogo. `conNombre` añade nombre y URL (rama del uuid); sin él solo se
// rellenan uuid, web, país y favicon.
func rellenarDesdeCatalogo(n *emisoras.Nueva, e catalogo.Emisora, conNombre bool) {
	if conNombre {
		if n.Nombre == "" {
			n.Nombre = e.Nombre
		}
		if n.URL == "" {
			n.URL = e.URL
		}
	}
	if n.UUID == "" {
		n.UUID = e.UUID
	}
	if n.Web == "" {
		n.Web = e.Web
	}
	if n.Pais == "" {
		n.Pais = e.Pais
	}
	if n.Favicon == "" {
		n.Favicon = e.Favicon
	}
}

// probarURL prueba una URL con el plazo del alta. Los campos abrir/probar son
// inyectables para las pruebas.
func (r *Rutas) probarURL(ctx context.Context, url string) (origen.Sonda, error) {
	ctx, cancelar := context.WithTimeout(ctx, plazoProbarAlta)
	defer cancelar()
	return r.probar(ctx, url)
}

// cuerpoCambios es el cuerpo de PUT /api/radio/emisoras/:id. Los punteros
// distinguen «no lo toques» de «ponlo a vacío».
type cuerpoCambios struct {
	Nombre  *string  `json:"nombre"`
	URL     *string  `json:"url"`
	Carpeta *string  `json:"carpeta"`
	Volumen *float64 `json:"volumen"`
}

// emisorasCambiar es PUT /api/radio/emisoras/:id.
func (r *Rutas) emisorasCambiar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	actual, ok := r.emisoras.Obtener(id)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	var cuerpo cuerpoCambios
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	emisora, err := r.emisoras.Cambiar(id, emisoras.Cambios{
		Nombre:  cuerpo.Nombre,
		URL:     cuerpo.URL,
		Carpeta: cuerpo.Carpeta,
		Volumen: cuerpo.Volumen,
	})
	if err != nil {
		return err
	}
	if cuerpo.URL != nil && strings.TrimSpace(*cuerpo.URL) != actual.URL {
		r.directo.Parar(id)
	}
	web.EnviarJSON(w, http.StatusOK, emisora, nil)
	return nil
}

// emisorasQuitar es DELETE /api/radio/emisoras/:id.
func (r *Rutas) emisorasQuitar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	if _, err := r.emisoras.Quitar(id); err != nil {
		return err
	}
	r.directo.Parar(id)
	r.olvidarCandidatas(id)
	if err := r.busqueda.Borrar(id); err != nil {
		log.Printf("radio: no se pudo borrar el logo de %s: %v", id, err)
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// cuerpoOrden es el cuerpo de PUT /api/radio/orden.
type cuerpoOrden struct {
	IDs      []string `json:"ids"`
	Carpetas []string `json:"carpetas"`
}

// emisorasOrden es PUT /api/radio/orden.
func (r *Rutas) emisorasOrden(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoOrden
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	lista, err := r.emisoras.Ordenar(cuerpo.IDs, cuerpo.Carpetas)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, lista, nil)
	return nil
}

// cuerpoCarpeta es el cuerpo de PUT /api/radio/carpetas.
type cuerpoCarpeta struct {
	Vieja string `json:"vieja"`
	Nueva string `json:"nueva"`
}

// emisorasCarpetas es PUT /api/radio/carpetas: renombra, fusiona o quita.
func (r *Rutas) emisorasCarpetas(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoCarpeta
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	lista, err := r.emisoras.RenombrarCarpeta(cuerpo.Vieja, cuerpo.Nueva)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, lista, nil)
	return nil
}

// cuerpoProbar es el cuerpo de POST /api/radio/probar.
type cuerpoProbar struct {
	URL string `json:"url"`
}

// emisorasProbar es POST /api/radio/probar: prueba una URL sin añadirla.
func (r *Rutas) emisorasProbar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoProbar
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	sonda, err := r.probarURL(req.Context(), cuerpo.URL)
	if err != nil {
		if req.Context().Err() != nil {
			return req.Context().Err()
		}
		return fallo.Nuevo(http.StatusUnprocessableEntity, mensajeRed(err))
	}
	web.EnviarJSON(w, http.StatusOK, sonda, nil)
	return nil
}

// resultadoImportar es la respuesta de POST /api/radio/importar. Tope avisa de
// que se llegó al máximo de emisoras y no se siguió importando.
type resultadoImportar struct {
	Anadidas  int  `json:"anadidas"`
	Repetidas int  `json:"repetidas"`
	Invalidas int  `json:"invalidas"`
	Tope      bool `json:"tope,omitempty"`
}

// emisorasImportar es POST /api/radio/importar: crea sin probar las emisoras de
// una lista .m3u/.pls/OPML y encola su comprobación y su logo.
func (r *Rutas) emisorasImportar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	datos, err := web.LeerCuerpo(req, topeImportar)
	if err != nil {
		return err
	}
	entradas, err := listas.Leer(datos)
	if err != nil {
		return fallo.Nuevo(http.StatusBadRequest, err.Error())
	}

	var resultado resultadoImportar
	// El total se lee una vez y se lleva en local: el almacén no ofrece un alta
	// en bloque, pero al menos no se recorre la lista entera en cada vuelta.
	total := len(r.emisoras.Leer().Emisoras)
	for _, entrada := range entradas {
		if total >= emisoras.MaxEmisoras {
			// Al tope no es un error: se avisa y se para, con lo hecho hasta aquí.
			resultado.Tope = true
			break
		}
		if _, repetida := r.emisoras.BuscarPorURL(entrada.URL); repetida {
			resultado.Repetidas++
			continue
		}
		nueva, err := r.emisoras.Crear(emisoras.Nueva{
			Nombre:  entrada.Nombre,
			URL:     entrada.URL,
			Carpeta: entrada.Carpeta,
			Favicon: entrada.Logo,
		})
		if err != nil {
			var propio *fallo.Error
			if errors.As(err, &propio) {
				switch propio.Estado {
				case http.StatusBadRequest:
					resultado.Invalidas++
					continue
				case http.StatusConflict:
					resultado.Repetidas++
					continue
				}
			}
			return err
		}
		total++
		resultado.Anadidas++
		r.encolar(tareaCola{id: nueva.ID, curar: true, logo: true})
	}
	web.EnviarJSON(w, http.StatusOK, resultado, nil)
	return nil
}

// emisorasExportar es GET /api/radio/exportar?formato=m3u|pls|opml.
func (r *Rutas) emisorasExportar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	lista := r.emisoras.Leer()
	entradas := make([]listas.Entrada, 0, len(lista.Emisoras))
	for _, e := range lista.Emisoras {
		entradas = append(entradas, listas.Entrada{
			Nombre:  e.Nombre,
			URL:     e.URL,
			Carpeta: e.Carpeta,
			Logo:    e.Favicon,
		})
	}

	var contenido []byte
	var extension, tipo string
	switch req.URL.Query().Get("formato") {
	case "m3u":
		contenido, extension, tipo = listas.EscribirM3U(entradas), "m3u", "audio/x-mpegurl"
	case "pls":
		contenido, extension, tipo = listas.EscribirPLS(entradas), "pls", "audio/x-scpls"
	case "opml":
		contenido, extension, tipo = listas.EscribirOPML(entradas, "Lauds"), "opml", "text/x-opml; charset=utf-8"
	default:
		return fallo.Nuevo(http.StatusBadRequest, mensajeFormatoExportar)
	}
	web.Enviar(w, http.StatusOK, contenido, map[string]string{
		"Content-Disposition": fmt.Sprintf("attachment; filename=\"lauds-radios.%s\"", extension),
		"Content-Type":        tipo,
	})
	return nil
}

// logoVer es GET /api/radio/:id/logo.
func (r *Rutas) logoVer(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinLogo)
	}
	emisora, ok := r.emisoras.Obtener(id)
	if !ok || emisora.Logo == "" {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinLogo)
	}
	ruta := filepath.Join(r.busqueda.Carpeta, emisora.Logo)
	info, err := os.Stat(ruta)
	if err != nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinLogo)
	}

	etag := fmt.Sprintf(`"%s-%d-%d"`, emisora.Logo, info.Size(), info.ModTime().UnixNano())
	// La URL versionada (?v=) apunta al logoVer del momento, así que el logo no
	// vuelve a cambiar para esa URL: se puede cachear para siempre.
	cache := fmt.Sprintf("private, max-age=%d", segundosCacheLogo)
	if req.URL.Query().Has("v") {
		cache = "public, max-age=31536000, immutable"
	}
	// El 304 se decide antes de leer el fichero: no hace falta su contenido.
	if req.Header.Get("If-None-Match") == etag {
		web.Enviar(w, http.StatusNotModified, nil, map[string]string{
			"Cache-Control": cache,
			"ETag":          etag,
		})
		return nil
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	web.Enviar(w, http.StatusOK, datos, map[string]string{
		"Content-Type":            tipoDeLogo(emisora.Logo),
		"Cache-Control":           cache,
		"ETag":                    etag,
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'",
		"X-Content-Type-Options":  "nosniff",
	})
	return nil
}

// logoPoner es PUT /api/radio/:id/logo: con Content-Type de imagen se sube la
// imagen; si no, el cuerpo es JSON {"url"} y se descarga.
func (r *Rutas) logoPoner(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	if _, ok := r.emisoras.Obtener(id); !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}

	var logo logos.Logo
	if strings.HasPrefix(req.Header.Get("Content-Type"), "image/") {
		datos, err := web.LeerCuerpo(req, logos.TopeBytes)
		if err != nil {
			return err
		}
		if logo, err = logos.Medir(datos); err != nil {
			return fallo.Nuevo(http.StatusBadRequest, mensajeSinImagen)
		}
		logo.Color = logos.ColorDominante(logo)
	} else {
		var cuerpo struct {
			URL       string `json:"url"`
			Candidata *int   `json:"candidata"`
			Busqueda  string `json:"busqueda"`
		}
		if err := leerJSON(req, &cuerpo); err != nil {
			return err
		}
		if cuerpo.Candidata != nil {
			elegida, err := r.candidataElegida(id, cuerpo.Busqueda, *cuerpo.Candidata)
			if err != nil {
				return err
			}
			elegida.Color = logos.ColorDominante(elegida)
			logo = elegida
		} else {
			descargado, err := r.busqueda.Descargar(req.Context(), cuerpo.URL)
			if err != nil {
				return fallo.Nuevo(http.StatusUnprocessableEntity, err.Error())
			}
			logo = descargado
		}
	}

	r.logosMu.Lock()
	defer r.logosMu.Unlock()

	// Se relee bajo el cerrojo: la emisora pudo desaparecer mientras se leía
	// el cuerpo de la petición.
	if _, ok := r.emisoras.Obtener(id); !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	nombre, err := r.busqueda.Guardar(id, logo)
	if err != nil {
		return err
	}
	emisora, err := r.emisoras.AnotarLogo(id, nombre, logo.Color, true)
	if err != nil {
		// La emisora ya no existe: no dejes el fichero huérfano.
		if errBorrar := r.busqueda.Borrar(id); errBorrar != nil {
			log.Printf("radio: no se pudo borrar el logo huérfano de %s: %v", id, errBorrar)
		}
		return err
	}
	web.EnviarJSON(w, http.StatusOK, emisora, nil)
	return nil
}

// logoQuitar es DELETE /api/radio/:id/logo: vuelve al logo automático.
func (r *Rutas) logoQuitar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	if _, ok := r.emisoras.Obtener(id); !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	if err := r.busqueda.Borrar(id); err != nil {
		log.Printf("radio: no se pudo borrar el logo de %s: %v", id, err)
	}
	emisora, err := r.emisoras.AnotarLogo(id, "", "", false)
	if err != nil {
		return err
	}
	r.encolar(tareaCola{id: id, logo: true})
	web.EnviarJSON(w, http.StatusOK, emisora, nil)
	return nil
}

// tipoDeLogo devuelve el Content-Type de un logo por su extensión.
func tipoDeLogo(nombre string) string {
	switch strings.ToLower(filepath.Ext(nombre)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}

// tareaCola es un trabajo de segundo plano de una emisora: curar su URL y
// buscar su logo. `forzar` cura aunque se acabe de comprobar (aviso de caída).
type tareaCola struct {
	id     string
	curar  bool
	logo   bool
	forzar bool
}

// encolar reparte una tarea a sus colas sin bloquear; si alguna está llena, lo
// avisa. Logo y curación van a colas distintas para no esperarse entre sí.
func (r *Rutas) encolar(t tareaCola) {
	if t.curar {
		select {
		case r.colaCuracion <- t:
		default:
			log.Printf("radio: la cola de curación está llena; se descarta %s", t.id)
		}
	}
	if t.logo {
		select {
		case r.colaLogos <- t:
		default:
			log.Printf("radio: la cola de logos está llena; se descarta %s", t.id)
		}
	}
}

// procesarColaCuracion atiende las curaciones de segundo plano de una en una
// hasta que el contexto acaba.
func (r *Rutas) procesarColaCuracion(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-r.colaCuracion:
			r.curarCon(ctx, t.id, t.forzar)
		}
	}
}

// procesarColaLogos atiende las búsquedas de logo de una en una hasta que el
// contexto acaba.
func (r *Rutas) procesarColaLogos(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-r.colaLogos:
			r.buscarLogo(ctx, t.id)
		}
	}
}

// buscarLogo busca el mejor logo de una emisora, lo guarda (sellando LogoVer
// con AnotarLogo) y anota siempre el intento. Nunca pisa un logo puesto a mano.
func (r *Rutas) buscarLogo(ctx context.Context, id string) {
	emisora, ok := r.emisoras.Obtener(id)
	if !ok || emisora.LogoManual {
		return
	}
	logo, errBuscar := r.busqueda.Buscar(ctx, emisora.Favicon, emisora.Web)
	if ctx.Err() != nil {
		return
	}

	r.logosMu.Lock()
	defer r.logosMu.Unlock()

	// Se relee bajo el cerrojo: mientras se buscaba, el usuario pudo poner un
	// logo a mano, que nunca se pisa.
	actual, ok := r.emisoras.Obtener(id)
	if !ok || actual.LogoManual {
		return
	}

	nombre := ""
	errGuardar := errBuscar
	if errBuscar == nil {
		nombre, errGuardar = r.busqueda.Guardar(id, logo)
	}

	// El logo (si se guardó) sella LogoVer; el intento se anota siempre, aunque
	// la búsqueda fallara.
	errAnotar := error(nil)
	if nombre != "" {
		_, errAnotar = r.emisoras.AnotarLogo(id, nombre, logo.Color, false)
	}
	if errAnotar == nil {
		_, errAnotar = r.emisoras.Anotar(id, func(x *emisoras.Emisora) {
			x.LogoIntento = time.Now().Unix()
		})
	}
	if errAnotar != nil {
		// La emisora ya no existe: no dejes el fichero huérfano.
		if nombre != "" {
			if errBorrar := r.busqueda.Borrar(id); errBorrar != nil {
				log.Printf("radio: no se pudo borrar el logo huérfano de %s: %v", id, errBorrar)
			}
		}
		log.Printf("radio: no se pudo anotar el intento de logo de %s: %v", id, errAnotar)
	}
	if errGuardar != nil {
		log.Printf("radio: no se pudo buscar el logo de %s: %v", id, errGuardar)
	}
}
