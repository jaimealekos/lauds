// Identidad: foto de las estrellas, apuntes, colecciones y playlists de un
// conjunto de pistas de Plex antes de moverlas o renombrarlas, y devolución a
// las claves nuevas de lo que Plex haya perdido al escanear.
//
// El módulo no decide cuándo: `edicion-rutas` llama a Fotografiar antes del
// trabajo de disco y a Reasignar tras el escaneo. Solo `servidor/indice` (para
// saber qué pistas caen bajo las carpetas) y `servidor/laudstats/almacen`
// (para traspasar las escuchas) entran por interfaces, de modo que las pruebas
// los sustituyan.
package identidad

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/apuntes"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

const (
	// plazoFoto es el tope de Fotografiar: la operación no se hace si tarda más.
	plazoFoto = 60 * time.Second
	// playlistALaVez es la concurrencia de lectura de elementos de playlist.
	playlistALaVez = 4
	// margenReciente es la ventana (s) al buscar discos recién añadidos.
	margenReciente = 60
	// topeDiscosRecientes es lo máximo que se pide a /all al buscar discos.
	topeDiscosRecientes = 200
)

// Indice da las pistas que el servidor tiene en memoria (cumple *indice.Almacen).
type Indice interface {
	PistasDe(ctx context.Context, srv plex.Servidor, seccion indice.Seccion) ([]modelo.Pista, error)
}

// Escuchas reasigna las de laudstats (cumple *sincro.Sincronizador). Puede ser nil.
type Escuchas interface {
	Reasignar(rs []almacen.Reasignacion) (int, error)
}

// Identidad guarda de dónde lee. ahora y simultaneas son privados con valores
// por defecto: el reloj de la máquina y playlistALaVez.
type Identidad struct {
	Plex     *plexed.Plex
	Indice   Indice
	Escuchas Escuchas // nil = laudstats no cargó; se salta

	ahora       func() time.Time
	simultaneas int
}

// momento es el reloj inyectable.
func (i *Identidad) momento() time.Time {
	if i.ahora == nil {
		return time.Now()
	}
	return i.ahora()
}

// aLaVez acota cuántas playlists se leen a la vez.
func (i *Identidad) aLaVez() int {
	if i.simultaneas <= 0 {
		return playlistALaVez
	}
	return i.simultaneas
}

// FotoPista es la identidad de una pista antes de mover.
type FotoPista struct {
	Clave, ClaveDisco int64
	Fichero           string  // ruta absoluta vieja
	Estrellas         float64 // 0 = sin
	Resumen           string  // summary de la pista (= su apunte)
	Guid              string
}

// FotoDisco es la identidad de un disco antes de mover.
type FotoDisco struct {
	Clave       int64
	Titulo      string
	Estrellas   float64
	Apunte      string  // apuntes.Separar(summary) → apunte
	Colecciones []int64 // ratingKey de las colecciones que lo contienen
}

// ElementoLista es una pista dentro de una playlist.
type ElementoLista struct {
	ClavePista int64
	IDElemento int64 // playlistItemID
}

// FotoLista es una playlist entera, en orden.
type FotoLista struct {
	Clave     int64
	Elementos []ElementoLista
}

// Foto es la identidad fotografiada de un conjunto de carpetas.
type Foto struct {
	Seccion  int64
	Hora     int64       // unix s al hacer la foto
	Carpetas []string    // las carpetas fotografiadas (rutas viejas)
	Pistas   []FotoPista // todas las pistas bajo esas carpetas
	Discos   []FotoDisco // los discos de esas pistas
	Listas   []FotoLista // solo playlists normales que contienen alguna de esas pistas
}

// Fotografiar se llama ANTES del trabajo de disco con las carpetas (o ficheros)
// que van a cambiar de ruta.
func (i *Identidad) Fotografiar(ctx context.Context, srv plex.Servidor, seccion indice.Seccion, carpetas []string) (Foto, error) {
	ctx, cancelar := context.WithTimeout(ctx, plazoFoto)
	defer cancelar()

	pistas, err := i.Indice.PistasDe(ctx, srv, seccion)
	if err != nil {
		return Foto{}, envolver(err)
	}

	bajo := make([]modelo.Pista, 0, len(pistas))
	for _, p := range pistas {
		if bajoAlguna(p.Fichero, carpetas) {
			bajo = append(bajo, p)
		}
	}

	foto := Foto{
		Seccion:  seccion.ID,
		Hora:     i.momento().Unix(),
		Carpetas: carpetas,
		Pistas:   []FotoPista{},
		Discos:   []FotoDisco{},
		Listas:   []FotoLista{},
	}
	if len(bajo) == 0 {
		// Carpetas sin música: foto vacía, sin error.
		return foto, nil
	}

	coles, err := i.coleccionesSeccion(ctx, srv, seccion.ID)
	if err != nil {
		return Foto{}, envolver(err)
	}

	clavesDisco := make([]int64, 0)
	porDisco := map[int64][]modelo.Pista{}
	for _, p := range bajo {
		if _, ok := porDisco[p.ClaveAlbum]; !ok {
			clavesDisco = append(clavesDisco, p.ClaveAlbum)
		}
		porDisco[p.ClaveAlbum] = append(porDisco[p.ClaveAlbum], p)
	}

	for _, claveDisco := range clavesDisco {
		disco, err := i.Plex.Disco(ctx, srv, claveDisco)
		if err != nil {
			return Foto{}, envolver(err)
		}
		plexPistas, err := i.Plex.PistasDeDisco(ctx, srv, claveDisco)
		if err != nil {
			return Foto{}, envolver(err)
		}
		porClave := make(map[int64]plexed.Pista, len(plexPistas))
		for _, pp := range plexPistas {
			porClave[pp.Clave] = pp
		}

		apunte, _ := apuntes.Separar(disco.Resumen)
		titulos, err := i.coleccionesDeDisco(ctx, srv, claveDisco)
		if err != nil {
			return Foto{}, envolver(err)
		}
		foto.Discos = append(foto.Discos, FotoDisco{
			Clave:       claveDisco,
			Titulo:      disco.Titulo,
			Estrellas:   disco.Estrellas,
			Apunte:      apunte,
			Colecciones: clavesDeTitulos(coles, titulos),
		})

		for _, p := range porDisco[claveDisco] {
			fp := FotoPista{Clave: p.Clave, ClaveDisco: claveDisco, Fichero: p.Fichero}
			if pp, ok := porClave[p.Clave]; ok {
				fp.Estrellas = pp.Estrellas
				fp.Resumen = pp.Resumen
				fp.Guid = pp.Guid
			}
			foto.Pistas = append(foto.Pistas, fp)
		}
	}

	listas, err := i.playlistsAudio(ctx, srv)
	if err != nil {
		return Foto{}, envolver(err)
	}
	foto.Listas, err = i.fotografiarListas(ctx, srv, listas, foto.Pistas)
	if err != nil {
		return Foto{}, envolver(err)
	}
	return foto, nil
}

// fotografiarListas lee (como mucho playlistALaVez a la vez) los elementos de
// cada playlist y se queda con las enteras que contienen alguna pista de la
// foto.
func (i *Identidad) fotografiarListas(ctx context.Context, srv plex.Servidor, listas []modelo.Playlist, pistas []FotoPista) ([]FotoLista, error) {
	claves := make(map[int64]bool, len(pistas))
	for _, p := range pistas {
		claves[p.Clave] = true
	}

	type resultado struct {
		items []ElementoLista
		err   error
	}
	resultados := make([]resultado, len(listas))
	var wg sync.WaitGroup
	sem := make(chan struct{}, i.aLaVez())
	for idx := range listas {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			items, err := i.itemsPlaylist(ctx, srv, listas[idx].Clave)
			resultados[idx] = resultado{items: items, err: err}
		}(idx)
	}
	wg.Wait()

	for idx := range listas {
		if resultados[idx].err != nil {
			return nil, resultados[idx].err
		}
	}

	salida := make([]FotoLista, 0, len(listas))
	for idx, pl := range listas {
		incluye := false
		for _, it := range resultados[idx].items {
			if claves[it.ClavePista] {
				incluye = true
				break
			}
		}
		if incluye {
			salida = append(salida, FotoLista{Clave: pl.Clave, Elementos: resultados[idx].items})
		}
	}
	return salida, nil
}

// bajoAlguna dice si el fichero es una de las rutas o está bajo ella.
func bajoAlguna(fichero string, carpetas []string) bool {
	for _, carpeta := range carpetas {
		if dentroDeRuta(carpeta, fichero) {
			return true
		}
	}
	return false
}

// envolver deja el error con el mensaje del contrato y conserva el estado de
// un *fallo.Error (500 si la causa no lo es).
func envolver(err error) error {
	estado := 500
	var f *fallo.Error
	if errors.As(err, &f) {
		estado = f.Estado
	}
	return fallo.Nuevo(estado, fmt.Sprintf("No se pudo guardar la identidad de las pistas antes de mover: %v", err))
}
