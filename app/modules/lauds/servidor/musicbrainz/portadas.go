// Portadas de Cover Art Archive.
//
// Van aparte de las consultas a MusicBrainz: es otro servicio y no comparte el
// límite de una petición por segundo. Las imágenes se guardan hasta que la carpeta
// llega a su tope, y entonces salen las escritas hace más tiempo. La marca de «ese
// disco no tiene portada» caduca además para volver a preguntar al día siguiente.
package musicbrainz

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
)

// Tamaños de carátula que admite Cover Art Archive.
const (
	tamanoCaratula250  = 250
	tamanoCaratula500  = 500
	tamanoCaratula1200 = 1200
)

// Topes de la carpeta de portadas. Las marcas de «sin portada» pesan poco, pero
// hay una por disco consultado: por eso se limita también el número de ficheros.
const (
	topeFicherosPortadas       = 5000
	topeBytesPortadas    int64 = 1 << 30
)

// extensionMarca es la de los ficheros que marcan un disco sin portada.
const extensionMarca = ".no"

// mapaExtensiones relaciona la extensión que se guarda con el Content-Type que
// se devuelve al leerla del disco.
var mapaExtensiones = map[string]string{
	".jpg": "image/jpeg",
	".png": "image/png",
}

// Portada devuelve la imagen frontal de un disco en el tamaño pedido. El tamaño
// tiene que ser 250, 500 o 1200; otro valor es un 400. Si el disco no tiene
// portada, marca el disco y devuelve ErrSinPortada.
func (c *Cliente) Portada(ctx context.Context, rgmbid string, tamano int) ([]byte, string, error) {
	if !esMBID(rgmbid) {
		return nil, "", ErrMBIDInvalido
	}
	if tamano != tamanoCaratula250 && tamano != tamanoCaratula500 && tamano != tamanoCaratula1200 {
		return nil, "", fallo.Nuevo(http.StatusBadRequest, "Tamaño de carátula no válido: 250, 500 o 1200")
	}

	if datos, tipo, hay := c.leerPortada(rgmbid, tamano); hay {
		return datos, tipo, nil
	}
	if c.sinPortadaVigente(rgmbid, tamano) {
		return nil, "", ErrSinPortada
	}

	ruta := "/release-group/" + rgmbid + "/front-" + strconv.Itoa(tamano)
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, c.basePortadas()+ruta, nil)
	if err != nil {
		return nil, "", fallo.Nuevo(http.StatusBadGateway, "Cover Art Archive no responde: "+causa(err))
	}
	peticion.Header.Set("User-Agent", AgenteUsuario)

	respuesta, err := c.clienteHTTP().Do(peticion)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", fallo.Nuevo(http.StatusBadGateway, "Cover Art Archive no responde: "+causa(err))
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, respuesta.Body)
		c.marcarSinPortada(rgmbid, tamano)
		return nil, "", ErrSinPortada
	}
	if respuesta.StatusCode >= 400 {
		io.Copy(io.Discard, respuesta.Body)
		return nil, "", fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf("Cover Art Archive respondió %d", respuesta.StatusCode))
	}

	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, TopeImagen+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", fallo.Nuevo(http.StatusBadGateway, "Cover Art Archive no responde: "+causa(err))
	}
	if len(datos) > TopeImagen {
		return nil, "", fallo.Nuevo(http.StatusBadGateway,
			fmt.Sprintf("Cover Art Archive respondió más de %d MiB", TopeImagen>>20))
	}
	tipo := respuesta.Header.Get("Content-Type")
	extension := extensionDeImagen(tipo)
	if extension == "" {
		return nil, "", fallo.Nuevo(http.StatusBadGateway, "Cover Art Archive respondió una imagen de tipo desconocido")
	}
	c.guardarPortada(rgmbid, tamano, extension, datos)
	return datos, tipo, nil
}

// leerPortada busca la imagen ya guardada de un disco y un tamaño.
func (c *Cliente) leerPortada(rgmbid string, tamano int) ([]byte, string, bool) {
	if c.carpetaPortadas == "" {
		return nil, "", false
	}
	for extension, tipo := range mapaExtensiones {
		datos, err := os.ReadFile(c.rutaPortada(rgmbid, tamano, extension))
		if err == nil {
			return datos, tipo, true
		}
	}
	return nil, "", false
}

// guardarPortada escribe la imagen para no volver a pedirla.
func (c *Cliente) guardarPortada(rgmbid string, tamano int, extension string, datos []byte) {
	if c.carpetaPortadas == "" {
		return
	}
	if err := disco.EscribirAtomico(c.rutaPortada(rgmbid, tamano, extension), datos); err != nil {
		log.Printf("musicbrainz: no se pudo guardar la portada de %s: %v", rgmbid, err)
	}
	purgarPortadas(c.carpetaPortadas, topeFicherosPortadas, topeBytesPortadas)
}

// purgarPortadas borra las imágenes y marcas escritas hace más tiempo hasta dejar
// la carpeta dentro de los topes. No toca los temporales de una escritura en curso.
func purgarPortadas(carpeta string, topeFicheros int, topeBytes int64) {
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		log.Printf("musicbrainz: no se pudo revisar la carpeta de portadas: %v", err)
		return
	}
	var ficheros []os.FileInfo
	var total int64
	for _, entrada := range entradas {
		extension := filepath.Ext(entrada.Name())
		if _, esImagen := mapaExtensiones[extension]; !esImagen && extension != extensionMarca {
			continue
		}
		info, err := entrada.Info()
		if err != nil {
			continue // borrado por otra purga mientras se recorría
		}
		ficheros = append(ficheros, info)
		total += info.Size()
	}
	sort.Slice(ficheros, func(i, j int) bool { return ficheros[i].ModTime().Before(ficheros[j].ModTime()) })
	for i := 0; i < len(ficheros) && (len(ficheros)-i > topeFicheros || total > topeBytes); i++ {
		if err := os.Remove(filepath.Join(carpeta, ficheros[i].Name())); err != nil && !os.IsNotExist(err) {
			log.Printf("musicbrainz: no se pudo purgar la portada %s: %v", ficheros[i].Name(), err)
		}
		total -= ficheros[i].Size()
	}
}

// rutaPortada es la ruta de la imagen guardada de un disco y un tamaño.
func (c *Cliente) rutaPortada(rgmbid string, tamano int, extension string) string {
	return filepath.Join(c.carpetaPortadas, fmt.Sprintf("%s-%d%s", rgmbid, tamano, extension))
}

// rutaMarcaSinPortada es la ruta de la marca de «no tiene portada».
func (c *Cliente) rutaMarcaSinPortada(rgmbid string, tamano int) string {
	return filepath.Join(c.carpetaPortadas, fmt.Sprintf("%s-%d%s", rgmbid, tamano, extensionMarca))
}

// sinPortadaVigente dice si ya se comprobó hace poco que el disco no tiene
// portada y la marca todavía vale.
func (c *Cliente) sinPortadaVigente(rgmbid string, tamano int) bool {
	if c.carpetaPortadas == "" {
		return false
	}
	datos, err := os.ReadFile(c.rutaMarcaSinPortada(rgmbid, tamano))
	if err != nil {
		return false
	}
	segundos, err := strconv.ParseInt(strings.TrimSpace(string(datos)), 10, 64)
	if err != nil {
		return false
	}
	return c.reloj().Sub(time.Unix(segundos, 0)) < VidaSinPortada
}

// marcarSinPortada apunta que el disco no tiene portada, con la hora.
func (c *Cliente) marcarSinPortada(rgmbid string, tamano int) {
	if c.carpetaPortadas == "" {
		return
	}
	marca := strconv.FormatInt(c.reloj().Unix(), 10)
	if err := disco.EscribirAtomico(c.rutaMarcaSinPortada(rgmbid, tamano), []byte(marca)); err != nil {
		log.Printf("musicbrainz: no se pudo marcar que %s no tiene portada: %v", rgmbid, err)
	}
	purgarPortadas(c.carpetaPortadas, topeFicherosPortadas, topeBytesPortadas)
}

// extensionDeImagen traduce un Content-Type de imagen a la extensión con la que
// se guarda. Devuelve "" si no es jpeg ni png.
func extensionDeImagen(tipo string) string {
	base := strings.ToLower(strings.TrimSpace(strings.SplitN(tipo, ";", 2)[0]))
	switch base {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	default:
		return ""
	}
}
