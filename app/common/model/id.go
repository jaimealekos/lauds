package model

// ID devuelve "<server>:<kind>:<nativeID>".
// kind y nativeID no pueden estar vacíos ni contener ':' en kind; si no, entra en pánico.
func ID(server Server, kind string, nativeID string) string {
	if kind == "" {
		panic("model.ID: kind vacío")
	}
	if nativeID == "" {
		panic("model.ID: nativeID vacío")
	}
	for _, r := range kind {
		if r == ':' {
			panic("model.ID: kind contiene ':'")
		}
	}
	return string(server) + ":" + kind + ":" + nativeID
}
