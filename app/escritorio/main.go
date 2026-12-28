//go:build windows

// Arranque del ejecutable de lauds.
//
// Comprueba la instancia única y llama al arranque del escritorio. Si algo
// falla antes de abrir la ventana, lo cuenta en un cuadro de mensaje (con
// -H windowsgui no hay consola donde verlo) y sale con un código distinto de
// cero, en vez de dejar una ventana a medias sin explicación.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"golang.org/x/sys/windows"
)

// El bucle de mensajes de WebView2 y su creación tienen que correr siempre en
// el mismo hilo del sistema operativo. go-webview2 ya lo fija al cargar su
// paquete, pero se deja aquí explícito para que no dependa de un detalle del
// vendor y para que las pruebas que creen una vista no se olviden.
func init() {
	runtime.LockOSThread()
	avisarEstado = func(err error) {
		mostrarCuadro(err.Error(), windows.MB_ICONWARNING)
	}
}

// mostrarCuadro enseña un cuadro de mensaje de Windows con el icono pedido. Es
// una variable para que las pruebas lo sustituyan y no abran nada en pantalla.
var mostrarCuadro = func(texto string, icono uint32) {
	textoUTF16, err := windows.UTF16PtrFromString(texto)
	if err != nil {
		fmt.Fprintln(os.Stderr, texto)
		return
	}
	tituloUTF16, err := windows.UTF16PtrFromString(tituloVentana)
	if err != nil {
		fmt.Fprintln(os.Stderr, texto)
		return
	}
	if _, err := windows.MessageBox(0, textoUTF16, tituloUTF16, windows.MB_OK|icono|windows.MB_SETFOREGROUND); err != nil {
		fmt.Fprintln(os.Stderr, texto)
	}
}

func main() {
	if err := arrancar(); err != nil {
		comunicarFallo(err)
		os.Exit(1)
	}
}

// comunicarFallo cuenta por qué no se pudo arrancar: en el cuadro de mensaje,
// que es lo único que se ve, y por la salida de errores para quien la redirija.
func comunicarFallo(err error) {
	fmt.Fprintln(os.Stderr, err)
	mostrarCuadro(err.Error(), windows.MB_ICONERROR)
}

// protegerCargaDeDll deja System32 como única carpeta de búsqueda de las DLL del
// proceso. Sin esto, go-webview2 cargaría un WebView2Loader.dll puesto junto al
// .exe (por ejemplo, descargado a la misma carpeta) y ejecutaría su código; con
// esto no lo encuentra y usa la copia que lleva incrustada.
func protegerCargaDeDll() error {
	if err := windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		return fmt.Errorf("no se pudo restringir la búsqueda de DLL a System32: %w; lauds necesita Windows 10 o posterior", err)
	}
	return nil
}

// arrancar comprueba la instancia única y encadena la configuración, el espejo
// y la ventana. El mutex se suelta al volver, después de que el arranque haya
// guardado el estado y cerrado el espejo.
func arrancar() error {
	if err := protegerCargaDeDll(); err != nil {
		return err
	}
	primera, err := tomarInstancia()
	if err != nil {
		return err
	}
	if !primera {
		return nil
	}
	defer liberarInstancia()
	rutaExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("no se pudo localizar el ejecutable para leer la configuración y el arranque: %w", err)
	}
	return arrancarAplicacion(filepath.Dir(rutaExe), os.Args[1:])
}
