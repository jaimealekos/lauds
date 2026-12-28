// Package plexapi lee de la API HTTP de Plex el historial de escuchas, las
// cuentas y los dispositivos.
//
// Es la fuente degradada de laudstats: se usa cuando la base de datos de Plex
// no está o no se puede leer. La API HTTP no da guid, duración, álbum por
// identificador, etiquetas, similares, notas ni saltos, así que los campos que
// dependen de ellos quedan vacíos; el ratingKey es el mismo item_id de la base.
package plexapi

import (
	"context"
	"encoding/json"
	"strconv"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// TamanoPorDefecto es cuántas entradas pide por página
// (X-Plex-Container-Size).
const TamanoPorDefecto = 200

// MaxPaginas acota una lectura del historial completo: 200 páginas de 200
// entradas cubren de sobra una biblioteca grande. Al llegar, se devuelve lo
// leído.
const MaxPaginas = 200

// Lector habla con un servidor Plex concreto. Se crea por sincronización.
type Lector struct {
	cliente  *plex.Cliente
	servidor plex.Servidor
	tamano   int // TamanoPorDefecto; las pruebas lo acortan
}

// Nuevo crea un Lector para el servidor y el cliente dados.
func Nuevo(cliente *plex.Cliente, servidor plex.Servidor) *Lector {
	return &Lector{cliente: cliente, servidor: servidor, tamano: TamanoPorDefecto}
}

// entrada es una fila del historial de Plex. Todos los campos numéricos van con
// modelo.Numero porque Plex los manda como número o como cadena según el caso.
type entrada struct {
	RatingKey        modelo.Numero `json:"ratingKey"` // número o cadena
	LibrarySectionID modelo.Numero `json:"librarySectionID"`
	Type             string        `json:"type"`
	Title            string        `json:"title"`
	ParentTitle      string        `json:"parentTitle"`
	GrandparentTitle string        `json:"grandparentTitle"`
	Index            modelo.Numero `json:"index"`
	ParentIndex      modelo.Numero `json:"parentIndex"`
	ViewedAt         modelo.Numero `json:"viewedAt"`
	AccountID        modelo.Numero `json:"accountID"`
	DeviceID         modelo.Numero `json:"deviceID"`
}

// contenedor es el envoltorio JSON con el que responde Plex: una única clave
// MediaContainer con los datos y, en su caso, las listas paginadas.
type contenedor struct {
	MediaContainer struct {
		TotalSize int               `json:"totalSize"`
		Metadata  []json.RawMessage `json:"Metadata"`
		Account   []json.RawMessage `json:"Account"`
		Device    []json.RawMessage `json:"Device"`
		Directory []json.RawMessage `json:"Directory"`
	} `json:"MediaContainer"`
}

// Vistas devuelve las escuchas musicales de las secciones ids con
// viewedAt >= desde, de la más vieja a la más nueva. Con ids vacía no se filtra
// por sección; solo se miran las entradas de tipo track. Los campos que la API
// no da van nil (DuracionMS, ArtistaID); el ratingKey es el item_id de la base,
// así que va a ItemID, y GUID queda "".
func (l *Lector) Vistas(ctx context.Context, ids []int64, desde int64) ([]almacen.Escucha, error) {
	vistas := make([]almacen.Escucha, 0)
	inicio := 0
	parar := false
	for pagina := 0; pagina < MaxPaginas && !parar; pagina++ {
		var respuesta contenedor
		err := l.cliente.JSON(ctx, l.servidor.BaseURI,
			"/status/sessions/history/all?sort=viewedAt:desc",
			plex.Opciones{
				Token: l.servidor.Token,
				Cabeceras: map[string]string{
					"X-Plex-Container-Start": strconv.Itoa(inicio),
					"X-Plex-Container-Size":  strconv.Itoa(l.tamano),
				},
			}, &respuesta)
		if err != nil {
			return nil, err
		}
		contenido := respuesta.MediaContainer
		// Sin Metadata no hay más historial que leer.
		if len(contenido.Metadata) == 0 {
			break
		}
		for _, cruda := range contenido.Metadata {
			var e entrada
			if err := json.Unmarshal(cruda, &e); err != nil {
				// Una entrada ilegible se salta como una a la que le falte un
				// campo; no invalida el resto de la página.
				continue
			}
			if e.Type != "track" {
				continue
			}
			if len(ids) > 0 && !contiene(ids, e.LibrarySectionID.Entero()) {
				continue
			}
			if !e.ViewedAt.Presente() {
				continue
			}
			// Vienen de más nueva a más vieja: en cuanto una se sale del rango,
			// las siguientes también.
			if e.ViewedAt.Entero() < desde {
				parar = true
				break
			}
			if escucha, ok := convertir(e); ok {
				vistas = append(vistas, escucha)
			}
		}
		if parar {
			break
		}
		if inicio+len(contenido.Metadata) >= contenido.TotalSize {
			break
		}
		inicio += len(contenido.Metadata)
	}
	invertir(vistas)
	return vistas, nil
}

// Cuentas devuelve las cuentas de Plex (id y nombre).
func (l *Lector) Cuentas(ctx context.Context) ([]almacen.Cuenta, error) {
	var respuesta contenedor
	if err := l.cliente.JSON(ctx, l.servidor.BaseURI, "/accounts",
		plex.Opciones{Token: l.servidor.Token}, &respuesta); err != nil {
		return nil, err
	}
	crudas := respuesta.MediaContainer.Account
	if len(crudas) == 0 {
		crudas = respuesta.MediaContainer.Directory
	}
	cuentas := make([]almacen.Cuenta, 0, len(crudas))
	for _, cruda := range crudas {
		var a struct {
			ID   modelo.Numero `json:"id"`
			Name string        `json:"name"`
		}
		if err := json.Unmarshal(cruda, &a); err != nil {
			continue
		}
		if !a.ID.Presente() {
			continue
		}
		cuentas = append(cuentas, almacen.Cuenta{ID: a.ID.Entero(), Nombre: a.Name})
	}
	return cuentas, nil
}

// Dispositivos devuelve los dispositivos de Plex (id, identificador, nombre y
// plataforma), con los campos que falten como cadenas vacías.
func (l *Lector) Dispositivos(ctx context.Context) ([]almacen.Dispositivo, error) {
	var respuesta contenedor
	if err := l.cliente.JSON(ctx, l.servidor.BaseURI, "/devices",
		plex.Opciones{Token: l.servidor.Token}, &respuesta); err != nil {
		return nil, err
	}
	crudas := respuesta.MediaContainer.Device
	if len(crudas) == 0 {
		crudas = respuesta.MediaContainer.Directory
	}
	dispositivos := make([]almacen.Dispositivo, 0, len(crudas))
	for _, cruda := range crudas {
		var d struct {
			ID               modelo.Numero `json:"id"`
			Name             string        `json:"name"`
			Platform         string        `json:"platform"`
			ClientIdentifier string        `json:"clientIdentifier"`
		}
		if err := json.Unmarshal(cruda, &d); err != nil {
			continue
		}
		if !d.ID.Presente() {
			continue
		}
		dispositivos = append(dispositivos, almacen.Dispositivo{
			ID:            d.ID.Entero(),
			Identificador: d.ClientIdentifier,
			Nombre:        d.Name,
			Plataforma:    d.Platform,
		})
	}
	return dispositivos, nil
}

// convertir traduce una fila del historial a la escucha de laudstats. Devuelve
// false si el ratingKey no sirve como item_id: ausente, no numérico o cero (los
// identificadores de Plex empiezan en 1).
func convertir(e entrada) (almacen.Escucha, bool) {
	itemID := e.RatingKey.Entero()
	if !e.RatingKey.Presente() || itemID == 0 {
		return almacen.Escucha{}, false
	}
	return almacen.Escucha{
		Cuenta:      e.AccountID.Entero(),
		Seccion:     e.LibrarySectionID.Entero(),
		GUID:        "",
		Titulo:      e.Title,
		Album:       e.ParentTitle,
		Artista:     e.GrandparentTitle,
		Indice:      puntero(e.Index, false),
		Disco:       puntero(e.ParentIndex, false),
		EscuchadoEn: e.ViewedAt.Entero(),
		Dispositivo: puntero(e.DeviceID, true),
		ItemID:      &itemID,
	}, true
}

// puntero devuelve nil si el campo falta; con descartarCero, también si vale 0
// (los identificadores de Plex empiezan en 1).
func puntero(n modelo.Numero, descartarCero bool) *int64 {
	if !n.Presente() {
		return nil
	}
	v := n.Entero()
	if descartarCero && v == 0 {
		return nil
	}
	return &v
}

// contiene dice si seccion está en ids.
func contiene(ids []int64, seccion int64) bool {
	for _, id := range ids {
		if id == seccion {
			return true
		}
	}
	return false
}

// invertir deja la lista de escuchas de más vieja a más nueva.
func invertir(vistas []almacen.Escucha) {
	for i, j := 0, len(vistas)-1; i < j; i, j = i+1, j-1 {
		vistas[i], vistas[j] = vistas[j], vistas[i]
	}
}
