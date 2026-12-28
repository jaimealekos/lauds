// Este paquete decide qué hacer con una carpeta bajada de Soulseek a mano:
// propone artista, disco, año, títulos, carátula y avisos a partir de las
// etiquetas, los nombres de fichero y de carpeta y, si se pide, MusicBrainz.
// Es puro: no escribe nada ni habla con Plex; lo que toca el disco o la red
// llega por las interfaces de Opciones.
package procesado

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"
)

// Orígenes de la carátula.
const (
	OrigenCarpeta     = "carpeta"
	OrigenIncrustada  = "incrustada"
	OrigenMusicBrainz = "musicbrainz"
	// OrigenPropia es la imagen que sube el usuario en la pestaña Procesar (T65).
	OrigenPropia  = "propia"
	OrigenNinguna = "ninguna"
)

// NombreCaratulaPropia es el fichero que la pestaña Procesar deja junto a los
// ficheros del trabajo (T65): desde que existe, es la carátula elegida y gana
// al arte de la carpeta, a la incrustada y a la búsqueda.
const NombreCaratulaPropia = "portada-propia"

// Avisos de la propuesta.
const (
	AvisoSinAnio         = "sin-anio"
	AvisoSinArtista      = "sin-artista"
	AvisoCaratulaPequena = "caratula-pequena"
	AvisoSinCaratula     = "sin-caratula"
	AvisoPistasSinTitulo = "pistas-sin-titulo"
	AvisoVariosArtistas  = "varios-artistas"
	AvisoFaltanDiscos    = "faltan-discos"
)

const (
	// ArtistaVarios es el artista de un disco de recopilación.
	ArtistaVarios = "Various Artists"
	// anioMinimo es el primer año plausible de un disco.
	anioMinimo = 1900
	// margenAnio son los años por delante del actual que aún se aceptan.
	margenAnio = 1
	// ladoMinimoCaratula es el lado en píxeles bajo el que una carátula es pequeña.
	ladoMinimoCaratula = 500
	// tamanoCaratulaMB es el tamaño que se pide a Cover Art Archive.
	tamanoCaratulaMB = 1200
	// discoPorDefecto es el disco de una pista sin carpeta ni etiqueta de disco.
	discoPorDefecto = 1
)

// Pista es una pista de la propuesta. Ruta es relativa a la carpeta del
// trabajo y lleva barras normales.
type Pista struct {
	Ruta    string `json:"ruta"`
	Disco   int    `json:"disco"`
	Numero  int    `json:"numero"`
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
}

// Caratula describe la carátula propuesta. Ruta solo se rellena con origen
// «carpeta».
type Caratula struct {
	Origen string `json:"origen"`
	Ruta   string `json:"ruta,omitempty"`
	Ancho  int    `json:"ancho"`
	Alto   int    `json:"alto"`
}

// Propuesta es lo que lauds sugiere para una carpeta. Anio va como texto:
// vacío es «sin año».
type Propuesta struct {
	Artista  string   `json:"artista"`
	Disco    string   `json:"disco"`
	Anio     string   `json:"anio"`
	RGMBID   string   `json:"rgmbid"`
	Pistas   []Pista  `json:"pistas"`
	Caratula Caratula `json:"caratula"`
	Avisos   []string `json:"avisos"`

	imagen Elegida
}

// Imagen devuelve la carátula propuesta (datos y tipo MIME); ok es false si
// la propuesta no tiene ninguna.
func (p Propuesta) Imagen() (datos []byte, mime string, ok bool) {
	return p.imagen.Datos, p.imagen.Mime, p.imagen.Caratula.Origen != OrigenNinguna
}

// Opciones son las dependencias de Proponer. Catalogo y Portadas nil = sin
// MusicBrainz; Ahora nil = time.Now.
type Opciones struct {
	Lector   Lector
	Catalogo Catalogo
	Portadas Portadas
	Ahora    func() time.Time
}

func (o Opciones) anioActual() int {
	if o.Ahora != nil {
		return o.Ahora().Year()
	}
	return time.Now().Year()
}

// Proponer analiza la carpeta de un trabajo. nombre es el nombre de la carpeta
// de red de la que viene (la carpeta local lleva el id del trabajo).
func Proponer(ctx context.Context, carpeta, nombre string, o Opciones) (Propuesta, error) {
	audio, err := listarAudio(carpeta)
	if err != nil {
		return Propuesta{}, err
	}
	leidas := leerTodas(audio, o.Lector)
	hint := analizarNombreCarpeta(nombre)

	p := Propuesta{Pistas: []Pista{}, Avisos: []string{}}
	artista, varios := decidirArtista(leidas, nombre, hint.artista)
	if artista == "" {
		artista = hint.artista
	}
	p.Artista = artista
	p.Disco = decidirDisco(leidas, hint.disco)
	anio := decidirAnio(leidas, hint.anio, o.anioActual())
	p.Pistas = armarPistas(audio, leidas, p.Artista, varios)

	if coincidencia, ok := buscarEnMusicBrainz(ctx, o, p.Artista, p.Disco, len(p.Pistas)); ok {
		p.RGMBID = coincidencia.rgmbid
		if coincidencia.anio > 0 {
			anio = coincidencia.anio
		}
		for i, titulo := range coincidencia.titulos {
			if titulo != "" {
				p.Pistas[i].Titulo = titulo
			}
		}
	}
	if anio > 0 {
		p.Anio = strconv.Itoa(anio)
	}

	rutas := make([]string, len(audio))
	for i, f := range audio {
		rutas[i] = f.rel
	}
	p.imagen = ElegirCaratula(ctx, carpeta, rutas, p.RGMBID, o)
	p.Caratula = p.imagen.Caratula
	p.Avisos = avisosDe(p, varios, audio)
	return p, nil
}

// avisosDe calcula los avisos de una propuesta ya armada.
func avisosDe(p Propuesta, varios bool, audio []fichero) []string {
	avisos := []string{}
	if p.Anio == "" {
		avisos = append(avisos, AvisoSinAnio)
	}
	if p.Artista == "" {
		avisos = append(avisos, AvisoSinArtista)
	}
	switch {
	case p.Caratula.Origen == OrigenNinguna:
		avisos = append(avisos, AvisoSinCaratula)
	case p.imagen.lado() < ladoMinimoCaratula:
		avisos = append(avisos, AvisoCaratulaPequena)
	}
	for _, pista := range p.Pistas {
		if pista.Titulo == "" {
			avisos = append(avisos, AvisoPistasSinTitulo)
			break
		}
	}
	if varios || strings.EqualFold(p.Artista, ArtistaVarios) {
		avisos = append(avisos, AvisoVariosArtistas)
	}
	if hayHuecosDeDisco(audio) {
		avisos = append(avisos, AvisoFaltanDiscos)
	}
	return avisos
}

// hayHuecosDeDisco dice si los discos de las carpetas CDn tienen huecos
// (hay CD1 y CD3 pero no CD2).
func hayHuecosDeDisco(audio []fichero) bool {
	vistos := map[int]bool{}
	mayor := 0
	for _, f := range audio {
		if f.disco > 0 {
			vistos[f.disco] = true
			mayor = max(mayor, f.disco)
		}
	}
	for n := 1; n <= mayor; n++ {
		if !vistos[n] {
			return true
		}
	}
	return false
}

// avisoLog escribe en el log un fallo que no impide proponer.
func avisoLog(contexto string, err error) {
	log.Printf("soulseek: %s: %v", contexto, err)
}
