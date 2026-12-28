// Las rutas de un disco: leerlo (GET), editar sus etiquetas (PUT), cambiar su
// carátula y borrarlo. Aquí vive también la lectura del Disco, que comparten
// las demás escrituras y el deshacer.
package edicion

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

// Tipos de operación del registro.
const (
	tipoEditar         = "editar"
	tipoCaratula       = "caratula"
	tipoBorrarDisco    = "borrarDisco"
	tipoBorrarPistas   = "borrarPistas"
	tipoRenombrar      = "renombrar"
	tipoMover          = "mover"
	tipoCrearCarpeta   = "crearCarpeta"
	tipoBorrarCarpetas = "borrarCarpetas"
	tipoDeshacer       = "deshacer"
)

// mensajeSinPistas es el 404 de un disco que Plex no tiene o sin pistas.
const mensajeSinPistas = "Ese disco no tiene pistas en Plex"

// reCarpetaDeDisco casa el nombre de una subcarpeta de disco (CD1, Disc 2…).
var reCarpetaDeDisco = regexp.MustCompile(`(?i)^(cd|disc|disco|disk)\s*\d+$`)

// nombresCaratula son los ficheros de carátula que se reconocen en la carpeta.
var nombresCaratula = []string{"cover.jpg", "cover.png", "folder.jpg", "front.jpg"}

// pistaLeida es una pista de Plex con sus etiquetas del fichero, si se
// pudieron leer.
type pistaLeida struct {
	plexed.Pista
	Formato   string
	Editable  bool
	Etiquetas etiquetas.Etiquetas // vacías si no es editable
}

// discoLeido es un disco con sus pistas ya comprobadas contra la guarda.
type discoLeido struct {
	plex    plexed.Disco
	pistas  []pistaLeida
	carpeta string
}

// leerDisco lee el disco de Plex y las etiquetas de sus ficheros.
func (r *Rutas) leerDisco(ctx context.Context, c contexto, clave int64) (discoLeido, error) {
	d, err := r.plex.Disco(ctx, c.srv, clave)
	if err != nil {
		return discoLeido{}, err
	}
	pistasPlex, err := r.plex.PistasDeDisco(ctx, c.srv, clave)
	if err != nil {
		return discoLeido{}, err
	}
	if len(pistasPlex) == 0 {
		return discoLeido{}, fallo.Nuevo(http.StatusNotFound, mensajeSinPistas)
	}

	leido := discoLeido{plex: d, pistas: make([]pistaLeida, 0, len(pistasPlex))}
	ficheros := make([]string, 0, len(pistasPlex))
	for _, p := range pistasPlex {
		fichero, err := c.guarda.Interior(p.Fichero)
		if err != nil {
			return discoLeido{}, err
		}
		p.Fichero = fichero
		ficheros = append(ficheros, fichero)
		pista := pistaLeida{Pista: p, Formato: etiquetas.Formato(fichero), Editable: etiquetas.Editable(fichero)}
		if pista.Editable {
			et, err := etiquetas.Leer(fichero)
			if err != nil {
				log.Printf("[edicion] no se pudieron leer las etiquetas de %s: %v", fichero, err)
				pista.Editable = false
			} else {
				pista.Etiquetas = et
			}
		}
		leido.pistas = append(leido.pistas, pista)
	}
	leido.carpeta = carpetaDeDisco(ficheros)
	if _, err := c.guarda.Dentro(leido.carpeta); err != nil {
		return discoLeido{}, err
	}
	sort.SliceStable(leido.pistas, func(i, j int) bool {
		a, b := leido.pistas[i], leido.pistas[j]
		if a.numeroDisco() != b.numeroDisco() {
			return a.numeroDisco() < b.numeroDisco()
		}
		if a.numeroPista() != b.numeroPista() {
			return a.numeroPista() < b.numeroPista()
		}
		return a.Fichero < b.Fichero
	})
	return leido, nil
}

// numeroDisco, numeroPista, titulo y artista son los valores que se muestran:
// los del fichero si es editable y los de Plex si no.
func (p pistaLeida) numeroDisco() int {
	if p.Editable {
		return p.Etiquetas.NumeroDisco
	}
	return p.Disco
}

func (p pistaLeida) numeroPista() int {
	if p.Editable {
		return p.Etiquetas.NumeroPista
	}
	return p.Numero
}

func (p pistaLeida) titulo() string {
	if p.Editable {
		return p.Etiquetas.Titulo
	}
	return p.Titulo
}

func (p pistaLeida) artista() string {
	if p.Editable {
		return p.Etiquetas.Artista
	}
	return p.Artista
}

// carpetaDeDisco es el directorio común más largo de los ficheros; si su
// nombre es de una subcarpeta de disco (CD1…), su padre.
func carpetaDeDisco(ficheros []string) string {
	comun := filepath.Dir(ficheros[0])
	for _, f := range ficheros[1:] {
		for !dentroDe(comun, f) {
			padre := filepath.Dir(comun)
			if padre == comun {
				break
			}
			comun = padre
		}
	}
	if reCarpetaDeDisco.MatchString(filepath.Base(comun)) {
		return filepath.Dir(comun)
	}
	return comun
}

// editables devuelve las pistas cuyo fichero se puede escribir.
func (d discoLeido) editables() []pistaLeida {
	var lista []pistaLeida
	for _, p := range d.pistas {
		if p.Editable {
			lista = append(lista, p)
		}
	}
	return lista
}

// ficheros devuelve la ruta de todas las pistas.
func (d discoLeido) ficheros() []string {
	rutas := make([]string, 0, len(d.pistas))
	for _, p := range d.pistas {
		rutas = append(rutas, p.Fichero)
	}
	return rutas
}

// valoresDeDisco son los campos de disco con el valor común de las pistas.
type valoresDeDisco struct {
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
	Anio    int    `json:"anio"`
	Genero  string `json:"genero"`
}

// pistaJSON es una pista en la respuesta de GET disco.
type pistaJSON struct {
	Clave    int64  `json:"clave"`
	Fichero  string `json:"fichero"`
	Formato  string `json:"formato"`
	Editable bool   `json:"editable"`
	Disco    int    `json:"disco"`
	Numero   int    `json:"numero"`
	Titulo   string `json:"titulo"`
	Artista  string `json:"artista"`
}

// discoJSON es la respuesta de GET disco.
type discoJSON struct {
	Clave         int64          `json:"clave"`
	Carpeta       string         `json:"carpeta"`
	Disco         valoresDeDisco `json:"disco"`
	VariosValores []string       `json:"variosValores"`
	Caratula      bool           `json:"caratula"`
	Pistas        []pistaJSON    `json:"pistas"`
	NombreCarpeta string         `json:"nombreCarpeta"`
}

// aJSON arma la respuesta de GET disco.
func (d discoLeido) aJSON() discoJSON {
	valores, varios := d.valoresComunes()
	resp := discoJSON{
		Clave:         d.plex.Clave,
		Carpeta:       d.carpeta,
		Disco:         valores,
		VariosValores: varios,
		Caratula:      d.hayCaratula(),
		Pistas:        make([]pistaJSON, 0, len(d.pistas)),
		NombreCarpeta: filepath.Base(d.carpeta),
	}
	for _, p := range d.pistas {
		resp.Pistas = append(resp.Pistas, pistaJSON{
			Clave: p.Clave, Fichero: filepath.Base(p.Fichero), Formato: p.Formato,
			Editable: p.Editable, Disco: p.numeroDisco(), Numero: p.numeroPista(),
			Titulo: p.titulo(), Artista: p.artista(),
		})
	}
	return resp
}

// valoresComunes devuelve el valor común de cada campo de disco entre las
// pistas editables (o el de Plex si no hay ninguna) y los campos en los que
// discrepan, que quedan con valor vacío.
func (d discoLeido) valoresComunes() (valoresDeDisco, []string) {
	varios := []string{}
	editables := d.editables()
	if len(editables) == 0 {
		return valoresDeDisco{
			Titulo: d.plex.Titulo, Artista: d.plex.Artista, Anio: d.plex.Anio,
			Genero: strings.Join(d.plex.Generos, ", "),
		}, varios
	}
	primera := editables[0].Etiquetas
	comun := valoresDeDisco{
		Titulo: primera.Disco, Artista: primera.ArtistaDisco, Anio: primera.Anio, Genero: primera.Genero,
	}
	distinto := map[string]bool{}
	for _, p := range editables[1:] {
		e := p.Etiquetas
		distinto["titulo"] = distinto["titulo"] || e.Disco != comun.Titulo
		distinto["artista"] = distinto["artista"] || e.ArtistaDisco != comun.Artista
		distinto["anio"] = distinto["anio"] || e.Anio != comun.Anio
		distinto["genero"] = distinto["genero"] || e.Genero != comun.Genero
	}
	for _, campo := range []string{"titulo", "artista", "anio", "genero"} {
		if !distinto[campo] {
			continue
		}
		varios = append(varios, campo)
		switch campo {
		case "titulo":
			comun.Titulo = ""
		case "artista":
			comun.Artista = ""
		case "anio":
			comun.Anio = 0
		case "genero":
			comun.Genero = ""
		}
	}
	return comun, varios
}

// hayCaratula dice si alguna pista lleva imagen o la carpeta tiene un fichero
// de carátula.
func (d discoLeido) hayCaratula() bool {
	for _, p := range d.pistas {
		if p.Editable && p.Etiquetas.Caratula {
			return true
		}
	}
	entradas, err := os.ReadDir(d.carpeta)
	if err != nil {
		return false
	}
	for _, e := range entradas {
		if e.IsDir() {
			continue
		}
		for _, nombre := range nombresCaratula {
			if strings.EqualFold(e.Name(), nombre) {
				return true
			}
		}
	}
	return false
}

// leerDiscoRuta atiende GET /api/edicion/disco/:key.
func (r *Rutas) leerDiscoRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	clave, err := claveDe(p)
	if err != nil {
		return err
	}
	d, err := r.leerDisco(req.Context(), c, clave)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, d.aJSON(), nil)
	return nil
}

// errorEscritura es el 500 de un fichero que no se pudo escribir.
func errorEscritura(fichero string, causa error) error {
	return fallo.Nuevo(http.StatusInternalServerError,
		fmt.Sprintf("No se pudo escribir «%s»: %s", filepath.Base(fichero), causa.Error()))
}
