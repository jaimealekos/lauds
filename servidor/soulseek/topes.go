// Topes configurables de lo que se acepta de una fuente de Soulseek. Se leen
// del entorno al crear las rutas; sin variable (o con un valor no válido, que
// se avisa en el registro) rigen los valores por defecto de trabajos y descargas.
package soulseek

import (
	"log"
	"os"
	"strconv"
)

const (
	// envMaxFicheroMiB es el tope por fichero, en MiB. Por defecto, 32 GiB
	// (descargas.MaxTamanoFicheroPorDefecto).
	envMaxFicheroMiB = "GB_SOULSEEK_MAX_FICHERO_MIB"
	// envMaxFicherosCarpeta es el tope de ficheros por carpeta. Por defecto,
	// 10 000 (trabajos.MaxFicherosCarpeta).
	envMaxFicherosCarpeta = "GB_SOULSEEK_MAX_FICHEROS_CARPETA"

	bytesPorMiB = 1 << 20
)

// topesDeEntorno lee los topes; 0 significa el valor por defecto del gestor.
func topesDeEntorno() (maxTamanoFichero int64, maxFicherosCarpeta int) {
	return int64(enteroDeEntorno(envMaxFicheroMiB)) * bytesPorMiB, enteroDeEntorno(envMaxFicherosCarpeta)
}

// enteroDeEntorno lee un entero positivo de 31 bits; ausente o no válido da 0.
func enteroDeEntorno(nombre string) int {
	valor := os.Getenv(nombre)
	if valor == "" {
		return 0
	}
	n, err := strconv.ParseInt(valor, 10, 32)
	if err != nil || n <= 0 {
		log.Printf("[soulseek] %s=%q no es un entero positivo: se usa el valor por defecto", nombre, valor)
		return 0
	}
	return int(n)
}
