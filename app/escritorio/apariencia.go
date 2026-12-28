// Apariencia de la app: Sistema, Día o Noche, como en los Ajustes de la web.
//
// La elección vive en la web (localStorage). La app guarda una copia en
// lauds-estado.ini porque necesita el color antes de que haya página: el fondo
// con el que nace la ventana y la página de caída.
package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	aparienciaSistema = "sistema"
	aparienciaDia     = "dia"
	aparienciaNoche   = "noche"

	// nombrePuenteApariencia es la función con la que la web dice qué se eligió.
	nombrePuenteApariencia = "laudsApariencia"
)

// aparienciaValida dice si el valor es uno de los que ofrece la web.
func aparienciaValida(valor string) bool {
	return valor == aparienciaSistema || valor == aparienciaDia || valor == aparienciaNoche
}

// esDeDia resuelve la apariencia; vacía o «sistema», manda lo que diga Windows.
func esDeDia(apariencia string, sistemaDeDia bool) bool {
	switch apariencia {
	case aparienciaDia:
		return true
	case aparienciaNoche:
		return false
	default:
		return sistemaDeDia
	}
}

// AparienciaJS devuelve el JavaScript que avisa a la app de la apariencia al
// cargar la web y cada vez que cambia el modo. La clave y el evento son los de
// core/web/js/apariencia.js.
func AparienciaJS(origen string) string {
	origenJSON, err := json.Marshal(origen)
	if err != nil {
		panic(fmt.Sprintf("el origen siempre se puede pasar a JSON: %v", err))
	}
	return strings.NewReplacer("{{ORIGEN}}", string(origenJSON), "{{PUENTE}}", nombrePuenteApariencia).Replace(plantillaAparienciaJS)
}

const plantillaAparienciaJS = `(function () {
  if (window !== window.top || location.origin !== {{ORIGEN}}) return;
  function avisar() {
    var elegida = localStorage.getItem('lauds.apariencia');
    window.{{PUENTE}}(elegida === 'dia' || elegida === 'noche' ? elegida : 'sistema').catch(function (error) {
      console.error('No se pudo guardar la apariencia en la app:', error);
    });
  }
  window.addEventListener('lauds:apariencia', avisar);
  window.addEventListener('pagehide', avisar);
  avisar();
})();`
