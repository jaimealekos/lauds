// Migración de los nombres viejos de horae a lauds y de los datos
// del usuario a la carpeta del ejecutable.
//
// Al actualizar, el ini de configuración y el del estado de la ventana, junto
// al ejecutable, se copian de los nombres viejos si los nuevos no existen.
// Además, los datos de %LOCALAPPDATA%\horae se llevan a
// <carpetaExe>\datos la primera vez que arranca lauds desde su carpeta, y los de una
// instalación de horae en la carpeta vecina (..\horae), también.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	esperaReintentoMigracion = 250 * time.Millisecond
	tiempoMaximoMigracion    = 5 * time.Second
)

// Se sustituyen en las pruebas para simular fallos de renombrado, no esperar
// y forzar la rama de copia entre volúmenes.
var (
	renombrarCarpeta = os.Rename
	esperarReintento = time.Sleep
	mismoVolumen     = func(origen, destino string) bool {
		return strings.EqualFold(filepath.VolumeName(origen), filepath.VolumeName(destino))
	}
)

// copiarSiFalta copia origen a destino si el origen existe y el destino no.
// Que falte el origen no es un error: no hay nada que migrar. Que el destino ya
// exista tampoco: manda lo que ya escribió lauds.
func copiarSiFalta(origen, destino string) error {
	if _, err := os.Stat(destino); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no se pudo comprobar si existe «%s»: %w; revisa la carpeta y vuelve a abrir lauds", destino, err)
	}
	datos, err := os.ReadFile(origen)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo leer «%s» para migrarlo a «%s»: %w; copia el fichero a mano y vuelve a abrir lauds", origen, destino, err)
	}
	if err := os.MkdirAll(filepath.Dir(destino), 0o755); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta de «%s» al migrar «%s»: %w; comprueba que se puede escribir en ella", destino, origen, err)
	}
	if err := os.WriteFile(destino, datos, 0o600); err != nil {
		return fmt.Errorf("no se pudo escribir «%s» al migrar «%s»: %w; comprueba que la carpeta tiene permiso de escritura", destino, origen, err)
	}
	return nil
}

// migrarDatosUsuario lleva la carpeta de datos de %LOCALAPPDATA%\horae a
// <carpetaExe>\datos. No hace nada si la nueva ya existe o si la vieja no
// existe. En el mismo volumen la mueve con reintentos, porque los procesos de
// WebView2 de la sesión anterior pueden tardar en soltar los ficheros; entre
// volúmenes la copia primero. Si la migración falla devuelve error para no
// arrancar con datos vacíos.
func migrarDatosUsuario(carpetaVieja, carpetaNueva string) error {
	if _, err := os.Stat(carpetaNueva); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no se pudo comprobar la carpeta de datos «%s»: %w; revisa sus permisos y vuelve a abrir lauds", carpetaNueva, err)
	}
	if _, err := os.Stat(carpetaVieja); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("no se pudo comprobar la carpeta de datos antigua «%s»: %w; revisa sus permisos y vuelve a abrir lauds", carpetaVieja, err)
	}
	if mismoVolumen(carpetaVieja, carpetaNueva) {
		return moverCarpetaDatos(carpetaVieja, carpetaNueva)
	}
	return copiarCarpetaDatos(carpetaVieja, carpetaNueva)
}

// moverCarpetaDatos renombra la carpeta de datos reintentando cada
// esperaReintentoMigracion durante tiempoMaximoMigracion. Si sigue fallando,
// devuelve el error con las dos carpetas y qué hacer.
func moverCarpetaDatos(carpetaVieja, carpetaNueva string) error {
	intentos := int(tiempoMaximoMigracion/esperaReintentoMigracion) + 1
	var ultimo error
	for intento := 0; intento < intentos; intento++ {
		ultimo = renombrarCarpeta(carpetaVieja, carpetaNueva)
		if ultimo == nil {
			return nil
		}
		if intento < intentos-1 {
			esperarReintento(esperaReintentoMigracion)
		}
	}
	return fmt.Errorf("no se pudo mover la carpeta de datos «%s» a «%s»: %w; cierra horae del todo desde la bandeja y vuelve a abrir", carpetaVieja, carpetaNueva, ultimo)
}

// copiarCarpetaDatos copia la carpeta de datos a <carpetaNueva>.nuevo, la
// renombra a <carpetaNueva> y solo entonces borra la vieja. Si borrar la vieja
// falla, los datos ya están en su sitio: se avisa y se sigue.
func copiarCarpetaDatos(carpetaVieja, carpetaNueva string) error {
	nuevaTemporal := carpetaNueva + ".nuevo"
	if err := os.RemoveAll(nuevaTemporal); err != nil {
		return fmt.Errorf("no se pudo borrar el resto de una migración anterior «%s»: %w; bórralo a mano y vuelve a abrir lauds", nuevaTemporal, err)
	}
	if err := os.CopyFS(nuevaTemporal, os.DirFS(carpetaVieja)); err != nil {
		return fmt.Errorf("no se pudo copiar la carpeta de datos «%s» a «%s»: %w; cierra horae del todo desde la bandeja y vuelve a abrir", carpetaVieja, nuevaTemporal, err)
	}
	if err := renombrarCarpeta(nuevaTemporal, carpetaNueva); err != nil {
		return fmt.Errorf("no se pudo renombrar la carpeta de datos copiada «%s» a «%s»: %w; cierra horae del todo desde la bandeja y vuelve a abrir", nuevaTemporal, carpetaNueva, err)
	}
	if err := os.RemoveAll(carpetaVieja); err != nil {
		avisarEstado(fmt.Errorf("los datos se copiaron a «%s», pero no se pudo borrar la carpeta antigua «%s»: %w; bórrala a mano", carpetaNueva, carpetaVieja, err))
	}
	return nil
}

// migrarInstalacionAnterior trae los datos, la configuración y el estado de la
// ventana de horae (el nombre anterior del programa) si está instalado en la
// carpeta vecina. Los datos van primero: si horae sigue abierto la migración
// falla ahí, antes de copiar un estado de ventana que horae reescribe al cerrar.
func migrarInstalacionAnterior(carpetaExe string) error {
	vieja := filepath.Join(filepath.Dir(carpetaExe), carpetaAnterior)
	if err := migrarDatosUsuario(filepath.Join(vieja, carpetaDatos), filepath.Join(carpetaExe, carpetaDatos)); err != nil {
		return err
	}
	if err := copiarSiFalta(filepath.Join(vieja, nombreFicheroConfigAnterior), filepath.Join(carpetaExe, nombreFicheroConfig)); err != nil {
		return err
	}
	return copiarSiFalta(filepath.Join(vieja, nombreFicheroEstadoAnterior), filepath.Join(carpetaExe, nombreFicheroEstado))
}

// migrarConfigJuntoAlExe copia horae.ini → lauds.ini junto al
// ejecutable si el viejo existe y el nuevo no; así el arranque lee lauds.ini.
func migrarConfigJuntoAlExe(carpetaExe string) error {
	return copiarSiFalta(
		filepath.Join(carpetaExe, nombreFicheroConfigAnterior),
		filepath.Join(carpetaExe, nombreFicheroConfig),
	)
}

// migrarEstadoJuntoAlExe copia horae-estado.ini → lauds-estado.ini
// junto al ejecutable si el viejo existe y el nuevo no.
func migrarEstadoJuntoAlExe(carpetaExe string) error {
	return copiarSiFalta(
		filepath.Join(carpetaExe, nombreFicheroEstadoAnterior),
		filepath.Join(carpetaExe, nombreFicheroEstado),
	)
}
