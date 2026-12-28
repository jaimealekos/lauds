// Modo Hit&Run: conectar a Soulseek solo cuando una petición necesita la red y
// desconectar tras N minutos sin actividad. El modo «siempre» no pasa por aquí
// salvo para marcar actividad.
//
// El vigilante lee el modo de los ajustes en cada vuelta y no desmonta el
// motor al cambiar de modo: los trabajos no se pierden.
package soulseek

import (
	"context"
	"log"
	"net/http"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/soulseek/sesion"
)

const (
	// modoHitRun es el valor de soulseekModo que conecta bajo demanda.
	modoHitRun = "hitrun"
	// plazoConectarHitRun es lo máximo que asegurar espera a que conecte. Es
	// mayor que el plazo del login de la sesión (sesion.TiempoLoginPorDefecto, 30 s) para no
	// cortar un login lento que está a punto de entrar.
	plazoConectarHitRun = 45 * time.Second
	// intervaloHitRun es cada cuánto revisa el vigilante el modo y la
	// inactividad (inyectable en pruebas por Rutas.intervaloHitRun).
	intervaloHitRun = 15 * time.Second
	// pasoHitRun es el sondeo del estado mientras asegurar espera.
	pasoHitRun = 200 * time.Millisecond
	// ventanaTraficoHitRun es cuánto vale como actividad un byte recibido: una
	// descarga que lleva más tiempo esperando en una cola ajena ya no mantiene
	// la conexión abierta.
	ventanaTraficoHitRun = 2 * time.Minute
)

// esHitRun dice si el módulo está en modo Hit&Run, según los ajustes vivos.
func (r *Rutas) esHitRun() bool {
	return r.ajustes().SoulseekModo == modoHitRun
}

// asegurar deja la conexión lista para una petición que necesita la red: marca
// actividad y, en Hit&Run, conecta y espera hasta plazoHitRun. En modo
// «siempre» no reconecta. `metodo` y `ruta` solo dejan en el log qué petición
// pidió la conexión (diagnóstico de la tarea 37).
func (r *Rutas) asegurar(ctx context.Context, metodo, ruta string) error {
	hitrun := r.esHitRun()

	r.mu.Lock()
	m := r.motor
	if m != nil {
		m.ultimaActividad = r.ahora()
		// La bandera de «desconectado a mano» solo se perdona en Hit&Run.
		if hitrun {
			m.desconectadoAMano = false
		}
	}
	r.mu.Unlock()
	if m == nil {
		return fallo.Nuevo(http.StatusConflict, mensajeNoConectado)
	}

	if conexion, _ := m.sesion.Estado(); conexion == sesion.Conectado {
		r.trabajos.ReanudarRed()
		return nil
	}
	if !hitrun {
		return fallo.Nuevo(http.StatusServiceUnavailable, mensajeNoConectado)
	}

	log.Printf("[soulseek] conexión pedida por %s %s", metodo, ruta)
	// La abre Hit&Run, no «Conectar»: la inactividad sí la cortará.
	r.mu.Lock()
	m.abiertaAMano = false
	r.mu.Unlock()
	m.sesion.Reconectar()
	fin := time.Now().Add(r.plazoHitRun)
	for time.Now().Before(fin) {
		if conexion, _ := m.sesion.Estado(); conexion == sesion.Conectado {
			r.trabajos.ReanudarRed()
			return nil
		}
		select {
		case <-ctx.Done():
			// La petición se fue: mismo trato que al vencer el plazo.
			return cerrarEspera(m)
		case <-time.After(pasoHitRun):
		}
	}
	return cerrarEspera(m)
}

// cerrarEspera resuelve una espera de asegurar que no acabó en Conectado: un
// login aún Conectando no se corta (el vigilante la cerrará por inactividad si
// acaba entrando) y la petición debe reintentarlo; si no, se desconecta para no
// reintentar en segundo plano y se devuelve el motivo del fallo.
func cerrarEspera(m *motor) error {
	conexion, motivo := m.sesion.Estado()
	if conexion == sesion.Conectando {
		return fallo.Nuevo(http.StatusServiceUnavailable, mensajeSigueConectando)
	}
	// El motivo se lee antes de Desconectar, que lo borra.
	m.desconectar()
	if motivo == "" {
		motivo = "tiempo agotado"
	}
	return fallo.Nuevo(http.StatusServiceUnavailable, "No se pudo conectar a Soulseek: "+motivo)
}

// tocar marca actividad en el motor actual.
func (r *Rutas) tocar() {
	r.mu.Lock()
	if m := r.motor; m != nil {
		m.ultimaActividad = r.ahora()
	}
	r.mu.Unlock()
}

// tocarSiHayAlgoVivo marca actividad solo si hay una búsqueda o un trabajo en
// curso: una pestaña abierta sin nada en marcha no mantiene la conexión.
func (r *Rutas) tocarSiHayAlgoVivo() {
	m := r.motorActual()
	if m == nil || !r.hayAlgoEnCurso(m) {
		return
	}
	r.tocar()
}

// hayAlgoEnCurso dice si hay búsquedas vivas o trabajos con tráfico real. Un
// trabajo que solo espera en la cola de otro usuario no cuenta: la conexión no
// le sirve de nada hasta que el par le dé turno.
func (r *Rutas) hayAlgoEnCurso(m *motor) bool {
	if m.buscador.Activas() > 0 {
		return true
	}
	return r.trabajos.HayTrafico(ventanaTraficoHitRun)
}

// vigilarHitRun revisa el modo y la inactividad cada intervaloHitRun.
func (r *Rutas) vigilarHitRun(ctx context.Context) {
	defer r.fondo.Done()
	reloj := time.NewTicker(r.intervaloHitRun)
	defer reloj.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-reloj.C:
			r.revisarHitRun()
		}
	}
}

// revisarHitRun aplica el modo actual: reconecta al volver a «siempre» y
// desconecta en «hitrun» tras los minutos sin actividad.
func (r *Rutas) revisarHitRun() {
	aj := r.ajustes()

	r.mu.Lock()
	m := r.motor
	if m == nil {
		r.mu.Unlock()
		return
	}
	cambioModo := aj.SoulseekModo != m.modo
	if cambioModo {
		m.modo = aj.SoulseekModo
		// Al cambiar de modo la inactividad empieza a contar desde cero.
		m.ultimaActividad = r.ahora()
	}
	// Los ajustes vivos son la única fuente del modo.
	modo := aj.SoulseekModo
	manual := m.desconectadoAMano
	fijada := m.abiertaAMano
	r.mu.Unlock()

	conexion, _ := m.sesion.Estado()
	// Al volver la conexión se retoman los trabajos que Hit&Run dejó en cola.
	if conexion == sesion.Conectado {
		r.trabajos.ReanudarRed()
	}

	if modo != modoHitRun {
		// De hitrun a siempre: reconecta si no se desconectó a mano.
		if cambioModo {
			if conexion == sesion.Desconectado && !manual {
				m.sesion.Reconectar()
			}
		}
		return
	}

	if conexion != sesion.Conectado {
		return
	}
	// Una conexión abierta con «Conectar» solo la cierra «Desconectar».
	if fijada || r.hayAlgoEnCurso(m) {
		return
	}
	minutos := aj.SoulseekMinutosInactividad
	// Releer la actividad con el cerrojo tomado: si una petición la marcó
	// entre la comprobación y ahora, no se desconecta.
	r.mu.Lock()
	if r.motor != m {
		r.mu.Unlock()
		return
	}
	if r.ahora().Sub(m.ultimaActividad) >= time.Duration(minutos)*time.Minute {
		m.desconectar()
		r.mu.Unlock()
		log.Printf("[soulseek] Hit&Run: desconectado tras %d min sin actividad", minutos)
		return
	}
	r.mu.Unlock()
}
