// Traducción de una letra: POST /api/traduccion.
//
// Detecta el idioma de la letra y, si se pide, la traduce línea a línea con el
// punto gtx de Google Translate y, si falla, con MyMemory. Es la segunda salida
// a internet de las letras y la apaga el mismo GB_LETRAS_FUERA=0 que apaga
// LRCLIB. Porta el modelo de translate.js de dopesheetwriter (mismos servicios
// y mismo orden).
package letras

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/web"
)

// reDestino es un código de idioma: dos o tres letras y, opcionalmente, una
// variante (es, zh-CN).
var reDestino = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)

// TraduccionMaxRespuesta es lo máximo que se lee de una respuesta externa.
const TraduccionMaxRespuesta = 1 << 20

// peticionTraduccion es el cuerpo de POST /api/traduccion.
type peticionTraduccion struct {
	Lineas  []string `json:"lineas"`
	Destino string   `json:"destino"`
}

// respuestaTraduccion es la respuesta de POST /api/traduccion.
type respuestaTraduccion struct {
	Origen  string   `json:"origen"`
	Destino string   `json:"destino"`
	Lineas  []string `json:"lineas"`
}

// respuestaGoogle es la parte de translate_a/single que se usa: data[0] son
// los segmentos y data[2] el idioma detectado.
type respuestaGoogle []any

// respuestaMyMemory es lo que se lee de /get de MyMemory.
type respuestaMyMemory struct {
	ResponseStatus any `json:"responseStatus"`
	ResponseData   struct {
		TranslatedText any `json:"translatedText"`
	} `json:"responseData"`
}

// trozoGoogle es un grupo de líneas que viaja en una sola petición a Google.
type trozoGoogle struct {
	texto   string
	indices []int
}

// traducir es el manejador de POST /api/traduccion.
func (l *Letras) traducir(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	if _, err := l.Sesiones.Servidor(r); err != nil {
		return err
	}
	if !l.LetrasFuera {
		return fallo.Nuevo(http.StatusForbidden, "La traducción está apagada (GB_LETRAS_FUERA=0).")
	}

	var peticion peticionTraduccion
	if err := web.LeerJSON(r, &peticion); err != nil {
		return err
	}
	if len(peticion.Lineas) == 0 {
		return fallo.Nuevo(http.StatusBadRequest, "Falta el campo lineas (al menos una línea).")
	}
	if peticion.Destino != "" && !reDestino.MatchString(peticion.Destino) {
		return fallo.Nuevo(http.StatusBadRequest, "El campo destino no es un idioma válido (por ejemplo es o zh-CN).")
	}
	if len(peticion.Lineas) > TraduccionMaxLineas {
		return fallo.Nuevo(http.StatusBadRequest,
			fmt.Sprintf("Demasiadas líneas: el máximo es %d.", TraduccionMaxLineas))
	}
	total := 0
	for _, linea := range peticion.Lineas {
		total += utf8.RuneCountInString(linea)
	}
	if total > TraduccionMaxCaracteres {
		return fallo.Nuevo(http.StatusBadRequest,
			fmt.Sprintf("Texto demasiado largo: el máximo son %d caracteres.", TraduccionMaxCaracteres))
	}

	clave := claveTraduccion(peticion.Destino, peticion.Lineas)
	if guardada, ok := l.leerTraduccion(clave); ok {
		web.EnviarJSON(w, http.StatusOK, guardada, nil)
		return nil
	}

	var respuesta respuestaTraduccion
	if peticion.Destino == "" {
		respuesta = respuestaTraduccion{
			Origen:  l.detectar(r.Context(), peticion.Lineas),
			Destino: "",
			Lineas:  make([]string, 0),
		}
	} else {
		origen, lineas, err := l.traducirTodo(r.Context(), peticion.Destino, peticion.Lineas)
		if err != nil {
			if r.Context().Err() != nil {
				return r.Context().Err()
			}
			return fallo.Nuevo(http.StatusBadGateway, "No se pudo traducir: "+err.Error())
		}
		respuesta = respuestaTraduccion{Origen: origen, Destino: peticion.Destino, Lineas: lineas}
	}
	if r.Context().Err() != nil {
		return r.Context().Err()
	}

	l.guardarTraduccion(clave, respuesta)
	web.EnviarJSON(w, http.StatusOK, respuesta, nil)
	return nil
}

// detectar pide a Google que detecte el idioma de la letra. Un fallo no es un
// error: se responde con origen vacío y no se prueba MyMemory.
func (l *Letras) detectar(ctx context.Context, lineas []string) string {
	partes := make([]string, 0, len(lineas))
	for _, linea := range lineas {
		if js.Recortar(linea) != "" {
			partes = append(partes, linea)
		}
	}
	if len(partes) == 0 {
		return ""
	}
	texto := recortarRunas(strings.Join(partes, "\n"), TraduccionDeteccion)
	_, origen, err := l.pedirGoogle(ctx, "en", texto)
	if err != nil {
		log.Printf("[letras] traducción: Google falló: %v", causaDe(err))
		return ""
	}
	return origen
}

// traducirTodo traduce las líneas no vacías y deja las vacías como estaban.
func (l *Letras) traducirTodo(ctx context.Context, destino string, lineas []string) (string, []string, error) {
	indices := make([]int, 0, len(lineas))
	for i, linea := range lineas {
		if js.Recortar(linea) != "" {
			indices = append(indices, i)
		}
	}
	salida := make([]string, len(lineas))
	if len(indices) == 0 {
		return "", salida, nil
	}

	origen, identidad, err := l.traducirConGoogle(ctx, destino, lineas, indices, salida)
	if err == nil {
		if identidad {
			return origen, append([]string(nil), lineas...), nil
		}
		return origen, salida, nil
	}
	log.Printf("[letras] traducción: Google falló: %v", causaDe(err))

	for _, idx := range indices {
		salida[idx], err = l.traducirConMyMemory(ctx, destino, lineas[idx])
		if err != nil {
			return "", nil, err
		}
	}
	return "", salida, nil
}

// traducirConGoogle reparte las líneas en trozos de TraduccionTrozo runas y los
// traduce en orden. El tercer valor dice que el idioma detectado es el mismo
// que el de destino y hay que devolver las líneas originales.
func (l *Letras) traducirConGoogle(ctx context.Context, destino string, lineas []string, indices []int, salida []string) (string, bool, error) {
	origen := ""
	for _, trozo := range agruparLineas(indices, lineas) {
		texto, detectado, err := l.pedirGoogle(ctx, destino, trozo.texto)
		if err != nil {
			return "", false, err
		}
		if origen == "" {
			origen = detectado
		}
		if mismoIdioma(origen, destino) {
			return origen, true, nil
		}
		piezas := strings.Split(texto, "\n")
		if len(piezas) == len(trozo.indices) {
			for j, idx := range trozo.indices {
				salida[idx] = strings.TrimSpace(piezas[j])
			}
			continue
		}
		for _, idx := range trozo.indices {
			texto, detectado, err := l.pedirGoogle(ctx, destino, lineas[idx])
			if err != nil {
				return "", false, err
			}
			if origen == "" {
				origen = detectado
			}
			if mismoIdioma(origen, destino) {
				return origen, true, nil
			}
			salida[idx] = strings.TrimSpace(texto)
		}
	}
	return origen, false, nil
}

// traducirConMyMemory traduce una línea, partiéndola si pasa del máximo.
func (l *Letras) traducirConMyMemory(ctx context.Context, destino, linea string) (string, error) {
	piezas := trocearMyMemory(linea)
	traducidas := make([]string, 0, len(piezas))
	for _, pieza := range piezas {
		texto, err := l.pedirMyMemory(ctx, destino, pieza)
		if err != nil {
			return "", err
		}
		traducidas = append(traducidas, texto)
	}
	return strings.Join(traducidas, " "), nil
}

// pedirGoogle hace una petición a translate_a/single y devuelve el texto
// traducido y el idioma detectado ("" si no viene).
func (l *Letras) pedirGoogle(ctx context.Context, destino, texto string) (string, string, error) {
	ctx, cancelar := context.WithTimeout(ctx, l.plazoTraduccion)
	defer cancelar()

	direccion := l.BaseGoogle + "/translate_a/single?client=gtx&sl=auto&tl=" +
		url.QueryEscape(destino) + "&dt=t&q=" + url.QueryEscape(texto)
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return "", "", err
	}
	peticion.Header.Set("User-Agent", "lauds")

	respuesta, err := l.HTTP.Do(peticion)
	if err != nil {
		return "", "", err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("Google respondió %d", respuesta.StatusCode)
	}
	cuerpo, err := io.ReadAll(io.LimitReader(respuesta.Body, TraduccionMaxRespuesta+1))
	if err != nil {
		return "", "", err
	}
	if len(cuerpo) > TraduccionMaxRespuesta {
		return "", "", errors.New("respuesta de Google demasiado grande")
	}

	var datos respuestaGoogle
	if err := json.Unmarshal(cuerpo, &datos); err != nil {
		return "", "", err
	}
	if len(datos) == 0 {
		return "", "", errors.New("respuesta de Google sin datos")
	}
	segmentos, ok := datos[0].([]any)
	if !ok {
		return "", "", errors.New("respuesta de Google sin segmentos")
	}
	var textoTraducido strings.Builder
	for _, segmento := range segmentos {
		partes, ok := segmento.([]any)
		if !ok || len(partes) == 0 {
			return "", "", errors.New("segmento de Google no válido")
		}
		parte, ok := partes[0].(string)
		if !ok {
			return "", "", errors.New("segmento de Google no válido")
		}
		textoTraducido.WriteString(parte)
	}
	if textoTraducido.Len() == 0 {
		return "", "", errors.New("respuesta de Google vacía")
	}

	origen := ""
	if len(datos) > 2 {
		if s, ok := datos[2].(string); ok {
			origen = s
		}
	}
	return textoTraducido.String(), origen, nil
}

// pedirMyMemory hace una petición a /get de MyMemory y descodifica las
// entidades HTML de la respuesta.
func (l *Letras) pedirMyMemory(ctx context.Context, destino, texto string) (string, error) {
	ctx, cancelar := context.WithTimeout(ctx, l.plazoTraduccion)
	defer cancelar()

	direccion := l.BaseMyMemory + "/get?q=" + url.QueryEscape(texto) +
		"&langpair=" + url.QueryEscape("Autodetect|"+destino)
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return "", err
	}
	peticion.Header.Set("User-Agent", "lauds")

	respuesta, err := l.HTTP.Do(peticion)
	if err != nil {
		return "", fmt.Errorf("MyMemory no respondió: %s", causaDe(err))
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return "", fmt.Errorf("MyMemory respondió %d", respuesta.StatusCode)
	}
	cuerpo, err := io.ReadAll(io.LimitReader(respuesta.Body, TraduccionMaxRespuesta+1))
	if err != nil {
		return "", errors.New("respuesta de MyMemory ilegible")
	}
	if len(cuerpo) > TraduccionMaxRespuesta {
		return "", errors.New("respuesta de MyMemory demasiado grande")
	}

	var datos respuestaMyMemory
	if err := json.Unmarshal(cuerpo, &datos); err != nil {
		return "", errors.New("respuesta de MyMemory ilegible")
	}
	if !esEstado200(datos.ResponseStatus) {
		return "", fmt.Errorf("MyMemory no dio una traducción (responseStatus %v)", datos.ResponseStatus)
	}
	textoTraducido := textoDe(datos.ResponseData.TranslatedText)
	if textoTraducido == "" {
		return "", errors.New("MyMemory devolvió una traducción vacía")
	}
	return descodificarEntidades(textoTraducido), nil
}

// agruparLineas reparte las líneas no vacías en trozos de como mucho
// TraduccionTrozo runas unidas por "\n"; una línea más larga va sola.
func agruparLineas(indices []int, lineas []string) []trozoGoogle {
	trozos := make([]trozoGoogle, 0)
	var partes []string
	var enTrozo []int
	longitud := 0
	cerrar := func() {
		if len(enTrozo) == 0 {
			return
		}
		trozos = append(trozos, trozoGoogle{texto: strings.Join(partes, "\n"), indices: enTrozo})
		partes = nil
		enTrozo = nil
		longitud = 0
	}
	for _, idx := range indices {
		linea := lineas[idx]
		n := utf8.RuneCountInString(linea)
		if n > TraduccionTrozo {
			cerrar()
			trozos = append(trozos, trozoGoogle{texto: linea, indices: []int{idx}})
			continue
		}
		extra := n
		if len(partes) > 0 {
			extra++
		}
		if longitud+extra > TraduccionTrozo {
			cerrar()
			extra = n
		}
		partes = append(partes, linea)
		enTrozo = append(enTrozo, idx)
		longitud += extra
	}
	cerrar()
	return trozos
}

// trocearMyMemory parte una línea de más de TraduccionMyMemoryMax runas por el
// último espacio anterior al límite o por el límite.
func trocearMyMemory(linea string) []string {
	runas := []rune(linea)
	trozos := make([]string, 0)
	for len(runas) > TraduccionMyMemoryMax {
		corte := TraduccionMyMemoryMax
		separado := false
		for i := corte - 1; i > 0; i-- {
			if runas[i] == ' ' {
				corte = i
				separado = true
				break
			}
		}
		trozos = append(trozos, string(runas[:corte]))
		if separado {
			runas = runas[corte+1:]
		} else {
			runas = runas[corte:]
		}
	}
	return append(trozos, string(runas))
}

// recortarRunas deja los primeros maximo caracteres de s.
func recortarRunas(s string, maximo int) string {
	runas := []rune(s)
	if len(runas) <= maximo {
		return s
	}
	return string(runas[:maximo])
}

// mismoIdioma compara la parte antes de "-", en minúsculas.
func mismoIdioma(a, b string) bool {
	return baseIdioma(a) == baseIdioma(b)
}

// baseIdioma quita la variante de un código de idioma y lo pasa a minúsculas.
func baseIdioma(codigo string) string {
	if i := strings.IndexByte(codigo, '-'); i >= 0 {
		codigo = codigo[:i]
	}
	return strings.ToLower(codigo)
}

// esEstado200 reconoce el 200 de MyMemory, que llega como número o texto.
func esEstado200(v any) bool {
	switch x := v.(type) {
	case float64:
		return x == 200
	case string:
		return x == "200"
	default:
		return false
	}
}

// descodificarEntidades deshace las entidades HTML que mete MyMemory. El orden
// importa: "&amp;" va al final para no deshacer dos veces.
func descodificarEntidades(s string) string {
	s = strings.ReplaceAll(s, "&#39;", "'")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	return strings.ReplaceAll(s, "&amp;", "&")
}

// causaDe quita la URL de un error de red para no repetir la consulta.
func causaDe(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err.Error()
	}
	return err.Error()
}

// claveTraduccion es destino + NUL + el sha256 de las líneas unidas por "\n".
func claveTraduccion(destino string, lineas []string) string {
	suma := sha256.Sum256([]byte(strings.Join(lineas, "\n")))
	return destino + "\x00" + hex.EncodeToString(suma[:])
}

// leerTraduccion devuelve la respuesta guardada para clave, si la hay.
func (l *Letras) leerTraduccion(clave string) (respuestaTraduccion, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	valor, ok := l.trad[clave]
	return valor, ok
}

// guardarTraduccion guarda la respuesta y echa la más antigua si está llena.
func (l *Letras) guardarTraduccion(clave string, valor respuestaTraduccion) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.trad[clave]; ok {
		l.trad[clave] = valor
		return
	}
	if len(l.trad) >= TraduccionCache {
		delete(l.trad, l.ordenTrad[0])
		l.ordenTrad = l.ordenTrad[1:]
	}
	l.ordenTrad = append(l.ordenTrad, clave)
	l.trad[clave] = valor
}
