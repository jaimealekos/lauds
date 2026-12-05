// Arranque del ejecutable de lauds.
//
// Lee la configuración que está junto al .exe y abre la ventana, minimizada si
// llega el argumento --minimizado de la entrada de arranque de Windows. Si algo
// falla antes de abrirla, lo cuenta en un cuadro de mensaje (con -H windowsgui
// no hay consola donde verlo) y sale con un código distinto de cero, en vez de
// dejar una ventana a medias sin explicación.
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
}

// nombreFicheroConfig es el fichero que se lee junto al ejecutable.
const nombreFicheroConfig = "lauds.ini"

// nombreFicheroEstado es el fichero aparte donde lauds recuerda la geometría de
// la ventana. Se escribe al cerrar y se lee al abrir.
const nombreFicheroEstado = "lauds-estado.ini"

// pideMinimizado dice si los argumentos traen ArgumentoMinimizado.
func pideMinimizado(args []string) bool {
	for _, a := range args {
		if a == ArgumentoMinimizado {
			return true
		}
	}
	return false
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

// leerEstadoOAvisar lee la geometría guardada. Es un dato prescindible: si el
// fichero no se entiende, avisa de qué pasa y sigue sin estado en vez de impedir
// que lauds arranque; al cerrar se vuelve a escribir bien.
func leerEstadoOAvisar(ruta string) (EstadoVentana, bool) {
	estado, hay, err := LeerEstado(ruta)
	if err != nil {
		mostrarCuadro(err.Error(), windows.MB_ICONWARNING)
		return EstadoVentana{}, false
	}
	return estado, hay
}

// pararYLiberar suelta la instancia antes de parar el servidor: Parar puede
// tardar varios segundos y, hasta que se suelta el mutex, una copia nueva sale
// sin ventana.
func pararYLiberar(parar func()) {
	liberarInstancia()
	parar()
}

// arrancar encadena la configuración, el estado guardado y la ventana, en ese
// orden. Al cerrarse la ventana escribe la geometría que muestreó; si esa
// escritura falla lo avisa pero no convierte un cierre normal en un error.
// Devuelve el primer fallo antes de abrir, para no continuar con datos a medias;
// el estado guardado no cuenta como fallo (ver leerEstadoOAvisar).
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
	rutaExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("no se pudo localizar el ejecutable para leer la configuración y el arranque: %w", err)
	}
	carpeta := filepath.Dir(rutaExe)
	cfg, err := Leer(filepath.Join(carpeta, nombreFicheroConfig))
	if err != nil {
		return err
	}
	if cfg.URL == "" {
		datos, err := rutaDatosWebView(true, os.Getenv)
		if err != nil {
			return err
		}
		cfg.DatosWebView = datos
		url, parar, err := arrancarLocal(cfg)
		if err != nil {
			return err
		}
		defer pararYLiberar(parar)
		cfg.URL = url
	}
	rutaEstado := filepath.Join(carpeta, nombreFicheroEstado)
	alternativaEstado := rutaEstadoAlternativa()
	guardado, hayGuardado := leerEstadoOAvisar(elegirRutaEstado(rutaEstado, alternativaEstado))
	estado, hayEstado, err := abrirVentana(cfg, guardado, hayGuardado, pideMinimizado(os.Args[1:]))
	if err != nil {
		return err
	}
	if !hayEstado {
		return nil
	}
	if err := GuardarEstado(rutaEstado, alternativaEstado, estado); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return nil
}
