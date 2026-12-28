// Lo que pasa en segundo plano tras el trabajo de disco de una escritura:
// escaneo de Plex, reasignación de identidad, campos de Plex, papelera,
// reindexado y asiento en el registro.
package edicion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
)

const (
	// mensajeSinVaciar es el aviso de una operación que deja llena la papelera.
	mensajeSinVaciar = "La papelera de Plex no se ha vaciado: conserva los datos de lo que no se ha podido casar"
	// topeSinCasarEnAviso es cuántos ficheros sin casar se nombran en el aviso.
	topeSinCasarEnAviso = 5
)

// planEditar es el paso Plex (3) de una edición de etiquetas.
type planEditar struct {
	disco        int64
	carpeta      string            // carpeta del disco tras la edición (para reimportarlo)
	carpetaVieja string            // carpeta antes de la edición ("" si no se renombró)
	artista      *string           // artista nuevo del disco; nil si no cambia
	camposDisco  map[string]string // campos de Plex del disco: title, year, genre
	pistas       []planPista
	refrescar    bool // se escribió alguna etiqueta: Plex tiene que releer el disco
}

// planPista son los campos de Plex que cambian en una pista.
type planPista struct {
	clave    int64
	campos   map[string]string // title, originalTitle, index, parentIndex
	editable bool              // false: se fijan directamente, sin refresco
}

// asentar hace en segundo plano los pasos 1–5 de la arquitectura: escaneo,
// reasignación, campos de Plex, refrescar y vaciar papelera. Un error en un paso
// deja la operación en «fallo» con su mensaje pero sigue, y al final siempre
// apunta el asiento (la inversa se conserva). El reindexado sale del turno:
// después de cerrar la operación se lanza en segundo plano, contado en r.fondo.
func (r *Rutas) asentar(id, tipo string, c contexto, ef efecto) {
	ctx, cancelar := context.WithTimeout(context.Background(), topeAsentar)
	defer cancelar()

	primero := ef.causa
	anotar := func(paso string, err error) {
		log.Printf("[edicion] %s %s: %s: %v", tipo, id, paso, err)
		if primero == nil {
			primero = fmt.Errorf("No se pudo %s: %w", paso, err)
		}
	}

	r.ops.estado(id, estadoEscaneando)
	tocadas, avisos := r.escanear(ctx, c, ef.carpetas, anotar)

	claves := map[int64]int64{}
	if ef.foto != nil && len(ef.foto.Pistas) > 0 {
		r.ops.estado(id, estadoReasignando)
		nuevas, avisosIdentidad, err := r.reasignar(ctx, c, *ef.foto, ef.mapa)
		if err != nil {
			anotar("reasignar la identidad", err)
		} else {
			claves = nuevas
			avisos = append(avisos, avisosIdentidad...)
		}
	}

	// Si un disco renombrado no consiguió clave nueva, no se escribe sobre su
	// clave vieja (ya no existe): se busca por su carpeta nueva y, si no
	// aparece, la operación acaba en fallo. En ese caso la inversa no vale
	// (tiene las claves viejas), así que no se guarda; el mapa vieja → nueva
	// del disco sí viaja al navegador (lo apunta asentarEdicion).
	sinDisco := false
	for _, plan := range ef.ediciones {
		disco, porClaves, err := r.discoDeEdicion(ctx, c, plan, claves)
		if err != nil {
			anotar("fijar los campos en Plex", err)
			sinDisco = true
			continue
		}
		if !porClaves && disco != plan.disco {
			sinDisco = true
		}
		if err := r.asentarEdicion(ctx, c, plan, disco, claves); err != nil {
			anotar("fijar los campos en Plex", err)
		}
	}
	if sinDisco {
		ef.inversa = nil
	}
	for _, disco := range ef.refrescar {
		if _, err := r.plex.Refrescar(ctx, c.srv, claveNueva(claves, disco)); err != nil {
			anotar("refrescar el disco en Plex", err)
		}
	}
	// La papelera guarda lo que aún no se ha casado (y es de toda la sección):
	// solo se vacía si el escaneo acabó y todo casó, sin ningún fallo ni aviso, y
	// sin operaciones de la cola apartadas, que aún pueden necesitarla.
	if ef.vaciar && (primero != nil || len(avisos) > 0 || r.cola.hayTrabajoEnCola()) {
		avisos = append(avisos, mensajeSinVaciar)
	} else if ef.vaciar {
		for _, s := range tocadas {
			if err := r.plex.VaciarPapelera(ctx, c.srv, s.ID); err != nil {
				anotar("vaciar la papelera de Plex", err)
			}
		}
	}

	// Los avisos del propio trabajo van después de decidir la papelera: no son
	// fallos y no deben impedir vaciarla.
	avisos = append(avisos, ef.avisos...)
	r.ops.avisos(id, avisos)
	r.registrarFin(id, tipo, c, ef, claves, primero)

	// La operación ya está cerrada: el reindexado se agrupa con el resto y no
	// retiene el turno, así que otra edición puede empezar mientras tanto.
	r.programarReindexado(tocadas, c.srv)
}

// registrarFin apunta el asiento (con la inversa reescrita con las claves
// nuevas) y deja la operación en listo o fallo.
func (r *Rutas) registrarFin(id, tipo string, c contexto, ef efecto, claves map[int64]int64, causa error) {
	inversa := reescribirInversa(ef.inversa, claves)
	estado, mensaje := estadoListo, ""
	if causa != nil {
		estado, mensaje = estadoFallo, causa.Error()
	}
	detalle := ef.detalle
	if detalle == nil {
		detalle = map[string]any{}
	}
	r.ops.claves(id, claves)
	r.registro.agregar(Asiento{
		ID: id, H: r.ahora().Unix(), Tipo: tipo, Usuario: c.usuario,
		Detalle: aCrudo(detalle), Inversa: inversa, Estado: estado, Error: mensaje,
	})
	r.ops.terminar(id, estado, mensaje, inversa != nil)
}

// escanear pide a Plex el escaneo de cada carpeta (sin repetir ni escanear una
// que ya cae dentro de otra) y devuelve las secciones tocadas, sin repetir, y un
// aviso por cada escaneo que venció su tope sin acabar.
func (r *Rutas) escanear(ctx context.Context, c contexto, carpetas []string, anotar func(string, error)) ([]plexed.Seccion, []string) {
	var tocadas []plexed.Seccion
	var avisos []string
	vistas := map[int64]bool{}
	for _, carpeta := range sinHijas(carpetas) {
		seccion, ok := plexed.SeccionDeRuta(c.secciones, carpeta)
		if !ok {
			anotar("escanear «"+carpeta+"»", fmt.Errorf("no está en ninguna sección de música de Plex"))
			continue
		}
		if !vistas[seccion.ID] {
			vistas[seccion.ID] = true
			tocadas = append(tocadas, seccion)
		}
		terminado, err := r.plex.EscanearCarpeta(ctx, c.srv, seccion.ID, carpeta)
		if err != nil {
			anotar("escanear «"+carpeta+"»", err)
		} else if !terminado {
			avisos = append(avisos, fmt.Sprintf("Plex no acabó a tiempo de escanear «%s»", carpeta))
		}
	}
	return tocadas, avisos
}

// sinHijas limpia las rutas, quita las repetidas y las que están dentro de otra
// de la lista, y las ordena.
func sinHijas(rutas []string) []string {
	limpias := make([]string, 0, len(rutas))
	vistas := map[string]bool{}
	for _, ruta := range rutas {
		limpia := filepath.Clean(ruta)
		if !vistas[limpia] {
			vistas[limpia] = true
			limpias = append(limpias, limpia)
		}
	}
	sort.Strings(limpias)
	resultado := make([]string, 0, len(limpias))
	for _, ruta := range limpias {
		if !tieneMadre(resultado, ruta) {
			resultado = append(resultado, ruta)
		}
	}
	return resultado
}

// tieneMadre dice si alguna de las rutas contiene a ruta.
func tieneMadre(madres []string, ruta string) bool {
	for _, madre := range madres {
		if dentroDe(madre, ruta) {
			return true
		}
	}
	return false
}

// dentroDe dice si objetivo es base o está dentro de base (por componentes).
func dentroDe(base, objetivo string) bool {
	rel, err := filepath.Rel(base, objetivo)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// claveNueva devuelve la clave que Plex dio a clave tras el escaneo, o la
// misma si no cambió.
func claveNueva(claves map[int64]int64, clave int64) int64 {
	if nueva, ok := claves[clave]; ok {
		return nueva
	}
	return clave
}

// discoDeEdicion devuelve la clave que Plex tiene ahora del disco de una
// edición. Si la reasignación le dio clave nueva, es esa. Si no y la carpeta
// se renombró, la busca por su carpeta nueva (Plex pudo reasignarle una clave
// distinta sin que la identidad la casara); devuelve porClaves=false entonces,
// porque no hay mapa de pistas. Si no aparece, error y no se toca nada.
func (r *Rutas) discoDeEdicion(ctx context.Context, c contexto, plan planEditar, claves map[int64]int64) (int64, bool, error) {
	if nueva, ok := claves[plan.disco]; ok {
		return nueva, true, nil
	}
	if plan.carpetaVieja == "" || plan.carpetaVieja == plan.carpeta {
		return plan.disco, true, nil
	}
	seccion, ok := plexed.SeccionDeRuta(c.secciones, plan.carpeta)
	if !ok {
		return 0, false, fmt.Errorf("no se encontró en Plex el disco nuevo de «%s»: la carpeta no está en ninguna sección de música", plan.carpeta)
	}
	clave, esta, err := r.plex.DiscoPorCarpeta(ctx, c.srv, seccion.ID, plan.carpeta)
	if err != nil {
		return 0, false, err
	}
	if !esta {
		return 0, false, fmt.Errorf("no se encontró en Plex el disco nuevo de «%s»; sus campos no se tocaron", plan.carpeta)
	}
	return clave, false, nil
}

// asentarEdicion es el paso 3 de editar: primero el artista del disco (puede
// cambiarle la clave) y luego los campos. Un fallo del artista no impide fijar
// los campos; se devuelve al final. Tras asentar el artista se vuelve a
// resolver el disco: si éste reimportó la carpeta, `reimportarDisco` sumó a
// `claves` la clave nueva y los pasos siguientes no pueden escribir sobre la
// vieja. `tocaPistas` sale de esa segunda resolución: un disco hallado por su
// carpeta (sin mapa de pistas) no fija las pistas, para no escribir sobre
// claves muertas, y su mapa vieja → nueva se apunta en `claves` para que el
// navegador remapee el disco y `#/album/N`.
func (r *Rutas) asentarEdicion(ctx context.Context, c contexto, plan planEditar, disco int64, claves map[int64]int64) error {
	errArtista := r.asentarArtista(ctx, c, plan, disco, claves)
	if errArtista != nil {
		errArtista = fmt.Errorf("fijar el artista: %w", errArtista)
	}
	actual, tocaPistas, errDisco := r.discoDeEdicion(ctx, c, plan, claves)
	if errDisco != nil {
		return errors.Join(errArtista, errDisco)
	}
	if !tocaPistas {
		claves[plan.disco] = actual
	}
	return errors.Join(errArtista, r.asentarCampos(ctx, c, plan, actual, claves, tocaPistas))
}

// reasignar pasa la foto de identidad a Plex, escribe los avisos del informe
// en el log y devuelve las claves nuevas (nunca nil) y los avisos para quien
// usa lauds: un fallo parcial o algo sin casar.
func (r *Rutas) reasignar(ctx context.Context, c contexto, foto identidad.Foto, mapa map[string]string) (map[int64]int64, []string, error) {
	informe, err := r.identidad.Reasignar(ctx, c.srv, foto, mapa)
	if err != nil {
		return nil, nil, err
	}
	return informe.ClavesNuevas, avisosDeInforme(informe), nil
}

// avisosDeInforme junta y registra los avisos de una reasignación.
func avisosDeInforme(informe identidad.Informe) []string {
	avisos := append([]string{}, informe.Avisos...)
	if len(informe.SinCasar) > 0 {
		avisos = append(avisos, avisoSinCasar(informe.SinCasar))
	}
	for _, aviso := range avisos {
		log.Printf("[edicion] identidad: %s", aviso)
	}
	return avisos
}

// avisoSinCasar resume los ficheros que Plex no tiene tras el escaneo, con sus
// nombres hasta topeSinCasarEnAviso.
func avisoSinCasar(sinCasar []string) string {
	nombres := make([]string, 0, topeSinCasarEnAviso)
	for _, fichero := range sinCasar {
		if len(nombres) == topeSinCasarEnAviso {
			break
		}
		nombres = append(nombres, filepath.Base(fichero))
	}
	aviso := fmt.Sprintf("Plex no encuentra %d ficheros tras el escaneo: %s", len(sinCasar), strings.Join(nombres, ", "))
	if resto := len(sinCasar) - len(nombres); resto > 0 {
		aviso += fmt.Sprintf(" y %d más", resto)
	}
	return aviso
}

// asentarCampos desbloquea los campos tocados, pide el refresco del disco y
// fija en Plex, con bloqueo, lo que no coincide con lo escrito. Las pistas no
// editables se fijan directamente. Con `tocaPistas` falso (el disco se encontró
// por su carpeta, sin mapa de pistas) solo se tocan los campos del disco.
func (r *Rutas) asentarCampos(ctx context.Context, c contexto, plan planEditar, disco int64, claves map[int64]int64, tocaPistas bool) error {
	if plan.refrescar {
		if err := r.desbloquear(ctx, c, disco, plan, claves, tocaPistas); err != nil {
			return err
		}
		if _, err := r.plex.Refrescar(ctx, c.srv, disco); err != nil {
			return err
		}
	}
	if len(plan.camposDisco) > 0 {
		if err := r.fijarDisco(ctx, c, disco, plan); err != nil {
			return err
		}
	}
	if !tocaPistas {
		return nil
	}
	for _, p := range plan.pistas {
		if p.editable || len(p.campos) == 0 {
			continue
		}
		if err := r.plex.FijarCampos(ctx, c.srv, claveNueva(claves, p.clave), p.campos, true); err != nil {
			return err
		}
	}
	return r.fijarPistasSiDifieren(ctx, c, disco, plan, claves)
}

// desbloquear quita el bloqueo de los campos que la edición va a tocar.
func (r *Rutas) desbloquear(ctx context.Context, c contexto, disco int64, plan planEditar, claves map[int64]int64, tocaPistas bool) error {
	if err := r.plex.Desbloquear(ctx, c.srv, disco, nombresDe(plan.camposDisco)); err != nil {
		return err
	}
	if !tocaPistas {
		return nil
	}
	for _, p := range plan.pistas {
		if !p.editable {
			continue
		}
		if err := r.plex.Desbloquear(ctx, c.srv, claveNueva(claves, p.clave), nombresDe(p.campos)); err != nil {
			return err
		}
	}
	return nil
}

// nombresDe devuelve las claves del mapa, ordenadas.
func nombresDe(campos map[string]string) []string {
	nombres := make([]string, 0, len(campos))
	for nombre := range campos {
		nombres = append(nombres, nombre)
	}
	sort.Strings(nombres)
	return nombres
}

// fijarDisco fija los campos de Plex del disco: tras el refresco solo los que
// no coinciden con lo escrito; sin refresco (no se tocó ninguna etiqueta), todos.
func (r *Rutas) fijarDisco(ctx context.Context, c contexto, disco int64, plan planEditar) error {
	if plan.refrescar {
		return r.fijarDiscoSiDifiere(ctx, c, disco, plan.camposDisco)
	}
	return r.plex.FijarCampos(ctx, c.srv, disco, plan.camposDisco, true)
}

// fijarDiscoSiDifiere compara el disco de Plex con lo escrito y fija con
// bloqueo los campos que no coinciden.
func (r *Rutas) fijarDiscoSiDifiere(ctx context.Context, c contexto, disco int64, campos map[string]string) error {
	actual, err := r.plex.Disco(ctx, c.srv, disco)
	if err != nil {
		return err
	}
	distintos := map[string]string{}
	for campo, valor := range campos {
		switch campo {
		case "title":
			if actual.Titulo != valor {
				distintos[campo] = valor
			}
		case "year":
			if strconv.Itoa(actual.Anio) != valor {
				distintos[campo] = valor
			}
		case "genre":
			if !mismoGenero(actual.Generos, valor) {
				distintos[campo] = valor
			}
		}
	}
	if len(distintos) == 0 {
		return nil
	}
	return r.plex.FijarCampos(ctx, c.srv, disco, distintos, true)
}

// mismoGenero dice si Plex ya tiene exactamente ese género (o ninguno, si
// valor está vacío).
func mismoGenero(generos []string, valor string) bool {
	if valor == "" {
		return len(generos) == 0
	}
	return len(generos) == 1 && generos[0] == valor
}

// fijarPistasSiDifieren compara las pistas editables de Plex con lo escrito y
// fija con bloqueo los campos que no coinciden.
func (r *Rutas) fijarPistasSiDifieren(ctx context.Context, c contexto, disco int64, plan planEditar, claves map[int64]int64) error {
	if !plan.refrescar || !hayEditables(plan) {
		return nil
	}
	pistas, err := r.plex.PistasDeDisco(ctx, c.srv, disco)
	if err != nil {
		return err
	}
	porClave := make(map[int64]plexed.Pista, len(pistas))
	for _, p := range pistas {
		porClave[p.Clave] = p
	}
	for _, p := range plan.pistas {
		if !p.editable || len(p.campos) == 0 {
			continue
		}
		clave := claveNueva(claves, p.clave)
		actual, ok := porClave[clave]
		if !ok {
			continue
		}
		distintos := camposDistintos(actual, p.campos)
		if len(distintos) == 0 {
			continue
		}
		if err := r.plex.FijarCampos(ctx, c.srv, clave, distintos, true); err != nil {
			return err
		}
	}
	return nil
}

// hayEditables dice si el plan trae alguna pista editable con campos.
func hayEditables(plan planEditar) bool {
	for _, p := range plan.pistas {
		if p.editable && len(p.campos) > 0 {
			return true
		}
	}
	return false
}

// camposDistintos devuelve los campos de campos que la pista de Plex no tiene
// ya con ese valor.
func camposDistintos(actual plexed.Pista, campos map[string]string) map[string]string {
	distintos := map[string]string{}
	for campo, valor := range campos {
		igual := false
		switch campo {
		case "title":
			igual = actual.Titulo == valor
		case "originalTitle":
			igual = actual.Artista == valor || (valor == "" && !actual.ArtistaPropio)
		case "index":
			igual = strconv.Itoa(actual.Numero) == valor
		case "parentIndex":
			igual = strconv.Itoa(actual.Disco) == valor
		}
		if !igual {
			distintos[campo] = valor
		}
	}
	return distintos
}

// reescribirInversa cambia en los pasos las claves viejas por las nuevas que
// dio Plex. Sin cambios devuelve la misma inversa.
func reescribirInversa(inversa []Paso, claves map[int64]int64) []Paso {
	if len(inversa) == 0 || len(claves) == 0 {
		return inversa
	}
	nueva := make([]Paso, len(inversa))
	for i, paso := range inversa {
		nueva[i] = paso
		if paso.Tipo != pasoEditar {
			continue
		}
		nueva[i].Clave = claveNueva(claves, paso.Clave)
		var cuerpo cuerpoEditar
		if err := json.Unmarshal(paso.Cuerpo, &cuerpo); err != nil {
			log.Printf("[edicion] no se pudo reescribir la inversa: %v", err)
			continue
		}
		for j := range cuerpo.Pistas {
			cuerpo.Pistas[j].Clave = claveNueva(claves, cuerpo.Pistas[j].Clave)
		}
		nueva[i].Cuerpo = aCrudo(cuerpo)
	}
	return nueva
}

// aCrudo codifica v como JSON; un fallo (imposible con estos tipos) se avisa
// al log y deja null.
func aCrudo(v any) json.RawMessage {
	datos, err := json.Marshal(v)
	if err != nil {
		log.Printf("[edicion] no se pudo codificar %T: %v", v, err)
		return json.RawMessage("null")
	}
	return datos
}
