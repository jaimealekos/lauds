// Comentarios Vorbis: consulta, cambio y (des)serialización.
//
// Los métodos de Comentarios no tocan disco. interpretarComentario y
// serializarComentario traducen entre el bloque y los datos, en little-endian
// como manda el formato Vorbis.
package flac

import (
	"bytes"
	"strings"
)

// Valor devuelve el primer valor con esa clave, sin distinguir mayúsculas; ""
// si no hay.
func (c Comentarios) Valor(clave string) string {
	for _, campo := range c.Campos {
		if strings.EqualFold(campo.Clave, clave) {
			return campo.Valor
		}
	}
	return ""
}

// Valores devuelve todos los valores con esa clave, en orden.
func (c Comentarios) Valores(clave string) []string {
	var valores []string
	for _, campo := range c.Campos {
		if strings.EqualFold(campo.Clave, clave) {
			valores = append(valores, campo.Valor)
		}
	}
	return valores
}

// Fijar cambia el valor de la clave, que se escribe en MAYÚSCULAS. Si ya había
// campos con esa clave, el primero cambia en su sitio y los demás se quitan; si
// no, se añade al final. Valor "" = Quitar. Una clave inválida no hace nada.
func (c *Comentarios) Fijar(clave, valor string) {
	if !claveValida(clave) {
		return
	}
	if valor == "" {
		c.Quitar(clave)
		return
	}
	mayusculas := strings.ToUpper(clave)
	destino := make([]Campo, 0, len(c.Campos)+1)
	puesto := false
	for _, campo := range c.Campos {
		if strings.EqualFold(campo.Clave, clave) {
			if !puesto {
				destino = append(destino, Campo{Clave: mayusculas, Valor: valor})
				puesto = true
			}
			continue
		}
		destino = append(destino, campo)
	}
	if !puesto {
		destino = append(destino, Campo{Clave: mayusculas, Valor: valor})
	}
	c.Campos = destino
}

// Quitar borra todos los campos con esa clave.
func (c *Comentarios) Quitar(clave string) {
	destino := make([]Campo, 0, len(c.Campos))
	for _, campo := range c.Campos {
		if !strings.EqualFold(campo.Clave, clave) {
			destino = append(destino, campo)
		}
	}
	c.Campos = destino
}

// claveValida comprueba que la clave es ASCII imprimible (0x20–0x7D) y sin `=`.
func claveValida(clave string) bool {
	if clave == "" {
		return false
	}
	for i := 0; i < len(clave); i++ {
		b := clave[i]
		if b < 0x20 || b > 0x7D || b == '=' {
			return false
		}
	}
	return true
}

// interpretarComentario descodifica un bloque VORBIS_COMMENT. Las longitudes
// internas tienen que cuadrar exactamente con el bloque.
func interpretarComentario(datos []byte) (Comentarios, error) {
	pos := 0
	leerEntero := func() (uint32, bool) {
		if pos+4 > len(datos) {
			return 0, false
		}
		v := uint32(datos[pos]) | uint32(datos[pos+1])<<8 | uint32(datos[pos+2])<<16 | uint32(datos[pos+3])<<24
		pos += 4
		return v, true
	}
	leerTexto := func() (string, bool) {
		v, ok := leerEntero()
		if !ok || int(v) < 0 || pos+int(v) > len(datos) {
			return "", false
		}
		s := string(datos[pos : pos+int(v)])
		pos += int(v)
		return s, true
	}

	vendedor, ok := leerTexto()
	if !ok {
		return Comentarios{}, ErrCorrupto
	}
	cuantos, ok := leerEntero()
	if !ok || int(cuantos) < 0 || int(cuantos) > (len(datos)-pos)/4 {
		return Comentarios{}, ErrCorrupto
	}
	c := Comentarios{Vendedor: vendedor}
	for i := uint32(0); i < cuantos; i++ {
		texto, ok := leerTexto()
		if !ok {
			return Comentarios{}, ErrCorrupto
		}
		clave, valor := dividirCampo(texto)
		c.Campos = append(c.Campos, Campo{Clave: clave, Valor: valor})
	}
	if pos != len(datos) {
		return Comentarios{}, ErrCorrupto
	}
	return c, nil
}

// dividirCampo parte «CLAVE=valor» por el primer `=`. Sin `=`, todo es clave;
// al reescribir quedará como «TEXTO=».
func dividirCampo(texto string) (string, string) {
	if i := strings.IndexByte(texto, '='); i >= 0 {
		return texto[:i], texto[i+1:]
	}
	return texto, ""
}

// serializarComentario arma el contenido de un bloque VORBIS_COMMENT en
// little-endian.
func serializarComentario(c Comentarios) []byte {
	var buf bytes.Buffer
	escribirEntero := func(n int) {
		buf.Write([]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)})
	}
	escribirEntero(len(c.Vendedor))
	buf.WriteString(c.Vendedor)
	escribirEntero(len(c.Campos))
	for _, campo := range c.Campos {
		texto := campo.Clave + "=" + campo.Valor
		escribirEntero(len(texto))
		buf.WriteString(texto)
	}
	return buf.Bytes()
}
