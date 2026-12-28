// Estado de la ventana del .exe de lauds.
//
// lauds recuerda al cerrarse el tamaño y la posición de su ventana en
// lauds-estado.ini, un fichero aparte de lauds.ini para no
// reescribir lo que escribió el usuario. Al abrir se recupera solo si la
// geometría sigue teniendo sentido en el escritorio actual: eso es lo que evita
// que la ventana acabe en un monitor que ya no está conectado y el usuario se
// quede sin verla. El fichero vive junto al ejecutable, dentro de su carpeta.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// rectangulo es el RECT de Win32 en los cuatro lados de la ventana.
type rectangulo struct {
	Izquierda int32
	Arriba    int32
	Derecha   int32
	Abajo     int32
}

// EstadoVentana es lo que lauds guarda entre arranques: la geometría de
// la ventana y la apariencia elegida.
type EstadoVentana struct {
	Ancho      int
	Alto       int
	X          int
	Y          int
	Maximizada bool
	// Apariencia es la elegida en la web; vacía si aún no ha dicho nada.
	Apariencia string
}

// AnalizarEstado lee el texto de lauds-estado.ini. Las líneas vacías y
// las que empiezan por # se ignoran; los espacios de alrededor se recortan y
// las claves no distinguen mayúsculas de minúsculas. Devuelve error en la
// primera línea que no encaje, con su número, para poder ir a corregirla.
func AnalizarEstado(texto string) (EstadoVentana, error) {
	// Igual que Analizar: el Bloc de notas guarda en UTF-8 con BOM y sin
	// quitarlo la primera clave llegaría como «\uFEFFancho».
	texto = strings.TrimPrefix(texto, "\uFEFF")
	var estado EstadoVentana
	for i, cruda := range strings.Split(texto, "\n") {
		numero := i + 1
		linea := strings.TrimSpace(cruda)
		if linea == "" || strings.HasPrefix(linea, "#") {
			continue
		}
		partes := strings.SplitN(linea, "=", 2)
		if len(partes) != 2 {
			return EstadoVentana{}, fmt.Errorf("línea %d: el formato es «clave = valor» y falta el «=»", numero)
		}
		clave := strings.ToLower(strings.TrimSpace(partes[0]))
		valor := strings.TrimSpace(partes[1])
		var err error
		switch clave {
		case "ancho":
			estado.Ancho, err = analizarNumeroEstado(numero, clave, valor)
		case "alto":
			estado.Alto, err = analizarNumeroEstado(numero, clave, valor)
		case "x":
			estado.X, err = analizarNumeroEstado(numero, clave, valor)
		case "y":
			estado.Y, err = analizarNumeroEstado(numero, clave, valor)
		case "maximizada":
			estado.Maximizada, err = analizarBooleanoEstado(numero, clave, valor)
		case "apariencia":
			if !aparienciaValida(valor) {
				return EstadoVentana{}, fmt.Errorf("línea %d: «%s» solo admite «sistema», «dia» o «noche», y llegó «%s»", numero, clave, valor)
			}
			estado.Apariencia = valor
		default:
			return EstadoVentana{}, fmt.Errorf("línea %d: clave desconocida «%s»; las claves válidas son ancho, alto, x, y, maximizada y apariencia", numero, clave)
		}
		if err != nil {
			return EstadoVentana{}, err
		}
	}
	return estado, nil
}

// LeerEstado lee el fichero de la ruta y lo pasa por AnalizarEstado. Que no
// exista no es un fallo: significa que no hay geometría guardada que aplicar.
func LeerEstado(ruta string) (EstadoVentana, bool, error) {
	datos, err := os.ReadFile(ruta)
	if errors.Is(err, os.ErrNotExist) {
		return EstadoVentana{}, false, nil
	}
	if err != nil {
		return EstadoVentana{}, false, fmt.Errorf("no se pudo leer el estado de la ventana «%s»: %w; lo escribe lauds al cerrar y se puede borrar para volver al tamaño de lauds.ini", ruta, err)
	}
	estado, err := AnalizarEstado(string(datos))
	if err != nil {
		return EstadoVentana{}, false, fmt.Errorf("el estado de la ventana «%s» no se pudo interpretar: %w; bórralo para que lauds vuelva a abrir con el tamaño de lauds.ini", ruta, err)
	}
	return estado, true, nil
}

// EscribirEstado deja el fichero completo con sus claves y una cabecera
// que explica qué es. La escritura es atómica: primero un temporal en la misma
// carpeta y luego un Rename encima, para que un corte a medias no deje un
// estado corrupto. Los saltos son \r\n porque es un ini de Windows que puede
// abrir el Bloc de notas.
func EscribirEstado(ruta string, e EstadoVentana) error {
	contenido := cabeceraEstado + fmt.Sprintf(
		"ancho = %d\r\nalto = %d\r\nx = %d\r\ny = %d\r\nmaximizada = %s\r\n",
		e.Ancho, e.Alto, e.X, e.Y, siNo(e.Maximizada))
	if e.Apariencia != "" {
		contenido += fmt.Sprintf("apariencia = %s\r\n", e.Apariencia)
	}

	carpeta := filepath.Dir(ruta)
	temporal, err := os.CreateTemp(carpeta, ".lauds-estado-*.tmp")
	if err != nil {
		return fmt.Errorf("no se pudo crear el fichero temporal del estado en «%s»: %w; comprueba que la carpeta del ejecutable tiene permiso de escritura", carpeta, err)
	}
	nombreTemporal := temporal.Name()
	defer os.Remove(nombreTemporal)

	if _, err := temporal.WriteString(contenido); err != nil {
		temporal.Close()
		return fmt.Errorf("no se pudo escribir el estado de la ventana en «%s»: %w; comprueba que la carpeta del ejecutable tiene permiso de escritura", nombreTemporal, err)
	}
	if err := temporal.Close(); err != nil {
		return fmt.Errorf("no se pudo cerrar el fichero temporal del estado «%s»: %w; comprueba que la carpeta del ejecutable tiene permiso de escritura", nombreTemporal, err)
	}
	if err := os.Rename(nombreTemporal, ruta); err != nil {
		return fmt.Errorf("no se pudo guardar el estado de la ventana en «%s»: %w; comprueba que la carpeta del ejecutable tiene permiso de escritura", ruta, err)
	}
	return nil
}

// cabeceraEstado es el comentario con el que arranca el fichero: dice quién lo
// escribe y cómo deshacerse de él sin tocar lauds.ini.
const cabeceraEstado = "# Geometría de la ventana de lauds. Lo escribe lauds al cerrar;\r\n" +
	"# bórralo para que la próxima apertura vuelva al tamaño y la posición de lauds.ini.\r\n"

// EstadoUsable decide si una geometría guardada se puede aplicar en el
// escritorio actual, que puede tener coordenadas negativas. La ventana tiene que
// tener al menos su tamaño mínimo dentro de «virtual»: así no se recupera una
// ventana en un monitor que ya no está conectado.
func EstadoUsable(e EstadoVentana, virtual rectangulo) bool {
	if e.Ancho < anchoMinimo || e.Alto < altoMinimo {
		return false
	}
	solapeAncho := min(e.X+e.Ancho, int(virtual.Derecha)) - max(e.X, int(virtual.Izquierda))
	solapeAlto := min(e.Y+e.Alto, int(virtual.Abajo)) - max(e.Y, int(virtual.Arriba))
	return solapeAncho >= anchoMinimo && solapeAlto >= altoMinimo
}

// analizarNumeroEstado valida un valor numérico del estado. A diferencia de
// analizarEntero no impone mínimo ni signo: x e y pueden ser negativas, y que
// el tamaño sea pequeño lo decide EstadoUsable, no el análisis.
func analizarNumeroEstado(numero int, clave, valor string) (int, error) {
	n, err := strconv.Atoi(valor)
	if err != nil {
		return 0, fmt.Errorf("línea %d: «%s» debe ser un número entero, y llegó «%s»", numero, clave, valor)
	}
	return n, nil
}

// analizarBooleanoEstado solo admite «si» y «no»; cualquier otra cosa se avisa
// con la clave y el valor tal cual llegaron, para no adivinar qué quiso decir
// quien lo escribió.
func analizarBooleanoEstado(numero int, clave, valor string) (bool, error) {
	switch valor {
	case "si":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, fmt.Errorf("línea %d: «%s» solo admite «si» o «no», y llegó «%s»", numero, clave, valor)
	}
}

// siNo traduce el booleano a lo que guarda el ini.
func siNo(v bool) string {
	if v {
		return "si"
	}
	return "no"
}
