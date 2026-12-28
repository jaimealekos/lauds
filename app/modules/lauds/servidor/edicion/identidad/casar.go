// Casar las pistas de la foto con las que Plex tiene ahora: por ruta esperada
// (RutaNueva), buscando candidatas entre las pistas de los discos viejos y las
// de los discos recién añadidos a la sección. Todo es puro salvo las lecturas a
// Plex.
package identidad

import (
	"context"
	"log"
	"path/filepath"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/plex"
)

// RutaNueva (pura, exportada para probarla): aplica el mapa por componentes.
// Para cada par del mapa, si el fichero es la ruta vieja o está bajo ella,
// sustituye ese prefijo; la entrada más larga gana. Sin coincidencia devuelve
// ("", false).
func RutaNueva(fichero string, mapa map[string]string) (string, bool) {
	mejorVieja := ""
	mejorNueva := ""
	for vieja, nueva := range mapa {
		if !dentroDeRuta(vieja, fichero) {
			continue
		}
		if len(vieja) > len(mejorVieja) || (len(vieja) == len(mejorVieja) && vieja < mejorVieja) {
			mejorVieja = vieja
			mejorNueva = nueva
		}
	}
	if mejorVieja == "" {
		return "", false
	}
	return mejorNueva + fichero[len(mejorVieja):], true
}

// dentroDeRuta compara por componentes: true si `objetivo` está dentro de
// `base` o es `base`. `/x/MUSICA-FLACX` no cae dentro de `/x/MUSICA-FLAC`.
func dentroDeRuta(base, objetivo string) bool {
	rel, err := filepath.Rel(base, objetivo)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// pistaCasar es una pista vieja casada con su nueva.
type pistaCasar struct {
	Vieja           FotoPista
	Nueva           plexed.Pista
	ClaveDiscoNueva int64
}

// cambio dice si Plex dio a la pista una clave nueva.
func (p pistaCasar) cambio() bool { return p.Vieja.Clave != p.Nueva.Clave }

// resultadoCasar es lo que sale de casar.
type resultadoCasar struct {
	Pistas   []pistaCasar
	SinCasar []string
	// Discos mapea clave de disco viejo a la nueva más frecuente entre sus
	// pistas casadas; solo incluye los que cambiaron.
	Discos map[int64]int64
	// FalloLectura: no se pudo leer un disco que Plex aún tiene, así que SinCasar
	// puede dar por perdido lo que solo no se pudo leer.
	FalloLectura error
}

// candidata es una pista de Plex con el disco al que pertenece.
type candidata struct {
	pista plexed.Pista
	disco int64
}

// casar casa cada pista de la foto con la ruta nueva esperada. Candidatas: las
// pistas de cada disco viejo y las de los discos de la sección añadidos O
// cambiados desde la foto (`addedAt` y `updatedAt`: Plex recrea un disco
// conservando el `addedAt` original pero con un `updatedAt` nuevo). Como
// último recurso, el disco se busca por la carpeta nueva que dice el mapa. Un
// fallo leyendo un disco viejo (ya no existe) se registra y se sigue: si Plex
// perdió las claves, están en los discos recientes.
func (i *Identidad) casar(ctx context.Context, srv plex.Servidor, foto Foto, mapa map[string]string) (resultadoCasar, error) {
	res := resultadoCasar{Pistas: []pistaCasar{}, SinCasar: []string{}, Discos: map[int64]int64{}}
	porRuta := map[string]candidata{}
	leidos := map[int64]bool{}

	leerDisco := func(clave int64) {
		if leidos[clave] {
			return
		}
		leidos[clave] = true
		pistas, err := i.Plex.PistasDeDisco(ctx, srv, clave)
		if err != nil {
			log.Printf("[edicion] identidad: disco %d no legible: %v", clave, err)
			if !esNoEncontrado(err) && (res.FalloLectura == nil || plexNoResponde(err)) {
				res.FalloLectura = err
			}
			return
		}
		for _, p := range pistas {
			if p.Fichero != "" {
				porRuta[p.Fichero] = candidata{pista: p, disco: clave}
			}
		}
	}

	for _, d := range foto.Discos {
		leerDisco(d.Clave)
	}
	recientes, err := i.discosRecientes(ctx, srv, foto.Seccion, foto.Hora-margenReciente)
	if err != nil {
		return res, err
	}
	for _, clave := range recientes {
		leerDisco(clave)
	}
	actualizados, err := i.discosActualizados(ctx, srv, foto.Seccion, foto.Hora-margenReciente)
	if err != nil {
		return res, err
	}
	for _, clave := range actualizados {
		leerDisco(clave)
	}

	res.Pistas, res.SinCasar = casarPistas(foto.Pistas, porRuta, mapa)

	// Último recurso: Plex puede dar al disco una clave nueva sin tocar ni
	// `addedAt` ni `updatedAt`; el mapa sí conoce su carpeta nueva.
	if len(res.SinCasar) > 0 {
		for _, nueva := range carpetasNuevas(mapa) {
			clave, esta, err := i.Plex.DiscoPorCarpeta(ctx, srv, foto.Seccion, nueva)
			if err != nil {
				return res, err
			}
			if esta {
				leerDisco(clave)
			}
		}
		res.Pistas, res.SinCasar = casarPistas(foto.Pistas, porRuta, mapa)
	}

	for _, d := range foto.Discos {
		cuenta := map[int64]int{}
		orden := []int64{}
		for _, pc := range res.Pistas {
			if pc.Vieja.ClaveDisco != d.Clave {
				continue
			}
			if _, visto := cuenta[pc.ClaveDiscoNueva]; !visto {
				orden = append(orden, pc.ClaveDiscoNueva)
			}
			cuenta[pc.ClaveDiscoNueva]++
		}
		mejor, mejorN := int64(0), 0
		for _, clave := range orden {
			if cuenta[clave] > mejorN {
				mejor, mejorN = clave, cuenta[clave]
			}
		}
		if mejor != 0 && mejor != d.Clave {
			res.Discos[d.Clave] = mejor
		}
	}
	return res, nil
}

// casarPistas casa cada pista de la foto con la candidata de su ruta nueva
// esperada (pura salvo RutaNueva); devuelve las casadas y las que no están.
func casarPistas(pistas []FotoPista, porRuta map[string]candidata, mapa map[string]string) ([]pistaCasar, []string) {
	casadas := []pistaCasar{}
	sinCasar := []string{}
	for _, vieja := range pistas {
		esperada, ok := RutaNueva(vieja.Fichero, mapa)
		if !ok {
			esperada = vieja.Fichero
		}
		c, ok := porRuta[esperada]
		if !ok {
			sinCasar = append(sinCasar, esperada)
			continue
		}
		casadas = append(casadas, pistaCasar{Vieja: vieja, Nueva: c.pista, ClaveDiscoNueva: c.disco})
	}
	return casadas, sinCasar
}

// carpetasNuevas devuelve, sin repetir y ordenadas, las carpetas de destino de
// un mapa vieja → nueva.
func carpetasNuevas(mapa map[string]string) []string {
	vistas := map[string]bool{}
	salida := make([]string, 0, len(mapa))
	for _, nueva := range mapa {
		if nueva == "" || vistas[nueva] {
			continue
		}
		vistas[nueva] = true
		salida = append(salida, nueva)
	}
	sort.Strings(salida)
	return salida
}
