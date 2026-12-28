// Reasignar: tras el escaneo de Plex, devolver a las claves nuevas lo que Plex
// haya perdido (estrellas, resumen, apunte del disco, colecciones y playlists)
// y traspasar las escuchas de laudstats. Cada paso que falla añade un aviso y
// sigue; solo un contexto cancelado corta con error. Informe.Fallo lo señala para
// quien tenga la foto a salvo y pueda decidir si reintenta.
package identidad

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"lauds/modules/lauds/servidor/apuntes"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/plex"
)

// Informe es el resultado de Reasignar.
type Informe struct {
	Reasignadas int      // pistas cuya clave cambió y se trató
	SinCasar    []string // ficheros nuevos esperados que Plex no tiene
	Avisos      []string // fallos parciales (se siguió con el resto)
	// Fallo: algún paso no se hizo; nil si todos. Si hubo un 5xx es ese, para que
	// quien reintenta distinga Plex caído de un rechazo. Repetir Reasignar con la
	// misma foto completa lo que faltó.
	Fallo error
	// ClavesNuevas: clave vieja → nueva de cada pista y cada disco que cambió
	// (edicion-rutas reescribe con ella la inversa antes de registrarla).
	ClavesNuevas map[int64]int64 // nunca nil
}

// Reasignar se llama tras el escaneo. mapa: ruta vieja → ruta nueva de cada
// carpeta (o fichero) movido o renombrado.
func (i *Identidad) Reasignar(ctx context.Context, srv plex.Servidor, foto Foto, mapa map[string]string) (Informe, error) {
	informe := Informe{
		SinCasar:     []string{},
		Avisos:       []string{},
		ClavesNuevas: map[int64]int64{},
	}

	res, err := i.casar(ctx, srv, foto, mapa)
	if err != nil {
		if ctx.Err() != nil {
			return Informe{}, ctx.Err()
		}
		// Sin casar no se puede seguir: quien tenga la foto a salvo reintenta.
		informe.anotarFallo(err)
		informe.Avisos = append(informe.Avisos, "casar: "+err.Error())
		return informe, nil
	}
	informe.SinCasar = res.SinCasar
	if res.FalloLectura != nil {
		informe.anotarFallo(res.FalloLectura)
		informe.Avisos = append(informe.Avisos, "leer discos: "+res.FalloLectura.Error()+"; puede faltar alguna pista")
	}

	cambios := map[int64]int64{} // clave vieja -> nueva
	for _, pc := range res.Pistas {
		if pc.cambio() {
			cambios[pc.Vieja.Clave] = pc.Nueva.Clave
			informe.ClavesNuevas[pc.Vieja.Clave] = pc.Nueva.Clave
			informe.Reasignadas++
		}
	}
	log.Printf("[edicion] identidad: %d pistas, %d cambiadas, %d sin casar",
		len(res.Pistas), informe.Reasignadas, len(informe.SinCasar))

	// 1 y 2: estrellas y resumen de las pistas nuevas.
	for _, pc := range res.Pistas {
		if !pc.cambio() {
			continue
		}
		if pc.Vieja.Estrellas > 0 && pc.Nueva.Estrellas == 0 {
			if err := i.Plex.Valorar(ctx, srv, pc.Nueva.Clave, pc.Vieja.Estrellas); err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("estrellas de pista %d", pc.Nueva.Clave), err); err != nil {
					return Informe{}, err
				}
			}
		}
		if pc.Vieja.Resumen != "" && pc.Nueva.Resumen == "" {
			if err := i.Plex.FijarResumen(ctx, srv, pc.Nueva.Clave, pc.Vieja.Resumen); err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("resumen de pista %d", pc.Nueva.Clave), err); err != nil {
					return Informe{}, err
				}
			}
		}
	}

	// 3 y 4: discos que cambiaron de clave.
	var cols []coleccion
	colsLeidas := false
	for _, d := range foto.Discos {
		nueva, ok := res.Discos[d.Clave]
		if !ok {
			continue
		}
		informe.ClavesNuevas[d.Clave] = nueva

		nuevoDisco, err := i.Plex.Disco(ctx, srv, nueva)
		if err != nil {
			if err := apuntar(ctx, &informe, fmt.Sprintf("leer disco nuevo %d", nueva), err); err != nil {
				return Informe{}, err
			}
			continue
		}
		if d.Estrellas > 0 && nuevoDisco.Estrellas == 0 {
			if err := i.Plex.Valorar(ctx, srv, nueva, d.Estrellas); err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("estrellas de disco %d", nueva), err); err != nil {
					return Informe{}, err
				}
			}
		}
		apunte, textoNuevo := apuntes.Separar(nuevoDisco.Resumen)
		if d.Apunte != "" && apunte == "" {
			if err := i.Plex.FijarResumen(ctx, srv, nueva, apuntes.Juntar(d.Apunte, textoNuevo)); err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("apunte de disco %d", nueva), err); err != nil {
					return Informe{}, err
				}
			}
		}

		if len(d.Colecciones) == 0 {
			continue
		}
		if !colsLeidas {
			if cols, err = i.coleccionesSeccion(ctx, srv, foto.Seccion); err != nil {
				if err := apuntar(ctx, &informe, "colecciones de la sección", err); err != nil {
					return Informe{}, err
				}
				cols = nil
			}
			colsLeidas = true
		}
		titulosNuevos, err := i.coleccionesDeDisco(ctx, srv, nueva)
		if err != nil {
			if err := apuntar(ctx, &informe, fmt.Sprintf("colecciones del disco %d", nueva), err); err != nil {
				return Informe{}, err
			}
			continue
		}
		for _, claveCol := range d.Colecciones {
			if yaEnColeccion(claveCol, cols, titulosNuevos) {
				continue
			}
			if err := i.agregarAColeccion(ctx, srv, claveCol, nueva); err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("colección %d", claveCol), err); err != nil {
					return Informe{}, err
				}
			}
		}
	}

	// 5: playlists, en su posición relativa.
	for _, lista := range foto.Listas {
		anterior := int64(0)
		for _, el := range lista.Elementos {
			nueva, cambio := cambios[el.ClavePista]
			if !cambio {
				anterior = el.IDElemento
				continue
			}
			items, err := i.itemsPlaylist(ctx, srv, lista.Clave)
			if err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("playlist %d", lista.Clave), err); err != nil {
					return Informe{}, err
				}
				anterior = el.IDElemento
				continue
			}
			idNuevo, esta := idDePista(items, nueva)
			if !esta {
				if err := i.agregarAPlaylist(ctx, srv, lista.Clave, nueva); err != nil {
					if err := apuntar(ctx, &informe, fmt.Sprintf("añadir a playlist %d", lista.Clave), err); err != nil {
						return Informe{}, err
					}
					anterior = el.IDElemento
					continue
				}
				antes := items
				if items, err = i.itemsPlaylist(ctx, srv, lista.Clave); err != nil {
					if err := apuntar(ctx, &informe, fmt.Sprintf("releer playlist %d", lista.Clave), err); err != nil {
						return Informe{}, err
					}
					anterior = el.IDElemento
					continue
				}
				idNuevo = idNuevoDe(antes, items, nueva)
				if idNuevo == 0 {
					if err := apuntar(ctx, &informe, fmt.Sprintf("elemento nuevo de playlist %d", lista.Clave),
						errors.New("no apareció la pista añadida")); err != nil {
						return Informe{}, err
					}
					anterior = el.IDElemento
					continue
				}
			}
			if err := i.moverEnPlaylist(ctx, srv, lista.Clave, idNuevo, anterior); err != nil {
				if err := apuntar(ctx, &informe, fmt.Sprintf("mover en playlist %d", lista.Clave), err); err != nil {
					return Informe{}, err
				}
			}
			if err := i.quitarDePlaylist(ctx, srv, lista.Clave, el.IDElemento); err != nil && !esNoEncontrado(err) {
				if err := apuntar(ctx, &informe, fmt.Sprintf("quitar de playlist %d", lista.Clave), err); err != nil {
					return Informe{}, err
				}
			}
			anterior = idNuevo
		}
	}

	// 6: escuchas de laudstats.
	if i.Escuchas != nil && len(cambios) > 0 {
		en := i.momento().Unix()
		rs := make([]almacen.Reasignacion, 0, len(cambios))
		for _, pc := range res.Pistas {
			if !pc.cambio() {
				continue
			}
			r := almacen.Reasignacion{
				ItemViejo: pc.Vieja.Clave,
				ItemNuevo: pc.Nueva.Clave,
				En:        en,
			}
			if pc.Vieja.Guid != pc.Nueva.Guid {
				r.GUIDViejo = pc.Vieja.Guid
				r.GUIDNuevo = pc.Nueva.Guid
			}
			rs = append(rs, r)
		}
		if _, err := i.Escuchas.Reasignar(rs); err != nil {
			if err := apuntar(ctx, &informe, "escuchas", err); err != nil {
				return Informe{}, err
			}
		}
	}

	log.Printf("[edicion] identidad: reasignación terminada (%d avisos)", len(informe.Avisos))
	return informe, nil
}

// esNoEncontrado dice si Plex respondió 404: el elemento ya no existe, que es lo
// que se quería.
func esNoEncontrado(err error) bool {
	var f *fallo.Error
	return errors.As(err, &f) && f.Estado == http.StatusNotFound
}

// plexNoResponde dice si el error es de Plex caído: el cliente da un *fallo.Error
// 5xx tanto si Plex contesta así como si no se puede conectar. Un 4xx es una
// respuesta y repetir no la cambia.
func plexNoResponde(err error) bool {
	var f *fallo.Error
	return errors.As(err, &f) && f.Estado >= http.StatusInternalServerError
}

// anotarFallo guarda el primer fallo, salvo que luego llegue uno de Plex caído.
func (informe *Informe) anotarFallo(err error) {
	if informe.Fallo == nil || (plexNoResponde(err) && !plexNoResponde(informe.Fallo)) {
		informe.Fallo = err
	}
}

// apuntar añade un aviso y sigue. Devuelve un error solo si el contexto se
// canceló, que es lo único que corta.
func apuntar(ctx context.Context, informe *Informe, que string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	informe.anotarFallo(err)
	informe.Avisos = append(informe.Avisos, que+": "+err.Error())
	log.Printf("[edicion] identidad: %s: %v", que, err)
	return nil
}

// idDePista devuelve el playlistItemID de la pista en la lista y si está.
func idDePista(items []ElementoLista, clave int64) (int64, bool) {
	for _, it := range items {
		if it.ClavePista == clave {
			return it.IDElemento, true
		}
	}
	return 0, false
}

// idNuevoDe devuelve el playlistItemID de la pista en `despues` que no estaba
// en `antes` (el que acaba de añadirse).
func idNuevoDe(antes, despues []ElementoLista, clave int64) int64 {
	vistos := make(map[int64]bool, len(antes))
	for _, it := range antes {
		vistos[it.IDElemento] = true
	}
	for _, it := range despues {
		if it.ClavePista == clave && !vistos[it.IDElemento] {
			return it.IDElemento
		}
	}
	return 0
}

// yaEnColeccion dice si el disco nuevo ya está en la colección: busca por
// clave entre las de la sección y comprueba si su título está entre los del
// disco.
func yaEnColeccion(clave int64, cols []coleccion, titulos []string) bool {
	for _, c := range cols {
		if c.Clave != clave {
			continue
		}
		for _, t := range titulos {
			if t == c.Titulo {
				return true
			}
		}
		return false
	}
	return false
}
