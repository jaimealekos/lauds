package servidor

import (
	"fmt"
	"path/filepath"

	"lauds/modules/lauds/servidor/js"
)

// Valores por defecto de la configuración, los de server.js 35-38 y 47-48.
const (
	puertoPorDefecto         = "32500"     // GB_PORT, en texto: pasa por parseInt
	hostPorDefecto           = "127.0.0.1" // GB_HOST; la unidad del NAS fija 0.0.0.0
	carpetaDatosPorDefecto   = "data"      // GB_DATA_DIR, junto al ejecutable
	carpetaPublicaPorDefecto = "public"    // GB_PUBLIC_DIR, junto al ejecutable
	// puertoMinimo y puertoMaximo acotan GB_PORT.
	puertoMinimo = 1
	puertoMaximo = 65535
)

// Configuracion es lo que el servidor lee del entorno al arrancar.
type Configuracion struct {
	Puerto         int    // GB_PORT
	Host           string // GB_HOST
	CarpetaDatos   string // GB_DATA_DIR
	CarpetaPublica string // GB_PUBLIC_DIR
	BasePlex       string // GB_PLEX_DB: base de Plex para las fechas de alta; "" = sin ella
	Sqlite         string // GB_SQLITE: ejecutable de sqlite3; "" = el del PATH
	LetrasFuera    bool   // GB_LETRAS_FUERA distinta de "0": se consulta LRCLIB
	// LaudstatsZona es GB_LAUDSTATS_TZ: la zona horaria en la que laudstats
	// agrupa días, meses y años. Vacía (lo normal) es la del sistema, que en
	// el NAS es Europe/Madrid.
	LaudstatsZona string
	// LaudstatsSync es GB_LAUDSTATS_SYNC distinta de "0": arranca el bucle de
	// sincronización de laudstats con Plex. Puesta a "0", laudstats solo se
	// pone al día con POST /api/laudstats/sync.
	LaudstatsSync bool
	// URLPruebaPuerto es GB_SOULSEEK_PRUEBA_PUERTO: el servicio externo que
	// comprueba si el puerto de Soulseek está abierto desde Internet. Vacía
	// (lo normal) usa el de los autores de Soulseek.
	URLPruebaPuerto string
	// CookieSegura es GB_COOKIE_SEGURA == "1": añade «; Secure» a la cookie.
	// Solo con HTTPS en todos los clientes.
	CookieSegura bool
	// RadioLocalRed es GB_RADIO_RED_LOCAL == "1": deja sintonizar emisoras en
	// la red local. Apagada por defecto.
	RadioLocalRed bool
	// SoulseekMaxFileMiB es GB_SOULSEEK_MAX_FICHERO_MIB: tope por fichero de
	// las descargas, en MiB. 0 usa el valor por defecto.
	SoulseekMaxFileMiB int
	// SoulseekMaxFilesFolder es GB_SOULSEEK_MAX_FICHEROS_CARPETA: tope de
	// ficheros por carpeta. 0 usa el valor por defecto.
	SoulseekMaxFilesFolder int
	// ModoLocal es el .exe público: el servidor vive en el proceso de la
	// carcasa, la entrada es solo por PIN y las capacidades dependen de lo que
	// haya en esta máquina. Lo pone ArrancarLocal; LeerConfiguracion no lo toca.
	ModoLocal bool
}

// LeerConfiguracion lee la configuración con getenv, que en producción es
// os.Getenv. Una variable vacía cuenta como no puesta, como el || de
// server.js. carpetaEjecutable es la carpeta del ejecutable: ahí van data y
// public cuando GB_DATA_DIR o GB_PUBLIC_DIR no están. No toca el disco. Solo
// falla si GB_PORT no da un puerto.
func LeerConfiguracion(getenv func(string) string, carpetaEjecutable string) (Configuracion, error) {
	puerto, err := leerPuerto(getenv, "GB_PORT", puertoPorDefecto)
	if err != nil {
		return Configuracion{}, err
	}
	return Configuracion{
		Puerto:          puerto,
		Host:            oPorDefecto(getenv("GB_HOST"), hostPorDefecto),
		CarpetaDatos:    oPorDefecto(getenv("GB_DATA_DIR"), filepath.Join(carpetaEjecutable, carpetaDatosPorDefecto)),
		CarpetaPublica:  oPorDefecto(getenv("GB_PUBLIC_DIR"), filepath.Join(carpetaEjecutable, carpetaPublicaPorDefecto)),
		BasePlex:        getenv("GB_PLEX_DB"),
		Sqlite:          getenv("GB_SQLITE"),
		LetrasFuera:     getenv("GB_LETRAS_FUERA") != "0",
		LaudstatsZona:   getenv("GB_LAUDSTATS_TZ"),
		LaudstatsSync:   getenv("GB_LAUDSTATS_SYNC") != "0",
		URLPruebaPuerto: getenv("GB_SOULSEEK_PRUEBA_PUERTO"),
		CookieSegura:    getenv("GB_COOKIE_SEGURA") == "1",
		RadioLocalRed:   getenv("GB_RADIO_RED_LOCAL") == "1",
	}, nil
}

// avisoBasePlex es la línea de registro que avisa al arrancar sin GB_PLEX_DB, o
// "" si la variable está puesta.
func avisoBasePlex(c Configuracion) string {
	if c.BasePlex != "" {
		return ""
	}
	return "[aviso] GB_PLEX_DB sin poner: las fechas de alta de las playlists y laudstats no tendrán datos de Plex. Ponla con la ruta de com.plexapp.plugins.library.db"
}

// oPorDefecto es el || de JavaScript sobre process.env: devuelve porDefecto si
// valor es vacío y valor si no. No distingue una variable vacía de una que no
// está.
func oPorDefecto(valor, porDefecto string) string {
	if valor == "" {
		return porDefecto
	}
	return valor
}

// leerPuerto recorta el valor de una variable de puerto con el parseInt de
// JavaScript y comprueba que quede dentro de [puertoMinimo, puertoMaximo]. Un
// valor que no da entero o que se sale devuelve el error de configuración.
func leerPuerto(getenv func(string) string, nombre, porDefecto string) (int, error) {
	valor := oPorDefecto(getenv(nombre), porDefecto)
	n, ok := js.Entero(valor)
	if !ok || n < puertoMinimo || n > puertoMaximo {
		return 0, fmt.Errorf("%s no es un puerto válido (entero de %d a %d): %q", nombre, puertoMinimo, puertoMaximo, valor)
	}
	return int(n), nil
}
