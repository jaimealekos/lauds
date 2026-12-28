// La cola de descargas de episodios al NAS.
//
// Baja el audio a `<carpeta>/<Podcast>/<AAAA-MM-DD> - <Título>.<ext>` con un
// fichero `.parte` que se renombra al terminar, para que un fichero a medias
// nunca quede con el nombre final. Nunca borra nada por su cuenta: solo borra
// `Borrar` cuando se lo piden. Los estados viven en el almacén.
package descargas

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/podcasts/feed"
	"lauds/modules/lauds/servidor/podcasts/red"
	"lauds/modules/lauds/servidor/version"
)

// descargasALaVez es cuántos episodios se bajan a la vez.
const descargasALaVez = 2

// plazoDescarga es el tope de una descarga.
const plazoDescarga = 30 * time.Minute

// topeDescargaBytes es el máximo que se baja de un episodio (2 GiB).
const topeDescargaBytes = 2 << 30

// topeAvisoNombre acorta el nombre de fichero, en bytes, para no pasarse en el NAS
// (los sistemas de ficheros limitan el nombre a 255 bytes, no a 255 caracteres).
const topeAvisoNombre = 120

// topeCola es el tamaño del canal de trabajos pendientes.
const topeCola = 1024

// agentePorDefecto es el User-Agent de las descargas.
const agentePorDefecto = version.Agente + " (podcasts)"

// Opciones configura el descargador.
type Opciones struct {
	// Carpeta devuelve la carpeta base de descargas; "" usa la de por defecto
	// del almacén (DATA_DIR/podcasts/audio).
	Carpeta func() string
	// Cliente es el http.Client; nil usa uno sin plazo propio (lo pone el
	// contexto de cada descarga).
	Cliente *http.Client
	// Ahora es el reloj; nil usa time.Now.
	Ahora func() time.Time
}

// Descargador es la cola de descargas.
type Descargador struct {
	almacen  *almacen.Almacen
	opciones Opciones

	cola chan string
	wg   sync.WaitGroup

	mu      sync.Mutex
	enCurso map[string]bool
	// progreso es el avance de las descargas en curso, solo en memoria: el
	// almacén no se toca en cada bloque.
	progreso map[string]progresoDescarga
}

// progresoDescarga son los bytes recibidos y el total anunciado por el
// servidor. Total 0 quiere decir que no dijo cuánto pesa (sin Content-Length).
type progresoDescarga struct {
	bytes int64
	total int64
}

// Nuevo crea el descargador. No arranca gorrutinas.
func Nuevo(a *almacen.Almacen, opciones Opciones) *Descargador {
	if opciones.Cliente == nil {
		opciones.Cliente = red.Cliente()
	}
	if opciones.Ahora == nil {
		opciones.Ahora = time.Now
	}
	return &Descargador{
		almacen:  a,
		opciones: opciones,
		cola:     make(chan string, topeCola),
		enCurso:  map[string]bool{},
		progreso: map[string]progresoDescarga{},
	}
}

// Arrancar lanza descargasALaVez gorrutinas que atienden la cola hasta que ctx
// acaba. No bloquea.
func (d *Descargador) Arrancar(ctx context.Context) {
	d.reencolarPendientes()
	for i := 0; i < descargasALaVez; i++ {
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			d.bucle(ctx)
		}()
	}
}

// bucle atiende la cola de una en una hasta que ctx acaba.
func (d *Descargador) bucle(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case eid := <-d.cola:
			d.descargar(ctx, eid)
		}
	}
}

// Encolar pone un episodio en la cola y deja su entrada en estado «cola».
// Devuelve la entrada actual si ya estaba descargado o en curso.
func (d *Descargador) Encolar(eid string) (almacen.Descarga, error) {
	if _, _, ok := d.almacen.Episodio(eid); !ok {
		return almacen.Descarga{}, fallo.Nuevo(404, "Ese episodio ya no está en tus podcasts")
	}

	d.mu.Lock()
	if d.enCurso[eid] {
		d.mu.Unlock()
		if actual, ok := d.almacen.Descarga(eid); ok {
			return actual, nil
		}
		return almacen.Descarga{}, nil
	}
	if actual, ok := d.almacen.Descarga(eid); ok {
		switch actual.Estado {
		case almacen.DescargaLista, almacen.DescargaBajando:
			d.mu.Unlock()
			return actual, nil
		case almacen.DescargaEnCola:
			// Quedó en «cola» sin estar en curso (la cola se llenó): vuelve a
			// intentarlo en vez de darlo por encolado.
			d.enCurso[eid] = true
			d.mu.Unlock()
			d.ponerEnCola(eid)
			return actual, nil
		}
	}
	d.enCurso[eid] = true
	d.mu.Unlock()

	episodio, podcast, _ := d.almacen.Episodio(eid)
	entrada := almacen.Descarga{
		Ruta:   d.rutaDestino(podcast, episodio.Episodio),
		Fecha:  d.opciones.Ahora().Unix(),
		Estado: almacen.DescargaEnCola,
	}
	if err := d.almacen.GuardarDescarga(eid, entrada); err != nil {
		d.olvidar(eid)
		return almacen.Descarga{}, err
	}
	d.ponerEnCola(eid)
	return entrada, nil
}

// ponerEnCola manda el trabajo al canal de descargas. Con la cola llena lo deja
// en «cola» para el siguiente refresco y lo saca de la lista de descargas en
// curso para poder intentarlo otra vez.
func (d *Descargador) ponerEnCola(eid string) {
	select {
	case d.cola <- eid:
	default:
		log.Printf("[podcasts] la cola de descargas está llena; se deja %s para luego", eid)
		d.olvidar(eid)
	}
}

// reencolarPendientes vuelve a poner en la cola las descargas que quedaron «en
// cola» o «bajando» al apagar el servidor, y borra el `.parte` huérfano: la
// cola en memoria se pierde al reiniciar, las entradas del almacén no.
func (d *Descargador) reencolarPendientes() {
	for eid, entrada := range d.almacen.Descargas() {
		if entrada.Estado != almacen.DescargaEnCola && entrada.Estado != almacen.DescargaBajando {
			continue
		}
		d.mu.Lock()
		enCurso := d.enCurso[eid]
		d.mu.Unlock()
		if enCurso {
			continue
		}
		if entrada.Ruta != "" {
			if err := os.Remove(entrada.Ruta + ".parte"); err != nil && !errors.Is(err, fs.ErrNotExist) {
				log.Printf("[podcasts] no se pudo borrar el fichero a medias %s.parte: %v", entrada.Ruta, err)
			}
		}
		entrada.Estado = almacen.DescargaEnCola
		entrada.Error = ""
		if err := d.almacen.GuardarDescarga(eid, entrada); err != nil {
			log.Printf("[podcasts] no se pudo reencolar la descarga de %s: %v", eid, err)
			continue
		}
		d.mu.Lock()
		d.enCurso[eid] = true
		d.mu.Unlock()
		d.ponerEnCola(eid)
	}
}

// AutoDescargar encola los N episodios más nuevos de cada podcast con
// autoDescargar > 0 que no estén ya descargados. Nunca borra nada.
func (d *Descargador) AutoDescargar() {
	for _, p := range d.almacen.Podcasts() {
		cuantos := p.Ajustes.AutoDescargar
		if cuantos <= 0 {
			continue
		}
		episodios := d.almacen.EpisodiosDe(p.ID)
		sort.SliceStable(episodios, func(i, j int) bool {
			return episodios[i].Fecha > episodios[j].Fecha
		})
		if cuantos > len(episodios) {
			cuantos = len(episodios)
		}
		for i := 0; i < cuantos; i++ {
			if _, err := d.Encolar(episodios[i].ID); err != nil {
				log.Printf("[podcasts] no se pudo encolar la descarga de %s: %v", episodios[i].ID, err)
			}
		}
	}
}

// Borrar quita el fichero de una descarga (y su `.parte`) y su entrada del
// almacén. Devuelve 404 si no estaba.
func (d *Descargador) Borrar(eid string) error {
	entrada, ok := d.almacen.Descarga(eid)
	if !ok {
		return fallo.Nuevo(404, "Ese episodio no está descargado")
	}
	if entrada.Ruta != "" {
		if err := os.Remove(entrada.Ruta); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("no se pudo borrar el fichero %s: %w", entrada.Ruta, err)
		}
		if err := os.Remove(entrada.Ruta + ".parte"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("no se pudo borrar el fichero a medias %s.parte: %w", entrada.Ruta, err)
		}
	}
	_, _, err := d.almacen.QuitarDescarga(eid)
	return err
}

// descargar baja un episodio y deja su estado en «lista» o «fallo». Antes de
// nada comprueba que la entrada siga ahí (pudo borrarse al desuscribirse).
func (d *Descargador) descargar(ctx context.Context, eid string) {
	defer d.olvidar(eid)

	entrada, ok := d.almacen.Descarga(eid)
	if !ok {
		return
	}
	episodio, _, ok := d.almacen.Episodio(eid)
	if !ok {
		d.fallar(eid, entrada, "El episodio ya no está en tus podcasts")
		return
	}

	entrada.Estado = almacen.DescargaBajando
	entrada.Error = ""
	if err := d.almacen.GuardarDescarga(eid, entrada); err != nil {
		log.Printf("[podcasts] no se pudo anotar la descarga de %s: %v", eid, err)
	}

	if err := d.bajar(ctx, eid, episodio.Audio, entrada.Ruta); err != nil {
		d.fallar(eid, entrada, err.Error())
		return
	}
	if _, ok := d.almacen.Descarga(eid); !ok {
		// La descarga se borró (o el podcast se dio de baja) mientras bajaba:
		// quita el fichero recién bajado y no recrees la entrada.
		if err := os.Remove(entrada.Ruta); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("[podcasts] no se pudo borrar el fichero %s de una descarga ya quitada: %v", entrada.Ruta, err)
		}
		return
	}
	info, err := os.Stat(entrada.Ruta)
	if err != nil {
		d.fallar(eid, entrada, "El fichero descargado no está")
		return
	}
	entrada.Estado = almacen.DescargaLista
	entrada.Bytes = info.Size()
	if err := d.almacen.GuardarDescarga(eid, entrada); err != nil {
		log.Printf("[podcasts] no se pudo anotar la descarga terminada de %s: %v", eid, err)
	}
}

// bajar hace la descarga con contexto y escribe el `.parte`, que renombra al
// terminar. Un fallo no deja el fichero final. Mientras baja va anotando en
// memoria los bytes recibidos para que la API pueda decir el avance.
func (d *Descargador) bajar(ctx context.Context, eid, url, destino string) error {
	contexto, cancelar := context.WithTimeout(ctx, plazoDescarga)
	defer cancelar()
	defer d.progresoTermina(eid)

	peticion, err := http.NewRequestWithContext(contexto, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("La dirección del audio no es válida")
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)

	respuesta, err := d.opciones.Cliente.Do(peticion)
	if err != nil {
		if errors.Is(err, red.ErrLocal) {
			return red.ErrLocal
		}
		return fmt.Errorf("No se pudo descargar el audio; revisa la conexión del NAS a internet")
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(respuesta.Body, 1<<20))
		return fmt.Errorf("El servidor del audio respondió %d", respuesta.StatusCode)
	}
	d.progresoComienza(eid, respuesta.ContentLength)

	if err := os.MkdirAll(filepath.Dir(destino), 0o755); err != nil {
		return fmt.Errorf("No se pudo crear la carpeta %s", filepath.Dir(destino))
	}
	parte := destino + ".parte"
	fichero, err := os.Create(parte)
	if err != nil {
		return fmt.Errorf("No se pudo crear el fichero %s", parte)
	}
	if err := copiarConTope(contador{d: d, eid: eid, w: fichero}, respuesta.Body, topeDescargaBytes); err != nil {
		fichero.Close()
		os.Remove(parte)
		if errors.Is(err, errDescargaGrande) {
			return errDescargaGrande
		}
		return fmt.Errorf("Se cortó la descarga")
	}
	if err := fichero.Sync(); err != nil {
		fichero.Close()
		os.Remove(parte)
		return fmt.Errorf("No se pudo escribir el fichero %s", parte)
	}
	if err := fichero.Close(); err != nil {
		os.Remove(parte)
		return fmt.Errorf("No se pudo cerrar el fichero %s", parte)
	}
	if err := os.Chmod(parte, 0o644); err != nil {
		os.Remove(parte)
		return fmt.Errorf("No se pudo dar permisos al fichero %s", parte)
	}
	if err := os.Rename(parte, destino); err != nil {
		os.Remove(parte)
		return fmt.Errorf("No se pudo renombrar el fichero a %s", destino)
	}
	return nil
}

// errDescargaGrande: el audio pasa de topeDescargaBytes.
var errDescargaGrande = fmt.Errorf("El audio pasa de %d GiB; lauds no lo descarga", topeDescargaBytes>>30)

// copiarConTope copia origen en destino y falla con errDescargaGrande si trae más
// de tope bytes, en vez de dar por buena una copia truncada.
func copiarConTope(destino io.Writer, origen io.Reader, tope int64) error {
	copiados, err := io.Copy(destino, io.LimitReader(origen, tope+1))
	if err != nil {
		return err
	}
	if copiados > tope {
		return errDescargaGrande
	}
	return nil
}

// fallar deja la entrada en «fallo» con el motivo.
func (d *Descargador) fallar(eid string, entrada almacen.Descarga, motivo string) {
	entrada.Estado = almacen.DescargaFallo
	entrada.Error = motivo
	if err := d.almacen.GuardarDescarga(eid, entrada); err != nil {
		log.Printf("[podcasts] no se pudo anotar el fallo de la descarga de %s: %v", eid, err)
	}
}

// olvidar saca el id de la lista de descargas en curso.
func (d *Descargador) olvidar(eid string) {
	d.mu.Lock()
	delete(d.enCurso, eid)
	d.mu.Unlock()
}

// progresoComienza anota el arranque de una descarga. `total` es lo que anuncia
// el servidor; <= 0 quiere decir que no lo dijo.
func (d *Descargador) progresoComienza(eid string, total int64) {
	d.mu.Lock()
	d.progreso[eid] = progresoDescarga{total: total}
	d.mu.Unlock()
}

// progresoSuma añade los bytes que acaban de llegar.
func (d *Descargador) progresoSuma(eid string, n int64) {
	d.mu.Lock()
	p := d.progreso[eid]
	p.bytes += n
	d.progreso[eid] = p
	d.mu.Unlock()
}

// progresoTermina olvida el avance de una descarga que ya no está en curso.
func (d *Descargador) progresoTermina(eid string) {
	d.mu.Lock()
	delete(d.progreso, eid)
	d.mu.Unlock()
}

// Pct devuelve el tanto por ciento (0-100) de la descarga en curso de un
// episodio, o nil si no hay ninguna en curso o el servidor no dijo el total
// (sin Content-Length). No escribe nada en disco.
func (d *Descargador) Pct(eid string) *int {
	d.mu.Lock()
	p, ok := d.progreso[eid]
	d.mu.Unlock()
	if !ok || p.total <= 0 {
		return nil
	}
	pct := int(p.bytes * 100 / p.total)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return &pct
}

// contador envuelve el destino de una descarga y va anotando en memoria los
// bytes escritos, para no tocar el almacén en cada bloque.
type contador struct {
	d   *Descargador
	eid string
	w   io.Writer
}

func (c contador) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 {
		c.d.progresoSuma(c.eid, int64(n))
	}
	return n, err
}

// rutaDestino arma `<carpeta>/<Podcast>/<AAAA-MM-DD> - <Título>.<ext>` con los
// nombres saneados. Si dos episodios del mismo podcast comparten fecha y
// título, la segunda añade el id corto del episodio para no pisarse.
func (d *Descargador) rutaDestino(podcast almacen.Podcast, episodio feed.Episodio) string {
	base := filepath.Join(d.carpeta(), saneado(podcast.Titulo, "podcast"), nombreArchivo(episodio))
	if !d.rutaOcupada(base, episodio.ID) {
		return base
	}
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext) + " (" + idCorto(episodio.ID) + ")" + ext
}

// rutaOcupada dice si esa ruta ya es de otra descarga (o de un fichero ya en
// disco), sin contar la del propio episodio.
func (d *Descargador) rutaOcupada(ruta, excepto string) bool {
	if _, err := os.Stat(ruta); err == nil {
		return true
	}
	for eid, entrada := range d.almacen.Descargas() {
		if eid != excepto && entrada.Ruta == ruta {
			return true
		}
	}
	return false
}

// idCorto es el id de un episodio recortado, para desempatar nombres.
func idCorto(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// carpeta es la carpeta base de descargas.
func (d *Descargador) carpeta() string {
	if d.opciones.Carpeta != nil {
		if carpeta := strings.TrimSpace(d.opciones.Carpeta()); carpeta != "" {
			return carpeta
		}
	}
	return d.almacen.RutaDescargasPorDefecto()
}

// nombreArchivo arma el nombre del fichero de un episodio.
func nombreArchivo(e feed.Episodio) string {
	fecha := "sin fecha"
	if e.Fecha > 0 {
		fecha = time.Unix(e.Fecha, 0).Format("2006-01-02")
	}
	return fmt.Sprintf("%s - %s.%s", fecha, saneado(e.Titulo, "episodio"), extensionDe(e.Tipo, e.Audio))
}

// saneado deja un nombre que Windows y Linux aceptan: quita los caracteres
// reservados y de control, recorta puntos y espacios de los extremos y limita
// el largo.
func saneado(nombre, porDefecto string) string {
	var b strings.Builder
	for _, r := range nombre {
		switch {
		case r < 32 || r == 127:
			b.WriteRune(' ')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune(' ')
		case unicode.IsControl(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	limpio := strings.Join(strings.Fields(b.String()), " ")
	limpio = strings.Trim(limpio, " .")
	if len(limpio) > topeAvisoNombre {
		corte := topeAvisoNombre
		for corte > 0 && !utf8.RuneStart(limpio[corte]) {
			corte--
		}
		limpio = strings.Trim(limpio[:corte], " .")
	}
	if limpio == "" {
		return porDefecto
	}
	return limpio
}

// extensionesAudio es la extensión que se usa por tipo MIME.
var extensionesAudio = map[string]string{
	"audio/mpeg": "mp3", "audio/mp3": "mp3", "audio/mp4": "m4a",
	"audio/x-m4a": "m4a", "audio/m4a": "m4a", "audio/aac": "aac",
	"audio/x-aac": "aac", "audio/ogg": "ogg", "audio/opus": "opus",
	"audio/wav": "wav", "audio/x-wav": "wav", "audio/flac": "flac",
	"audio/x-flac": "flac", "audio/webm": "webm", "audio/aiff": "aiff",
	"audio/x-aiff": "aiff",
}

// extensionDe elige la extensión por tipo MIME y, si no, por la URL. Si no se
// sabe, usa mp3.
func extensionDe(tipo, url string) string {
	base := strings.TrimSpace(tipo)
	if i := strings.IndexByte(base, ';'); i >= 0 {
		base = base[:i]
	}
	if ext, ok := extensionesAudio[strings.ToLower(strings.TrimSpace(base))]; ok {
		return ext
	}
	ruta := url
	if i := strings.IndexAny(ruta, "?#"); i >= 0 {
		ruta = ruta[:i]
	}
	if i := strings.LastIndexByte(ruta, '.'); i >= 0 {
		ext := strings.ToLower(strings.TrimSpace(ruta[i+1:]))
		for _, admitida := range extensionesAudio {
			if ext == admitida {
				return ext
			}
		}
	}
	return "mp3"
}
