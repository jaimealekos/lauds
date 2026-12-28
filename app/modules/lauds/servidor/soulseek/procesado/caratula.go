package procesado

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // registra el formato para image.DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// Puntos del nombre de una imagen de la carpeta.
const (
	puntosNombreCaratula = 10 // cover, folder, front
	puntosNombreOtro     = 1
	puntosNombreMalo     = -1 // back, cd, inlay
)

const (
	// topeImagenCaratula es lo máximo que se lee de una imagen suelta de la
	// carpeta; las mayores se saltan. Sobra para el escaneo más generoso.
	topeImagenCaratula = 64 << 20
	// bytesDeteccionTipo es lo que mira http.DetectContentType.
	bytesDeteccionTipo = 512
)

// tiposImagenAdmitidos son los únicos tipos que se aceptan como carátula: el
// contenido de la carpeta viene de un par remoto y se sirve desde el origen de
// lauds, así que un cover.jpg con HTML dentro no puede salir como text/html.
var tiposImagenAdmitidos = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true, "image/bmp": true,
}

// Elegida es la carátula escogida con sus datos.
type Elegida struct {
	Caratula Caratula
	Datos    []byte
	Mime     string
	Ext      string // extensión sin punto para guardarla como cover.<ext>
}

// lado es el menor de los lados de la imagen; 0 si no hay o no se pudo medir.
func (e Elegida) lado() int {
	return min(e.Caratula.Ancho, e.Caratula.Alto)
}

// ElegirCaratula escoge la carátula de una carpeta: la que subió el usuario
// (T65) si está junto a los ficheros; si no, la mejor imagen suelta por
// nombre, después la incrustada en la primera pista (audio son rutas relativas
// a carpeta) y, si la elegida mide menos de 500 px de lado o no hay ninguna, la
// de Cover Art Archive cuando hay rgmbid y Portadas.
func ElegirCaratula(ctx context.Context, carpeta string, audio []string, rgmbid string, o Opciones) Elegida {
	if propia, ok := caratulaPropiaDeCarpeta(carpeta); ok {
		return propia
	}
	mejor, ok := mejorImagenDeCarpeta(carpeta)
	if !ok {
		mejor, ok = incrustadaDe(carpeta, audio, o.Lector)
	}
	if (!ok || mejor.lado() < ladoMinimoCaratula) && rgmbid != "" && o.Portadas != nil {
		if remota, hay := portadaDeMusicBrainz(ctx, o.Portadas, rgmbid); hay && (!ok || remota.lado() > mejor.lado()) {
			return remota
		}
	}
	if !ok {
		return Elegida{Caratula: Caratula{Origen: OrigenNinguna}}
	}
	return mejor
}

// puntosDeNombre puntúa el nombre de una imagen: cover, folder y front suben;
// back, cd e inlay la descartan.
func puntosDeNombre(nombre string) int {
	base := strings.TrimSuffix(nombre, filepath.Ext(nombre))
	palabras := strings.FieldsFunc(strings.ToLower(base), func(r rune) bool { return !unicode.IsLetter(r) })
	puntos := puntosNombreOtro
	for _, p := range palabras {
		switch p {
		case "back", "cd", "inlay":
			return puntosNombreMalo
		case "cover", "folder", "front":
			puntos = puntosNombreCaratula
		}
	}
	return puntos
}

// mejorImagenDeCarpeta busca las imágenes de la carpeta y se queda con la de
// más puntos por nombre; a igualdad, la más grande y luego la primera por ruta.
// De las candidatas solo mira la cabecera: en memoria entra únicamente la
// ganadora. Salta las que pasan de topeImagenCaratula o no son una imagen.
func mejorImagenDeCarpeta(carpeta string) (Elegida, bool) {
	type candidata struct {
		ruta   string
		rel    string
		puntos int
		e      Elegida
	}
	var candidatas []candidata
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			avisoLog("no se pudo recorrer "+ruta, err)
			return nil
		}
		if d.IsDir() || !puntuacion.EsImagen(puntuacion.Extension(d.Name())) {
			return nil
		}
		puntos := puntosDeNombre(d.Name())
		if puntos <= 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			avisoLog("no se pudo leer la imagen "+ruta, err)
			return nil
		}
		if info.Size() > topeImagenCaratula {
			avisoLog(fmt.Sprintf("se salta la imagen %q", ruta), fmt.Errorf("mide %d bytes y el tope es %d", info.Size(), topeImagenCaratula))
			return nil
		}
		mime, ancho, alto, err := examinarImagen(ruta)
		if err != nil {
			avisoLog("no se pudo leer la imagen "+ruta, err)
			return nil
		}
		if !tiposImagenAdmitidos[mime] {
			avisoLog(fmt.Sprintf("se salta la imagen %q", ruta), fmt.Errorf("su contenido es %s", mime))
			return nil
		}
		rel, _ := filepath.Rel(carpeta, ruta)
		rel = filepath.ToSlash(rel)
		candidatas = append(candidatas, candidata{ruta, rel, puntos, Elegida{
			Caratula: Caratula{Origen: OrigenCarpeta, Ruta: rel, Ancho: ancho, Alto: alto},
			Mime:     mime, Ext: extensionDeFichero(d.Name()),
		}})
		return nil
	})
	if err != nil {
		avisoLog("no se pudo recorrer "+carpeta, err)
	}
	sort.SliceStable(candidatas, func(i, j int) bool {
		a, b := candidatas[i], candidatas[j]
		if a.puntos != b.puntos {
			return a.puntos > b.puntos
		}
		if a.e.lado() != b.e.lado() {
			return a.e.lado() > b.e.lado()
		}
		return a.rel < b.rel
	})
	for _, c := range candidatas {
		datos, err := os.ReadFile(c.ruta)
		if err != nil {
			avisoLog("no se pudo leer la imagen "+c.ruta, err)
			continue
		}
		c.e.Datos = datos
		return c.e, true
	}
	return Elegida{}, false
}

// examinarImagen da el tipo y las medidas de una imagen leyendo solo su cabecera.
func examinarImagen(ruta string) (mime string, ancho, alto int, err error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()
	cabecera := make([]byte, bytesDeteccionTipo)
	n, err := io.ReadFull(f, cabecera)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", 0, 0, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, 0, err
	}
	// Sin medidas (WebP, BMP o cabecera rara) se queda en 0, 0, como medir.
	if cfg, _, err := image.DecodeConfig(f); err == nil {
		ancho, alto = cfg.Width, cfg.Height
	}
	return http.DetectContentType(cabecera[:n]), ancho, alto, nil
}

// caratulaPropiaDeCarpeta lee la carátula que subió el usuario (T65) si está
// junto a los ficheros del trabajo: gana a todo lo demás.
func caratulaPropiaDeCarpeta(carpeta string) (Elegida, bool) {
	for _, ext := range []string{"jpg", "png"} {
		ruta := filepath.Join(carpeta, NombreCaratulaPropia+"."+ext)
		// Un par remoto también puede mandar un fichero con este nombre.
		if info, err := os.Stat(ruta); err != nil || info.Size() > topeImagenCaratula {
			continue
		}
		datos, err := os.ReadFile(ruta)
		if err != nil {
			continue
		}
		ancho, alto := medir(datos)
		mime := tipoDe(datos)
		if !tiposImagenAdmitidos[mime] {
			continue
		}
		return Elegida{
			Caratula: Caratula{Origen: OrigenPropia, Ancho: ancho, Alto: alto},
			Datos:    datos, Mime: mime, Ext: extensionDeTipo(mime),
		}, true
	}
	return Elegida{}, false
}

// incrustadaDe lee la carátula incrustada en la primera pista.
func incrustadaDe(carpeta string, audio []string, l Lector) (Elegida, bool) {
	if l == nil || len(audio) == 0 {
		return Elegida{}, false
	}
	datos, _, err := l.Incrustada(filepath.Join(carpeta, filepath.FromSlash(audio[0])))
	if err != nil {
		// Que el fichero no lleve imagen es lo normal y no se registra.
		if !errors.Is(err, errSinImagen) && !errors.Is(err, etiquetas.ErrFormatoNoSoportado) {
			avisoLog("no se pudo leer la carátula incrustada de "+audio[0], err)
		}
		return Elegida{}, false
	}
	if len(datos) == 0 {
		return Elegida{}, false
	}
	ancho, alto := medir(datos)
	mime := tipoDe(datos)
	if !tiposImagenAdmitidos[mime] {
		avisoLog(fmt.Sprintf("se salta la carátula incrustada de %q", audio[0]), fmt.Errorf("su contenido es %s", mime))
		return Elegida{}, false
	}
	return Elegida{
		Caratula: Caratula{Origen: OrigenIncrustada, Ancho: ancho, Alto: alto},
		Datos:    datos, Mime: mime, Ext: extensionDeTipo(mime),
	}, true
}

// portadaDeMusicBrainz baja la carátula de Cover Art Archive; un fallo va al log.
func portadaDeMusicBrainz(ctx context.Context, p Portadas, rgmbid string) (Elegida, bool) {
	datos, _, err := p.Portada(ctx, rgmbid, tamanoCaratulaMB)
	if err != nil || len(datos) == 0 {
		if err != nil {
			avisoLog("Cover Art Archive no dio la carátula de "+rgmbid, err)
		}
		return Elegida{}, false
	}
	ancho, alto := medir(datos)
	mime := tipoDe(datos)
	if !tiposImagenAdmitidos[mime] {
		avisoLog("Cover Art Archive no dio una imagen para "+rgmbid, fmt.Errorf("su contenido es %s", mime))
		return Elegida{}, false
	}
	return Elegida{
		Caratula: Caratula{Origen: OrigenMusicBrainz, Ancho: ancho, Alto: alto},
		Datos:    datos, Mime: mime, Ext: extensionDeTipo(mime),
	}, true
}

// medir devuelve el ancho y el alto de una imagen JPEG, PNG o GIF; 0, 0 si no
// se puede leer.
func medir(datos []byte) (ancho, alto int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(datos))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// tipoDe devuelve el tipo MIME de una imagen por su contenido.
func tipoDe(datos []byte) string {
	return http.DetectContentType(datos)
}

// extensionDeFichero es la extensión de una imagen, con «jpeg» como «jpg».
func extensionDeFichero(nombre string) string {
	ext := puntuacion.Extension(nombre)
	if ext == "jpeg" {
		return "jpg"
	}
	return ext
}

// extensionDeTipo es la extensión (sin punto) de un tipo MIME de imagen.
func extensionDeTipo(mime string) string {
	if mime == "image/png" {
		return "png"
	}
	return "jpg"
}
