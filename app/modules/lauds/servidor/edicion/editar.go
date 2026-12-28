// Editar un disco: PUT /api/edicion/disco/:key. Valida el cuerpo, escribe las
// etiquetas de los ficheros (devolviéndolas a su valor si alguno falla),
// renombra la carpeta si se pide y deja listo el paso de Plex y la inversa.
package edicion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

const (
	// pasoEditar es el tipo del paso de inversa que edita un disco.
	pasoEditar = "editar"
	// anioMaximo es el mayor año admitido.
	anioMaximo = 9999
	// tipoNulo es el nombre que tipoJSON da a null.
	tipoNulo = "nulo"
)

// Mensajes de la validación del cuerpo de editar.
const (
	mensajeNadaQueCambiar = "Nada que cambiar"
	plantillaCampoDesc    = "Campo desconocido: «%s»"
	plantillaAnio         = "«%s» tiene que ser un entero entre 0 y 9999"
	plantillaNatural      = "«%s» tiene que ser un entero mayor o igual que 0"
	plantillaTipo         = "«%s» tiene que ser texto, no %s"
	plantillaPistaAjena   = "La pista %d no es de este disco"
	plantillaYaHay        = "Ya hay algo llamado «%s» en esa carpeta"
)

// cambiosDisco son los campos de disco que se aplican a todas las pistas
// editables. Un puntero nil es «no tocar».
type cambiosDisco struct {
	Titulo  *string `json:"titulo,omitempty"`
	Artista *string `json:"artista,omitempty"`
	Anio    *int    `json:"anio,omitempty"`
	Genero  *string `json:"genero,omitempty"`
}

// cambioPista son los campos que cambian en una pista. Los cuatro últimos son
// de disco y solo los usan las inversas, que restauran cada pista por separado
// (exacto aunque el disco tuviera varios valores).
type cambioPista struct {
	Clave        int64   `json:"clave"`
	Disco        *int    `json:"disco,omitempty"`
	Numero       *int    `json:"numero,omitempty"`
	Titulo       *string `json:"titulo,omitempty"`
	Artista      *string `json:"artista,omitempty"`
	TituloDisco  *string `json:"tituloDisco,omitempty"`
	ArtistaDisco *string `json:"artistaDisco,omitempty"`
	Anio         *int    `json:"anio,omitempty"`
	Genero       *string `json:"genero,omitempty"`
}

// cuerpoEditar es el cuerpo de PUT disco y el de un paso de inversa «editar».
type cuerpoEditar struct {
	Disco         *cambiosDisco              `json:"disco,omitempty"`
	Pistas        []cambioPista              `json:"pistas,omitempty"`
	NombreCarpeta *string                    `json:"nombreCarpeta,omitempty"`
	Crudas        map[int64]etiquetas.Crudas `json:"crudas,omitempty"`
}

// aEtiquetas traduce los campos de la pista a los de la fachada de etiquetas.
func (c cambioPista) aEtiquetas() etiquetas.Cambios {
	return etiquetas.Cambios{
		Titulo: c.Titulo, Artista: c.Artista, Disco: c.TituloDisco, ArtistaDisco: c.ArtistaDisco,
		Genero: c.Genero, Anio: c.Anio, NumeroDisco: c.Disco, NumeroPista: c.Numero,
	}
}

// vacio dice si no cambia nada en los ficheros.
func (c cambioPista) vacio() bool {
	return c.aEtiquetas().Vacio()
}

// inversaDe devuelve los mismos campos que c con los valores que tenían las
// etiquetas viejas.
func (c cambioPista) inversaDe(v etiquetas.Etiquetas) cambioPista {
	inversa := cambioPista{Clave: c.Clave}
	if c.Disco != nil {
		inversa.Disco = &v.NumeroDisco
	}
	if c.Numero != nil {
		inversa.Numero = &v.NumeroPista
	}
	if c.Titulo != nil {
		inversa.Titulo = &v.Titulo
	}
	if c.Artista != nil {
		inversa.Artista = &v.Artista
	}
	if c.TituloDisco != nil {
		inversa.TituloDisco = &v.Disco
	}
	if c.ArtistaDisco != nil {
		inversa.ArtistaDisco = &v.ArtistaDisco
	}
	if c.Anio != nil {
		inversa.Anio = &v.Anio
	}
	if c.Genero != nil {
		inversa.Genero = &v.Genero
	}
	return inversa
}

// camposDePlex devuelve los campos de pista que se fijan en Plex.
func (c cambioPista) camposDePlex() map[string]string {
	campos := map[string]string{}
	if c.Titulo != nil {
		campos["title"] = *c.Titulo
	}
	if c.Artista != nil {
		campos["originalTitle"] = *c.Artista
	}
	if c.Numero != nil {
		campos["index"] = strconv.Itoa(*c.Numero)
	}
	if c.Disco != nil {
		campos["parentIndex"] = strconv.Itoa(*c.Disco)
	}
	return campos
}

// camposDePlex devuelve los campos de disco que se fijan en Plex. El artista
// no está: en Plex es el artista padre y lo cambia asentarArtista.
func (c cambiosDisco) camposDePlex() map[string]string {
	campos := map[string]string{}
	if c.Titulo != nil {
		campos["title"] = *c.Titulo
	}
	if c.Anio != nil {
		campos["year"] = strconv.Itoa(*c.Anio)
	}
	if c.Genero != nil {
		campos["genre"] = *c.Genero
	}
	return campos
}

// vacio dice si no toca ningún campo.
func (c cambiosDisco) vacio() bool {
	return c == cambiosDisco{}
}

// editarDiscoRuta atiende PUT /api/edicion/disco/:key.
func (r *Rutas) editarDiscoRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	clave, err := claveDe(p)
	if err != nil {
		return err
	}
	cuerpo, err := leerCuerpoEditar(req)
	if err != nil {
		return err
	}
	return r.escribir(w, req, c, tipoEditar, func(ctx context.Context) (efecto, error) {
		return r.editarDisco(ctx, c, clave, cuerpo)
	}, http.StatusAccepted)
}

// leerCuerpoEditar lee y valida el cuerpo del PUT: solo los campos admitidos y
// con valores en rango.
func leerCuerpoEditar(req *http.Request) (cuerpo cuerpoEditar, err error) {
	var crudo struct {
		Disco         map[string]json.RawMessage   `json:"disco"`
		Pistas        []map[string]json.RawMessage `json:"pistas"`
		NombreCarpeta *string                      `json:"nombreCarpeta"`
	}
	if err := web.LeerJSON(req, &crudo); err != nil {
		return cuerpo, err
	}
	cuerpo.NombreCarpeta = crudo.NombreCarpeta
	if crudo.Disco != nil {
		pista, err := leerCampos(crudo.Disco, map[string]bool{"titulo": true, "artista": true, "anio": true, "genero": true})
		if err != nil {
			return cuerpo, err
		}
		cuerpo.Disco = &cambiosDisco{Titulo: pista.Titulo, Artista: pista.Artista, Anio: pista.Anio, Genero: pista.Genero}
	}
	for _, cruda := range crudo.Pistas {
		pista, err := leerCampos(cruda, map[string]bool{"clave": true, "disco": true, "numero": true, "titulo": true, "artista": true})
		if err != nil {
			return cuerpo, err
		}
		cuerpo.Pistas = append(cuerpo.Pistas, pista)
	}
	return cuerpo, nil
}

// leerCampos descodifica los campos de un objeto del cuerpo. Los de texto
// «titulo», «artista» y «genero» valen para disco y pista; en el de disco
// «anio» es el año y en el de pista «disco» y «numero» son enteros ≥ 0.
func leerCampos(cruda map[string]json.RawMessage, admitidos map[string]bool) (cambioPista, error) {
	var pista cambioPista
	for _, nombre := range ordenados(cruda) {
		if !admitidos[nombre] {
			return pista, fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf(plantillaCampoDesc, nombre))
		}
		valor := cruda[nombre]
		var err error
		switch nombre {
		case "clave":
			pista.Clave, err = leerClave(nombre, valor)
		case "disco", "numero":
			var n *int
			if n, err = leerEntero(nombre, valor, 0, math.MaxInt32, plantillaNatural); err == nil {
				if nombre == "disco" {
					pista.Disco = n
				} else {
					pista.Numero = n
				}
			}
		case "anio":
			pista.Anio, err = leerEntero(nombre, valor, 0, anioMaximo, plantillaAnio)
		case "titulo":
			pista.Titulo, err = leerTexto(nombre, valor)
		case "artista":
			pista.Artista, err = leerTexto(nombre, valor)
		case "genero":
			pista.Genero, err = leerTexto(nombre, valor)
		}
		if err != nil {
			return pista, err
		}
	}
	return pista, nil
}

// ordenados devuelve las claves del objeto en orden alfabético, para que el
// primer error sea siempre el mismo.
func ordenados(m map[string]json.RawMessage) []string {
	nombres := make([]string, 0, len(m))
	for nombre := range m {
		nombres = append(nombres, nombre)
	}
	sort.Strings(nombres)
	return nombres
}

// leerClave descodifica la clave de una pista: un entero ≥ 0 sin más tope que
// el de int64 (las claves de Plex no caben siempre en 32 bits).
func leerClave(nombre string, valor json.RawMessage) (int64, error) {
	clave, err := strconv.ParseInt(strings.TrimSpace(string(valor)), 10, 64)
	if err != nil || clave < 0 {
		return 0, fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf(plantillaNatural, nombre))
	}
	return clave, nil
}

// leerEntero descodifica un entero entre minimo y maximo; si no lo es (o es
// null), el 400 de la plantilla.
func leerEntero(nombre string, valor json.RawMessage, minimo, maximo int, plantilla string) (*int, error) {
	var f float64
	if err := json.Unmarshal(valor, &f); err != nil || tipoJSON(valor) == tipoNulo || f != math.Trunc(f) || f < float64(minimo) || f > float64(maximo) {
		return nil, fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf(plantilla, nombre))
	}
	n := int(f)
	return &n, nil
}

// leerTexto descodifica un texto; otro tipo es un 400 que dice cuál llegó.
func leerTexto(nombre string, valor json.RawMessage) (*string, error) {
	var s string
	if err := json.Unmarshal(valor, &s); err != nil || tipoJSON(valor) == tipoNulo {
		return nil, fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf(plantillaTipo, nombre, tipoJSON(valor)))
	}
	return &s, nil
}

// tipoJSON nombra, en el vocabulario de los ajustes, el tipo de un valor JSON.
func tipoJSON(valor json.RawMessage) string {
	var v any
	if err := json.Unmarshal(valor, &v); err != nil {
		return tipoNulo
	}
	switch v.(type) {
	case bool:
		return "booleano"
	case float64:
		return "número"
	case string:
		return "texto"
	case []any:
		return "lista"
	case map[string]any:
		return "objeto"
	default:
		return tipoNulo
	}
}

// escritura es una pista editable con lo que se le va a escribir.
type escritura struct {
	pista   pistaLeida
	cambios cambioPista
	// crudas son los valores del fichero antes de escribir; nil hasta que se
	// capturan (o si el cuerpo ya las trae).
	crudas *etiquetas.Crudas
	// previas son los valores que había al empezar a restaurar (al deshacer);
	// sirven para la vuelta atrás, porque allí crudas es el destino.
	previas *etiquetas.Crudas
	// restaurar dice que hay que devolver las crudas del cuerpo en vez de
	// escribir los cambios.
	restaurar bool
}

// editarDisco hace el trabajo de disco de editar (y de su inversa): escribe
// las etiquetas, renombra la carpeta si se pide y prepara lo que Plex tiene
// que asentar.
func (r *Rutas) editarDisco(ctx context.Context, c contexto, clave int64, cuerpo cuerpoEditar) (efecto, error) {
	d, err := r.leerDisco(ctx, c, clave)
	if err != nil {
		return efecto{}, err
	}
	escrituras, soloPlex, err := repartirCambios(d, cuerpo)
	if err != nil {
		return efecto{}, err
	}
	for i := range escrituras {
		if crudas, ok := cuerpo.Crudas[escrituras[i].pista.Clave]; ok {
			escrituras[i].crudas = &crudas
			escrituras[i].restaurar = true
		}
	}
	discoPlex := cambiosDeDisco(cuerpo)
	nuevoNombre, err := r.comprobarRenombrado(c, d.carpeta, cuerpo.NombreCarpeta)
	if err != nil {
		return efecto{}, err
	}
	if len(escrituras) == 0 && len(soloPlex) == 0 && discoPlex.vacio() && nuevoNombre == "" {
		return efecto{}, fallo.Nuevo(http.StatusBadRequest, mensajeNadaQueCambiar)
	}

	var foto *identidad.Foto
	if nuevoNombre != "" {
		seccion, err := c.seccionDe(d.carpeta)
		if err != nil {
			return efecto{}, err
		}
		f, err := r.identidad.Fotografiar(ctx, c.srv, seccionIndice(seccion), []string{d.carpeta})
		if err != nil {
			return efecto{}, err
		}
		foto = &f
	}

	if err := escribirEtiquetas(escrituras); err != nil {
		return efecto{}, err
	}
	final := d.carpeta
	mapa := map[string]string{}
	if nuevoNombre != "" {
		final, err = c.cambiarNombre(d.carpeta, nuevoNombre)
		if err != nil {
			return efecto{}, conRestos(err, devolverEtiquetas(escrituras))
		}
		mapa[d.carpeta] = final
	}

	ef := efecto{
		detalle:   map[string]any{"disco": clave, "carpeta": final},
		respuesta: map[string]any{"carpeta": final},
		inversa:   []Paso{inversaEditar(d, escrituras, soloPlex, discoPlex, nuevoNombre)},
		carpetas:  []string{final},
		vaciar:    nuevoNombre != "",
		ediciones: []planEditar{planDeEdicion(clave, final, d.carpeta, escrituras, soloPlex, discoPlex)},
	}
	if nuevoNombre != "" {
		ef.carpetas = []string{filepath.Dir(d.carpeta)}
		ef.foto = foto
		ef.mapa = mapa
	}
	return ef, nil
}

// cambiosDeDisco devuelve los campos de disco efectivos: los del cuerpo y, si
// vienen de una inversa, los que traen las pistas (todas llevan lo mismo).
func cambiosDeDisco(cuerpo cuerpoEditar) cambiosDisco {
	var d cambiosDisco
	if cuerpo.Disco != nil {
		d = *cuerpo.Disco
	}
	for _, p := range cuerpo.Pistas {
		if d.Titulo == nil {
			d.Titulo = p.TituloDisco
		}
		if d.Artista == nil {
			d.Artista = p.ArtistaDisco
		}
		if d.Anio == nil {
			d.Anio = p.Anio
		}
		if d.Genero == nil {
			d.Genero = p.Genero
		}
	}
	return d
}

// repartirCambios reparte el cuerpo entre las pistas editables (lo que se
// escribe en su fichero, con los campos de disco incluidos) y las que solo
// cambian en Plex. Falla si una pista del cuerpo no es del disco.
func repartirCambios(d discoLeido, cuerpo cuerpoEditar) ([]escritura, []cambioPista, error) {
	porClave := make(map[int64]pistaLeida, len(d.pistas))
	for _, p := range d.pistas {
		porClave[p.Clave] = p
	}
	propios := make(map[int64]cambioPista, len(cuerpo.Pistas))
	for _, cp := range cuerpo.Pistas {
		if _, ok := porClave[cp.Clave]; !ok {
			return nil, nil, fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf(plantillaPistaAjena, cp.Clave))
		}
		propios[cp.Clave] = fundir(propios[cp.Clave], cp)
	}

	var escrituras []escritura
	var soloPlex []cambioPista
	for _, p := range d.pistas {
		cambios := propios[p.Clave]
		cambios.Clave = p.Clave
		if !p.Editable {
			if len(cambios.camposDePlex()) > 0 {
				soloPlex = append(soloPlex, cambios)
			}
			continue
		}
		if cuerpo.Disco != nil {
			cambios = fundir(aPista(*cuerpo.Disco, p.Clave), cambios)
		}
		if !cambios.vacio() {
			escrituras = append(escrituras, escritura{pista: p, cambios: cambios})
		}
	}
	return escrituras, soloPlex, nil
}

// aPista pasa los campos de disco a los de disco por pista.
func aPista(d cambiosDisco, clave int64) cambioPista {
	return cambioPista{Clave: clave, TituloDisco: d.Titulo, ArtistaDisco: d.Artista, Anio: d.Anio, Genero: d.Genero}
}

// fundir devuelve base con los campos no nil de encima.
func fundir(base, encima cambioPista) cambioPista {
	if encima.Disco != nil {
		base.Disco = encima.Disco
	}
	if encima.Numero != nil {
		base.Numero = encima.Numero
	}
	if encima.Titulo != nil {
		base.Titulo = encima.Titulo
	}
	if encima.Artista != nil {
		base.Artista = encima.Artista
	}
	if encima.TituloDisco != nil {
		base.TituloDisco = encima.TituloDisco
	}
	if encima.ArtistaDisco != nil {
		base.ArtistaDisco = encima.ArtistaDisco
	}
	if encima.Anio != nil {
		base.Anio = encima.Anio
	}
	if encima.Genero != nil {
		base.Genero = encima.Genero
	}
	return base
}

// comprobarRenombrado devuelve el nombre nuevo de la carpeta ("" si no hay
// que renombrar). Lo comprueba entero antes de que se escriba nada: nombre
// válido, la carpeta no es una raíz y no hay otra con ese nombre.
func (r *Rutas) comprobarRenombrado(c contexto, carpeta string, pedido *string) (string, error) {
	if pedido == nil || *pedido == filepath.Base(carpeta) {
		return "", nil
	}
	nombre := *pedido
	comprobarNombre := ficheros.ComprobarNombre
	if c.deshaciendo {
		comprobarNombre = ficheros.ComprobarNombreOriginal
	}
	if err := comprobarNombre(nombre); err != nil {
		return "", err
	}
	if _, err := c.guarda.Interior(carpeta); err != nil {
		return "", err
	}
	hermanas, err := os.ReadDir(filepath.Dir(carpeta))
	if err != nil {
		return "", fallo.Nuevo(http.StatusInternalServerError,
			fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(filepath.Dir(carpeta)), err.Error()))
	}
	for _, e := range hermanas {
		if e.Name() != filepath.Base(carpeta) && strings.EqualFold(e.Name(), nombre) {
			return "", fallo.Nuevo(http.StatusConflict, fmt.Sprintf(plantillaYaHay, nombre))
		}
	}
	return nombre, nil
}

// escribirCampos es etiquetas.Escribir. Es una variable para que las pruebas
// puedan forzar un fallo de escritura en cualquier plataforma.
var escribirCampos = etiquetas.Escribir

// escribirEtiquetas captura las crudas de todos los ficheros antes de escribir
// nada; si alguna falla, la edición falla sin tocar el disco. Al deshacer, las
// crudas del cuerpo son el destino, así que el estado previo se guarda aparte
// para poder volver a él. Después escribe los cambios (o devuelve las crudas del
// cuerpo). Si uno falla, devuelve los ya escritos a sus valores y da el 500 con
// el fichero.
func escribirEtiquetas(escrituras []escritura) error {
	for i := range escrituras {
		crudas, err := etiquetas.LeerCrudas(escrituras[i].pista.Fichero, escrituras[i].cambios.aEtiquetas())
		if err != nil {
			return errorLecturaCrudas(escrituras[i].pista.Fichero, err)
		}
		if escrituras[i].restaurar {
			escrituras[i].previas = &crudas
			continue
		}
		escrituras[i].crudas = &crudas
	}
	for i, e := range escrituras {
		var err error
		if e.restaurar && e.crudas != nil {
			err = etiquetas.RestaurarCrudas(e.pista.Fichero, *e.crudas)
		} else {
			err = escribirCampos(e.pista.Fichero, e.cambios.aEtiquetas())
		}
		if err != nil {
			return conRestos(errorEscritura(e.pista.Fichero, err), devolverEtiquetas(escrituras[:i]))
		}
	}
	return nil
}

// errorLecturaCrudas es el 500 de un fichero que no se pudo leer antes de
// editarlo; no se ha escrito nada.
func errorLecturaCrudas(fichero string, causa error) error {
	return fallo.Nuevo(http.StatusInternalServerError,
		fmt.Sprintf("No se pudo leer «%s» antes de editarla: %v. No se ha cambiado nada",
			filepath.Base(fichero), causa))
}

// devolverEtiquetas deja cada fichero con los valores crudos que tenía antes y
// devuelve los nombres de los que no pudo devolver (también al log).
func devolverEtiquetas(escrituras []escritura) []string {
	var sinDevolver []string
	for _, e := range escrituras {
		var err error
		// Al deshacer, crudas es el destino y previas el estado al que hay que
		// volver si algo falla.
		valores := e.crudas
		if e.previas != nil {
			valores = e.previas
		}
		if valores != nil {
			err = etiquetas.RestaurarCrudas(e.pista.Fichero, *valores)
		} else {
			inversa := e.cambios.inversaDe(e.pista.Etiquetas)
			err = escribirCampos(e.pista.Fichero, inversa.aEtiquetas())
		}
		if err != nil {
			log.Printf("[edicion] no se pudo devolver %s a sus valores: %v", e.pista.Fichero, err)
			sinDevolver = append(sinDevolver, filepath.Base(e.pista.Fichero))
		}
	}
	return sinDevolver
}

// conRestos añade al mensaje de err los ficheros que no se pudieron devolver a
// su valor (mismo estado HTTP; 500 si err no lleva uno).
func conRestos(err error, sinDevolver []string) error {
	if len(sinDevolver) == 0 {
		return err
	}
	estado := http.StatusInternalServerError
	var f *fallo.Error
	if errors.As(err, &f) {
		estado = f.Estado
	}
	return fallo.Nuevo(estado, fmt.Sprintf("%s. No se pudieron devolver a sus valores: %s",
		err.Error(), strings.Join(sinDevolver, ", ")))
}

// inversaEditar arma el paso que deshace la edición: por pista, los valores
// viejos de lo tocado.
func inversaEditar(d discoLeido, escrituras []escritura, soloPlex []cambioPista, disco cambiosDisco, nuevoNombre string) Paso {
	var cuerpo cuerpoEditar
	for _, e := range escrituras {
		cuerpo.Pistas = append(cuerpo.Pistas, e.cambios.inversaDe(e.pista.Etiquetas))
		if e.crudas != nil {
			if cuerpo.Crudas == nil {
				cuerpo.Crudas = map[int64]etiquetas.Crudas{}
			}
			cuerpo.Crudas[e.pista.Clave] = *e.crudas
		}
	}
	for _, cp := range soloPlex {
		cuerpo.Pistas = append(cuerpo.Pistas, cp.inversaDe(viejasDePlex(d, cp.Clave)))
	}
	if len(escrituras) == 0 && !disco.vacio() {
		cuerpo.Disco = viejoDisco(d, disco)
	}
	if nuevoNombre != "" {
		viejo := filepath.Base(d.carpeta)
		cuerpo.NombreCarpeta = &viejo
	}
	return Paso{Tipo: pasoEditar, Clave: d.plex.Clave, Cuerpo: aCrudo(cuerpo)}
}

// viejasDePlex devuelve los valores que Plex tenía de una pista.
func viejasDePlex(d discoLeido, clave int64) etiquetas.Etiquetas {
	for _, p := range d.pistas {
		if p.Clave == clave {
			return etiquetas.Etiquetas{Titulo: p.Titulo, Artista: p.Artista, NumeroDisco: p.Disco, NumeroPista: p.Numero}
		}
	}
	return etiquetas.Etiquetas{}
}

// viejoDisco devuelve los valores que Plex tenía de los campos de disco
// tocados (para discos sin ninguna pista editable).
func viejoDisco(d discoLeido, tocado cambiosDisco) *cambiosDisco {
	var viejo cambiosDisco
	if tocado.Titulo != nil {
		viejo.Titulo = &d.plex.Titulo
	}
	if tocado.Artista != nil {
		viejo.Artista = &d.plex.Artista
	}
	if tocado.Anio != nil {
		viejo.Anio = &d.plex.Anio
	}
	if tocado.Genero != nil {
		genero := strings.Join(d.plex.Generos, ", ")
		viejo.Genero = &genero
	}
	return &viejo
}

// planDeEdicion arma el paso de Plex de la edición. `carpeta` es la carpeta
// final y `carpetaVieja` la de antes (distinta si se renombró).
func planDeEdicion(clave int64, carpeta, carpetaVieja string, escrituras []escritura, soloPlex []cambioPista, disco cambiosDisco) planEditar {
	plan := planEditar{
		disco: clave, carpeta: carpeta, carpetaVieja: carpetaVieja, artista: disco.Artista,
		camposDisco: disco.camposDePlex(), refrescar: len(escrituras) > 0,
	}
	for _, e := range escrituras {
		plan.pistas = append(plan.pistas, planPista{clave: e.pista.Clave, campos: e.cambios.camposDePlex(), editable: true})
	}
	for _, cp := range soloPlex {
		plan.pistas = append(plan.pistas, planPista{clave: cp.Clave, campos: cp.camposDePlex()})
	}
	return plan
}
