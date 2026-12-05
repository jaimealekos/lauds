package etiquetas

import "strings"

// MBIDVariosArtistas es el MBID de «Various Artists» en MusicBrainz. Plex junta
// los discos por el MBID del artista del álbum y le pone el nombre de uno de
// ellos: un MBID que no casa con su nombre renombra al artista de todos los
// discos que lo comparten (tarea 44: «Various Artists» salió como «James Holden»).
const MBIDVariosArtistas = "89ad4ac3-39f7-470e-963a-56509c546377"

// coherenciaArtistaDisco ajusta los cambios para que el MBID del artista del
// álbum no contradiga su nombre una vez escrito:
//   - si cambia el nombre y el MBID no viene en los cambios, el MBID viejo ya no
//     es de ese artista y se quita;
//   - un nombre de recopilatorio lleva el MBID de Various Artists;
//   - el MBID de Various Artists con otro nombre se quita.
//
// nombreActual y mbidActual son los del fichero antes de escribir.
func coherenciaArtistaDisco(c Cambios, nombreActual, mbidActual string) Cambios {
	nombre, mbid := nombreActual, mbidActual
	if c.ArtistaDisco != nil {
		nombre = *c.ArtistaDisco
		if c.MBIDArtistaDisco == nil && strings.TrimSpace(nombre) != strings.TrimSpace(nombreActual) {
			mbid = ""
		}
	}
	if c.MBIDArtistaDisco != nil {
		mbid = *c.MBIDArtistaDisco
	}
	switch {
	case EsVariosArtistas(nombre):
		mbid = MBIDVariosArtistas
	case strings.TrimSpace(mbid) == MBIDVariosArtistas:
		mbid = ""
	}
	// Se escribe si ya venía en los cambios o si el ajuste cambia el del fichero.
	if c.MBIDArtistaDisco != nil || strings.TrimSpace(mbid) != strings.TrimSpace(mbidActual) {
		c.MBIDArtistaDisco = &mbid
	}
	return c
}
