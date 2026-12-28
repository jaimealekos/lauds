// Valores crudos de las etiquetas: los que hay en el fichero, con sus
// repeticiones y su texto exacto, para poder deshacer una edición sin perder
// nada (B6). La fachada sigue interpretando los campos; esto es aparte.
package etiquetas

import (
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
	"lauds/modules/lauds/servidor/edicion/etiquetas/id3"
)

// Crudas guarda los valores tal como están en el fichero, solo de los campos
// pedidos.
type Crudas struct {
	Formato string              `json:"formato"` // "flac" o "id3"
	Valores map[string][]string `json:"valores"` // clave Vorbis o marco ID3 → todos sus valores
}

// Prefijos de las claves ID3 que no son un marco de texto directo: los TXXX
// llevan la descripción y el UFID el dueño, para no confundir los MusicBrainz.
const (
	prefijoTXXX = "TXXX:"
	prefijoUFID = "UFID:"
)

// LeerCrudas devuelve los valores crudos de las claves que tocaría
// Escribir(ruta, c). Un formato sin escritor devuelve ErrFormatoNoSoportado.
func LeerCrudas(ruta string, c Cambios) (Crudas, error) {
	switch Formato(ruta) {
	case "flac":
		return leerCrudasFLAC(ruta, clavesDe(c, "flac"))
	case "mp3":
		return leerCrudasID3(ruta, clavesDe(c, "id3"))
	default:
		return Crudas{}, ErrFormatoNoSoportado
	}
}

// RestaurarCrudas deja esas claves con sus valores exactos y no toca ninguna
// otra.
func RestaurarCrudas(ruta string, crudas Crudas) error {
	switch Formato(ruta) {
	case "flac":
		if len(crudas.Valores) == 0 {
			return nil
		}
		return restaurarFLAC(ruta, crudas)
	case "mp3":
		if len(crudas.Valores) == 0 {
			return nil
		}
		return restaurarID3(ruta, crudas)
	default:
		return ErrFormatoNoSoportado
	}
}

// clavesDe devuelve, en el orden de los escritores, las claves que tocaría un
// Cambios. Sale de la misma tabla que los escritores; ArtistaDisco incluye
// también su MBID, porque la coherencia lo puede quitar al escribir.
func clavesDe(c Cambios, formato string) []string {
	claves := make([]string, 0, 16)
	vistas := make(map[string]bool, 16)
	añadir := func(clave string) {
		if vistas[clave] {
			return
		}
		vistas[clave] = true
		claves = append(claves, clave)
	}
	for _, campo := range camposDeEtiqueta {
		if !campo.tocado(c) {
			continue
		}
		suyas := campo.flac
		if formato == "id3" {
			suyas = campo.id3
		}
		for _, clave := range suyas {
			añadir(clave)
		}
	}
	return claves
}

// leerCrudasFLAC guarda todos los valores de cada clave, en su orden. Una clave
// que no está entra con lista vacía para que restaurar la quite.
func leerCrudasFLAC(ruta string, claves []string) (Crudas, error) {
	fe, err := flac.Leer(ruta)
	if err != nil {
		return Crudas{}, err
	}
	valores := make(map[string][]string, len(claves))
	for _, clave := range claves {
		encontrados := fe.Comentarios.Valores(clave)
		if encontrados == nil {
			encontrados = []string{}
		}
		valores[clave] = encontrados
	}
	return Crudas{Formato: "flac", Valores: valores}, nil
}

// leerCrudasID3 guarda todos los valores de cada marco, en su orden: los de
// texto pueden llevar varios separados por NUL en cualquier codificación, y los
// TXXX se agrupan por descripción (puede haber más de uno) y los UFID por dueño.
func leerCrudasID3(ruta string, claves []string) (Crudas, error) {
	e, err := id3.Leer(ruta)
	if err != nil {
		return Crudas{}, err
	}
	valores := make(map[string][]string, len(claves))
	for _, clave := range claves {
		switch {
		case strings.HasPrefix(clave, prefijoTXXX):
			valores[clave] = listaNoNula(e.ValoresUsuario(strings.TrimPrefix(clave, prefijoTXXX)))
		case strings.HasPrefix(clave, prefijoUFID):
			valores[clave] = listaDeUno(e.UFID(strings.TrimPrefix(clave, prefijoUFID)))
		default:
			valores[clave] = e.Valores(clave)
		}
	}
	return Crudas{Formato: "id3", Valores: valores}, nil
}

// listaDeUno convierte el único valor de un UFID en lista; vacío no tiene
// valores.
func listaDeUno(valor string) []string {
	if valor == "" {
		return []string{}
	}
	return []string{valor}
}

// listaNoNula deja una lista vacía (no nil) cuando no hay valores, para que la
// clave guardada diga «no había nada» y restaurar la quite.
func listaNoNula(valores []string) []string {
	if valores == nil {
		return []string{}
	}
	return valores
}

// restaurarFLAC sustituye las claves pedidas en su sitio, conserva el orden de
// los valores y no toca las demás ni las imágenes.
func restaurarFLAC(ruta string, crudas Crudas) error {
	fe, err := flac.Leer(ruta)
	if err != nil {
		return err
	}
	pedidas := make(map[string][]string, len(crudas.Valores))
	nombres := make(map[string]string, len(crudas.Valores))
	for clave, valores := range crudas.Valores {
		minusculas := strings.ToLower(clave)
		pedidas[minusculas] = valores
		nombres[minusculas] = strings.ToUpper(clave)
	}

	puestas := make(map[string]bool, len(pedidas))
	campos := make([]flac.Campo, 0, len(fe.Comentarios.Campos)+len(pedidas))
	for _, campo := range fe.Comentarios.Campos {
		clave := strings.ToLower(campo.Clave)
		valores, ok := pedidas[clave]
		if !ok {
			campos = append(campos, campo)
			continue
		}
		if !puestas[clave] {
			for _, valor := range valores {
				campos = append(campos, flac.Campo{Clave: nombres[clave], Valor: valor})
			}
			puestas[clave] = true
		}
	}
	for _, clave := range clavesOrdenadas(pedidas) {
		if puestas[clave] {
			continue
		}
		for _, valor := range pedidas[clave] {
			campos = append(campos, flac.Campo{Clave: nombres[clave], Valor: valor})
		}
	}
	fe.Comentarios.Campos = campos
	return flac.Escribir(ruta, fe)
}

// restaurarID3 sustituye los marcos pedidos y no toca los demás.
func restaurarID3(ruta string, crudas Crudas) error {
	e, err := id3.Leer(ruta)
	if err != nil {
		return err
	}
	for _, clave := range clavesOrdenadas(crudas.Valores) {
		valores := crudas.Valores[clave]
		switch {
		case strings.HasPrefix(clave, prefijoTXXX):
			fijarTXXX(&e, strings.TrimPrefix(clave, prefijoTXXX), valores)
		case strings.HasPrefix(clave, prefijoUFID):
			fijarUFID(&e, strings.TrimPrefix(clave, prefijoUFID), valores)
		default:
			e.FijarTexto(clave, strings.Join(valores, "\x00"))
		}
	}
	return id3.Escribir(ruta, e)
}

// fijarTXXX deja un TXXX por valor; sin valores, quita los de esa descripción.
func fijarTXXX(e *id3.Etiqueta, descripcion string, valores []string) {
	e.FijarTextoUsuario(descripcion, "")
	for _, valor := range valores {
		if valor == "" {
			continue
		}
		datos := append([]byte{3}, []byte(descripcion)...)
		datos = append(datos, 0)
		datos = append(datos, []byte(valor)...)
		e.Frames = append(e.Frames, id3.Frame{ID: "TXXX", Datos: datos})
	}
}

// fijarUFID deja un UFID por valor; sin valores, quita los de ese dueño.
func fijarUFID(e *id3.Etiqueta, dueno string, valores []string) {
	e.FijarUFID(dueno, "")
	for _, valor := range valores {
		if valor == "" {
			continue
		}
		datos := append([]byte(dueno), 0)
		datos = append(datos, []byte(valor)...)
		e.Frames = append(e.Frames, id3.Frame{ID: "UFID", Datos: datos})
	}
}

// clavesOrdenadas devuelve las claves del mapa en orden, para que la escritura
// de las que faltaban sea siempre la misma.
func clavesOrdenadas(m map[string][]string) []string {
	claves := make([]string, 0, len(m))
	for clave := range m {
		claves = append(claves, clave)
	}
	sort.Strings(claves)
	return claves
}
