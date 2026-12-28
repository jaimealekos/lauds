// El año de la carpeta, para la música que Plex no identificó.
//
// El año sale del nombre de la carpeta que contiene el fichero, y solo de ahí:
// ni del nombre del fichero (una pista suelta puede llevar otro año) ni de
// carpetas de más arriba («2019 rips» no dice nada del álbum). Primero se
// prueba la forma «Artista - AAAA - Álbum», que resuelve los nombres con dos
// años; un año suelto solo vale si es el único, y ante la duda, 0. Es
// anioDeRuta de server/anio.js con el año en curso como parámetro.
package modelo

import (
	"regexp"
	"strconv"

	"lauds/modules/lauds/servidor/js"
)

var (
	// separadores parte la ruta por barras, como split de JavaScript: cadenas
	// vacías incluidas.
	separadores = regexp.MustCompile(`[\\/]+`)
	// anioEnMedio es la forma de la casa, «Artista - AAAA - Álbum», con los
	// espacios de JavaScript alrededor de los guiones.
	anioEnMedio = regexp.MustCompile(js.ClaseEspacio + `+-` + js.ClaseEspacio +
		`+((?:19|20)[0-9]{2})` + js.ClaseEspacio + `+-` + js.ClaseEspacio + `+`)
)

// AnioDeRuta es anioDeRuta de anio.js: el año del nombre de la carpeta que
// contiene el fichero, o 0 si no se puede saber o pasa de anioActual + 1.
func AnioDeRuta(ruta string, anioActual int) int {
	if ruta == "" {
		return 0
	}
	partes := separadores.Split(ruta, -1)
	// El último segmento es el nombre del fichero, no la carpeta.
	partes = partes[:len(partes)-1]
	carpeta := ""
	if len(partes) > 0 {
		carpeta = partes[len(partes)-1]
	}

	var anio int
	if m := anioEnMedio.FindStringSubmatch(carpeta); m != nil {
		anio, _ = strconv.Atoi(m[1])
	} else {
		// Un año suelto solo vale si es el único: con dos, cuál es el del disco
		// es una adivinanza.
		var unico int
		cuantos := 0
		for i := 0; i+4 <= len(carpeta); i++ {
			if !esAnioSuelto(carpeta, i) {
				continue
			}
			cuantos++
			unico, _ = strconv.Atoi(carpeta[i : i+4])
		}
		if cuantos != 1 {
			return 0
		}
		anio = unico
	}
	// El suelo de 1900 ya lo fija el patrón; aquí solo queda el tope por
	// arriba, porque un número por delante del año que viene casi nunca es un
	// año de música.
	if anio > anioActual+1 {
		return 0
	}
	return anio
}

// esAnioSuelto dice si en la posición i de carpeta empieza un año de cuatro
// cifras que empieza por 19 o 20 y no lleva otra cifra pegada delante ni
// detrás. El regexp de Go no tiene (?<! ni (?!, así que se comprueba a mano.
func esAnioSuelto(carpeta string, i int) bool {
	if !(carpeta[i] == '1' && carpeta[i+1] == '9' || carpeta[i] == '2' && carpeta[i+1] == '0') {
		return false
	}
	if !esCifra(carpeta[i+2]) || !esCifra(carpeta[i+3]) {
		return false
	}
	if i > 0 && esCifra(carpeta[i-1]) {
		return false
	}
	if i+4 < len(carpeta) && esCifra(carpeta[i+4]) {
		return false
	}
	return true
}

// esCifra es la clase [0-9] de JavaScript sin la bandera u: solo las cifras
// árabes cuentan.
func esCifra(c byte) bool {
	return c >= '0' && c <= '9'
}
