package almacen

import (
	"sort"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/feed"
)

// FusionarEpisodios sustituye la lista de episodios de un podcast por la que
// acaba de leerse del feed, guarda el ETag y el Last-Modified y devuelve cuántos
// eran nuevos (los que no estaban antes). Los que desaparecen del feed pero tienen
// descarga o estado guardado se conservan al final: un feed recortado no deja su
// audio huérfano. El id de un episodio se calcula en `feed` a partir del guid: si
// un episodio cambia de URL de audio pero conserva el guid, conserva su id y no
// vuelve a contar como nuevo.
func (a *Almacen) FusionarEpisodios(podcastID, etag, modificado string, leidos []feed.Episodio) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.podcastDe(podcastID); !ok {
		return 0, fallo.Nuevo(404, "Ese podcast ya no está en tus suscripciones")
	}

	antes := make(map[string]bool, len(a.episodios[podcastID].Episodios))
	for _, e := range a.episodios[podcastID].Episodios {
		antes[e.ID] = true
	}
	nuevos := 0
	for _, e := range leidos {
		if !antes[e.ID] {
			nuevos++
		}
	}

	fichero := FicheroEpisodios{
		ETag:       etag,
		Modificado: modificado,
		Leido:      a.ahora().Unix(),
		Episodios:  a.conDesaparecidos(podcastID, leidos),
	}
	if err := disco.GuardarJSON(a.rutaEpisodios(podcastID), fichero); err != nil {
		return 0, err
	}
	a.episodios[podcastID] = fichero
	return nuevos, nil
}

// conDesaparecidos añade a leidos los episodios guardados que ya no están en el
// feed y tienen descarga o estado. Nunca devuelve nil. Hay que tener el mutex.
func (a *Almacen) conDesaparecidos(podcastID string, leidos []feed.Episodio) []feed.Episodio {
	presentes := make(map[string]bool, len(leidos))
	for _, e := range leidos {
		presentes[e.ID] = true
	}
	resultado := append([]feed.Episodio{}, leidos...)
	for _, e := range a.episodios[podcastID].Episodios {
		if presentes[e.ID] {
			continue
		}
		_, descargado := a.descargas[e.ID]
		_, conEstado := a.estado.Episodios[e.ID]
		if descargado || conEstado {
			resultado = append(resultado, e)
		}
	}
	return resultado
}

// EpisodiosDe devuelve los episodios de un podcast con su estado calculado, tal
// y como los guarda el feed (del más nuevo al más viejo si el feed los ordena
// así). Quien los sirva decide el orden según los ajustes.
func (a *Almacen) EpisodiosDe(podcastID string) []EpisodioEstado {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.episodiosDe(podcastID)
}

// Episodio busca un episodio por su id en todos los podcasts. Devuelve también
// su podcast.
func (a *Almacen) Episodio(eid string) (EpisodioEstado, Podcast, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for pid, fichero := range a.episodios {
		for _, e := range fichero.Episodios {
			if e.ID == eid {
				podcast, _ := a.podcastDe(pid)
				return EpisodioEstado{Episodio: e, Estado: a.estadoDe(e)}, podcast, true
			}
		}
	}
	return EpisodioEstado{}, Podcast{}, false
}

// EstadoDe devuelve el estado de un episodio.
func (a *Almacen) EstadoDe(e feed.Episodio) EstadoEpisodio {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.estadoDe(e)
}

// Nuevos cuenta los episodios nuevos de un podcast.
func (a *Almacen) Nuevos(podcastID string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	nuevos := 0
	for _, e := range a.episodios[podcastID].Episodios {
		if a.estadoDe(e).Estado == EstadoNuevo {
			nuevos++
		}
	}
	return nuevos
}

// Novedades devuelve los episodios nuevos de todas las suscripciones, del más
// reciente al más viejo.
func (a *Almacen) Novedades() []EpisodioEstado {
	a.mu.Lock()
	defer a.mu.Unlock()
	var novedades []EpisodioEstado
	for pid := range a.episodios {
		for _, e := range a.episodiosDe(pid) {
			if e.Estado.Estado == EstadoNuevo {
				novedades = append(novedades, e)
			}
		}
	}
	ordenarPorFecha(novedades)
	return novedades
}

// Empezados devuelve los episodios empezados de todas las suscripciones, del
// último que se escuchó al primero.
func (a *Almacen) Empezados() []EpisodioEstado {
	a.mu.Lock()
	defer a.mu.Unlock()
	var empezados []EpisodioEstado
	for pid := range a.episodios {
		for _, e := range a.episodiosDe(pid) {
			if e.Estado.Estado == EstadoEmpezado {
				empezados = append(empezados, e)
			}
		}
	}
	sort.SliceStable(empezados, func(i, j int) bool {
		return empezados[i].Estado.Act > empezados[j].Estado.Act
	})
	return empezados
}

// EpisodiosFavoritos devuelve los episodios nuevos posteriores a `desde` de los
// podcasts marcados como favoritos, del más reciente al más viejo.
func (a *Almacen) EpisodiosFavoritos(desde int64) []EpisodioEstado {
	a.mu.Lock()
	defer a.mu.Unlock()
	var avisos []EpisodioEstado
	for _, p := range a.podcasts {
		if !p.Ajustes.Favorito {
			continue
		}
		for _, e := range a.episodiosDe(p.ID) {
			if e.Estado.Estado == EstadoNuevo && e.Fecha > desde {
				avisos = append(avisos, e)
			}
		}
	}
	ordenarPorFecha(avisos)
	return avisos
}

// Estados aplica un cambio en lote (PUT /api/podcasts/estado). `estado` y `pos`
// son opcionales; `pos` solo vale con un id. Al guardar una posición sin estado,
// un episodio nuevo o visto pasa a empezado (nunca se baja de escuchado).
func (a *Almacen) Estados(ids []string, estado *string, pos *int) (map[string]EstadoEpisodio, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(ids) == 0 {
		return nil, fallo.Nuevo(400, "No has indicado ningún episodio")
	}
	if pos != nil && len(ids) != 1 {
		return nil, fallo.Nuevo(400, "La posición solo se guarda de un episodio a la vez")
	}
	if estado != nil && !estadoValido(*estado) {
		return nil, fallo.Nuevo(400, "El estado tiene que ser nuevo, empezado o escuchado")
	}
	if pos != nil && *pos < 0 {
		return nil, fallo.Nuevo(400, "La posición no puede ser negativa")
	}

	nuevos := a.copiaEstados()
	resultado := make(map[string]EstadoEpisodio, len(ids))
	ahora := a.ahora().Unix()
	for _, eid := range ids {
		actual, ok := nuevos[eid]
		if !ok {
			actual = a.estadoPorID(eid)
		}
		if estado != nil {
			actual.Estado = *estado
		}
		if pos != nil {
			actual.Pos = *pos
			if estado == nil && actual.Estado != EstadoEscuchado {
				actual.Estado = EstadoEmpezado
			}
		}
		actual.Act = ahora
		nuevos[eid] = actual
		resultado[eid] = actual
	}

	if err := a.guardarEstadoDatos(a.estado.Cola, a.estado.Sonando, nuevos); err != nil {
		return nil, err
	}
	a.estado.Episodios = nuevos
	return resultado, nil
}

// Cola devuelve la cola del modo podcast y el episodio sonando.
func (a *Almacen) Cola() ([]string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cola := make([]string, len(a.estado.Cola))
	copy(cola, a.estado.Cola)
	return cola, a.estado.Sonando
}

// GuardarCola guarda la cola y, si viene, el episodio sonando.
func (a *Almacen) GuardarCola(cola []string, sonando *string) ([]string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	nueva := make([]string, len(cola))
	copy(nueva, cola)
	sonandoActual := a.estado.Sonando
	if sonando != nil {
		sonandoActual = *sonando
	}
	if err := a.guardarEstadoDatos(nueva, sonandoActual, a.estado.Episodios); err != nil {
		return nil, "", err
	}
	a.estado.Cola = nueva
	a.estado.Sonando = sonandoActual
	return nueva, sonandoActual, nil
}

// guardarEstadoDatos escribe estado.json con los datos dados; no toca memoria.
func (a *Almacen) guardarEstadoDatos(cola []string, sonando string, estados map[string]EstadoEpisodio) error {
	if cola == nil {
		cola = []string{}
	}
	if estados == nil {
		estados = map[string]EstadoEpisodio{}
	}
	return disco.GuardarJSON(a.ruta(FicheroEstado), Estado{
		Episodios: estados,
		Cola:      cola,
		Sonando:   sonando,
	})
}

// episodiosDe devuelve los episodios con estado de un podcast. Hay que tener el
// mutex.
func (a *Almacen) episodiosDe(podcastID string) []EpisodioEstado {
	fichero := a.episodios[podcastID]
	episodios := make([]EpisodioEstado, 0, len(fichero.Episodios))
	for _, e := range fichero.Episodios {
		episodios = append(episodios, EpisodioEstado{Episodio: e, Estado: a.estadoDe(e)})
	}
	return episodios
}

// estadoDe calcula el estado de un episodio: el guardado si lo hay; si no,
// «nuevo» cuando su fecha es posterior al alta del podcast y «visto» cuando no.
// Hay que tener el mutex.
func (a *Almacen) estadoDe(e feed.Episodio) EstadoEpisodio {
	if est, ok := a.estado.Episodios[e.ID]; ok {
		return est
	}
	if p, ok := a.podcastDe(e.Podcast); ok && e.Fecha > p.Alta {
		return EstadoEpisodio{Estado: EstadoNuevo}
	}
	return EstadoEpisodio{Estado: EstadoVisto}
}

// estadoPorID calcula el estado base de un id que no está en ningún episodio
// conocido (un cliente que se adelanta): visto, para no contarlo como nuevo.
func (a *Almacen) estadoPorID(eid string) EstadoEpisodio {
	for _, fichero := range a.episodios {
		for _, e := range fichero.Episodios {
			if e.ID == eid {
				return a.estadoDe(e)
			}
		}
	}
	return EstadoEpisodio{Estado: EstadoVisto}
}

// estadoValido indica si un estado es de los que se guardan.
func estadoValido(estado string) bool {
	switch estado {
	case EstadoNuevo, EstadoEmpezado, EstadoEscuchado:
		return true
	}
	return false
}
