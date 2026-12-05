// Pruebas de idioma.go. IdiomaDeEtiquetas es pura y se comprueba sin tocar
// Windows; IdiomaDeWindows sí llama a Windows de verdad, así que solo se
// comprueba que el resultado es uno de los dos idiomas válidos.
package main

import "testing"

func TestIdiomaDeEtiquetasCasosDelContrato(t *testing.T) {
	casos := []struct {
		nombre    string
		etiquetas []string
		esperado  string
	}{
		{"nil", nil, IdiomaIngles},
		{"vacía", []string{}, IdiomaIngles},
		{"es-ES", []string{"es-ES"}, IdiomaEspanol},
		{"es", []string{"es"}, IdiomaEspanol},
		{"es-419", []string{"es-419"}, IdiomaEspanol},
		{"ES-mx en mayúsculas", []string{"ES-mx"}, IdiomaEspanol},
		{"en-US", []string{"en-US"}, IdiomaIngles},
		{"solo decide la primera", []string{"fr-FR", "es-ES"}, IdiomaIngles},
		{"catalán no es español", []string{"ca-ES"}, IdiomaIngles},
		{"es- degenerada", []string{"es-"}, IdiomaEspanol},
		{"primera cadena vacía", []string{""}, IdiomaIngles},
	}
	for _, caso := range casos {
		if obtenido := IdiomaDeEtiquetas(caso.etiquetas); obtenido != caso.esperado {
			t.Errorf("%s: IdiomaDeEtiquetas(%v) debería dar %q y dio %q", caso.nombre, caso.etiquetas, caso.esperado, obtenido)
		}
	}
}

// IdiomaDeWindows llama de verdad a GetUserPreferredUILanguages: la prueba no
// afirma cuál de los dos idiomas da, solo que nunca revienta ni devuelve otra
// cosa que IdiomaEspanol o IdiomaIngles.
func TestIdiomaDeWindowsDevuelveUnIdiomaValido(t *testing.T) {
	obtenido := IdiomaDeWindows()
	if obtenido != IdiomaEspanol && obtenido != IdiomaIngles {
		t.Errorf("IdiomaDeWindows() debería dar %q o %q y dio %q", IdiomaEspanol, IdiomaIngles, obtenido)
	}
}
