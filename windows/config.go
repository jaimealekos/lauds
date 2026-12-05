// Configuración del .exe.
//
// El ejecutable se instala junto a un lauds.ini editable, para que cambiar la
// URL de la web o el tamaño de la ventana no obligue a recompilar. La URL no
// tiene valor por defecto: cada instalación apunta a su servidor, y sin ella
// abrirVentana explica cómo poner la clave «url». Si el fichero falta, el resto
// queda en sus valores por defecto; si una línea está mal, se avisa con su número
// en vez de abrir una ventana a medias, porque un fallo silencioso aquí es un
// usuario mirando una pantalla en blanco sin saber por qué.
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Configuracion son los valores con los que se abre la ventana.
type Configuracion struct {
	URL   string
	Ancho int
	Alto  int
	// Puerto es el del servidor local, que solo se usa cuando URL está vacía.
	Puerto int
	// BasePlex y Sqlite solo se usan en modo local: la base de Plex y el
	// ejecutable de sqlite3 de esta máquina. Vacíos significan que no hay base
	// o que se busque sqlite3 en el PATH.
	BasePlex string
	Sqlite   string
	// DatosWebView es la carpeta de datos de WebView2. En modo local cuelga de
	// %LOCALAPPDATA%\lauds\webview2; en modo remoto queda vacía para no cambiar
	// la que ya usa quien tiene «url» en lauds.ini.
	DatosWebView string
}

// Valores por defecto y mínimo de la ventana, con nombre para que no queden
// sueltos por el código. El puerto local se acota con estos dos.
const (
	anchoPorDefecto = 1280
	altoPorDefecto  = 860
	ventanaMinima   = 200
	puertoMinimo    = 1
	puertoMaximo    = 65535
)

// PorDefecto devuelve la configuración de partida cuando no hay fichero que la
// cambie. Su URL está vacía: sin clave «url», la carcasa arranca el servidor
// local en Puerto.
func PorDefecto() Configuracion {
	return Configuracion{
		Ancho:  anchoPorDefecto,
		Alto:   altoPorDefecto,
		Puerto: puertoLocalPorDefecto,
	}
}

// Analizar parte de PorDefecto y aplica encima las claves del texto. Las líneas
// vacías y las que empiezan por # se ignoran; los espacios de alrededor se
// recortan y las claves no distinguen mayúsculas de minúsculas. Devuelve error
// en la primera línea que no encaje, con su número, para poder ir a corregirla.
func Analizar(texto string) (Configuracion, error) {
	// El Bloc de notas guarda en UTF-8 con BOM: sin quitarlo, la primera clave
	// llegaría como «\uFEFFurl» y se rechazaría como desconocida. Solo se
	// recorta al principio del texto, que es donde el BOM significa algo.
	texto = strings.TrimPrefix(texto, "\uFEFF")
	cfg := PorDefecto()
	// El puerto solo tiene sentido en modo local: con «url» la configuración es
	// remota y un valor inválido no debe impedir abrir la ventana. Por eso se
	// apunta y se valida al final, cuando ya se sabe si hay URL.
	puertoNumero := 0
	puertoValor := ""
	puertoVisto := false
	for i, cruda := range strings.Split(texto, "\n") {
		numero := i + 1
		linea := strings.TrimSpace(cruda)
		if linea == "" || strings.HasPrefix(linea, "#") {
			continue
		}
		// SplitN con 2 para que un valor pueda contener «=», como una URL con
		// query. El primer «=» es el separador; el resto es cosa del valor.
		partes := strings.SplitN(linea, "=", 2)
		if len(partes) != 2 {
			return Configuracion{}, fmt.Errorf("línea %d: el formato es «clave = valor» y falta el «=»", numero)
		}
		clave := strings.ToLower(strings.TrimSpace(partes[0]))
		valor := strings.TrimSpace(partes[1])
		var err error
		switch clave {
		case "url":
			cfg.URL = valor
		case "ancho":
			cfg.Ancho, err = analizarEntero(numero, clave, valor, ventanaMinima, 0)
		case "alto":
			cfg.Alto, err = analizarEntero(numero, clave, valor, ventanaMinima, 0)
		case "puerto":
			puertoNumero = numero
			puertoValor = valor
			puertoVisto = true
		case "baseplex":
			cfg.BasePlex = valor
		case "sqlite":
			cfg.Sqlite = valor
		case "arranque":
			// Compatibilidad con lauds.ini viejos: el arranque con Windows ya lo
			// decide la opción de la web, y esta línea se ignora para que no
			// impida abrir.
		default:
			return Configuracion{}, fmt.Errorf("línea %d: clave desconocida «%s»; las claves válidas son url, ancho, alto, puerto, baseplex y sqlite", numero, clave)
		}
		if err != nil {
			return Configuracion{}, err
		}
	}
	if cfg.URL == "" && puertoVisto {
		puerto, err := analizarEntero(puertoNumero, "puerto", puertoValor, puertoMinimo, puertoMaximo)
		if err != nil {
			return Configuracion{}, err
		}
		cfg.Puerto = puerto
	}
	return cfg, nil
}

// Leer lee el fichero de la ruta y lo pasa por Analizar. Que no exista no es un
// fallo: significa que no hay nada que sobrescribir.
func Leer(ruta string) (Configuracion, error) {
	datos, err := os.ReadFile(ruta)
	if errors.Is(err, os.ErrNotExist) {
		return PorDefecto(), nil
	}
	if err != nil {
		return Configuracion{}, fmt.Errorf("no se pudo leer la configuración «%s»: %w", ruta, err)
	}
	return Analizar(string(datos))
}

// analizarEntero valida un número entero dentro de [minimo, maximo]. Con
// maximo 0 no hay tope: es el caso de ancho y alto, donde solo importa que no
// bajen del mínimo de la ventana. El puerto local sí lleva tope, y su error
// dice el rango completo para que se pueda corregir de un vistazo.
func analizarEntero(numero int, clave, valor string, minimo, maximo int) (int, error) {
	n, err := strconv.Atoi(valor)
	if maximo > 0 {
		if err != nil || n < minimo || n > maximo {
			return 0, fmt.Errorf("línea %d: «%s» debe ser un entero de %d a %d y llegó «%s»", numero, clave, minimo, maximo, valor)
		}
		return n, nil
	}
	if err != nil {
		return 0, fmt.Errorf("línea %d: «%s» debe ser un número entero de al menos %d, y llegó «%s»", numero, clave, minimo, valor)
	}
	if n < minimo {
		return 0, fmt.Errorf("línea %d: «%s» no puede ser menor que %d, y llegó %d", numero, clave, minimo, n)
	}
	return n, nil
}
