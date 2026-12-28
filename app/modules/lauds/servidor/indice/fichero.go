// El índice guardado en disco, con el mismo nombre y formato que el servidor
// Node: index-<machineId>-<sección>.json.gz. En el fichero va la base (lo que
// dio Plex más los confirmados); el publicado se calcula al cargar aplicando la
// capa. Los índices no se leen hasta que se pide una sección. Lo que escribe
// Node lo lee Go y al revés, con cualquier nivel de compresión.
package indice

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"

	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// cabecera es lo único que hace falta leer de un índice guardado.
type cabecera struct {
	Seccion   Seccion       `json:"section"`
	BuiltAt   modelo.Numero `json:"builtAt"`
	TotalSize modelo.Numero `json:"totalSize"`
}

// rutaFichero es indexFile: el fichero del índice de una sección. Los pares de
// rutas no identidad añaden su huella para no reutilizar un índice de otras
// carpetas; los pares identidad y la ausencia de pares dejan el nombre de
// siempre. La huella es la de la entrada, no la de los ajustes del momento: un
// parche o una construcción vieja no escriben en el fichero de los pares nuevos.
func (a *Almacen) rutaFichero(servidor plex.Servidor, seccionID int64, huella string) string {
	nombre := "index-" + servidor.MachineID + "-" + strconv.FormatInt(seccionID, 10)
	if huella != "" {
		nombre += "-" + huella
	}
	return filepath.Join(a.carpeta, nombre+".json.gz")
}

// cargarDeDisco es loadIndexFromDisk: lee la base de la sección y devuelve su
// entrada, o nil si no está o no se puede leer. En disco solo está la base; el
// publicado se calcula aquí aplicando la capa vigente. Si la capa cambia
// mientras se calcula, se repite para no publicar una ruta vieja.
func (a *Almacen) cargarDeDisco(servidor plex.Servidor, seccionID int64, huella string) *entrada {
	ruta := a.rutaFichero(servidor, seccionID, huella)
	base, err := os.ReadFile(ruta)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("[index] no se pudo leer %s: %v", ruta, err)
		}
		return nil
	}
	construidoReal, total, seccion, err := leerCabecera(base)
	if err != nil {
		log.Printf("[index] no se pudo leer %s: %v", ruta, err)
		return nil
	}

	k := clave{maquina: servidor.MachineID, seccion: seccionID, huella: huella}
	kr := claveRutas{maquina: servidor.MachineID, seccion: seccionID}
	for {
		a.mu.Lock()
		if existente := a.entradas[k]; existente != nil {
			a.mu.Unlock()
			return existente
		}
		capa := append([]cambioRuta(nil), a.rutas[kr]...)
		a.mu.Unlock()
		a.enCostura(costuraCarga)

		// Con capa, el builtAt publicado es el de ahora: una ventana que cargó
		// antes del cambio tiene que recargar aunque el reinicio llegue antes
		// que su sondeo.
		publicadoEn := a.horaPublicada(capa, construidoReal)
		gz, err := publicarDesdeBase(base, capa, publicadoEn, a.windows)
		if err != nil {
			log.Printf("[index] no se pudo aplicar la capa a %s: %v", ruta, err)
			return nil
		}

		a.mu.Lock()
		if existente := a.entradas[k]; existente != nil {
			a.mu.Unlock()
			return existente
		}
		if !mismosCambios(capa, a.rutas[kr]) {
			a.mu.Unlock()
			continue
		}
		nueva := &entrada{
			huella:         huella,
			base:           base,
			gz:             gz,
			etag:           etagDe(gz),
			generacion:     1,
			construidoEn:   publicadoEn,
			construidoReal: construidoReal,
			totalSize:      total,
			seccion:        seccion,
			// revisadoEn 0: tras un reinicio se vuelve a preguntar a Plex.
		}
		a.entradas[k] = nueva
		a.mu.Unlock()
		return nueva
	}
}

// leerCabecera descomprime el índice y saca su builtAt, su totalSize y su
// sección sin guardar las pistas. Valida el texto entero como JSON.parse.
func leerCabecera(gz []byte) (construidoEn, total int64, seccion Seccion, err error) {
	datos, err := descomprimirGZ(gz)
	if err != nil {
		return 0, 0, Seccion{}, err
	}
	texto := bytes.TrimLeft(datos, " \t\r\n")
	if len(texto) == 0 || texto[0] != '{' {
		return 0, 0, Seccion{}, errors.New("el índice no es un objeto JSON")
	}
	var c cabecera
	if err := json.Unmarshal(datos, &c); err != nil {
		return 0, 0, Seccion{}, err
	}
	return c.BuiltAt.Entero(), c.TotalSize.Entero(), c.Seccion, nil
}
