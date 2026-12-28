// Cambiar la carátula de un disco y borrarlo: PUT /api/edicion/disco/:key/caratula
// y DELETE /api/edicion/disco/:key. Sin inversa ninguna de las dos.
package edicion

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/web"
)

const (
	mimeJPEG = "image/jpeg"
	mimePNG  = "image/png"
	// mensajeCaratulaTipo es el 415 de una imagen que no es JPEG ni PNG.
	mensajeCaratulaTipo = "La carátula tiene que ser JPEG o PNG"
	// mensajeFaltaImagen es el 400 de una carátula vacía.
	mensajeFaltaImagen = "Falta la imagen"
	// mensajeSinPistasPedidas es el 400 de un borrado de pistas sin ninguna.
	mensajeSinPistasPedidas = "No se ha indicado ninguna pista"
	// mensajeCaratulaSinSitio es el 409 de un disco sin carpeta propia ni
	// pistas en las que incrustar.
	mensajeCaratulaSinSitio = "Este disco comparte carpeta con otros y sus pistas no admiten carátula incrustada"
	// avisoCoverCompartido sale cuando la carátula solo se incrusta y la carpeta
	// compartida ya tiene un cover: Plex puede seguir enseñando ese. %s es el
	// nombre del fichero.
	avisoCoverCompartido = "La carpeta la comparten otros discos: la carátula nueva va solo dentro de las pistas y Plex puede seguir enseñando su %s"
	// carpetaIndiceSynology es la carpeta de miniaturas que Synology crea en
	// cada carpeta.
	carpetaIndiceSynology = "@eaDir"
	// prefijoAppleDouble es el de los ficheros auxiliares que deja macOS.
	prefijoAppleDouble = "._"
)

// firmas de los dos formatos de imagen admitidos.
var (
	firmaJPEG = []byte{0xFF, 0xD8, 0xFF}
	firmaPNG  = []byte{0x89, 0x50, 0x4E, 0x47}
)

// extensionesAudio son las de los ficheros que cuentan como audio de otro disco.
// .mp4 no está: suele ser un vídeo extra, y no debe hacer «ajena» la carpeta (al
// borrar se conserva igual, porque tampoco es prescindible).
var extensionesAudio = map[string]bool{
	".flac": true, ".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".opus": true,
	".wav": true, ".aif": true, ".aiff": true, ".wma": true, ".ape": true, ".wv": true,
	".dsf": true, ".dff": true, ".mka": true, ".m4b": true, ".mpc": true, ".tta": true,
}

// extensionesPrescindibles son las de los ficheros que pueden irse con la
// carpeta de un disco: carátulas y restos del ripeo. Fuera se queda todo lo que
// alguien pueda querer conservar (vídeos, PDF, textos…).
var extensionesPrescindibles = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".bmp": true,
	".nfo": true, ".cue": true, ".log": true, ".m3u": true, ".m3u8": true, ".sfv": true,
	".md5": true, ".ffp": true, ".accurip": true, ".lrc": true, ".lauds-tmp": true,
}

// nombresPrescindibles son los ficheros, en minúsculas, que crea el sistema.
var nombresPrescindibles = map[string]bool{"thumbs.db": true, "desktop.ini": true, ".ds_store": true}

// caratulaRuta atiende PUT /api/edicion/disco/:key/caratula.
func (r *Rutas) caratulaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	clave, err := claveDe(p)
	if err != nil {
		return err
	}
	datos, tipo, err := r.imagenDe(req)
	if err != nil {
		return err
	}
	return r.escribir(w, req, c, tipoCaratula, func(ctx context.Context) (efecto, error) {
		return r.ponerCaratula(ctx, c, clave, datos, tipo)
	}, http.StatusAccepted)
}

// imagenDe saca la imagen de la petición: el cuerpo tal cual (JPEG o PNG, por
// su firma) o la carátula por internet que diga el JSON.
func (r *Rutas) imagenDe(req *http.Request) ([]byte, string, error) {
	tipo, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	switch tipo {
	case "application/json":
		return r.imagenDeInternet(req)
	case mimeJPEG, mimePNG:
		datos, err := web.LeerCuerpo(req, topeImagen)
		if err != nil {
			return nil, "", err
		}
		return comprobarImagen(datos, tipo)
	default:
		return nil, "", fallo.Nuevo(http.StatusUnsupportedMediaType, mensajeCaratulaTipo)
	}
}

// imagenDeInternet baja la carátula elegida del origen que diga el JSON:
// MusicBrainz, iTunes o Deezer. Sin origen se entiende MusicBrainz, que es lo
// que mandaba el cliente de antes (T102).
func (r *Rutas) imagenDeInternet(req *http.Request) ([]byte, string, error) {
	var cuerpo struct {
		Origen string `json:"origen"`
		RGMBID string `json:"rgmbid"`
		URL    string `json:"url"`
	}
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return nil, "", err
	}
	origen := cuerpo.Origen
	if origen == "" {
		origen = "musicbrainz"
	}
	if r.bajarCaratula == nil {
		return nil, "", fallo.Nuevo(http.StatusServiceUnavailable, "La búsqueda de carátulas por internet no está disponible")
	}
	datos, tipo, err := r.bajarCaratula(req.Context(), caratulas.Eleccion{
		Origen: origen, RGMBID: cuerpo.RGMBID, URL: cuerpo.URL,
	})
	if err != nil {
		return nil, "", traducirMusicBrainz(err)
	}
	tipo, _, _ = mime.ParseMediaType(tipo)
	return comprobarImagen(datos, tipo)
}

// traducirMusicBrainz da estado y mensaje a los errores propios del cliente.
func traducirMusicBrainz(err error) error {
	switch {
	case errors.Is(err, musicbrainz.ErrNoEncontrado):
		return fallo.Nuevo(http.StatusNotFound, "MusicBrainz no tiene ese dato")
	case errors.Is(err, musicbrainz.ErrMBIDInvalido):
		return fallo.Nuevo(http.StatusBadRequest, "Identificador de MusicBrainz no válido")
	case errors.Is(err, musicbrainz.ErrSinPortada):
		return fallo.Nuevo(http.StatusNotFound, "Ese disco no tiene carátula en Cover Art Archive")
	default:
		return err
	}
}

// comprobarImagen exige que los datos no estén vacíos y que su firma sea la
// del tipo declarado.
func comprobarImagen(datos []byte, tipo string) ([]byte, string, error) {
	if len(datos) == 0 {
		return nil, "", fallo.Nuevo(http.StatusBadRequest, mensajeFaltaImagen)
	}
	switch {
	case tipo == mimeJPEG && bytes.HasPrefix(datos, firmaJPEG):
		return datos, mimeJPEG, nil
	case tipo == mimePNG && bytes.HasPrefix(datos, firmaPNG):
		return datos, mimePNG, nil
	default:
		return nil, "", fallo.Nuevo(http.StatusUnsupportedMediaType, mensajeCaratulaTipo)
	}
}

// ponerCaratula incrusta la imagen en las pistas editables y, si la carpeta es
// solo de este disco, la escribe como cover.jpg o cover.png (borrando la del
// otro formato). En una carpeta compartida esos ficheros son también de otros.
func (r *Rutas) ponerCaratula(ctx context.Context, c contexto, clave int64, datos []byte, tipo string) (efecto, error) {
	d, err := r.leerDisco(ctx, c, clave)
	if err != nil {
		return efecto{}, err
	}
	carpetaPropia := !c.esRaiz(d.carpeta) && !hayAudioAjeno(d.carpeta, d.ficheros())
	if !carpetaPropia && len(d.editables()) == 0 {
		return efecto{}, fallo.Nuevo(http.StatusConflict, mensajeCaratulaSinSitio)
	}
	for _, p := range d.editables() {
		if err := etiquetas.PonerImagen(p.Fichero, datos, tipo); err != nil {
			return efecto{}, errorEscritura(p.Fichero, err)
		}
	}
	if carpetaPropia {
		if err := escribirCover(d.carpeta, datos, tipo); err != nil {
			return efecto{}, err
		}
	}
	ef := efecto{
		detalle:   map[string]any{"disco": clave, "carpeta": d.carpeta},
		carpetas:  []string{d.carpeta},
		refrescar: []int64{clave},
	}
	if !carpetaPropia {
		if cover := coverExistente(d.carpeta); cover != "" {
			ef.avisos = []string{fmt.Sprintf(avisoCoverCompartido, cover)}
		}
	}
	return ef, nil
}

// coverExistente devuelve el nombre del cover.jpg o cover.png que haya en la
// carpeta, o "" si no hay ninguno.
func coverExistente(carpeta string) string {
	for _, nombre := range []string{"cover.jpg", "cover.png"} {
		if info, err := os.Stat(filepath.Join(carpeta, nombre)); err == nil && info.Mode().IsRegular() {
			return nombre
		}
	}
	return ""
}

// escribirCover deja en carpeta el cover del tipo dado y quita el del otro.
func escribirCover(carpeta string, datos []byte, tipo string) error {
	nombre, otro := "cover.jpg", "cover.png"
	if tipo == mimePNG {
		nombre, otro = otro, nombre
	}
	if err := disco.EscribirAtomicoLegible(filepath.Join(carpeta, nombre), datos); err != nil {
		return errorEscritura(filepath.Join(carpeta, nombre), err)
	}
	if err := os.Remove(filepath.Join(carpeta, otro)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errorEscritura(filepath.Join(carpeta, otro), err)
	}
	return nil
}

// borrarDiscoRuta atiende DELETE /api/edicion/disco/:key.
func (r *Rutas) borrarDiscoRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	clave, err := claveDe(p)
	if err != nil {
		return err
	}
	return r.escribirEnFondo(w, c, tipoBorrarDisco, func(ctx context.Context) (efecto, error) {
		return r.borrarDisco(ctx, c, clave)
	}, http.StatusAccepted)
}

// borrarDisco borra la carpeta entera si, quitadas las pistas de este disco, lo
// que queda es prescindible; si no (o la carpeta es una raíz), solo los ficheros
// de sus pistas.
func (r *Rutas) borrarDisco(ctx context.Context, c contexto, clave int64) (efecto, error) {
	d, err := r.leerDisco(ctx, c, clave)
	if err != nil {
		return efecto{}, err
	}
	ficherosDelDisco := d.ficheros()
	borrados := 0
	for _, f := range ficherosDelDisco {
		if extensionesAudio[strings.ToLower(filepath.Ext(f))] {
			borrados++
		}
	}
	carpetas := []string{filepath.Dir(d.carpeta)}
	if c.esRaiz(d.carpeta) || !soloQuedaPrescindible(d.carpeta, ficherosDelDisco) {
		n, err := c.guarda.BorrarFicheros(ficherosDelDisco)
		if err != nil {
			return efecto{}, err
		}
		borrados = n
		carpetas = []string{d.carpeta}
	} else if _, err := c.guarda.BorrarCarpetas([]string{d.carpeta}); err != nil {
		return efecto{}, err
	}
	return efecto{
		detalle:   map[string]any{"disco": clave, "carpeta": d.carpeta, "borrados": borrados},
		respuesta: map[string]any{"borrados": borrados},
		carpetas:  carpetas,
		vaciar:    true,
	}, nil
}

// cuerpoBorrarPistas es el cuerpo de POST /api/edicion/disco/:key/borrar-pistas.
type cuerpoBorrarPistas struct {
	Pistas []int64 `json:"pistas"`
}

// borrarPistasRuta atiende POST /api/edicion/disco/:key/borrar-pistas.
func (r *Rutas) borrarPistasRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	clave, err := claveDe(p)
	if err != nil {
		return err
	}
	var cuerpo cuerpoBorrarPistas
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	return r.escribir(w, req, c, tipoBorrarPistas, func(ctx context.Context) (efecto, error) {
		return r.borrarPistas(ctx, c, clave, cuerpo.Pistas)
	}, http.StatusAccepted)
}

// borrarPistas borra los ficheros de las pistas pedidas, que tienen que ser de
// ese disco. Si se piden todas, es exactamente borrarDisco (y la respuesta lo
// dice con «disco»). Sin inversa.
func (r *Rutas) borrarPistas(ctx context.Context, c contexto, clave int64, claves []int64) (efecto, error) {
	if len(claves) == 0 {
		return efecto{}, fallo.Nuevo(http.StatusBadRequest, mensajeSinPistasPedidas)
	}
	d, err := r.leerDisco(ctx, c, clave)
	if err != nil {
		return efecto{}, err
	}
	porClave := make(map[int64]string, len(d.pistas))
	for _, p := range d.pistas {
		porClave[p.Clave] = p.Fichero
	}
	pedidas := make(map[int64]bool, len(claves))
	for _, pista := range claves {
		if _, ok := porClave[pista]; !ok {
			return efecto{}, fallo.Nuevo(http.StatusBadRequest,
				fmt.Sprintf("La pista %d no es de ese disco", pista))
		}
		pedidas[pista] = true
	}
	if len(pedidas) == len(d.pistas) {
		ef, err := r.borrarDisco(ctx, c, clave)
		if err != nil {
			return efecto{}, err
		}
		if ef.respuesta == nil {
			ef.respuesta = map[string]any{}
		}
		ef.respuesta["disco"] = true
		return ef, nil
	}
	ficheros := make([]string, 0, len(pedidas))
	for pista := range pedidas {
		ficheros = append(ficheros, porClave[pista])
	}
	borrados, err := c.guarda.BorrarFicheros(ficheros)
	if err != nil {
		return efecto{}, err
	}
	return efecto{
		detalle:   map[string]any{"disco": clave, "pistas": claves, "borradas": borrados},
		respuesta: map[string]any{"borradas": borrados},
		carpetas:  []string{d.carpeta},
		vaciar:    true,
	}, nil
}

// esRaiz dice si ruta es una raíz de la biblioteca: la guarda la deja pasar
// como «dentro» pero la rechaza como «interior».
func (c contexto) esRaiz(ruta string) bool {
	if _, err := c.guarda.Dentro(ruta); err != nil {
		return false
	}
	_, err := c.guarda.Interior(ruta)
	return err != nil
}

// hayAudioAjeno dice si bajo carpeta (recursivo) hay audio que no es de los
// ficheros dados. Una carpeta que no se puede recorrer cuenta como «sí»: ante
// la duda, solo se borran los ficheros del disco.
func hayAudioAjeno(carpeta string, propios []string) bool {
	suyos := make(map[string]bool, len(propios))
	for _, f := range propios {
		suyos[f] = true
	}
	ajeno := false
	err := filepath.WalkDir(carpeta, func(ruta string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() && extensionesAudio[strings.ToLower(filepath.Ext(ruta))] && !suyos[ruta] {
			ajeno = true
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		log.Printf("[edicion] no se pudo recorrer %s: %v", carpeta, err)
		return true
	}
	return ajeno
}

// soloQuedaPrescindible dice si bajo carpeta no hay más que los ficheros dados y
// otros prescindibles al lado de ellos: una subcarpeta sin pistas del disco
// (Scans, Extras…) no se da por prescindible, salvo las vacías y las de
// miniaturas de Synology. Ante la duda (una carpeta que no se puede recorrer, un
// enlace), no.
func soloQuedaPrescindible(carpeta string, propios []string) bool {
	suyos := make(map[string]bool, len(propios))
	conPistas := map[string]bool{}
	for _, f := range propios {
		suyos[f] = true
		for d := filepath.Dir(f); dentroDe(carpeta, d) && !conPistas[d]; d = filepath.Dir(d) {
			conPistas[d] = true
		}
	}
	prescindible := true
	err := filepath.WalkDir(carpeta, func(ruta string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && e.Name() == carpetaIndiceSynology:
			return fs.SkipDir
		case e.IsDir() || suyos[ruta]:
			return nil
		case !e.Type().IsRegular() || !conPistas[filepath.Dir(ruta)] || !esPrescindible(e.Name()):
			prescindible = false
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		log.Printf("[edicion] no se pudo recorrer %s: %v", carpeta, err)
		return false
	}
	return prescindible
}

// esPrescindible dice si un fichero, por su nombre, puede irse con su carpeta.
func esPrescindible(nombre string) bool {
	minusculas := strings.ToLower(nombre)
	return extensionesPrescindibles[filepath.Ext(minusculas)] || nombresPrescindibles[minusculas] ||
		strings.HasPrefix(nombre, prefijoAppleDouble)
}
