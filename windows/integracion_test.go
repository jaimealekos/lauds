// Pruebas de integración de la carcasa de Windows.
//
// Recorren el camino que se puede comprobar sin pantalla: del texto de un
// lauds.ini a las opciones con las que se abriría la ventana. No abren ninguna
// ventana ni tocan la red; solo encadenan windows-config con windows-ventana.
package main

import (
	"path/filepath"
	"testing"
)

// TestIntegracionIniAOpcionesDeVentana comprueba el recorrido completo: un
// lauds.ini cambia la URL, el ancho y el alto, y esos valores llegan a las
// opciones con las que se crea la ventana. El título y el IconId 1 son fijos y
// tienen que seguir ahí.
func TestIntegracionIniAOpcionesDeVentana(t *testing.T) {
	texto := "# lauds.ini de prueba\nurl = http://127.0.0.1:32500\nancho = 640\nalto = 480\narranque = si\n"
	cfg, err := Analizar(texto)
	if err != nil {
		t.Fatalf("Analizar no debería fallar y falló: %v", err)
	}

	if cfg.URL != "http://127.0.0.1:32500" {
		t.Errorf("la URL no llegó a la configuración: se esperaba %q y llegó %q", "http://127.0.0.1:32500", cfg.URL)
	}

	opciones := opcionesVentana(cfg)
	if opciones.Width != 640 {
		t.Errorf("el ancho de lauds.ini no llegó a las opciones: se esperaba 640 y llegó %d", opciones.Width)
	}
	if opciones.Height != 480 {
		t.Errorf("el alto de lauds.ini no llegó a las opciones: se esperaba 480 y llegó %d", opciones.Height)
	}
	if opciones.Title != tituloVentana {
		t.Errorf("el título debería ser %q y es %q", tituloVentana, opciones.Title)
	}
	if opciones.IconId != iconoVentana {
		t.Errorf("el icono debería ser el %d (el grupo que genera rsrc sin manifiesto) y es %d", iconoVentana, opciones.IconId)
	}
	if !opciones.Center {
		t.Error("la ventana debería salir centrada")
	}
}

// TestIntegracionIniInexistenteUsaPorDefecto cubre el caso límite de que el
// fichero no exista: Leer devuelve los valores por defecto y estos también
// tienen que llegar a la ventana, sin error.
func TestIntegracionIniInexistenteUsaPorDefecto(t *testing.T) {
	cfg, err := Leer(filepath.Join(t.TempDir(), "lauds.ini"))
	if err != nil {
		t.Fatalf("un lauds.ini que no existe no debería ser un error y llegó: %v", err)
	}

	opciones := opcionesVentana(cfg)
	defecto := PorDefecto()
	if opciones.Width != uint(defecto.Ancho) || opciones.Height != uint(defecto.Alto) {
		t.Errorf("sin fichero, la ventana debería salir a %d×%d y sale a %d×%d", defecto.Ancho, defecto.Alto, opciones.Width, opciones.Height)
	}
	if cfg.URL != defecto.URL {
		t.Errorf("sin fichero, la URL debería ser la de por defecto %q y es %q", defecto.URL, cfg.URL)
	}
	if opciones.IconId != iconoVentana {
		t.Errorf("el icono debería ser el %d y es %d", iconoVentana, opciones.IconId)
	}
}
