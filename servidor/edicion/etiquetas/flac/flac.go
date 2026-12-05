// Lectura y escritura de las etiquetas Vorbis y las imágenes de un FLAC.
//
// Este paquete solo conoce el formato: lee el bloque VORBIS_COMMENT (texto) y
// los PICTURE (carátulas) y los reescribe conservando el audio byte a byte y el
// resto de bloques en su orden. No toca Plex ni HTTP ni sabe de rutas; la
// fachada `edicion-etiquetas` decide qué fichero se toca.
package flac

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Campo es un comentario Vorbis. Clave tal cual venía (las comparaciones no
// distinguen mayúsculas); Valor en UTF-8.
type Campo struct {
	Clave string
	Valor string
}

// Comentarios es el bloque VORBIS_COMMENT entero, en su orden y con repetidos.
type Comentarios struct {
	Vendedor string
	Campos   []Campo
}

// Imagen es un bloque PICTURE.
type Imagen struct {
	Tipo                              uint32 // 3 = portada frontal
	Mime                              string // "image/jpeg", "image/png"
	Descripcion                       string
	Ancho, Alto, Profundidad, Colores uint32
	Datos                             []byte
}

// Etiquetas es lo que este paquete lee y escribe de un FLAC.
type Etiquetas struct {
	Comentarios Comentarios
	Imagenes    []Imagen // en el orden del fichero
}

const (
	// TipoPortada es el tipo PICTURE de una portada frontal.
	TipoPortada = 3
	// RellenoAlReescribir es el PADDING que se deja al reescribir el fichero.
	RellenoAlReescribir = 8192
	// VendedorPorDefecto es el vendedor cuando el fichero no tenía comentario.
	VendedorPorDefecto = "lauds"
)

var (
	// ErrNoEsFLAC: el fichero no empieza por `fLaC` (tras el ID3, si lo hay).
	ErrNoEsFLAC = errors.New("el fichero no es FLAC (no empieza por fLaC)")
	// ErrCorrupto: los metadatos del FLAC están dañados.
	ErrCorrupto = errors.New("los metadatos del FLAC están dañados")
	// ErrImagenGrande: la imagen no cabe en un bloque FLAC.
	ErrImagenGrande = errors.New("la imagen no cabe en un bloque FLAC (máximo 16 MB)")
	// ErrComentarioGrande: el comentario no cabe en un bloque FLAC.
	ErrComentarioGrande = errors.New("el comentario no cabe en un bloque FLAC (máximo 16 MB); reduce el número o la longitud de los campos")
)

// Leer devuelve los comentarios y las imágenes. Sin VORBIS_COMMENT:
// Comentarios vacío (Vendedor "", Campos nil) y sin error.
func Leer(ruta string) (Etiquetas, error) {
	est, err := leerEstructura(ruta)
	if err != nil {
		return Etiquetas{}, err
	}
	return etiquetasDe(est, ruta)
}

// etiquetasDe extrae comentarios e imágenes de los bloques ya leídos. Varios
// VORBIS_COMMENT: se usa el primero.
func etiquetasDe(est *estructura, ruta string) (Etiquetas, error) {
	var et Etiquetas
	hayComentario := false
	for _, b := range est.bloques {
		switch b.tipo {
		case tipoVorbisComment:
			if hayComentario {
				continue
			}
			comentarios, err := interpretarComentario(b.datos)
			if err != nil {
				return Etiquetas{}, corruptoDe(ruta)
			}
			et.Comentarios = comentarios
			hayComentario = true
		case tipoPicture:
			imagen, err := interpretarImagen(b.datos)
			if err != nil {
				return Etiquetas{}, corruptoDe(ruta)
			}
			et.Imagenes = append(et.Imagenes, imagen)
		}
	}
	return et, nil
}

// Escribir sustituye el VORBIS_COMMENT y TODOS los PICTURE del fichero por los
// de e; el resto de bloques se conservan en su orden, y el audio byte a byte.
// Siempre reescribe el fichero entero de forma atómica; si los bloques nuevos
// caben en el hueco de los viejos, el fichero no cambia de tamaño.
func Escribir(ruta string, e Etiquetas) error {
	// Las imágenes se validan antes de tocar nada.
	datosImagenes := make([][]byte, len(e.Imagenes))
	for i, imagen := range e.Imagenes {
		if tamanoImagen(imagen) > maxBloque {
			return ErrImagenGrande
		}
		datosImagenes[i] = serializarImagen(imagen)
	}

	comentarios := e.Comentarios
	if comentarios.Vendedor == "" {
		comentarios.Vendedor = VendedorPorDefecto
	}
	datosComentario := serializarComentario(comentarios)
	if len(datosComentario) > maxBloque {
		return fmt.Errorf("%s: %w", ruta, ErrComentarioGrande)
	}

	est, err := leerEstructura(ruta)
	if err != nil {
		return err
	}

	nuevos := armarBloquesNuevos(est.bloques, datosComentario, datosImagenes)
	var n int64
	for _, b := range nuevos {
		n += int64(4 + len(b.datos))
	}
	m := est.inicio - int64(len(est.prefijo)) - 4

	if n == m || (m-n >= 4 && m-n-4 <= maxBloque) {
		return escribirAtomico(ruta, est, metadatosEnHueco(nuevos, m, n))
	}
	metadatos := serializarBloques(nuevos, false)
	metadatos = append(metadatos, cabeceraBloque(tipoPadding, RellenoAlReescribir, true)...)
	metadatos = append(metadatos, make([]byte, RellenoAlReescribir)...)
	return escribirAtomico(ruta, est, metadatos)
}

// armarBloquesNuevos conserva STREAMINFO y los demás bloques en su orden (sin
// PADDING, VORBIS_COMMENT ni PICTURE) y añade el comentario y las imágenes
// nuevos.
func armarBloquesNuevos(actuales []bloque, datosComentario []byte, datosImagenes [][]byte) []bloque {
	nuevos := make([]bloque, 0, len(actuales)+1+len(datosImagenes))
	for i, b := range actuales {
		if i == 0 {
			nuevos = append(nuevos, b) // STREAMINFO
			continue
		}
		switch b.tipo {
		case tipoPadding, tipoVorbisComment, tipoPicture:
			continue
		}
		nuevos = append(nuevos, b)
	}
	nuevos = append(nuevos, bloque{tipo: tipoVorbisComment, datos: datosComentario})
	for _, datos := range datosImagenes {
		nuevos = append(nuevos, bloque{tipo: tipoPicture, datos: datos})
	}
	return nuevos
}

// metadatosEnHueco serializa los bloques para el hueco de m bytes de los viejos.
// Si sobra sitio (M−N ≥ 4), rellena con un PADDING.
func metadatosEnHueco(nuevos []bloque, m, n int64) []byte {
	datos := serializarBloques(nuevos, m == n)
	if m > n {
		relleno := int(m - n - 4)
		datos = append(datos, cabeceraBloque(tipoPadding, relleno, true)...)
		datos = append(datos, make([]byte, relleno)...)
	}
	return datos
}

// escribirAtomico reescribe en un temporal de la misma carpeta, en streaming
// (el audio se copia con io.Copy), y lo renombra encima del original.
func escribirAtomico(ruta string, est *estructura, metadatos []byte) error {
	temporal := filepath.Join(filepath.Dir(ruta), "."+filepath.Base(ruta)+".lauds-tmp")
	salida, err := os.OpenFile(temporal, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, est.permisos)
	if err != nil {
		return envueltoEscritura(ruta, err)
	}
	exito := false
	defer func() {
		if !exito {
			salida.Close()
			os.Remove(temporal)
		}
	}()

	for _, parte := range [][]byte{est.prefijo, []byte("fLaC"), metadatos} {
		if _, err := salida.Write(parte); err != nil {
			return envueltoEscritura(ruta, err)
		}
	}

	original, err := os.Open(ruta)
	if err != nil {
		return envueltoEscritura(ruta, err)
	}
	if _, err := original.Seek(est.inicio, io.SeekStart); err != nil {
		original.Close()
		return envueltoEscritura(ruta, err)
	}
	if _, err := io.Copy(salida, original); err != nil {
		original.Close()
		return envueltoEscritura(ruta, err)
	}
	// En Windows no se puede renombrar encima de un fichero abierto: ciérralo.
	if err := original.Close(); err != nil {
		return envueltoEscritura(ruta, err)
	}

	if err := salida.Sync(); err != nil {
		return envueltoEscritura(ruta, err)
	}
	if err := salida.Close(); err != nil {
		return envueltoEscritura(ruta, err)
	}

	info, err := os.Stat(temporal)
	if err != nil {
		return envueltoEscritura(ruta, err)
	}
	esperado := int64(len(est.prefijo)) + 4 + int64(len(metadatos)) + (est.tamano - est.inicio)
	if info.Size() != esperado {
		return fmt.Errorf("no se pudo escribir %s: el temporal quedó con %d bytes, se esperaban %d", ruta, info.Size(), esperado)
	}
	if err := os.Chmod(temporal, est.permisos); err != nil {
		return envueltoEscritura(ruta, err)
	}
	if err := os.Rename(temporal, ruta); err != nil {
		return envueltoEscritura(ruta, err)
	}
	exito = true
	return nil
}

// envueltoEscritura envuelve un error de os con la ruta y el verbo de escritura.
func envueltoEscritura(ruta string, err error) error {
	return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
}
