// El reindexado aplazado que sigue a una edición de metadatos.
//
// Porta programarReindex (server.js 1378-1405). Tras editar, el índice en
// caché miente, pero no se reconstruye en el acto: una tanda de correcciones
// son muchas llamadas seguidas y cada reconstrucción cuesta unos 40 s, así que
// se espera a que el usuario pare. Por cada servidor y sección solo queda el
// último reindexado programado. La reconstrucción corre fuera de la petición,
// con context.Background() (convención 13).
package biblioteca

import (
	"context"
	"log"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
)

// esperaReindex es el retraso de programarReindex: lo que se espera a que el
// usuario deje de corregir antes de reconstruir el índice.
const esperaReindex = 20 * time.Second

// claveReindex es indexKey: un reindexado aplazado por servidor y sección.
type claveReindex struct {
	maquina string // machineId del servidor
	seccion int64
}

// programador aplaza las reconstrucciones de índice que siguen a una edición
// de metadatos y agrupa las que llegan seguidas: por cada servidor y sección
// solo queda la última. Es seguro entre gorrutinas.
type programador struct {
	plex   *plex.Cliente
	indice *indice.Almacen
	espera time.Duration // esperaReindex; las pruebas la acortan

	mu         sync.Mutex
	pendientes map[claveReindex]*time.Timer
	fondo      sync.WaitGroup // reconstrucciones en marcha; solo pruebas
}

// nuevoProgramador crea un programador vacío con la espera de esperaReindex.
func nuevoProgramador(cliente *plex.Cliente, almacen *indice.Almacen) *programador {
	return &programador{
		plex:       cliente,
		indice:     almacen,
		espera:     esperaReindex,
		pendientes: map[claveReindex]*time.Timer{},
	}
}

// programar es programarReindex: cancela el reindexado pendiente de esa
// sección, si lo había, y apunta otro para dentro de p.espera.
func (p *programador) programar(servidor plex.Servidor, seccionID int64) {
	k := claveReindex{maquina: servidor.MachineID, seccion: seccionID}
	p.mu.Lock()
	defer p.mu.Unlock()
	if previo := p.pendientes[k]; previo != nil {
		if previo.Stop() {
			// No llegará a correr: se le da su Done aquí.
			p.fondo.Done()
		}
	}
	p.fondo.Add(1)
	p.pendientes[k] = time.AfterFunc(p.espera, func() {
		defer p.fondo.Done()
		p.reconstruir(servidor, seccionID)
	})
}

// reconstruir es el cuerpo del setTimeout de programarReindex: lo que corre
// cuando vence la espera.
func (p *programador) reconstruir(servidor plex.Servidor, seccionID int64) {
	k := claveReindex{maquina: servidor.MachineID, seccion: seccionID}
	p.mu.Lock()
	delete(p.pendientes, k)
	p.mu.Unlock()

	ctx := context.Background()
	secciones, err := pedirSecciones(ctx, p.plex, servidor)
	if err != nil {
		log.Printf("[meta] no se pudo reconstruir el índice: %v", err)
		return
	}
	d, hay := buscarSeccion(secciones, seccionID)
	if !hay {
		return
	}
	if err := p.indice.Reconstruir(ctx, servidor, indice.SeccionDe(seccionID, d.Directorio)); err != nil {
		log.Printf("[meta] no se pudo reconstruir el índice: %v", err)
		return
	}
	log.Printf("[meta] índice de %s reconstruido tras editar", string(d.Title))
}

// esperarFondo espera a que terminen las reconstrucciones lanzadas. Solo lo
// llaman las pruebas.
func (p *programador) esperarFondo() {
	p.fondo.Wait()
}
