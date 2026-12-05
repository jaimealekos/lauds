// Arranque de sesión de Windows.
//
// lauds se pone o se quita del arranque escribiendo en la clave Run del
// usuario. Se usa HKEY_CURRENT_USER y no HKEY_LOCAL_MACHINE a propósito: así el
// programa no necesita permisos de administrador, que es lo que convierte un
// «no arranca» en un aviso claro en lugar de un fallo de permisos.
package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

// ClaveArranque es la clave Run del usuario, la que lee Windows al iniciar la
// sesión. En producción se le pasa a Aplicar y a Activo; las pruebas usan una
// clave de usar y tirar.
const ClaveArranque = `Software\Microsoft\Windows\CurrentVersion\Run`

// nombreValorArranque es el nombre con el que lauds firma su entrada en la
// clave Run. En una máquina que ya tuviera la entrada vieja, el registro
// conserva el nombre con la grafía «Lauds» —un nombre de valor no cambia de
// caja al sobrescribirlo—: el dato apunta bien y el arranque funciona, pero el
// Administrador de tareas la sigue enseñando con mayúscula. En una instalación
// desde cero el nombre es «lauds».
const nombreValorArranque = "lauds"

// ArgumentoMinimizado es el argumento que lleva la entrada de la clave Run: con
// él, lauds arranca con la ventana minimizada (o escondida en la bandeja).
const ArgumentoMinimizado = "--minimizado"

// aplicarArranque envuelve Aplicar para que las pruebas del puente no escriban
// en la clave Run real de la máquina.
var aplicarArranque = Aplicar

// activoArranque envuelve Activo por la misma razón que aplicarArranque.
var activoArranque = Activo

// borrarValor envuelve el borrado del valor para que las pruebas puedan forzar
// un fallo distinto de «no existe» sin tocar el arranque real de la máquina.
var borrarValor = func(k registry.Key, nombre string) error {
	return k.DeleteValue(nombre)
}

// Aplicar pone o quita el arranque de lauds. Con activo true escribe el valor
// en la clave indicada; con activo false lo borra si está y no falla si ya no
// está. La ruta se guarda entre comillas dobles para que Windows la trate como
// una sola aunque lleve espacios, seguida de ArgumentoMinimizado.
func Aplicar(clave string, activo bool, rutaExe string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, clave, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("no se pudo abrir la clave «%s» de HKEY_CURRENT_USER para cambiar el arranque: %w; se escribe en HKEY_CURRENT_USER, así que no hacen falta permisos de administrador", clave, err)
	}
	defer k.Close()

	if !activo {
		if err := borrarValor(k, nombreValorArranque); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("no se pudo borrar el valor «%s» de la clave «%s» de HKEY_CURRENT_USER: %w; se escribe en HKEY_CURRENT_USER, así que no hacen falta permisos de administrador", nombreValorArranque, clave, err)
		}
		return nil
	}

	valor := valorArranque(rutaExe)
	if err := k.SetStringValue(nombreValorArranque, valor); err != nil {
		return fmt.Errorf("no se pudo escribir el valor «%s» en la clave «%s» de HKEY_CURRENT_USER: %w; se escribe en HKEY_CURRENT_USER, así que no hacen falta permisos de administrador", nombreValorArranque, clave, err)
	}
	return nil
}

// valorArranque es el comando que se guarda en la clave Run para rutaExe.
func valorArranque(rutaExe string) string {
	return `"` + rutaExe + `" ` + ArgumentoMinimizado
}

// ArranqueWindows es lo que ejecuta el puente laudsArranqueWindows: pone o quita
// lauds del arranque de la sesión con la ruta del .exe en marcha. La página lo
// llama en cada carga, así que al activar no reescribe la entrada si ya es la
// pedida. Un fallo explica qué no se pudo hacer.
func ArranqueWindows(activo bool) error {
	rutaExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("no se pudo localizar el ejecutable para cambiar el arranque con Windows: %w", err)
	}
	if activo {
		if ya, err := activoArranque(ClaveArranque, rutaExe); err == nil && ya {
			return nil
		}
	}
	return aplicarArranque(ClaveArranque, activo, rutaExe)
}

// EstadoArranqueWindows es lo que ejecuta el puente laudsArranqueWindowsEstado:
// lee la entrada real del registro de esta máquina para la ruta del .exe en
// marcha. Es una lectura, así que no escribe nada ni pide permisos de más.
func EstadoArranqueWindows() (bool, error) {
	rutaExe, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("no se pudo localizar el ejecutable para leer el arranque con Windows: %w", err)
	}
	return activoArranque(ClaveArranque, rutaExe)
}

// Activo dice si la clave tiene el valor de lauds y si apunta a rutaExe con el
// argumento de arranque minimizado. Si el valor falta, devuelve false sin error;
// si la clave no se puede leer, devuelve el error que lo explica.
func Activo(clave string, rutaExe string) (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, clave, registry.QUERY_VALUE)
	if err != nil {
		return false, fmt.Errorf("no se pudo abrir la clave «%s» de HKEY_CURRENT_USER para leer el arranque: %w; se lee de HKEY_CURRENT_USER, así que no hacen falta permisos de administrador", clave, err)
	}
	defer k.Close()

	valor, _, err := k.GetStringValue(nombreValorArranque)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("no se pudo leer el valor «%s» de la clave «%s» de HKEY_CURRENT_USER: %w; se lee de HKEY_CURRENT_USER, así que no hacen falta permisos de administrador", nombreValorArranque, clave, err)
	}
	return valor == valorArranque(rutaExe), nil
}
