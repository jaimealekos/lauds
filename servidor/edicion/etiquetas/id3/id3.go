// Package id3 lee etiquetas ID3v2.3 e ID3v2.4 de un MP3 y las escribe siempre
// como ID3v2.4 en UTF-8, conservando los frames no tocados y sin tocar el audio
// ni una etiqueta ID3v1 del final. Solo biblioteca estándar.
package id3

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Frame es un frame tal cual, para conservar los que no se tocan.
type Frame struct {
	ID       string // "TIT2", "APIC", ...
	Banderas uint16 // las de v2.4 (convertidas si venían de v2.3)
	Datos    []byte // ya sin desincronización ni indicador de longitud
}

// Imagen es un APIC.
type Imagen struct {
	Tipo        byte // 3 = portada frontal
	Mime        string
	Descripcion string
	Datos       []byte
}

// Etiqueta es la ID3v2 entera de un fichero. Version es 3 o 4 al leer; 0 si el
// fichero no tenía etiqueta.
type Etiqueta struct {
	Version int
	Frames  []Frame // en orden; los APIC también están aquí
}

const (
	// TipoPortada es el tipo de APIC de portada frontal.
	TipoPortada = 3
	// RellenoAlReescribir son los bytes de relleno que se añaden al reescribir.
	RellenoAlReescribir = 4096
	// DuenoMusicBrainz es el dueño del UFID del ID de grabación.
	DuenoMusicBrainz = "http://musicbrainz.org"
)

var (
	// ErrCorrupta señala una etiqueta ID3 dañada.
	ErrCorrupta = errors.New("la etiqueta ID3 está dañada")
	// ErrVersion señala una versión de ID3 no admitida.
	ErrVersion = errors.New("versión de ID3 no admitida (solo 2.3 y 2.4)")
	// ErrFrameCifrado señala frames comprimidos o cifrados que no se reescriben.
	ErrFrameCifrado = errors.New("la etiqueta tiene frames comprimidos o cifrados que lauds no sabe reescribir")
	// errNoCabe señala una etiqueta mayor que el límite syncsafe.
	errNoCabe = errors.New("la etiqueta ID3 no cabe (máximo 256 MB)")
)

// Leer lee la etiqueta ID3v2 de un fichero. Sin etiqueta devuelve Etiqueta{} y
// nil. Un fichero ilegible o una etiqueta dañada se devuelven envueltos.
func Leer(ruta string) (Etiqueta, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, err)
	}
	defer f.Close()

	var cabecera [tamCabecera]byte
	n, err := io.ReadFull(f, cabecera[:])
	if err != nil {
		if n >= 3 && string(cabecera[:3]) == "ID3" {
			return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, ErrCorrupta)
		}
		return Etiqueta{}, nil
	}
	if string(cabecera[:3]) != "ID3" {
		return Etiqueta{}, nil
	}
	version := int(cabecera[3])
	if version != 3 && version != 4 {
		return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, ErrVersion)
	}
	flags := cabecera[5]
	tamano := tamanoSyncsafe(cabecera[6:10])

	info, err := f.Stat()
	if err != nil {
		return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, err)
	}
	if int64(tamCabecera+tamano) > info.Size() {
		return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, ErrCorrupta)
	}
	cuerpo := make([]byte, tamano)
	if _, err := io.ReadFull(f, cuerpo); err != nil {
		return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, ErrCorrupta)
	}
	if version == 3 && flags&0x80 != 0 {
		cuerpo = desincronizar(cuerpo)
	}

	pos := 0
	if flags&0x40 != 0 {
		salto, err := tamanoCabeceraExtendida(cuerpo, version)
		if err != nil {
			return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, ErrCorrupta)
		}
		pos = salto
	}
	frames, err := analizarFrames(cuerpo, pos, version)
	if err != nil {
		return Etiqueta{}, fmt.Errorf("no se pudo leer %s: %w", ruta, ErrCorrupta)
	}
	if version == 3 {
		frames = convertirV23(frames)
	}
	return Etiqueta{Version: version, Frames: frames}, nil
}

// Escribir escribe la etiqueta siempre como ID3v2.4, reescribiendo el fichero
// entero de forma atómica y conservando audio e ID3v1. Si el tamaño nuevo cabe
// en el viejo, el hueco se mantiene y el fichero no cambia de tamaño. No toca la
// fecha de modificación a mano.
func Escribir(ruta string, e Etiqueta) error {
	for _, f := range e.Frames {
		if len(f.ID) != 4 || !idValido(f.ID) {
			return fmt.Errorf("id de frame ID3 no válido: %q", f.ID)
		}
		if noReescribible(f.Banderas) {
			return ErrFrameCifrado
		}
	}
	cuerpos := serializarFrames(e.Frames)
	if len(cuerpos) > maxCuerpo {
		return errNoCabe
	}

	v, err := medirEtiqueta(ruta)
	if err != nil {
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	tamano := len(cuerpos) + RellenoAlReescribir
	if v > 0 && tamCabecera+len(cuerpos) <= v {
		tamano = v - tamCabecera
	}
	cuerpo := make([]byte, tamano)
	copy(cuerpo, cuerpos)
	if len(cuerpo) > maxCuerpo {
		return errNoCabe
	}
	return reescribirAtomico(ruta, cuerpo, v)
}

// medirEtiqueta devuelve V, los bytes que ocupa la etiqueta actual (0 si no
// hay). Incluye cabecera y pie.
func medirEtiqueta(ruta string) (int, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	var cabecera [tamCabecera]byte
	n, err := io.ReadFull(f, cabecera[:])
	if err != nil {
		if n >= 3 && string(cabecera[:3]) == "ID3" {
			return 0, ErrCorrupta
		}
		return 0, nil
	}
	if string(cabecera[:3]) != "ID3" {
		return 0, nil
	}
	version := int(cabecera[3])
	if version != 3 && version != 4 {
		return 0, ErrVersion
	}
	v := tamCabecera + tamanoSyncsafe(cabecera[6:10])
	if version == 4 && cabecera[5]&0x10 != 0 {
		v += tamCabecera
	}
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if int64(v) > info.Size() {
		return 0, ErrCorrupta
	}
	return v, nil
}

// reescribirAtomico escribe la etiqueta con su relleno en un temporal de la
// misma carpeta, copia el resto desde V y renombra. Ante cualquier fallo, borra
// el temporal y deja el original intacto.
func reescribirAtomico(ruta string, cuerpo []byte, v int) error {
	orig, err := os.Open(ruta)
	if err != nil {
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	defer orig.Close()
	info, err := orig.Stat()
	if err != nil {
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	if int64(v) > info.Size() {
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, ErrCorrupta)
	}

	tmpRuta := filepath.Join(filepath.Dir(ruta), "."+filepath.Base(ruta)+".lauds-tmp")
	tmp, err := os.OpenFile(tmpRuta, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	limpiar := func() {
		tmp.Close()
		os.Remove(tmpRuta)
	}

	if _, err := tmp.Write(cabeceraTag(len(cuerpo))); err != nil {
		limpiar()
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	if _, err := tmp.Write(cuerpo); err != nil {
		limpiar()
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	if v > 0 {
		if _, err := orig.Seek(int64(v), io.SeekStart); err != nil {
			limpiar()
			return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
		}
	}
	if _, err := io.Copy(tmp, orig); err != nil {
		limpiar()
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	// En Windows no se puede renombrar sobre un fichero abierto.
	orig.Close()
	if err := tmp.Sync(); err != nil {
		limpiar()
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpRuta)
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}

	esperado := int64(tamCabecera+len(cuerpo)) + info.Size() - int64(v)
	if st, err := os.Stat(tmpRuta); err != nil || st.Size() != esperado {
		os.Remove(tmpRuta)
		return fmt.Errorf("no se pudo escribir %s: tamaño inesperado", ruta)
	}
	if err := os.Chmod(tmpRuta, info.Mode().Perm()); err != nil {
		os.Remove(tmpRuta)
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	if err := os.Rename(tmpRuta, ruta); err != nil {
		os.Remove(tmpRuta)
		return fmt.Errorf("no se pudo escribir %s: %w", ruta, err)
	}
	return nil
}
