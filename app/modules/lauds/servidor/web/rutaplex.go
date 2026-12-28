package web

import "strings"

// RutaPlexSegura dice si una ruta se puede reenviar a Plex (imágenes). Debe ser
// una ruta absoluta del propio servidor: ni «//host», que Plex resolvería como
// otro origen y sería un SSRF, ni barra invertida ni «..» para saltar a otros
// puntos de la API.
func RutaPlexSegura(p string) bool {
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return false
	}
	if strings.Contains(p, "..") || strings.Contains(p, "\\") {
		return false
	}
	return true
}
