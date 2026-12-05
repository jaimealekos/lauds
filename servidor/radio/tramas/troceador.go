// El troceador convierte un flujo de bytes arbitrarios en tramas completas de
// MP3 o AAC ADTS y entrega, además, los títulos ID3 que aparezcan en medio.
// Sin red ni disco: solo memoria.
package tramas

// topePendiente es lo máximo que el troceador retiene sin sincronizar; al
// superarlo descarta lo más viejo dejando ese último tramo.
const topePendiente = 1 << 20

// tamMinimoSiguiente son los bytes mínimos para seguir buscando una cabecera.
const tamMinimoSiguiente = 10

// Troceador recibe bytes en trozos arbitrarios y entrega tramas completas.
type Troceador struct {
	codec        Codec
	pendiente    []byte
	inicio       int
	sincronizado bool
	frecuencia   int
	kbps         int
}

// NuevoTroceador crea un troceador para el codec dado.
func NuevoTroceador(c Codec) *Troceador {
	return &Troceador{codec: c}
}

// Escribir añade bytes (se copian). Sin sincronía, descarta lo más viejo si se
// pasa del tope, para no crecer sin límite con flujos que no son audio.
func (t *Troceador) Escribir(b []byte) {
	t.pendiente = append(t.pendiente, b...)
	if !t.sincronizado {
		if exceso := len(t.pendiente) - t.inicio - topePendiente; exceso > 0 {
			t.inicio += exceso
		}
	}
	t.compactar()
}

// Kbps es el bitrate de la última trama entregada (0 si ninguna).
func (t *Troceador) Kbps() int {
	return t.kbps
}

// Siguiente devuelve el siguiente elemento completo; false si hacen falta más
// bytes.
func (t *Troceador) Siguiente() (Elemento, bool) {
	for {
		actual := t.pendiente[t.inicio:]

		// ID3 en medio del flujo: se consume la etiqueta entera y, si trae
		// título, se entrega como elemento; si no, se descarta.
		if total := finEtiquetaID3(actual); total > 0 {
			if total > topePendiente {
				// Una etiqueta que pasa del tope es basura: se descarta un byte
				// y se sigue buscando.
				t.avanzar(1)
				continue
			}
			if total > len(actual) {
				return Elemento{}, false
			}
			etiqueta := actual[:total]
			titulo := TituloID3(etiqueta)
			t.avanzar(total)
			if titulo != "" {
				return Elemento{Titulo: titulo}, true
			}
			continue
		}

		cab, ok := t.leerCabecera(actual)
		if !ok {
			t.sincronizado = false
			if len(actual) < tamMinimoSiguiente {
				return Elemento{}, false
			}
			t.avanzar(1)
			continue
		}

		if !t.sincronizado {
			confirmado, faltan := t.confirmaSiguiente(actual, cab)
			if faltan {
				return Elemento{}, false
			}
			if !confirmado {
				t.avanzar(1)
				continue
			}
			t.sincronizado = true
			t.frecuencia = cab.frecuencia
		} else if cab.frecuencia != t.frecuencia {
			// La frecuencia cambió: hay que volver a buscar sincronía, pero
			// esta cabecera puede ser la primera del nuevo flujo.
			t.sincronizado = false
			continue
		}

		if len(actual) < cab.longitud {
			return Elemento{}, false
		}
		datos := make([]byte, cab.longitud)
		copy(datos, actual[:cab.longitud])
		t.avanzar(cab.longitud)
		t.kbps = cab.kbps
		return Elemento{Trama: &Trama{Datos: datos, Duracion: cab.duracion}}, true
	}
}

// leerCabecera descifra la cabecera del principio de b según el codec.
func (t *Troceador) leerCabecera(b []byte) (cabecera, bool) {
	switch t.codec {
	case MP3:
		return leerMP3(b)
	case AAC:
		return leerADTS(b)
	default:
		return cabecera{}, false
	}
}

// tamCabecera es el mínimo de bytes para leer una cabecera del codec.
func (t *Troceador) tamCabecera() int {
	if t.codec == AAC {
		return tamCabeceraADTS
	}
	return tamCabeceraMP3
}

// confirmaSiguiente comprueba que tras la cabecera empieza otra del mismo codec
// y frecuencia. Una etiqueta ID3 en esa posición también confirma la trama. El
// segundo valor es true si aún no hay bytes suficientes para decidir.
func (t *Troceador) confirmaSiguiente(actual []byte, cab cabecera) (confirmado, faltan bool) {
	off := cab.longitud
	if off >= len(actual) {
		return false, true
	}
	resto := actual[off:]
	if len(resto) >= 3 && resto[0] == 'I' && resto[1] == 'D' && resto[2] == '3' {
		if len(resto) < tamCabeceraID3 {
			return false, true
		}
		return true, false
	}
	if len(resto) < t.tamCabecera() {
		return false, true
	}
	c, ok := t.leerCabecera(resto)
	if !ok {
		return false, false
	}
	return c.frecuencia == cab.frecuencia, false
}

// avanzar consume n bytes ya procesados del principio del pendiente.
func (t *Troceador) avanzar(n int) {
	t.inicio += n
	t.compactar()
}

// compactar mueve lo pendiente al principio cuando ya se ha consumido más de
// la mitad, para no arrastrar bytes muertos.
func (t *Troceador) compactar() {
	if t.inicio == 0 {
		return
	}
	if t.inicio >= len(t.pendiente) {
		t.pendiente = t.pendiente[:0]
		t.inicio = 0
		return
	}
	if t.inicio*2 > len(t.pendiente) {
		n := copy(t.pendiente, t.pendiente[t.inicio:])
		t.pendiente = t.pendiente[:n]
		t.inicio = 0
	}
}
