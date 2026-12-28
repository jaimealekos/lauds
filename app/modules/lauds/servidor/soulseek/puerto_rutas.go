package soulseek

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

// PlazoComprobarPuerto es el tope de la comprobación de si el puerto de
// escucha está abierto desde fuera.
const PlazoComprobarPuerto = 30 * time.Second

// margenLlegadaPrueba es lo que se espera, tras una respuesta «abierto», a que
// la conexión de prueba del servicio llegue a nuestra escucha. Si no llega en
// ese margen, el puerto va a otra máquina u otro programa aunque el servicio
// diga que está abierto.
const margenLlegadaPrueba = time.Second

// pasoLlegadaPrueba es cada cuánto se mira el contador de entrantes durante
// margenLlegadaPrueba.
const pasoLlegadaPrueba = 50 * time.Millisecond

// URLPruebaPuertoPorDefecto es el servicio de los autores de Soulseek que
// intenta conectar con la IP pública desde la que llega la petición y responde
// si el puerto está abierto. El puerto se pide en `?port=`.
const URLPruebaPuertoPorDefecto = "https://www.slsknet.org/porttest.php"

// topeCuerpoPruebaPuerto es lo máximo que se lee de la respuesta del servicio:
// una página de resultado es pequeña; más que esto es una respuesta rara.
const topeCuerpoPruebaPuerto = 1 << 20

// Textos de los errores de la comprobación de puerto. Llevan los datos con
// fmt.Sprintf: el servicio es configurable, así que el mensaje lo nombra.
const (
	mensajeSinMotorPuerto     = "Soulseek no está escuchando en ningún puerto: activa el módulo y guarda la cuenta"
	mensajePuertoURL          = "No se pudo comprobar el puerto: la URL del servicio no se puede interpretar: %s (%v)"
	mensajePuertoSinRespuesta = "No se pudo comprobar el puerto: %s no respondió en %d s"
	mensajePuertoFormato      = "No se pudo comprobar el puerto: la respuesta de %s no tiene el formato esperado"
	mensajePuertoEstado       = "No se pudo comprobar el puerto: %s respondió con estado %d"
	mensajePuertoContacto     = "No se pudo comprobar el puerto: no se pudo contactar con %s: %v"
	mensajePuertoOtro         = "No se pudo comprobar el puerto: %s comprobó el %d, no el %d"
)

var (
	reEtiquetasHTML = regexp.MustCompile(`<[^>]*>`)
	rePuertoPrueba  = regexp.MustCompile(`(?i)Port:\s*(\d+)/tcp\s+(open|closed)`)
	reIPPrueba      = regexp.MustCompile(`(?i)IP:\s*([0-9A-Fa-f.:]+)`)
)

// resultadoPuerto es la respuesta de POST /api/soulseek/puerto/comprobar.
// Ajeno avisa de que el servicio ve el puerto abierto pero la conexión de
// prueba no llegó a este lauds: el router la manda a otra máquina u otro
// programa. Límite conocido: la ventana empieza antes de pedir la prueba al
// servicio, así que una conexión de otro par durante esa petición o la espera
// también cuenta como llegada y da un falso «llega aquí».
type resultadoPuerto struct {
	Abierto bool   `json:"abierto"`
	Ajeno   bool   `json:"ajeno"`
	Puerto  int    `json:"puerto"`
	IP      string `json:"ip"`
}

// comprobarPuertoRuta atiende POST /api/soulseek/puerto/comprobar: el servicio
// externo intenta conectar con el puerto de escucha y se cuenta lo que diga.
func (r *Rutas) comprobarPuertoRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	r.mu.Lock()
	m := r.motor
	errMontaje := r.errMontaje
	r.mu.Unlock()
	if m == nil {
		if errMontaje != "" {
			return fallo.Nuevo(http.StatusConflict, errMontaje)
		}
		return fallo.Nuevo(http.StatusConflict, mensajeSinMotorPuerto)
	}
	ctx, cancelar := context.WithTimeout(req.Context(), r.plazoComprobarPuerto)
	defer cancelar()
	antes := m.red.Entrantes()
	res, err := r.comprobarPuerto(ctx, m.red.Puerto())
	if err != nil {
		return err
	}
	// Con el plazo agotado no se sabe si la prueba llegó: se queda en «abierto».
	if res.Abierto && !r.esperarLlegada(ctx, antes, m.red.Entrantes) && ctx.Err() == nil {
		res.Ajeno = true
	}
	web.EnviarJSON(w, http.StatusOK, res, nil)
	return nil
}

// esperarLlegada espera hasta margenComprobarPuerto, mirando cada
// pasoComprobarPuerto, a que el contador de entrantes suba por encima de antes.
// Devuelve false si no llegó ninguna conexión o si se agotó el contexto.
func (r *Rutas) esperarLlegada(ctx context.Context, antes uint64, entrantes func() uint64) bool {
	fin := time.Now().Add(r.margenComprobarPuerto)
	for {
		if entrantes() > antes {
			return true
		}
		if !time.Now().Before(fin) {
			return false
		}
		temporizador := time.NewTimer(r.pasoComprobarPuerto)
		select {
		case <-ctx.Done():
			temporizador.Stop()
			return false
		case <-temporizador.C:
		}
	}
}

// comprobarPuerto pide al servicio configurado que compruebe el puerto de
// escucha y traduce su respuesta. Todo lo que no sea una respuesta 200 con el
// formato esperado (red, plazo, estado raro, puerto que no es el pedido) es un
// 502 con el motivo.
func (r *Rutas) comprobarPuerto(ctx context.Context, puerto int) (resultadoPuerto, error) {
	servicio := r.urlPruebaPuerto
	host := hostDe(servicio)
	base, err := url.Parse(servicio)
	if err != nil {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoURL, servicio, err))
	}
	consulta := base.Query()
	consulta.Set("port", strconv.Itoa(puerto))
	base.RawQuery = consulta.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoContacto, host, err))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway,
				fmt.Sprintf(mensajePuertoSinRespuesta, host, int(r.plazoComprobarPuerto/time.Second)))
		}
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoContacto, host, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway,
			fmt.Sprintf(mensajePuertoEstado, host, resp.StatusCode))
	}
	cuerpo, err := io.ReadAll(io.LimitReader(resp.Body, topeCuerpoPruebaPuerto))
	if err != nil {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoContacto, host, err))
	}
	return interpretarPuerto(string(cuerpo), puerto, host)
}

// interpretarPuerto limpia las etiquetas HTML de la respuesta del servicio y
// saca de ahí si el puerto está abierto, el puerto que él comprobó y la IP
// pública. El puerto tiene que ser el pedido: si no, la respuesta no vale.
func interpretarPuerto(cuerpo string, puerto int, host string) (resultadoPuerto, error) {
	texto := reEtiquetasHTML.ReplaceAllString(cuerpo, " ")
	coincide := rePuertoPrueba.FindStringSubmatch(texto)
	if coincide == nil {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoFormato, host))
	}
	otro, err := strconv.Atoi(coincide[1])
	if err != nil || otro != puerto {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoOtro, host, otro, puerto))
	}
	ip := reIPPrueba.FindStringSubmatch(texto)
	if ip == nil {
		return resultadoPuerto{}, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf(mensajePuertoFormato, host))
	}
	return resultadoPuerto{Abierto: strings.EqualFold(coincide[2], "open"), Puerto: otro, IP: ip[1]}, nil
}

// hostDe saca el nombre del servicio de su URL, para los mensajes de error. Si
// no es una URL, devuelve la cadena tal cual.
func hostDe(direccion string) string {
	u, err := url.Parse(direccion)
	if err != nil || u.Host == "" {
		return direccion
	}
	return u.Host
}
