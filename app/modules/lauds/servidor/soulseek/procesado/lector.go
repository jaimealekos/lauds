package procesado

import (
	"errors"
	"fmt"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
	"lauds/modules/lauds/servidor/edicion/etiquetas/id3"
)

// Leida son las etiquetas de un fichero de audio más lo que etiquetas.Etiquetas
// no guarda.
type Leida struct {
	etiquetas.Etiquetas
	AnioOriginal int // ORIGINALDATE, ORIGINALYEAR o TDOR; 0 = sin él
}

// Lector lee las etiquetas y la carátula incrustada de un fichero de audio.
type Lector interface {
	Leer(ruta string) (Leida, error)
	Incrustada(ruta string) (datos []byte, mime string, err error)
}

// LectorReal lee con servidor/edicion/etiquetas y sus paquetes flac e id3.
type LectorReal struct{}

// Leer cumple Lector. Un formato sin lector devuelve etiquetas.ErrFormatoNoSoportado.
func (LectorReal) Leer(ruta string) (Leida, error) {
	e, err := etiquetas.Leer(ruta)
	if err != nil {
		return Leida{}, err
	}
	l := Leida{Etiquetas: e}
	switch etiquetas.Formato(ruta) {
	case "flac":
		fe, err := flac.Leer(ruta)
		if err != nil {
			avisoLog("no se pudo leer el año original de "+ruta, err)
			break
		}
		l.AnioOriginal = primerAnio(fe.Comentarios.Valor("ORIGINALDATE"), fe.Comentarios.Valor("ORIGINALYEAR"))
	case "mp3":
		ie, err := id3.Leer(ruta)
		if err != nil {
			avisoLog("no se pudo leer el año original de "+ruta, err)
			break
		}
		l.AnioOriginal = primerAnio(ie.Texto("TDOR"), ie.Texto("TORY"))
	}
	return l, nil
}

// Incrustada cumple Lector: la portada frontal, o la primera imagen.
func (LectorReal) Incrustada(ruta string) ([]byte, string, error) {
	switch etiquetas.Formato(ruta) {
	case "flac":
		fe, err := flac.Leer(ruta)
		if err != nil {
			return nil, "", err
		}
		var elegida *flac.Imagen
		for i := range fe.Imagenes {
			if elegida == nil || fe.Imagenes[i].Tipo == flac.TipoPortada && elegida.Tipo != flac.TipoPortada {
				elegida = &fe.Imagenes[i]
			}
		}
		if elegida != nil {
			return elegida.Datos, elegida.Mime, nil
		}
	case "mp3":
		ie, err := id3.Leer(ruta)
		if err != nil {
			return nil, "", err
		}
		var elegida *id3.Imagen
		imgs := ie.Imagenes()
		for i := range imgs {
			if elegida == nil || imgs[i].Tipo == id3.TipoPortada && elegida.Tipo != id3.TipoPortada {
				elegida = &imgs[i]
			}
		}
		if elegida != nil {
			return elegida.Datos, elegida.Mime, nil
		}
	default:
		return nil, "", etiquetas.ErrFormatoNoSoportado
	}
	return nil, "", errSinImagen
}

var errSinImagen = errors.New("el fichero no lleva carátula incrustada")

// primerAnio es el año de la primera cadena que empiece por 4 cifras.
func primerAnio(textos ...string) int {
	for _, t := range textos {
		if n := anioAlInicio(t); n > 0 {
			return n
		}
	}
	return 0
}

// leerFichero lee un fichero con el lector; un fichero sin etiquetas legibles
// da etiquetas vacías, y un fallo real queda en el log.
func leerFichero(l Lector, ruta string) Leida {
	if l == nil {
		return Leida{}
	}
	leida, err := l.Leer(ruta)
	if err != nil {
		if !errors.Is(err, etiquetas.ErrFormatoNoSoportado) {
			avisoLog(fmt.Sprintf("no se pudieron leer las etiquetas de %s", ruta), err)
		}
		return Leida{}
	}
	return leida
}
