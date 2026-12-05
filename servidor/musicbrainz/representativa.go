package musicbrainz

// Elección de la edición representativa de un disco. Es pura: no pide nada y
// solo mira las ediciones que le dan. Exportada para poder probarla sola.

// EdicionBreve es lo mínimo para elegir la representativa: qué edición es, si
// es oficial, su fecha y cuántas pistas tiene.
type EdicionBreve struct {
	MBID   string
	Estado string
	Fecha  string
	Pistas int
}

// Representativa elige la edición que representa al disco: primero se queda con
// las oficiales (si no hay ninguna, con todas); después busca el número de
// pistas más repetido (empate: el menor) y, entre las que lo tienen, la fecha
// más antigua (la vacía va al final); si aún empatan, la de MBID menor.
// Devuelve ("", false) si no hay ediciones.
func Representativa(ediciones []EdicionBreve) (string, bool) {
	if len(ediciones) == 0 {
		return "", false
	}

	candidatas := make([]EdicionBreve, 0, len(ediciones))
	for _, e := range ediciones {
		if e.Estado == "Official" {
			candidatas = append(candidatas, e)
		}
	}
	if len(candidatas) == 0 {
		candidatas = ediciones
	}

	modal := pistasModales(candidatas)
	mejor := EdicionBreve{}
	elegida := false
	for _, e := range candidatas {
		if e.Pistas != modal {
			continue
		}
		if !elegida || fechaAntes(e.Fecha, mejor.Fecha) ||
			(e.Fecha == mejor.Fecha && e.MBID < mejor.MBID) {
			mejor = e
			elegida = true
		}
	}
	return mejor.MBID, true
}

// pistasModales devuelve el número de pistas más repetido entre las candidatas;
// si hay empate, el menor.
func pistasModales(candidatas []EdicionBreve) int {
	frecuencia := make(map[int]int, len(candidatas))
	for _, e := range candidatas {
		frecuencia[e.Pistas]++
	}
	modal, tope := 0, -1
	for pistas, veces := range frecuencia {
		if veces > tope || (veces == tope && pistas < modal) {
			modal, tope = pistas, veces
		}
	}
	return modal
}

// fechaAntes dice si a es anterior a b. La fecha vacía se considera posterior a
// cualquier otra, así que va al final.
func fechaAntes(a, b string) bool {
	if a == "" {
		return false
	}
	if b == "" {
		return true
	}
	return a < b
}
