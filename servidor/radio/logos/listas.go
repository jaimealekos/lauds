// Utilidades para juntar listas de textos sin repetidos.
package logos

// JuntarSinRepetidos devuelve las listas unidas, sin vacíos ni repetidos,
// conservando el orden de aparición.
func JuntarSinRepetidos(listas ...[]string) []string {
	salida := make([]string, 0)
	vistos := make(map[string]bool)
	for _, lista := range listas {
		for _, valor := range lista {
			if valor == "" || vistos[valor] {
				continue
			}
			vistos[valor] = true
			salida = append(salida, valor)
		}
	}
	return salida
}
