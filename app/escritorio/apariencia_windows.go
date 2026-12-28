//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"

	"golang.org/x/sys/windows/registry"
)

// sistemaDeDia dice si Windows tiene las aplicaciones en claro. Sin el valor en
// el registro, Windows las pinta en claro.
func sistemaDeDia() bool {
	clave, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return true
	}
	if err != nil {
		log.Printf("apariencia: no se pudo leer el tema de Windows, se usa el claro: %v", err)
		return true
	}
	defer clave.Close()
	valor, _, err := clave.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		if !errors.Is(err, registry.ErrNotExist) {
			log.Printf("apariencia: no se pudo leer AppsUseLightTheme, se usa el claro: %v", err)
		}
		return true
	}
	return valor != 0
}

// engancharApariencia apunta lo que se elige en la web y repinta el fondo de la
// ventana con el color de ese modo.
func (v *ventanaWebView) engancharApariencia() error {
	if err := v.vista.Bind(nombrePuenteApariencia, func(apariencia string) error {
		if !aparienciaValida(apariencia) {
			return fmt.Errorf("apariencia desconocida «%s»: las válidas son sistema, dia y noche", apariencia)
		}
		v.mu.Lock()
		dia := esDeDia(apariencia, sistemaDeDia())
		cambia := v.deDia != dia
		v.apariencia, v.deDia = apariencia, dia
		v.mu.Unlock()
		if cambia {
			v.pintarFondo(dia)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de la apariencia: %w", nombrePuenteApariencia, err)
	}
	return nil
}
