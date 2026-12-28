// Lee los capítulos de un episodio: el JSON de Podcasting 2.0 o los marcos
// `CHAP` de una etiqueta ID3v2.3/2.4 al principio del audio.
//
// Para el ID3 solo se leen los bytes de la etiqueta (tope 4 MB): si el audio es
// remoto, basta un Range de ese tamaño. No toca la red.
package capitulos

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf16"
)

// Capitulo es un capítulo ya en los nombres de la arquitectura.
type Capitulo struct {
	T      float64 `json:"t"`
	Titulo string  `json:"titulo"`
	Imagen string  `json:"imagen,omitempty"`
	URL    string  `json:"url,omitempty"`
}

const (
	// topeJSON es el máximo del JSON de capítulos que se lee.
	topeJSON = 1 << 20
	// topeEtiqueta es el máximo de la etiqueta ID3 que se lee.
	topeEtiqueta = 4 << 20
	// id3Cabecera identifica una etiqueta ID3v2.
	id3Cabecera = "ID3"
	// id3TamCabecera son los 10 bytes de cabecera de la etiqueta.
	id3TamCabecera = 10
	// id3TamMarco son los bytes de cabecera de un marco.
	id3TamMarco = 10
	// id3Version23 e id3Version24 son las versiones que sabemos leer.
	id3Version23 = 3
	id3Version24 = 4
)

// docJSON es el JSON de capítulos de Podcasting 2.0.
type docJSON struct {
	Chapters []capJSON `json:"chapters"`
}

// capJSON es un capítulo del JSON; nunca lleva `toc` en los feeds reales, pero
// aparece en la especificación.
type capJSON struct {
	StartTime float64 `json:"startTime"`
	Title     string  `json:"title"`
	Img       string  `json:"img"`
	URL       string  `json:"url"`
	TOC       *bool   `json:"toc"`
}

// LeerJSON analiza el JSON de capítulos, descarta los `toc:false` y los ordena
// por tiempo.
func LeerJSON(r io.Reader) ([]Capitulo, error) {
	datos, err := io.ReadAll(io.LimitReader(r, topeJSON+1))
	if err != nil {
		return nil, fmt.Errorf("No se pudo leer el JSON de capítulos: %s", err)
	}
	if len(datos) > topeJSON {
		return nil, fmt.Errorf("El JSON de capítulos pasa de %d MB", topeJSON>>20)
	}
	var doc docJSON
	if err := json.Unmarshal(datos, &doc); err != nil {
		return nil, fmt.Errorf("El JSON de capítulos no es válido: %s", err)
	}
	capitulos := make([]Capitulo, 0, len(doc.Chapters))
	for _, c := range doc.Chapters {
		if c.TOC != nil && !*c.TOC {
			continue
		}
		capitulos = append(capitulos, Capitulo{
			T:      c.StartTime,
			Titulo: strings.TrimSpace(c.Title),
			Imagen: strings.TrimSpace(c.Img),
			URL:    strings.TrimSpace(c.URL),
		})
	}
	ordenar(capitulos)
	return capitulos, nil
}

// LeerID3 lee los marcos `CHAP` de la etiqueta ID3v2 que empieza en el offset 0.
// `tam` es el tamaño total del audio, para no pedir más bytes de los que hay.
// Sin etiqueta ID3 (o sin CAP) devuelve una lista vacía, no error.
func LeerID3(r io.ReaderAt, tam int64) ([]Capitulo, error) {
	if tam < id3TamCabecera {
		return []Capitulo{}, nil
	}
	cabecera := make([]byte, id3TamCabecera)
	if _, err := r.ReadAt(cabecera, 0); err != nil {
		return nil, fmt.Errorf("No se pudo leer la cabecera ID3: %s", err)
	}
	if string(cabecera[:3]) != id3Cabecera {
		return []Capitulo{}, nil
	}
	version := cabecera[3]
	if version != id3Version23 && version != id3Version24 {
		return []Capitulo{}, nil
	}

	tamano := tamanoSyncsafe(cabecera[6:10])
	if tamano <= 0 {
		return []Capitulo{}, nil
	}
	if tamano > topeEtiqueta {
		return nil, fmt.Errorf("La etiqueta ID3 pasa de %d MB", topeEtiqueta>>20)
	}
	total := int64(id3TamCabecera + tamano)
	if total > tam {
		total = tam
	}
	etiqueta := make([]byte, total)
	if _, err := r.ReadAt(etiqueta, 0); err != nil && err != io.EOF {
		return nil, fmt.Errorf("No se pudo leer la etiqueta ID3: %s", err)
	}

	capitulos := []Capitulo{}
	fin := len(etiqueta)
	pos := id3TamCabecera
	for pos+id3TamMarco <= fin {
		id := string(etiqueta[pos : pos+4])
		if id == "\x00\x00\x00\x00" {
			break
		}
		tamMarco := tamanoDeMarco(version, etiqueta[pos+4:pos+8])
		cuerpo := pos + id3TamMarco
		finCuerpo := cuerpo + tamMarco
		if finCuerpo > fin {
			finCuerpo = fin
		}
		if id == "CHAP" {
			if capitulo, ok := leerCHAP(etiqueta[cuerpo:finCuerpo], version); ok {
				capitulos = append(capitulos, capitulo)
			}
		}
		siguiente := cuerpo + tamMarco
		if siguiente <= pos {
			break
		}
		pos = siguiente
	}
	ordenar(capitulos)
	return capitulos, nil
}

// leerCHAP extrae un capítulo del cuerpo de un marco CHAP: el id (que
// ignoramos), el tiempo de inicio en milisegundos y, si está, el título TIT2 de
// los subframas. El marco es id + 4×uint32 (inicio, fin, offset inicio, offset
// fin); los subframas empiezan siempre 16 bytes después, valgan lo que valgan
// los offsets.
func leerCHAP(cuerpo []byte, version byte) (Capitulo, bool) {
	const cabeceraCHAP = 16
	i := 0
	for i < len(cuerpo) && cuerpo[i] != 0 {
		i++
	}
	if i >= len(cuerpo) {
		return Capitulo{}, false
	}
	i++ // el NUL del element ID
	if i+4 > len(cuerpo) {
		return Capitulo{}, false
	}
	inicio := binary.BigEndian.Uint32(cuerpo[i : i+4])

	var subframas []byte
	if i+cabeceraCHAP <= len(cuerpo) {
		subframas = cuerpo[i+cabeceraCHAP:]
	}
	return Capitulo{
		T:      float64(inicio) / 1000,
		Titulo: textoDeSubframa(subframas, version),
	}, true
}

// textoDeSubframa busca el primer subframa con ese id y devuelve su texto.
func textoDeSubframa(datos []byte, version byte) string {
	pos := 0
	for pos+id3TamMarco <= len(datos) {
		id := string(datos[pos : pos+4])
		if id == "\x00\x00\x00\x00" {
			return ""
		}
		tam := tamanoDeMarco(version, datos[pos+4:pos+8])
		cuerpo := pos + id3TamMarco
		fin := cuerpo + tam
		if fin > len(datos) {
			fin = len(datos)
		}
		if id == "TIT2" {
			return textoMarco(datos[cuerpo:fin])
		}
		siguiente := cuerpo + tam
		if siguiente <= pos {
			return ""
		}
		pos = siguiente
	}
	return ""
}

// tamanoDeMarco lee el tamaño de un marco: syncsafe en ID3v2.4, normal en
// v2.3.
func tamanoDeMarco(version byte, b []byte) int {
	if version == id3Version24 {
		return tamanoSyncsafe(b)
	}
	return tamanoNormal(b)
}

// tamanoSyncsafe lee un entero de 4 bytes con 7 bits útiles por byte.
func tamanoSyncsafe(b []byte) int {
	return int(b[0]&0x7F)<<21 | int(b[1]&0x7F)<<14 | int(b[2]&0x7F)<<7 | int(b[3]&0x7F)
}

// tamanoNormal lee un entero de 4 bytes con 8 bits útiles por byte.
func tamanoNormal(b []byte) int {
	return int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
}

// textoMarco descodifica el cuerpo de un marco de texto: el primer byte es la
// codificación y el resto, el texto.
func textoMarco(cuerpo []byte) string {
	if len(cuerpo) == 0 {
		return ""
	}
	datos := cuerpo[1:]
	var texto string
	switch cuerpo[0] {
	case 0:
		runas := make([]rune, len(datos))
		for i, b := range datos {
			runas[i] = rune(b)
		}
		texto = string(runas)
	case 1:
		sinBOM, orden := conBOM(datos)
		texto = utf16AString(sinBOM, orden)
	case 2:
		texto = utf16AString(datos, binary.BigEndian)
	case 3:
		texto = string(datos)
	default:
		return ""
	}
	if i := strings.IndexByte(texto, 0); i >= 0 {
		texto = texto[:i]
	}
	return strings.TrimSpace(texto)
}

// conBOM elige el orden de bytes por el BOM y lo quita.
func conBOM(datos []byte) ([]byte, binary.ByteOrder) {
	if len(datos) >= 2 {
		switch {
		case datos[0] == 0xFF && datos[1] == 0xFE:
			return datos[2:], binary.LittleEndian
		case datos[0] == 0xFE && datos[1] == 0xFF:
			return datos[2:], binary.BigEndian
		}
	}
	return datos, binary.BigEndian
}

// utf16AString convierte unidades de 16 bits a una cadena, emparejando
// subrogados.
func utf16AString(datos []byte, orden binary.ByteOrder) string {
	unidades := make([]uint16, len(datos)/2)
	for i := range unidades {
		unidades[i] = orden.Uint16(datos[i*2:])
	}
	return string(utf16.Decode(unidades))
}

// ordenar deja los capítulos de más antiguo a más nuevo, conservando el orden
// de los que empatan.
func ordenar(capitulos []Capitulo) {
	sort.SliceStable(capitulos, func(i, j int) bool { return capitulos[i].T < capitulos[j].T })
}
