package trabajos

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// nombreTemporal es el prefijo de los nombres provisionales con que se
// renombran las pistas en dos fases (así un nombre final puede ser el actual
// de otra pista).
const nombreTemporal = ".lauds-renombrando-"

// PistaProceso es una pista tal como la dejó el usuario. Ruta es relativa a la
// carpeta del trabajo y lleva barras normales.
type PistaProceso struct {
	Ruta    string `json:"ruta"`
	Disco   int    `json:"disco"`
	Numero  int    `json:"numero"`
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
}

// CaratulaForzada es la carátula que el usuario eligió a mano en la pestaña
// Procesar (T41). Gana siempre al arte de la carpeta; Origen es «musicbrainz»
// (con RGMBID) o «itunes» (con URL). La resuelve Opciones.Caratulas.
type CaratulaForzada struct {
	Origen string `json:"origen"`
	RGMBID string `json:"rgmbid,omitempty"`
	URL    string `json:"url,omitempty"`
}

// Proceso son las decisiones del usuario sobre las pistas de un trabajo suelto.
// El resto (artista, disco, año, destino) va en el propio Trabajo.
type Proceso struct {
	Pistas   []PistaProceso   `json:"pistas"`
	Caratula *CaratulaForzada `json:"caratula,omitempty"`
}

// PeticionProcesar es lo que soulseek-rutas ya validó (destino dentro de una
// raíz, nombre válido) para procesar un trabajo por procesar.
type PeticionProcesar struct {
	Artista, Disco string
	Anio           int
	RGMBID         string
	Pistas         []PistaProceso
	Caratula       *CaratulaForzada // elegida a mano en la pestaña Procesar (T41)
	Destino        string           // absoluta y limpia
	NombreCarpeta  string
	Servidor       plex.Servidor
}

// dejarPorProcesar deja un trabajo suelto ya verificado a la espera del usuario.
func (g *Gestor) dejarPorProcesar(ctx context.Context, r *registro, red Red) {
	if g.cambiar(ctx, r, func(r *registro) {
		r.Trabajo.Estado = PorProcesar
		r.Trabajo.Progreso = 1
		r.Trabajo.Error = ""
		r.Trabajo.Velocidad = 0
		r.Trabajo.PosicionCola = nil
		r.Trabajo.Espera = nil
		r.PasoFallido = ""
	}) {
		g.anotarPropuesta(red, r.Trabajo.ID)
	}
}

// Procesar da los datos del usuario a un trabajo por procesar y lo pone en la
// cola de etiquetar, renombrar, mover y escanear.
func (g *Gestor) Procesar(id string, p PeticionProcesar) (Trabajo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.buscar(id)
	if i < 0 {
		return Trabajo{}, fmt.Errorf("%w: %s", ErrNoExiste, id)
	}
	r := g.regs[i]
	if r.Trabajo.Estado != PorProcesar {
		return Trabajo{}, &errorTexto{"Solo se puede procesar un trabajo que espera en «Procesar»", ErrNoProcesable}
	}
	if g.hayActivoConRGMBID(p.RGMBID, id) {
		return Trabajo{}, errYaActivo()
	}
	if _, err := os.Lstat(filepath.Join(p.Destino, p.NombreCarpeta)); err == nil {
		return Trabajo{}, &errorTexto{
			fmt.Sprintf("Ya existe «%s» en %s: cambia el nombre de la carpeta", p.NombreCarpeta, p.Destino),
			ErrYaExiste,
		}
	}
	if err := comprobarPistas(carpetaTrabajo(r), p.Pistas); err != nil {
		return Trabajo{}, err
	}
	r.Proceso = &Proceso{Pistas: append([]PistaProceso{}, p.Pistas...), Caratula: p.Caratula}
	r.Servidor = p.Servidor
	r.Trabajo.Artista, r.Trabajo.Disco, r.Trabajo.Anio, r.Trabajo.RGMBID = p.Artista, p.Disco, p.Anio, p.RGMBID
	r.Trabajo.Destino, r.Trabajo.NombreCarpeta = p.Destino, p.NombreCarpeta
	r.Trabajo.RutaFinal = ""
	r.Trabajo.Error = ""
	r.Trabajo.AvisoCaratula = ""
	r.Trabajo.Terminado = 0
	r.Trabajo.Estado = EnCola
	r.PasoFallido = ""
	g.guardarTrabajos()
	g.avisar()
	return g.paraAPI(r), nil
}

// CarpetaPorProcesar devuelve un trabajo por procesar y su carpeta de trabajo.
// ErrNoExiste si no hay tal trabajo y ErrNoProcesable si no está por procesar.
func (g *Gestor) CarpetaPorProcesar(id string) (Trabajo, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.buscar(id)
	if i < 0 {
		return Trabajo{}, "", fmt.Errorf("%w: %s", ErrNoExiste, id)
	}
	r := g.regs[i]
	if r.Trabajo.Estado != PorProcesar {
		return Trabajo{}, "", &errorTexto{"Solo se puede procesar un trabajo que espera en «Procesar»", ErrNoProcesable}
	}
	return g.paraAPI(r), carpetaTrabajo(r), nil
}

// volverAProcesar devuelve a «por-procesar» un trabajo procesado que falló, si
// su carpeta de trabajo sigue ahí. Con el cerrojo tomado.
func (g *Gestor) volverAProcesar(r *registro) (Trabajo, error) {
	carpeta := carpetaTrabajo(r)
	if info, err := os.Stat(carpeta); err != nil || !info.IsDir() {
		return Trabajo{}, fmt.Errorf("No se puede volver a procesar: la carpeta de trabajo %s ya no existe; descarta el trabajo y baja el disco otra vez", carpeta)
	}
	r.Proceso = nil
	r.PasoFallido = ""
	r.Trabajo.RutaFinal = ""
	r.Trabajo.Error = ""
	r.Trabajo.Terminado = 0
	r.Trabajo.Estado = PorProcesar
	g.guardarTrabajos()
	return g.paraAPI(r), nil
}

// pasoInicialProcesado es el paso en que arranca (o reanuda) un trabajo ya procesado.
func pasoInicialProcesado(v registro) string {
	switch v.Trabajo.Estado {
	case Moviendo, Escaneando:
		return v.Trabajo.Estado
	case EnCola:
		if v.Trabajo.RutaFinal != "" && v.PasoFallido == Escaneando {
			return Escaneando
		}
	}
	return Etiquetando
}

// comprobarPistas valida las pistas que manda el usuario: rutas locales que
// existen y son audio, números positivos y nombres finales distintos.
func comprobarPistas(carpeta string, pistas []PistaProceso) error {
	if len(pistas) == 0 {
		return invalido("no llega ninguna pista")
	}
	vistas := map[string]bool{}
	for _, p := range pistas {
		ruta := filepath.FromSlash(p.Ruta)
		if p.Ruta == "" || !filepath.IsLocal(ruta) {
			return invalido(fmt.Sprintf("la ruta «%s» no está dentro de la carpeta del trabajo", p.Ruta))
		}
		if !puntuacion.EsAudio(puntuacion.Extension(p.Ruta)) {
			return invalido(fmt.Sprintf("«%s» no es un fichero de audio", p.Ruta))
		}
		if info, err := os.Stat(filepath.Join(carpeta, ruta)); err != nil || !info.Mode().IsRegular() {
			return invalido(fmt.Sprintf("«%s» no está en la carpeta del trabajo", p.Ruta))
		}
		if p.Disco < 1 || p.Numero < 1 {
			return invalido(fmt.Sprintf("«%s» necesita un disco y un número de pista mayores que 0", p.Ruta))
		}
		clave := filepath.Clean(ruta)
		if vistas[clave] {
			return invalido(fmt.Sprintf("«%s» sale dos veces", p.Ruta))
		}
		vistas[clave] = true
	}
	if _, err := nombresFinales(pistas); err != nil {
		return err
	}
	return nil
}

func invalido(motivo string) error {
	return &errorTexto{"Datos para procesar no válidos: " + motivo, ErrProcesoInvalido}
}

// nombresFinales da la ruta final (relativa) de cada pista: «NN - Artista -
// Título.ext»; en una subcarpeta CDn si el álbum tiene más de un disco. Dos
// pistas con el mismo nombre final son un error.
func nombresFinales(pistas []PistaProceso) ([]string, error) {
	multiple := false
	for _, p := range pistas {
		if p.Disco > 1 {
			multiple = true
		}
	}
	nombres := make([]string, len(pistas))
	usados := map[string]string{}
	for i, p := range pistas {
		nombre := procesado.NombrePista(p.Numero, p.Artista, p.Titulo, filepath.Ext(p.Ruta))
		if multiple {
			nombre = procesado.CarpetaDeDisco(p.Disco) + "/" + nombre
		}
		clave := strings.ToLower(nombre)
		if otra, repetida := usados[clave]; repetida {
			return nil, invalido(fmt.Sprintf("«%s» y «%s» se llamarían igual (%s): cambia el número o el título", otra, p.Ruta, nombre))
		}
		usados[clave] = p.Ruta
		nombres[i] = nombre
	}
	return nombres, nil
}

// procesarCarpeta es el paso «etiquetando» de un trabajo procesado: elige la
// carátula, escribe las etiquetas, borra la basura y renombra las pistas.
func (g *Gestor) procesarCarpeta(ctx context.Context, r *registro) error {
	if !g.estadoDePaso(ctx, r, Etiquetando) {
		return ctx.Err()
	}
	v := g.ver(r)
	carpeta := carpetaTrabajo(&v)
	pistas := v.Proceso.Pistas
	caratula, aviso, err := g.elegirCaratula(ctx, carpeta, v.Trabajo.RGMBID, v.Proceso.Caratula)
	if err != nil {
		return err
	}
	if aviso != "" && !g.cambiar(ctx, r, func(rr *registro) { rr.Trabajo.AvisoCaratula = aviso }) {
		return ctx.Err()
	}
	if err := g.etiquetarPistas(carpeta, v, pistas); err != nil {
		return err
	}
	if err := guardarCaratula(carpeta, caratula); err != nil {
		return err
	}
	if err := borrarCaratulaPropia(carpeta); err != nil {
		return err
	}
	if err := borrarBasura(carpeta); err != nil {
		return err
	}
	if err := renombrarPistas(carpeta, pistas); err != nil {
		return err
	}
	quitarCarpetasVacias(carpeta)
	return ctx.Err()
}

// GuardarCaratulaPropia guarda junto a los ficheros del trabajo la imagen que
// el usuario subió en la pestaña Procesar (T65), con la extensión que le da el
// llamante. Desde que existe, procesado la lee antes que el arte de la carpeta
// o la búsqueda; al procesar se copia a cover.<ext> y se borra.
func (g *Gestor) GuardarCaratulaPropia(id, ext string, datos []byte) error {
	g.mu.Lock()
	i := g.buscar(id)
	if i < 0 {
		g.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrNoExiste, id)
	}
	r := g.regs[i]
	if r.Trabajo.Estado != PorProcesar {
		g.mu.Unlock()
		return &errorTexto{"Solo se puede procesar un trabajo que espera en «Procesar»", ErrNoProcesable}
	}
	carpeta := carpetaTrabajo(r)
	g.mu.Unlock()

	/* La escritura (hasta 15 MB) va sin el cerrojo: no bloquea al gestor.
	 * Revalidar el estado después sobra: si el trabajo dejó de estar por
	 * procesar, su carpeta ya no es esta y el fichero no molesta. */
	if err := os.MkdirAll(carpeta, permisosCarpeta); err != nil {
		return fmt.Errorf("No se pudo crear la carpeta del trabajo: %w", err)
	}
	for _, otra := range []string{"jpg", "png"} {
		if otra == ext {
			continue
		}
		ruta := filepath.Join(carpeta, procesado.NombreCaratulaPropia+"."+otra)
		if err := os.Remove(ruta); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("No se pudo quitar %s: %w", ruta, err)
		}
	}
	if err := disco.EscribirAtomico(filepath.Join(carpeta, procesado.NombreCaratulaPropia+"."+ext), datos); err != nil {
		return fmt.Errorf("No se pudo guardar la carátula propia: %w", err)
	}
	return nil
}

// borrarCaratulaPropia quita la carátula que subió el usuario (T65) una vez
// copiada a cover.<ext>: no tiene que viajar a la biblioteca.
func borrarCaratulaPropia(carpeta string) error {
	for _, ext := range []string{"jpg", "png"} {
		if err := os.Remove(filepath.Join(carpeta, procesado.NombreCaratulaPropia+"."+ext)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("No se pudo borrar %s.%s: %w", procesado.NombreCaratulaPropia, ext, err)
		}
	}
	return nil
}

// elegirCaratula escoge la carátula con las reglas de la propuesta. Si el
// usuario eligió una a mano (T41) y se puede resolver, gana siempre al arte de
// la carpeta; si su descarga falla, devuelve un aviso para el trabajo y se cae
// al arte local.
func (g *Gestor) elegirCaratula(ctx context.Context, carpeta, rgmbid string, forzada *CaratulaForzada) (procesado.Elegida, string, error) {
	var aviso string
	var falloForzada error
	if forzada != nil && g.o.Caratulas != nil {
		elegida, err := g.o.Caratulas.ResolverCaratula(ctx, *forzada)
		if err == nil {
			return elegida, "", nil
		}
		log.Printf("soulseek: no se pudo usar la carátula elegida (%s); se sigue con el arte local: %v", forzada.Origen, err)
		falloForzada = err
		aviso = fmt.Sprintf("No se pudo bajar la carátula elegida; se usó la de la carpeta (%v)", err)
	}
	audio, err := procesado.Audio(carpeta)
	if err != nil {
		return procesado.Elegida{}, aviso, err
	}
	o := procesado.Opciones{Lector: g.o.Lector}
	if g.o.MusicBrainz != nil && g.ajustes().SoulseekEtiquetar {
		o.Portadas = g.o.MusicBrainz
	}
	elegida := procesado.ElegirCaratula(ctx, carpeta, audio, rgmbid, o)
	// Si de verdad se usó la carátula que subió el usuario (T65), el aviso lo
	// dice: «la de la carpeta» engañaría.
	if falloForzada != nil && elegida.Caratula.Origen == procesado.OrigenPropia {
		aviso = fmt.Sprintf("No se pudo bajar la carátula elegida; se usó la propia (%v)", falloForzada)
	}
	return elegida, aviso, nil
}

// etiquetarPistas escribe en cada pista las etiquetas homogéneas del disco. Un
// formato sin escritor de etiquetas se deja como está (y se renombra igual). En
// un recopilatorio, una pista sin artista se queda sin ARTIST.
func (g *Gestor) etiquetarPistas(carpeta string, v registro, pistas []PistaProceso) error {
	artistaDisco, compilacion := artistaDeRecopilatorio(v.Trabajo.Artista, procesado.EsVariosArtistas(v.Trabajo.Artista))
	for _, p := range pistas {
		ruta := filepath.Join(carpeta, filepath.FromSlash(p.Ruta))
		if !etiquetas.Editable(ruta) {
			log.Printf("soulseek: %s no admite etiquetas y se deja como está", p.Ruta)
			continue
		}
		artista := p.Artista
		if artista == "" && !compilacion {
			artista = artistaDisco
		}
		c := etiquetas.Cambios{
			ArtistaDisco: &artistaDisco, Artista: &artista, Disco: &v.Trabajo.Disco,
			NumeroPista: &p.Numero, NumeroDisco: &p.Disco, Titulo: &p.Titulo,
			Compilacion: &compilacion,
		}
		if v.Trabajo.Anio > 0 {
			c.Anio = &v.Trabajo.Anio
		}
		if v.Trabajo.RGMBID != "" {
			c.MBIDGrupo = &v.Trabajo.RGMBID
		}
		if err := g.o.Etiquetas.Escribir(ruta, c); err != nil {
			return fmt.Errorf("No se pudo etiquetar %s: %w", p.Ruta, err)
		}
	}
	return nil
}

// rePortadaAjena casa los nombres de portada que se sustituyen por
// cover.<ext>: cover.*, folder.*, front.* y albumart*.jpg (T41).
var rePortadaAjena = regexp.MustCompile(`(?i)^(cover|folder|front)\.(jpe?g|png|gif|webp|bmp)$|^albumart.*\.jpe?g$`)

// guardarCaratula escribe cover.<ext> con la carátula elegida (la elegida gana
// siempre) y borra las otras portadas que vinieran de la descarga. Si la
// elegida ya es el cover de la raíz de la carpeta, no se reescribe.
func guardarCaratula(carpeta string, e procesado.Elegida) error {
	if e.Caratula.Origen == procesado.OrigenNinguna || len(e.Datos) == 0 {
		return nil
	}
	nombre := nombrePortada + "." + e.Ext
	yaEsCover := e.Caratula.Origen == procesado.OrigenCarpeta && strings.EqualFold(e.Caratula.Ruta, nombre)
	if !yaEsCover {
		if err := disco.EscribirAtomicoLegible(filepath.Join(carpeta, nombre), e.Datos); err != nil {
			return fmt.Errorf("No se pudo guardar %s: %w", nombre, err)
		}
	}
	return borrarPortadasAjenas(carpeta, nombre)
}

// borrarPortadasAjenas quita de la raíz de la carpeta las portadas que no son
// el cover elegido, para que el disco quede con una sola.
func borrarPortadasAjenas(carpeta, conservar string) error {
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		return fmt.Errorf("No se pudo leer %s: %w", carpeta, err)
	}
	for _, entrada := range entradas {
		if entrada.IsDir() || strings.EqualFold(entrada.Name(), conservar) || !rePortadaAjena.MatchString(entrada.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(carpeta, entrada.Name())); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("No se pudo borrar %s: %w", entrada.Name(), err)
		}
	}
	return nil
}

// borrarBasura borra los ficheros basura (accesos directos, miniaturas,
// ejecutables) de la carpeta entera.
func borrarBasura(carpeta string) error {
	var basura []string
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && procesado.EsBasura(d.Name()) {
			basura = append(basura, ruta)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("No se pudo recorrer %s: %w", carpeta, err)
	}
	for _, ruta := range basura {
		if err := os.Remove(ruta); err != nil {
			return fmt.Errorf("No se pudo borrar %s: %w", ruta, err)
		}
	}
	return nil
}

// renombrarPistas deja cada pista con su nombre final, en dos fases para que
// el nombre final de una pista pueda ser el actual de otra. Antes de tocar nada
// comprueba que ningún nombre final lo ocupa un fichero ajeno a la lista. Si el
// proceso se cortó entre las dos fases, toma el temporal que quedó como punto
// de partida; una pista que ya tiene su nombre final se da por hecha.
func renombrarPistas(carpeta string, pistas []PistaProceso) error {
	finales, err := nombresFinales(pistas)
	if err != nil {
		return err
	}
	origenes := make([]string, len(pistas))
	propios := map[string]bool{}
	for i, p := range pistas {
		origenes[i] = filepath.Join(carpeta, filepath.FromSlash(p.Ruta))
		propios[strings.ToLower(filepath.Clean(origenes[i]))] = true
	}
	for i := range pistas {
		final := filepath.Join(carpeta, filepath.FromSlash(finales[i]))
		if existe(origenes[i]) && existe(final) && !propios[strings.ToLower(filepath.Clean(final))] {
			return fmt.Errorf("No se pudo renombrar %s a %s: ya hay un fichero con ese nombre; bórralo o cambia el número o el título", pistas[i].Ruta, finales[i])
		}
	}
	temporales := make([]string, len(pistas))
	for i, p := range pistas {
		temporal := filepath.Join(filepath.Dir(origenes[i]), fmt.Sprintf("%s%d%s", nombreTemporal, i, filepath.Ext(origenes[i])))
		switch {
		case existe(origenes[i]):
			if err := os.Rename(origenes[i], temporal); err != nil {
				return fmt.Errorf("No se pudo renombrar %s: %w", p.Ruta, err)
			}
			temporales[i] = temporal
		case existe(temporal):
			temporales[i] = temporal
		case existe(filepath.Join(carpeta, filepath.FromSlash(finales[i]))):
			continue
		default:
			return fmt.Errorf("No se encuentra %s en la carpeta de trabajo; descarta el trabajo y baja el disco otra vez", p.Ruta)
		}
	}
	for i, temporal := range temporales {
		if temporal == "" {
			continue
		}
		final := filepath.Join(carpeta, filepath.FromSlash(finales[i]))
		if err := os.MkdirAll(filepath.Dir(final), permisosCarpeta); err != nil {
			return fmt.Errorf("No se pudo crear la carpeta de %s: %w", finales[i], err)
		}
		if err := os.Rename(temporal, final); err != nil {
			return fmt.Errorf("No se pudo renombrar %s a %s: %w", pistas[i].Ruta, finales[i], err)
		}
	}
	return nil
}

// quitarCarpetasVacias borra las subcarpetas que se quedaron sin nada, de la
// más honda a la más alta; la carpeta de trabajo se queda.
func quitarCarpetasVacias(carpeta string) {
	var carpetas []string
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && ruta != carpeta {
			carpetas = append(carpetas, ruta)
		}
		return nil
	})
	if err != nil {
		log.Printf("soulseek: no se pudo recorrer %s para quitar carpetas vacías: %v", carpeta, err)
	}
	sort.Slice(carpetas, func(i, j int) bool { return len(carpetas[i]) > len(carpetas[j]) })
	for _, c := range carpetas {
		os.Remove(c) // falla si no está vacía: es lo esperado
	}
}
