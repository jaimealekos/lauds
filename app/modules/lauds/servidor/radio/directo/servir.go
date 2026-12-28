// Servir atiende a un oyente HTTP de una emisora: se une al sintonizador (o lo
// crea), espera a que haya audio, manda las cabeceras y va volcando los bloques
// desde la posición del retraso pedido hasta que el cliente se va o el
// sintonizador se para. La contabilidad del tiempo escuchado también vive aquí.
package directo

import (
	"net/http"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// periodoTiempo es cada cuánto se cuenta el tiempo escuchado. Es una variable
// (no constante) para que las pruebas puedan acortarla.
var periodoTiempo = 60 * time.Second

// plazoEscritura es el plazo máximo de cada escritura al oyente: si el cliente
// se queda mudo, la escritura falla y el oyente se da de baja.
const plazoEscritura = 30 * time.Second

// colchonPuestaAlDia es el audio que se manda a velocidad de línea al empezar a
// servir con retraso, para que el navegador tenga colchón.
const colchonPuestaAlDia = 10 * time.Second

// factorPuestaAlDia limita la puesta al día posterior a ese colchón.
const factorPuestaAlDia = 8

// Servir atiende GET /api/radio/:id/flujo. Crea o reutiliza el sintonizador de
// id (si la url cambió, lo reinicia), espera a tener audio (como mucho
// EsperaPrimera) y escribe el flujo desde ahora-retraso hasta que el cliente
// se va o el sintonizador muere. Devuelve error solo si no llegó a escribir
// cabeceras.
func (g *Gestor) Servir(w http.ResponseWriter, r *http.Request, id, url string, retraso time.Duration) error {
	s, err := g.obtener(id, url)
	if err != nil {
		return err
	}
	defer s.salir()

	espera := time.NewTimer(g.o.EsperaPrimera)
	defer espera.Stop()
	select {
	case <-s.listo:
	case <-r.Context().Done():
		return r.Context().Err()
	case <-s.terminado:
		return sinAudio(s)
	case <-espera.C:
		return sinAudio(s)
	}

	s.mu.Lock()
	codec := s.codec
	generacion := s.generacion
	s.mu.Unlock()

	seq, retrasoReal, ok := s.buf.posicion(retraso)
	if !ok {
		// No debería ocurrir tras «listo», pero sin bloque visible no hay
		// posición: se empieza por el primero.
		seq, retrasoReal = 0, 0
	}

	w.Header().Set("Content-Type", codec.TipoMIME())
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("X-Lauds-Retraso", strconv.FormatFloat(retrasoReal.Seconds(), 'f', 1, 64))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	inicio := g.o.Ahora()
	var enviado time.Duration
	desde := g.o.Ahora()
	ticker := time.NewTicker(periodoTiempo)
	defer ticker.Stop()
	// contar suma a AlTiempo el tramo de reloj pendiente y reanuda la cuenta.
	contar := func() {
		ahora := g.o.Ahora()
		if g.o.AlTiempo != nil && ahora.After(desde) {
			g.o.AlTiempo(id, desde, ahora)
		}
		desde = ahora
	}
	defer contar()

	for {
		// Si el codec cambió al reconectar, el MIME ya enviado no sirve:
		// este oyente termina y volverá a pedir con el codec nuevo.
		if s.generacionCodec() != generacion {
			return nil
		}
		// El aviso se toma antes de mirar el búfer para no perder el cierre
		// de un bloque que llegue entre la consulta y la espera.
		aviso := s.buf.esperar()
		b, sig, hay := s.buf.bloqueDesde(seq)
		// bloqueDesde devuelve el primero si ese seq ya no está. Si es anterior
		// al pedido, aún no ha llegado el bloque nuevo: toca esperar.
		if hay && b.seq >= seq {
			if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(plazoEscritura)); err != nil {
				return nil
			}
			if _, err := w.Write(b.datos); err != nil {
				return nil
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			enviado += b.dur
			if pausa := pausaPuestaAlDia(enviado, g.o.Ahora().Sub(inicio)); pausa > 0 {
				time.Sleep(pausa)
			}
			seq = sig
			continue
		}
		select {
		case <-aviso:
		case <-r.Context().Done():
			return nil
		case <-s.terminado:
			return nil
		case <-ticker.C:
			contar()
		}
	}
}

// pausaPuestaAlDia devuelve cuánto esperar antes de seguir escribiendo para no
// poner al día más rápido que factorPuestaAlDia× el tiempo real, una vez pasado
// el colchón inicial. Devuelve 0 si no hay que esperar.
func pausaPuestaAlDia(enviado, transcurrido time.Duration) time.Duration {
	permitido := colchonPuestaAlDia + time.Duration(factorPuestaAlDia)*transcurrido
	if enviado <= permitido {
		return 0
	}
	return (enviado-colchonPuestaAlDia)/time.Duration(factorPuestaAlDia) - transcurrido
}

// sinAudio construye el 504 de «la emisora no envía audio», con el último error
// de la fuente si lo hubo.
func sinAudio(s *sintonizador) error {
	s.mu.Lock()
	err := s.ultimoError
	s.mu.Unlock()
	detalle := "sin respuesta"
	if err != nil {
		detalle = err.Error()
	}
	return fallo.Nuevo(504, "La emisora no envía audio ("+detalle+")")
}
