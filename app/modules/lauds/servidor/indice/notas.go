// Las notas y las escuchas puestas desde lauds, aplicadas a la caché sin
// reconstruirla.
//
// El PUT o el scrobble a Plex ya se hizo; Plex tarda un momento en devolver la
// nota o la escucha en las siguientes peticiones, así que se apunta aquí y se
// parchea el índice cacheado. Se lanza sin esperar: la respuesta al navegador no
// tiene que pagar el parseo y la recompresión del índice entero. Los parches de
// una misma entrada van de uno en uno; si llega otra nota o escucha mientras se
// parchea, se marca pendiente y el parche en marcha se repite una vez con todas.
package indice

import (
	"encoding/json"
	"log"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// cargaParche es el JSON del índice tal como se parchea: todo lo que no son
// las pistas se conserva crudo, para no cambiar nada de un índice que pudo
// escribir Node. Con omitempty, una clave ausente sigue ausente y un null
// sigue siendo null.
type cargaParche struct {
	Servidor     json.RawMessage `json:"server,omitempty"`
	Seccion      json.RawMessage `json:"section,omitempty"`
	ConstruidoEn json.RawMessage `json:"builtAt,omitempty"`
	Total        json.RawMessage `json:"totalSize,omitempty"`
	Pistas       []modelo.Pista  `json:"tracks"`
	Albumes      json.RawMessage `json:"albums,omitempty"`
	Artistas     json.RawMessage `json:"artists,omitempty"`
}

// ApuntarNota es la parte de PUT /api/rate/:key que sigue al PUT a Plex:
// apunta la nota de la pista (nil la quita) con el momento actual y lanza sin
// esperar el parche de los índices en caché del servidor.
func (a *Almacen) ApuntarNota(servidor plex.Servidor, clavePista int64, nota *float64) {
	var copia *float64
	if nota != nil {
		// El mapa nunca guarda el puntero de quien llama.
		valor := *nota
		copia = &valor
	}
	a.mu.Lock()
	a.notasDe(servidor.MachineID)[clavePista] = modelo.NotaReciente{Nota: copia, En: a.ahora()}
	a.mu.Unlock()
	a.lanzarParche(servidor)
}

// lanzarParche arranca el parche de cada entrada en caché del servidor. Coge
// a.mu de principio a fin; se llama con el cerrojo libre.
func (a *Almacen) lanzarParche(servidor plex.Servidor) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Sin crearlos: si no hay nada apuntado, no hay nada que parchear.
	notas := a.notas[servidor.MachineID]
	escuchas := a.escuchas[servidor.MachineID]
	if len(notas) == 0 && len(escuchas) == 0 {
		return
	}
	for k, e := range a.entradas {
		if k.maquina != servidor.MachineID {
			continue
		}
		a.parchearEntrada(servidor, k, e)
	}
}

// parchearEntrada decide si la entrada necesita un parche y lo arranca. Se
// llama con a.mu cogido.
func (a *Almacen) parchearEntrada(servidor plex.Servidor, k clave, e *entrada) {
	// Sin base no hay nada que parchear; con una construcción en marcha, ella
	// aplicará las notas y las escuchas.
	if e.base == nil || e.construccion != nil {
		return
	}
	if e.parcheando {
		e.parchePendiente = true
		return
	}
	e.parcheando = true
	a.fondo.Add(1)
	go a.parchear(servidor, k, e)
}

// parchear es el do … while de parchearEntrada, en su gorrutina.
func (a *Almacen) parchear(servidor plex.Servidor, k clave, e *entrada) {
	defer a.fondo.Done()
	for {
		a.mu.Lock()
		e.parchePendiente = false
		if e.base == nil || e.construccion != nil {
			e.parcheando = false
			a.mu.Unlock()
			return
		}
		a.mu.Unlock()

		err := a.parchearUnaVez(servidor, k, e)
		if err != nil {
			log.Printf("[index] fallo parcheando la caché: %v", err)
			a.mu.Lock()
			e.parcheando = false
			a.mu.Unlock()
			return
		}

		a.mu.Lock()
		// Mirar el pendiente y bajar parcheando van en la misma sección
		// crítica: si no, una nota o una escucha que llegara entre las dos se
		// perdería.
		if e.parchePendiente {
			a.mu.Unlock()
			continue
		}
		e.parcheando = false
		a.mu.Unlock()
		return
	}
}

// parchearUnaVez aplica las notas y las escuchas a la base y recalcula el
// publicado desde la base y la capa. El trabajo pesado va fuera de a.mu; al
// volver se comprueba la generación y, si cambió, se descarta y se repite. Las
// notas y las escuchas nunca tocan builtAt ni revisadoEn: falsearlos congela el
// índice.
func (a *Almacen) parchearUnaVez(servidor plex.Servidor, k clave, e *entrada) error {
	// a.escritura serializa todo lo que publica o escribe una base. Se coge
	// antes del trabajo pesado: así builtAt y la base no cambian mientras se
	// calcula, y la capa (que no necesita este cerrojo) se vigila con la
	// generación.
	a.escritura.Lock()
	defer a.escritura.Unlock()

	kr := claveRutas{maquina: k.maquina, seccion: k.seccion}
	for {
		a.mu.Lock()
		base := e.base
		generacion := e.generacion
		capa := append([]cambioRuta(nil), a.rutas[kr]...)
		construidoEn := e.construidoEn
		a.mu.Unlock()
		a.enCostura(costuraParche)

		datos, err := descomprimirGZ(base)
		if err != nil {
			return err
		}
		var c cargaParche
		if err := json.Unmarshal(datos, &c); err != nil {
			return err
		}

		a.mu.Lock()
		if a.entradas[k] != e || e.construccion != nil {
			a.mu.Unlock()
			return nil
		}
		n := modelo.AplicarNotas(c.Pistas, a.notas[servidor.MachineID], 0)
		n += modelo.AplicarEscuchas(c.Pistas, a.escuchas[servidor.MachineID], 0)
		a.mu.Unlock()
		if n == 0 {
			return nil
		}

		nuevaBase, err := comprimir(c)
		if err != nil {
			return err
		}
		publicada, err := a.publicar(nuevaBase, capa, construidoEn, a.windows)
		if err != nil {
			return err
		}
		etag := etagDe(publicada)

		a.mu.Lock()
		vigente := a.entradas[k] == e && e.construccion == nil && e.generacion == generacion
		if !vigente {
			reemplazada := a.entradas[k] != e || e.construccion != nil
			a.mu.Unlock()
			if reemplazada {
				return nil
			}
			continue
		}
		e.base = nuevaBase
		e.gz = publicada
		e.etag = etag
		// Las notas y las escuchas no cambian rutas: el mapa de partes sigue valiendo.
		partesAlDia := e.partesGeneracion == e.generacion
		e.generacion++
		if partesAlDia {
			e.partesGeneracion = e.generacion
		}
		a.mu.Unlock()

		if err := disco.EscribirAtomico(a.rutaFichero(servidor, k.seccion, k.huella), nuevaBase); err != nil {
			log.Printf("[index] no se pudo guardar en disco el índice parcheado: %v", err)
		}
		return nil
	}
}
