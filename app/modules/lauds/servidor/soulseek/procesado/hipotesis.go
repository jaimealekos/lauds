package procesado

import (
	"context"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// Hipotesis es una pareja (artista, disco) candidata a casar con MusicBrainz.
type Hipotesis struct {
	Artista string
	Disco   string
}

// MaxConsultaPortada es el máximo de consultas a MusicBrainz que se hacen por
// trabajo al buscar su portada (T39).
const MaxConsultaPortada = 4

// carpetasFormato son subcarpetas que no son el disco: formato, calidad o
// escaneos.
var carpetasFormato = map[string]bool{
	"flac": true, "mp3": true, "ape": true, "alac": true, "wv": true,
	"lossless": true, "320": true, "24bit": true, "16bit": true,
	"scans": true, "scan": true, "artwork": true,
}

// raicesRuta son carpetas raíz de una biblioteca que no son ni artista ni disco.
var raicesRuta = map[string]bool{"music": true, "música": true, "musica": true}

// esCarpetaTecnica dice si el nombre de una carpeta no es el disco: una carpeta
// de disco (CD1, Disc 2, «d3») o un nombre de formato, calidad o escaneo.
func esCarpetaTecnica(nombre string) bool {
	n := strings.TrimSpace(nombre)
	if n == "" {
		return true
	}
	if puntuacion.EsCarpetaDeDisco(n) {
		return true
	}
	return carpetasFormato[strings.ToLower(strings.TrimRight(n, "."))]
}

// tramosDeRuta parte una ruta de red en sus carpetas, sin el usuario «@@» ni
// los tramos vacíos.
func tramosDeRuta(ruta string) []string {
	crudo := strings.FieldsFunc(ruta, func(r rune) bool { return r == '\\' || r == '/' })
	tramos := make([]string, 0, len(crudo))
	for _, t := range crudo {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		tramos = append(tramos, t)
	}
	if len(tramos) > 0 && strings.HasPrefix(tramos[0], "@@") {
		tramos = tramos[1:]
	}
	return tramos
}

// HipotesisDeRuta genera, por orden de fiabilidad, las parejas (artista, disco)
// que se pueden deducir de la ruta de red entera. La última carpeta no técnica
// es el disco; se prueba sola y con cada nivel de arriba como artista, saltando
// las raíces de la biblioteca. No repite parejas (T39).
func HipotesisDeRuta(ruta string) []Hipotesis {
	tramos := tramosDeRuta(ruta)
	for len(tramos) > 0 && esCarpetaTecnica(tramos[len(tramos)-1]) {
		tramos = tramos[:len(tramos)-1]
	}
	if len(tramos) == 0 {
		return nil
	}
	ultima := tramos[len(tramos)-1]
	disco := discoDeCarpeta(ultima)
	if disco == "" {
		return nil
	}
	var hipotesis []Hipotesis
	// La última carpeta sola: puede traer artista y disco («Artista - Disco»).
	d := analizarNombreCarpeta(ultima)
	artista := d.artista
	if esAnio(artista) {
		artista = ""
	}
	hipotesis = anadirHipotesis(hipotesis, Hipotesis{Artista: artista, Disco: disco})
	// La de arriba (y las de más arriba) como artista y la última como disco
	// («Artista/Año - Disco», «Música/Género/Artista/Disco»).
	for i := len(tramos) - 2; i >= 0; i-- {
		if raicesRuta[strings.ToLower(tramos[i])] {
			continue
		}
		hipotesis = anadirHipotesis(hipotesis, Hipotesis{Artista: artistaDeCarpeta(tramos[i]), Disco: disco})
	}
	return hipotesis
}

// AlbumDeRuta devuelve el disco de una ruta de red: el nombre del último nivel
// que no es una subcarpeta técnica, sin el año ni los grupos técnicos.
func AlbumDeRuta(ruta string) string {
	tramos := tramosDeRuta(ruta)
	for len(tramos) > 0 && esCarpetaTecnica(tramos[len(tramos)-1]) {
		tramos = tramos[:len(tramos)-1]
	}
	if len(tramos) == 0 {
		return ""
	}
	return discoDeCarpeta(tramos[len(tramos)-1])
}

// PortadaDeRuta busca la portada fiable de una ruta de red: genera sus
// hipótesis, les añade las de respaldo (por ejemplo el usuario de Soulseek) y
// prueba con PortadaFiable hasta la primera que case, como mucho
// MaxConsultaPortada consultas.
func PortadaDeRuta(ctx context.Context, o Opciones, ruta string, pistas int, respaldo ...Hipotesis) (string, bool) {
	candidatas := append(HipotesisDeRuta(ruta), respaldo...)
	vistas := map[string]bool{}
	consultas := 0
	for _, h := range candidatas {
		h.Artista, h.Disco = strings.TrimSpace(h.Artista), strings.TrimSpace(h.Disco)
		if h.Artista == "" || h.Disco == "" {
			continue
		}
		clave := strings.ToLower(h.Artista) + "\x00" + strings.ToLower(h.Disco)
		if vistas[clave] {
			continue
		}
		vistas[clave] = true
		if consultas >= MaxConsultaPortada {
			break
		}
		consultas++
		if rgmbid, ok := PortadaFiable(ctx, o, h.Artista, h.Disco, pistas); ok {
			return rgmbid, true
		}
	}
	return "", false
}

// discoDeCarpeta es el disco que dice el nombre de una carpeta.
func discoDeCarpeta(nombre string) string {
	return analizarNombreCarpeta(nombre).disco
}

// artistaDeCarpeta es el artista que dice el nombre de una carpeta; si no lo
// dice, se toma el nombre entero.
func artistaDeCarpeta(nombre string) string {
	if d := analizarNombreCarpeta(nombre); d.artista != "" && !esAnio(d.artista) {
		return d.artista
	}
	return strings.TrimSpace(nombre)
}

// esAnio dice si un texto es un año de cuatro cifras plausible.
func esAnio(texto string) bool {
	if len(texto) != 4 {
		return false
	}
	n, err := strconv.Atoi(texto)
	return err == nil && n >= 1900 && n <= 2099
}

// anadirHipotesis añade una pareja si tiene disco y no está ya (sin distinguir
// mayúsculas).
func anadirHipotesis(lista []Hipotesis, h Hipotesis) []Hipotesis {
	h.Artista, h.Disco = strings.TrimSpace(h.Artista), strings.TrimSpace(h.Disco)
	if h.Disco == "" {
		return lista
	}
	clave := strings.ToLower(h.Artista) + "\x00" + strings.ToLower(h.Disco)
	for _, x := range lista {
		if strings.ToLower(x.Artista)+"\x00"+strings.ToLower(x.Disco) == clave {
			return lista
		}
	}
	return append(lista, h)
}
