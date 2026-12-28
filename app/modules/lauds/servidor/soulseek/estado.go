package soulseek

import (
	"log"
	"net/http"

	"lauds/modules/lauds/servidor/soulseek/sesion"
	"lauds/modules/lauds/servidor/web"
)

// Estado es lo que ve la interfaz de la conexión y de las descargas.
type Estado struct {
	Activo             bool    `json:"activo"`
	Conexion           string  `json:"conexion"` // apagado|sin-cuenta|conectando|conectado|reintentando|expulsado|credenciales|desconectado|caido
	Usuario            string  `json:"usuario"`
	Puerto             int     `json:"puerto"`
	Error              string  `json:"error"`
	Activos            int     `json:"activos"`
	Progreso           float64 `json:"progreso"`
	Modo               string  `json:"modo"`               // siempre|hitrun
	MinutosInactividad int     `json:"minutosInactividad"` // solo en hitrun
}

// estado arma el Estado actual.
func (r *Rutas) estado() Estado {
	aj := r.ajustes()
	r.mu.Lock()
	cuenta := r.cuenta
	m := r.motor
	errMontaje := r.errMontaje
	r.mu.Unlock()

	e := Estado{Activo: aj.SoulseekActivo, Usuario: cuenta.Usuario, Puerto: aj.SoulseekPuerto,
		Modo: aj.SoulseekModo, MinutosInactividad: aj.SoulseekMinutosInactividad}
	e.Activos, e.Progreso = r.trabajos.Resumen()
	switch {
	case !aj.SoulseekActivo:
		e.Conexion = string(sesion.Apagado)
	case !cuenta.completa():
		e.Conexion = "sin-cuenta"
	case m == nil && errMontaje != "":
		e.Conexion, e.Error = string(sesion.Caido), errMontaje
	case m == nil:
		e.Conexion = string(sesion.Conectando)
	default:
		conexion, mensaje := m.sesion.Estado()
		e.Conexion, e.Error = string(conexion), mensaje
		e.Puerto = m.red.Puerto()
	}
	return e
}

// estadoRuta atiende GET /api/soulseek/estado: solo exige sesión.
func (r *Rutas) estadoRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.sesiones.Servidor(req); err != nil {
		return err
	}
	r.tocarSiHayAlgoVivo()
	web.EnviarJSON(w, http.StatusOK, r.estado(), nil)
	return nil
}

// conectarRuta atiende POST /api/soulseek/conectar: sin motor lo monta (si
// toca) olvidando el error anterior; con motor borra la desconexión a mano,
// marca actividad y reconecta. En Hit&Run responde al momento con el estado
// (conectando): el navegador ya sondea hasta verlo conectado o con su error, así
// que un login lento no bloquea la petición.
func (r *Rutas) conectarRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	m := r.motorActual()
	if m == nil {
		r.aplicar()
		m = r.motorActual()
	}
	if m != nil {
		if conexion, _ := m.sesion.Estado(); conexion != sesion.Conectado {
			log.Printf("[soulseek] conexión pedida por %s %s", req.Method, req.URL.Path)
		}
		r.mu.Lock()
		m.desconectadoAMano = false
		m.abiertaAMano = true
		m.ultimaActividad = r.ahora()
		r.mu.Unlock()
		m.sesion.Reconectar()
	}
	web.EnviarJSON(w, http.StatusOK, r.estado(), nil)
	return nil
}

// desconectarRuta atiende POST /api/soulseek/desconectar: cierra la sesión y la
// deja quieta en Desconectado, sin reintentos, hasta POST conectar. Mismas
// comprobaciones que conectar; responde 200 Estado.
func (r *Rutas) desconectarRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	if m := r.motorActual(); m != nil {
		r.mu.Lock()
		// A mano: en «siempre» no se reconecta solo al cambiar de modo.
		m.desconectadoAMano = true
		m.abiertaAMano = false
		r.mu.Unlock()
		m.desconectar()
	}
	web.EnviarJSON(w, http.StatusOK, r.estado(), nil)
	return nil
}
