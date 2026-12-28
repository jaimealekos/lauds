package almacen

import (
	"lauds/modules/lauds/servidor/disco"
)

// Descarga devuelve la entrada de descarga de un episodio.
func (a *Almacen) Descarga(eid string) (Descarga, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.descargas[eid]
	return d, ok
}

// Descargas devuelve una copia del mapa de descargas.
func (a *Almacen) Descargas() map[string]Descarga {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.copiaDescargas()
}

// DescargasDePodcast devuelve los ids de episodio descargados (o en curso) de un
// podcast.
func (a *Almacen) DescargasDePodcast(podcastID string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ids []string
	for _, e := range a.episodios[podcastID].Episodios {
		if _, ok := a.descargas[e.ID]; ok {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// GuardarDescarga guarda (o actualiza) la entrada de descarga de un episodio.
func (a *Almacen) GuardarDescarga(eid string, d Descarga) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	descargas := a.copiaDescargas()
	descargas[eid] = d
	if err := disco.GuardarJSON(a.ruta(FicheroDescargas), descargas); err != nil {
		return err
	}
	a.descargas = descargas
	return nil
}

// QuitarDescarga borra la entrada de descarga de un episodio y devuelve la que
// había.
func (a *Almacen) QuitarDescarga(eid string) (Descarga, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.descargas[eid]
	if !ok {
		return Descarga{}, false, nil
	}
	descargas := a.copiaDescargas()
	delete(descargas, eid)
	if err := disco.GuardarJSON(a.ruta(FicheroDescargas), descargas); err != nil {
		return Descarga{}, false, err
	}
	a.descargas = descargas
	return d, true, nil
}

// SumarTiempo añade segundos al día de hoy (zona del servidor) para un podcast
// (P16).
func (a *Almacen) SumarTiempo(podcastID string, segundos int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	dia := a.ahora().Format(formatoDia)

	tiempo := make([]Tiempo, len(a.tiempo))
	copy(tiempo, a.tiempo)
	encontrado := false
	for i := range tiempo {
		if tiempo[i].Dia == dia && tiempo[i].Podcast == podcastID {
			tiempo[i].Segundos += segundos
			encontrado = true
			break
		}
	}
	if !encontrado {
		tiempo = append(tiempo, Tiempo{Dia: dia, Podcast: podcastID, Segundos: segundos})
	}
	if err := disco.GuardarJSON(a.ruta(FicheroTiempo), tiempo); err != nil {
		return err
	}
	a.tiempo = tiempo
	return nil
}

// Tiempo devuelve las filas de tiempo entre dos días (incluidos). Con `desde` o
// `hasta` vacíos no filtra por ese extremo.
func (a *Almacen) Tiempo(desde, hasta string) []Tiempo {
	a.mu.Lock()
	defer a.mu.Unlock()
	salida := []Tiempo{}
	for _, t := range a.tiempo {
		if desde != "" && t.Dia < desde {
			continue
		}
		if hasta != "" && t.Dia > hasta {
			continue
		}
		salida = append(salida, t)
	}
	return salida
}
