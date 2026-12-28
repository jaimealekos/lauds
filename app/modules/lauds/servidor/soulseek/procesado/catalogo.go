package procesado

import (
	"context"
	"fmt"
	"strings"

	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
)

// Catalogo es lo que se usa de *musicbrainz.Cliente para casar un disco.
type Catalogo interface {
	BuscarEdiciones(ctx context.Context, artista, titulo string) ([]musicbrainz.EdicionMB, error)
	Edicion(ctx context.Context, mbid string) (musicbrainz.DiscoMB, error)
	Disco(ctx context.Context, rgmbid string) (musicbrainz.DiscoMB, error)
}

// Portadas es lo que se usa de *musicbrainz.Cliente para bajar una carátula
// de Cover Art Archive.
type Portadas interface {
	Portada(ctx context.Context, rgmbid string, tamano int) ([]byte, string, error)
}

// casada es lo que se toma de una edición de MusicBrainz que casa.
type casada struct {
	rgmbid  string
	anio    int // año de primera publicación del grupo; 0 = no se supo
	titulos []string
}

// buscarEnMusicBrainz busca el disco por artista y título y toma la primera
// edición con el mismo número de pistas. Un fallo de MusicBrainz o ninguna
// edición que case dejan la propuesta con lo de las etiquetas (ok es false).
func buscarEnMusicBrainz(ctx context.Context, o Opciones, artista, disco string, pistas int) (casada, bool) {
	if o.Catalogo == nil || pistas == 0 || (artista == "" && disco == "") {
		return casada{}, false
	}
	ediciones, err := o.Catalogo.BuscarEdiciones(ctx, artista, disco)
	if err != nil {
		avisoLog(fmt.Sprintf("MusicBrainz no buscó «%s - %s»", artista, disco), err)
		return casada{}, false
	}
	for _, e := range ediciones {
		if e.Pistas != pistas {
			continue
		}
		d, err := o.Catalogo.Edicion(ctx, e.MBID)
		if err != nil {
			avisoLog("MusicBrainz no dio la edición "+e.MBID, err)
			continue
		}
		if len(d.Pistas) != pistas {
			continue
		}
		c := casada{rgmbid: e.RGMBID, titulos: make([]string, pistas)}
		for i, p := range d.Pistas {
			c.titulos[i] = p.Titulo
		}
		c.anio = anioDelGrupo(ctx, o.Catalogo, e.RGMBID)
		return c, true
	}
	return casada{}, false
}

// anioDelGrupo es el año de primera publicación del grupo, o 0 si MusicBrainz
// no lo dio.
func anioDelGrupo(ctx context.Context, c Catalogo, rgmbid string) int {
	d, err := c.Disco(ctx, rgmbid)
	if err != nil {
		avisoLog("MusicBrainz no dio el disco "+rgmbid, err)
		return 0
	}
	return d.Anio
}

// PortadaFiable busca en MusicBrainz un disco que case con el artista y el
// título (y, si se conoce, con el número de pistas) y devuelve su rgmbid. Solo
// se acepta una coincidencia clara; si no, ok es false y el trabajo se queda
// sin carátula y el navegador pinta su distintivo (T22).
func PortadaFiable(ctx context.Context, o Opciones, artista, disco string, pistas int) (string, bool) {
	if o.Catalogo == nil || strings.TrimSpace(artista) == "" || strings.TrimSpace(disco) == "" {
		return "", false
	}
	ediciones, err := o.Catalogo.BuscarEdiciones(ctx, artista, disco)
	if err != nil {
		avisoLog(fmt.Sprintf("MusicBrainz no buscó la portada de «%s - %s»", artista, disco), err)
		return "", false
	}
	for _, e := range ediciones {
		if pistas > 0 && e.Pistas != pistas {
			continue
		}
		if !casan(artista, e.Artista) || !casan(disco, e.Titulo) {
			continue
		}
		return e.RGMBID, true
	}
	return "", false
}

// casan dice si dos textos son el mismo nombre una vez plegados (minúsculas,
// sin acentos y sin puntuación) y sin el artículo inglés «the». No vale que uno
// contenga al otro: «Air» no casa con «Airbourne».
func casan(a, b string) bool {
	pa, pb := sinArticulo(busqueda.Plegar(a)), sinArticulo(busqueda.Plegar(b))
	return pa != "" && pa == pb
}

// sinArticulo recorta el artículo «the» de un texto ya plegado.
func sinArticulo(plegado string) string {
	campos := strings.Fields(plegado)
	resto := campos[:0]
	for _, campo := range campos {
		if campo != "the" {
			resto = append(resto, campo)
		}
	}
	return strings.Join(resto, " ")
}
