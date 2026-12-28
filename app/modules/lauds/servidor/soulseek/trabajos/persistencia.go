package trabajos

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// Nombres de los ficheros de datos, dentro de Opciones.Carpeta.
const (
	ficheroTrabajos  = "trabajos.json"
	ficheroHistorial = "historial-usuarios.json"
)

// ficheroLista es un fichero de la lista del intento actual.
type ficheroLista struct {
	RutaRed   string `json:"rutaRed"`
	RutaLocal string `json:"rutaLocal"`
	Tamano    int64  `json:"tamano"`
}

// registro es lo que se guarda de cada trabajo; solo Trabajo sale por la API.
// Los campos sin etiqueta json son de ejecución y no se guardan.
type registro struct {
	Trabajo          Trabajo                    `json:"trabajo"`
	Busqueda         string                     `json:"busqueda"`
	Fuente           puntuacion.Fuente          `json:"fuente"`
	Original         puntuacion.Fuente          `json:"original"`
	UnFichero        bool                       `json:"unFichero,omitempty"` // suelto de una sola pista
	Alternativas     []puntuacion.Fuente        `json:"alternativas"`
	Descartadas      []string                   `json:"descartadas"`
	Pistas           []puntuacion.PistaEsperada `json:"pistas"`
	Ficheros         []ficheroLista             `json:"ficheros"`
	CarpetaDescargas string                     `json:"carpetaDescargas"`
	Servidor         plex.Servidor              `json:"servidor"`
	PasoFallido      string                     `json:"pasoFallido"`
	Proceso          *Proceso                   `json:"proceso,omitempty"`        // lo que el usuario decidió al procesar un trabajo suelto
	Propuesta        *procesado.Propuesta       `json:"propuesta,omitempty"`      // la de la pestaña Procesar, calculada al quedar listo
	FirmaPropuesta   string                     `json:"firmaPropuesta,omitempty"` // firma de la carpeta cuando se calculó la propuesta

	corriendo      bool
	cancelar       context.CancelFunc
	hecho          chan struct{}
	inicioFuente   time.Time
	ultimoProgreso time.Time
	// ultimoByte es cuándo se vio crecer Trabajo.Bytes por última vez. No se
	// persiste: tras reiniciar no hay bytes recientes que contar.
	ultimoByte time.Time
	// descargaEnMarcha dice si alguna de sus descargas está de verdad en Fase
	// Descargando (no basta con que el trabajo tenga ya el estado pegado).
	descargaEnMarcha bool
}

// cargar lee un fichero JSON. Ausente deja destino vacío; ilegible lo
// renombra a <nombre>.roto-<unix>, avisa al log y también lo deja vacío.
func (g *Gestor) cargar(nombre string, destino any) {
	ruta := filepath.Join(g.o.Carpeta, nombre)
	err := disco.LeerJSON(ruta, destino)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return
	}
	roto := ruta + ".roto-" + strconv.FormatInt(g.ahora().Unix(), 10)
	if errRen := os.Rename(ruta, roto); errRen != nil {
		log.Printf("soulseek: %s es ilegible (%v) y no se pudo apartar: %v", ruta, err, errRen)
		return
	}
	log.Printf("soulseek: %s era ilegible (%v); se apartó a %s y se empieza vacío", ruta, err, roto)
}

// cargarTodo carga los dos ficheros en el gestor.
func (g *Gestor) cargarTodo() {
	var regs []*registro
	g.cargar(ficheroTrabajos, &regs)
	for _, r := range regs {
		if r == nil {
			continue
		}
		normalizar(r)
		if !terminado(r.Trabajo.Estado) && !filepath.IsAbs(r.CarpetaDescargas) {
			marcarFallido(r, errCarpetaRelativa(r.CarpetaDescargas).Error(), g.ahora())
			log.Printf("soulseek: el trabajo %s se marca fallido: %s", r.Trabajo.ID, r.Trabajo.Error)
		}
		g.regs = append(g.regs, r)
	}
	g.cargar(ficheroHistorial, &g.historial)
	if g.historial == nil {
		g.historial = map[string]puntuacion.Historial{}
	}
}

// normalizar deja los campos de lista sin nil.
func normalizar(r *registro) {
	if r.Alternativas == nil {
		r.Alternativas = []puntuacion.Fuente{}
	}
	if r.Descartadas == nil {
		r.Descartadas = []string{}
	}
	if r.Pistas == nil {
		r.Pistas = []puntuacion.PistaEsperada{}
	}
	if r.Ficheros == nil {
		r.Ficheros = []ficheroLista{}
	}
}

// guardarTrabajos escribe trabajos.json. Se llama con el cerrojo tomado; un
// error va al log y no para nada. El estado por fichero de cada trabajo no se
// persiste: la lista ya está en registro.Ficheros y se reconstruye (T67).
func (g *Gestor) guardarTrabajos() {
	lista := make([]*registro, len(g.regs))
	for i, r := range g.regs {
		copia := *r
		copia.Trabajo.Ficheros = nil
		lista[i] = &copia
	}
	if err := disco.GuardarJSON(filepath.Join(g.o.Carpeta, ficheroTrabajos), lista); err != nil {
		log.Printf("soulseek: no se pudo guardar %s: %v", ficheroTrabajos, err)
	}
}

// guardarHistorial escribe historial-usuarios.json. Se llama con el cerrojo tomado.
func (g *Gestor) guardarHistorial() {
	if err := disco.GuardarJSON(filepath.Join(g.o.Carpeta, ficheroHistorial), g.historial); err != nil {
		log.Printf("soulseek: no se pudo guardar %s: %v", ficheroHistorial, err)
	}
}

// Historial devuelve una copia de historial-usuarios.json.
func (g *Gestor) Historial() map[string]puntuacion.Historial {
	g.mu.Lock()
	defer g.mu.Unlock()
	copia := make(map[string]puntuacion.Historial, len(g.historial))
	for u, h := range g.historial {
		copia[u] = h
	}
	return copia
}

// apuntarOk suma un éxito al usuario. Se llama con el cerrojo tomado.
func (g *Gestor) apuntarOk(usuario string) {
	h := g.historial[usuario]
	h.Ok++
	g.historial[usuario] = h
	g.guardarHistorial()
}

// apuntarFallo suma un fallo al usuario. Se llama con el cerrojo tomado.
func (g *Gestor) apuntarFallo(usuario string) {
	h := g.historial[usuario]
	h.Fallos++
	g.historial[usuario] = h
	g.guardarHistorial()
}
