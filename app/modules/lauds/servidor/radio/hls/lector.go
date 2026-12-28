// Lector de HLS en directo: carga la lista (maestra o de medios), elige la
// variante, baja los trozos en orden, los descifra si hace falta y entrega el
// audio elemental ya demultiplexado como un io.Reader continuo.
//
// Se apoya en `Analizar` y `ElegirVariante` (lista.go) y en `Demux` (ts.go).
// La descarga la hace una gorrutina productora; `Read` solo consume de los
// canales, de modo que `Close` puede desbloquearlo en cualquier momento.
package hls

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"lauds/modules/lauds/servidor/radio/tramas"
	"lauds/modules/lauds/servidor/version"
)

// Parámetros de la descarga y de la reproducción en directo.
const (
	// agenteLauds es el User-Agent con el que se pide todo a la emisora.
	agenteLauds = version.Agente + " (radio)"

	// maxCuerpo es el tope de bytes que se acepta en una respuesta.
	maxCuerpo = 16 << 20

	// intentosMax son los fallos seguidos antes de rendirse.
	intentosMax = 3

	// segmentosDirecto es cuántos segmentos antes del final se entra en directo.
	segmentosDirecto = 3

	// capacidadAudio es cuántos trozos caben esperando a que Read los lea.
	capacidadAudio = 4

	// capacidadTitulos es cuántos títulos caben esperando a que Read los lea.
	capacidadTitulos = 32

	// tamBloque es el tamaño de bloque del cifrado AES-128.
	tamBloque = 16

	// metodoAES128 es el único método de cifrado que se admite.
	metodoAES128 = "AES-128"
)

// intervaloMinimoRecarga es el tiempo mínimo entre recargas de la lista de
// medios. Es una variable para que las pruebas puedan acortarlo.
var intervaloMinimoRecarga = time.Second

// Lector es un io.Reader del audio elemental de una emisión en directo.
type Lector struct {
	ctx      context.Context
	cancel   context.CancelFunc
	cliente  *http.Client
	alTitulo func(string)

	urlMedios string
	claves    map[string][]byte

	audio   chan []byte
	titulos chan string
	fallo   chan error

	hecho chan struct{}

	pendiente []byte

	demux     *Demux
	troceador *tramas.Troceador
	codec     tramas.Codec

	// objetivo es la #EXT-X-TARGETDURATION de la lista en curso; 0 si falta.
	objetivo time.Duration

	// ultimaSeq es la última secuencia de segmento puesta a disposición de
	// Read; sirve para retomar una emisión tras una caída sin repetir.
	ultimaSeq atomic.Int64

	// errFinal guarda el error con el que terminó la productora para
	// devolverlo en todos los Read posteriores.
	errFinal error
}

// Abrir carga la lista (maestra o de medios), elige variante y prepara el
// lector. alTitulo se llama (desde Read) con cada título ID3 nuevo.
// Devuelve el codec ya detectado con el primer trozo.
//
// El parámetro opcional ultima es la última secuencia que el llamante ya
// entregó: si la siguiente sigue en la lista, se retoma por ahí en vez de
// volver al punto de entrada de directo (así una reconexión no repite audio).
func Abrir(ctx context.Context, cliente *http.Client, direccion string, alTitulo func(string), ultima ...int64) (*Lector, tramas.Codec, error) {
	if cliente == nil {
		cliente = http.DefaultClient
	}
	ctx, cancel := context.WithCancel(ctx)
	l := &Lector{
		ctx:      ctx,
		cancel:   cancel,
		cliente:  cliente,
		alTitulo: alTitulo,
		claves:   map[string][]byte{},
		audio:    make(chan []byte, capacidadAudio),
		titulos:  make(chan string, capacidadTitulos),
		fallo:    make(chan error, 1),
		hecho:    make(chan struct{}),
	}
	descartar := func(err error) (*Lector, tramas.Codec, error) {
		cancel()
		return nil, "", err
	}

	datos, final, err := l.bajar(ctx, direccion)
	if err != nil {
		return descartar(err)
	}
	l.urlMedios = final.String()
	maestra, media, err := Analizar(datos, final)
	if err != nil {
		return descartar(err)
	}
	if media == nil {
		l.urlMedios = ElegirVariante(maestra)
		if l.urlMedios == "" {
			return descartar(errors.New("la lista maestra no trae ninguna variante que se pueda escuchar"))
		}
		datos, final, err = l.bajar(ctx, l.urlMedios)
		if err != nil {
			return descartar(err)
		}
		l.urlMedios = final.String()
		media, err = analizarMedios(datos, final)
		if err != nil {
			return descartar(err)
		}
	}

	inicio := -1
	if len(ultima) > 0 && ultima[0] >= 0 {
		// Se retoma por la secuencia siguiente a la última entregada, si
		// todavía está en la ventana de la lista.
		if seg, ok := buscarSegmento(media, ultima[0]+1); ok {
			inicio = indiceDe(media, seg.Secuencia)
		}
	}
	if inicio < 0 {
		inicio = indiceDirecto(media)
	}
	if inicio < 0 {
		return descartar(errors.New("la lista de medios no trae ningún segmento"))
	}
	primero := media.Segmentos[inicio]
	audio, codec, err := l.traerProcesar(ctx, media, primero)
	if err != nil {
		return descartar(err)
	}
	l.codec = codec
	l.objetivo = media.DuracionObjetivo
	l.pendiente = audio
	l.ultimaSeq.Store(primero.Secuencia)

	go l.productor(media, primero.Secuencia+1)
	return l, codec, nil
}

// Objetivo es la #EXT-X-TARGETDURATION de la lista en curso (0 si no viene).
func (l *Lector) Objetivo() time.Duration {
	return l.objetivo
}

// UltimaSecuencia es la última secuencia de segmento puesta a disposición de
// Read; pasar este valor a Abrir retoma la emisión sin repetir audio.
func (l *Lector) UltimaSecuencia() int64 {
	return l.ultimaSeq.Load()
}

// Read entrega audio elemental; bloquea hasta tenerlo, un error o el cierre.
func (l *Lector) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(l.pendiente) == 0 {
		select {
		case audio, ok := <-l.audio:
			if !ok {
				return 0, l.errorFinal()
			}
			l.pendiente = audio
		case titulo := <-l.titulos:
			l.notificar(titulo)
		case <-l.ctx.Done():
			return 0, l.ctx.Err()
		}
	}
	l.drenarTitulos()
	n := copy(p, l.pendiente)
	l.pendiente = l.pendiente[n:]
	return n, nil
}

// Close cancela la descarga y espera a que termine la gorrutina productora.
func (l *Lector) Close() error {
	l.cancel()
	<-l.hecho
	return nil
}

// productor baja segmentos en orden y los entrega por los canales hasta que la
// lista se acaba (io.EOF), hay tres fallos seguidos o se cierra el lector.
func (l *Lector) productor(media *Media, esperada int64) {
	defer close(l.hecho)
	fallos := 0
	for {
		if l.ctx.Err() != nil {
			l.terminar(l.ctx.Err())
			return
		}

		if seg, ok := buscarSegmento(media, esperada); ok {
			audio, _, err := l.traerProcesar(l.ctx, media, seg)
			if err != nil {
				fallos++
				if fallos >= intentosMax {
					l.terminar(err)
					return
				}
				if !l.esperar(intervaloRecarga(media)) {
					l.terminar(l.ctx.Err())
					return
				}
				continue
			}
			fallos = 0
			esperada = seg.Secuencia + 1
			if !l.entregar(audio) {
				l.terminar(l.ctx.Err())
				return
			}
			l.ultimaSeq.Store(seg.Secuencia)
			continue
		}

		if media.Fin {
			l.terminar(io.EOF)
			return
		}
		if !l.esperar(intervaloRecarga(media)) {
			l.terminar(l.ctx.Err())
			return
		}
		nueva, err := l.recargarLista(l.ctx)
		if err != nil {
			fallos++
			if fallos >= intentosMax {
				l.terminar(err)
				return
			}
			continue
		}
		fallos = 0
		// Si la siguiente secuencia ya quedó fuera de la ventana (por debajo o
		// por encima) o la lista reinició su MEDIA-SEQUENCE, salta al punto de
		// entrada de directo.
		esperada = ajustarDirecto(media, nueva, esperada)
		media = nueva
	}
}

// ajustarDirecto decide por qué secuencia seguir tras recargar la lista: la
// misma si sigue estando en la ventana, o la del punto de directo si se salió
// por debajo, por delante de la última o si la lista reinició su secuencia.
func ajustarDirecto(anterior, nueva *Media, esperada int64) int64 {
	if nueva == nil || len(nueva.Segmentos) == 0 {
		return esperada
	}
	primera := nueva.Segmentos[0].Secuencia
	ultima := nueva.Segmentos[len(nueva.Segmentos)-1].Secuencia
	reinicio := anterior != nil && len(anterior.Segmentos) > 0 &&
		primera < anterior.Segmentos[0].Secuencia
	_, enLista := buscarSegmento(nueva, esperada)
	if enLista && !reinicio {
		return esperada
	}
	if reinicio || esperada < primera || esperada > ultima+1 {
		if i := indiceDirecto(nueva); i >= 0 {
			return nueva.Segmentos[i].Secuencia
		}
	}
	return esperada
}

// traerProcesar baja un segmento, lo descifra si lleva clave y lo convierte en
// audio elemental.
func (l *Lector) traerProcesar(ctx context.Context, media *Media, seg Segmento) ([]byte, tramas.Codec, error) {
	datos, _, err := l.bajar(ctx, seg.URL)
	if err != nil {
		return nil, "", err
	}
	if seg.Clave != nil {
		datos, err = l.descifrar(ctx, seg, datos)
		if err != nil {
			return nil, "", err
		}
	}
	return l.procesar(datos, media)
}

// procesar clasifica un trozo ya descifrado y devuelve su audio elemental.
func (l *Lector) procesar(datos []byte, media *Media) ([]byte, tramas.Codec, error) {
	if pareceTS(datos) {
		if l.demux == nil {
			l.demux = NuevoDemux()
		}
		if err := l.demux.Escribir(datos); err != nil {
			return nil, "", err
		}
		audio := l.demux.Audio()
		for _, titulo := range l.demux.Titulos() {
			l.anotarTitulo(titulo)
		}
		codec, ok := l.demux.Codec()
		if !ok {
			return audio, "", ErrCodecTS
		}
		l.codec = codec
		return audio, codec, nil
	}
	if pareceFMP4(datos, media) {
		return nil, "", ErrFMP4
	}

	if l.codec == "" {
		codec, ok := tramas.DetectarCodec("", datos)
		if !ok {
			return nil, "", ErrCodecTS
		}
		l.codec = codec
	}
	if l.troceador == nil {
		l.troceador = tramas.NuevoTroceador(l.codec)
	}
	l.troceador.Escribir(datos)
	var audio []byte
	for {
		el, ok := l.troceador.Siguiente()
		if !ok {
			break
		}
		if el.Titulo != "" {
			l.anotarTitulo(el.Titulo)
		}
		if el.Trama != nil {
			audio = append(audio, el.Trama.Datos...)
		}
	}
	return audio, l.codec, nil
}

// descifrar quita el cifrado AES-128-CBC con relleno PKCS#7 de un segmento.
func (l *Lector) descifrar(ctx context.Context, seg Segmento, datos []byte) ([]byte, error) {
	if seg.Clave.Metodo != metodoAES128 {
		return nil, ErrCifrado
	}
	clave, err := l.clave(ctx, seg.Clave.URL)
	if err != nil {
		return nil, err
	}
	iv := seg.Clave.IV
	if iv == nil {
		iv = ivDeSecuencia(seg.Secuencia)
	}
	if len(iv) != tamBloque {
		return nil, fmt.Errorf("el IV de %s mide %d bytes, se esperaban %d", seg.URL, len(iv), tamBloque)
	}
	bloque, err := aes.NewCipher(clave)
	if err != nil {
		log.Printf("radio: clave AES inválida para %s: %v", seg.URL, err)
		return nil, errors.New("La emisora usa una clave de cifrado que lauds no admite")
	}
	if len(datos) == 0 || len(datos)%tamBloque != 0 {
		return nil, fmt.Errorf("el trozo cifrado de %s no mide un múltiplo de %d bytes", seg.URL, tamBloque)
	}
	claro := make([]byte, len(datos))
	cipher.NewCBCDecrypter(bloque, iv).CryptBlocks(claro, datos)
	return quitarRellenoPKCS7(claro)
}

// clave baja (y cachea por URL) la clave de 16 bytes de un cifrado.
func (l *Lector) clave(ctx context.Context, direccion string) ([]byte, error) {
	if b, ok := l.claves[direccion]; ok {
		return b, nil
	}
	datos, _, err := l.bajar(ctx, direccion)
	if err != nil {
		return nil, err
	}
	if len(datos) != tamBloque {
		return nil, fmt.Errorf("la clave de %s mide %d bytes, se esperaban %d", direccion, len(datos), tamBloque)
	}
	l.claves[direccion] = datos
	return datos, nil
}

// bajar hace una petición GET con el agente y el contexto del lector. Devuelve
// también la URL final, tras redirecciones, para resolver URIs relativas.
func (l *Lector) bajar(ctx context.Context, direccion string) ([]byte, *url.URL, error) {
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return nil, nil, err
	}
	peticion.Header.Set("User-Agent", agenteLauds)
	respuesta, err := l.cliente.Do(peticion)
	if err != nil {
		return nil, nil, err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("la emisora respondió %d al pedir %s", respuesta.StatusCode, direccion)
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, maxCuerpo+1))
	if err != nil {
		return nil, nil, err
	}
	if len(datos) > maxCuerpo {
		return nil, nil, fmt.Errorf("la respuesta de %s pasa de %d MB", direccion, maxCuerpo>>20)
	}
	return datos, respuesta.Request.URL, nil
}

// recargarLista vuelve a pedir la lista de medios y la analiza.
func (l *Lector) recargarLista(ctx context.Context) (*Media, error) {
	datos, final, err := l.bajar(ctx, l.urlMedios)
	if err != nil {
		return nil, err
	}
	l.urlMedios = final.String()
	return analizarMedios(datos, final)
}

// entregar pasa un bloque de audio a Read; false si el lector se cerró.
func (l *Lector) entregar(audio []byte) bool {
	if len(audio) == 0 {
		return true
	}
	select {
	case l.audio <- audio:
		return true
	case <-l.ctx.Done():
		return false
	}
}

// anotarTitulo deja un título para que Read lo entregue.
func (l *Lector) anotarTitulo(titulo string) {
	if l.alTitulo == nil || titulo == "" {
		return
	}
	select {
	case l.titulos <- titulo:
	case <-l.ctx.Done():
	}
}

// esperar duerme el tiempo pedido salvo que se cierre el lector.
func (l *Lector) esperar(d time.Duration) bool {
	temporizador := time.NewTimer(d)
	defer temporizador.Stop()
	select {
	case <-temporizador.C:
		return true
	case <-l.ctx.Done():
		return false
	}
}

// terminar publica el error final y cierra el canal de audio.
func (l *Lector) terminar(err error) {
	if err == nil {
		err = io.EOF
	}
	select {
	case l.fallo <- err:
	default:
	}
	close(l.audio)
}

// errorFinal devuelve el error con el que terminó la productora, guardándolo
// para devolverlo también en los Read posteriores.
func (l *Lector) errorFinal() error {
	if l.errFinal != nil {
		return l.errFinal
	}
	select {
	case err := <-l.fallo:
		if err == nil {
			err = io.EOF
		}
		l.errFinal = err
	default:
		l.errFinal = io.EOF
	}
	return l.errFinal
}

// notificar avisa del título si el llamante puso callback.
func (l *Lector) notificar(titulo string) {
	if l.alTitulo != nil {
		l.alTitulo(titulo)
	}
}

// drenarTitulos entrega los títulos que ya estén esperando, sin bloquear.
func (l *Lector) drenarTitulos() {
	for {
		select {
		case titulo := <-l.titulos:
			l.notificar(titulo)
		default:
			return
		}
	}
}

// analizarMedios exige que la URL sirva una lista de medios.
func analizarMedios(datos []byte, base *url.URL) (*Media, error) {
	_, media, err := Analizar(datos, base)
	if err != nil {
		return nil, err
	}
	if media == nil {
		return nil, fmt.Errorf("la URL %s ya no sirve una lista de medios", base)
	}
	return media, nil
}

// buscarSegmento devuelve el segmento de esa secuencia, si está en la lista.
func buscarSegmento(media *Media, secuencia int64) (Segmento, bool) {
	i := indiceDe(media, secuencia)
	if i < 0 {
		return Segmento{}, false
	}
	return media.Segmentos[i], true
}

// indiceDe devuelve la posición de esa secuencia en la lista, o -1.
func indiceDe(media *Media, secuencia int64) int {
	if media == nil {
		return -1
	}
	for i := range media.Segmentos {
		if media.Segmentos[i].Secuencia == secuencia {
			return i
		}
	}
	return -1
}

// indiceDirecto es el punto de entrada en directo: tres segmentos antes del
// final, o el primero si aún hay menos.
func indiceDirecto(media *Media) int {
	if media == nil || len(media.Segmentos) == 0 {
		return -1
	}
	i := len(media.Segmentos) - segmentosDirecto
	if i < 0 {
		i = 0
	}
	return i
}

// intervaloRecarga es max(DuracionObjetivo/2, intervaloMinimoRecarga).
func intervaloRecarga(media *Media) time.Duration {
	var espera time.Duration
	if media != nil {
		espera = media.DuracionObjetivo / 2
	}
	if espera < intervaloMinimoRecarga {
		espera = intervaloMinimoRecarga
	}
	return espera
}

// pareceTS dice si el trozo es MPEG-TS: empieza por 0x47 y hay otro a 188.
func pareceTS(datos []byte) bool {
	if len(datos) == 0 || datos[0] != syncTS {
		return false
	}
	return len(datos) < tamPaqueteTS+1 || datos[tamPaqueteTS] == syncTS
}

// pareceFMP4 dice si el trozo (o la lista) es fMP4, que no se sabe convertir.
func pareceFMP4(datos []byte, media *Media) bool {
	if media != nil && media.Mapa != "" {
		return true
	}
	if len(datos) < 8 {
		return false
	}
	switch string(datos[4:8]) {
	case "ftyp", "styp", "moof":
		return true
	}
	return false
}

// ivDeSecuencia deriva el IV implícito: la secuencia en big-endian en 16 bytes.
func ivDeSecuencia(secuencia int64) []byte {
	iv := make([]byte, tamBloque)
	binary.BigEndian.PutUint64(iv[tamBloque-8:], uint64(secuencia))
	return iv
}

// quitarRellenoPKCS7 comprueba y quita el relleno de un descifrado.
func quitarRellenoPKCS7(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("el trozo descifrado está vacío")
	}
	n := int(b[len(b)-1])
	if n == 0 || n > tamBloque || n > len(b) {
		return nil, fmt.Errorf("relleno PKCS#7 inválido: %d", n)
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, errors.New("relleno PKCS#7 inválido")
		}
	}
	return b[:len(b)-n], nil
}
