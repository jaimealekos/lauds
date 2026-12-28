// Busca, descarga y guarda el logo de una emisora.
//
// El trabajo pesado es elegir bien: se prueban los candidatos en orden y gana
// el de mayor nota, con un corte temprano en cuanto aparece uno grande. Los
// ficheros se guardan con escritura atómica y un solo logo por emisora.
package logos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/podcasts/red"
	"lauds/modules/lauds/servidor/version"
)

const (
	// TopeBytes es el tamaño máximo de una imagen (descargada o subida).
	TopeBytes = 2 << 20
	// topeHTML es el tamaño máximo del HTML de la web que se analiza.
	topeHTML = 1 << 20
	// topeManifiesto es el tamaño máximo del manifest web.
	topeManifiesto = 256 << 10
	// notaCorte es la nota a partir de la cual se deja de buscar candidatos.
	notaCorte = 512
	// tamanoAny es el tamaño que se atribuye a un icono «sizes=any» para que
	// quede el primero.
	tamanoAny = 1 << 20
	// tiempoDescarga es el tiempo máximo de cada descarga.
	tiempoDescarga = 8 * time.Second
	// agentePorDefecto es el User-Agent de las descargas si no se configura otro.
	agentePorDefecto = version.Agente + " (radio)"
	// maxRedirecciones es el tope de redirecciones que sigue el cliente.
	maxRedirecciones = 10
)

// ErrSinLogo se devuelve cuando ningún candidato alcanza la nota mínima.
var ErrSinLogo = errors.New("No se encontró ningún logo de calidad para esta emisora")

// reIdentificador valida el id de emisora: solo dígitos y letras hex
// minúsculas, para que no pueda escaparse de la carpeta.
var reIdentificador = regexp.MustCompile(`^[0-9a-f]+$`)

// extensionesAdmitidas son las seis extensiones válidas de un logo.
var extensionesAdmitidas = map[string]bool{
	"png": true, "jpg": true, "gif": true, "webp": true, "svg": true, "ico": true,
}

// Logo es una imagen admitida como logo, ya medida.
type Logo struct {
	Datos       []byte
	Tipo        string // "image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml", "image/x-icon"
	Ext         string // "png", "jpg", "gif", "webp", "svg", "ico"
	Ancho, Alto int    // 0 en SVG
	Color       string // "#rrggbb" o ""
}

// transporteGuardado es el de las descargas con el cliente por defecto: el
// guardián de red actúa en el dial, con la IP a la que de verdad se conecta, y
// evita que una lista maliciosa obligue al servidor a pedir a su red interna.
var transporteGuardado = red.Transporte()

// Buscador reúne lo necesario para buscar y guardar logos de una instalación.
type Buscador struct {
	HTTP    *http.Client // nil = Timeout 8 s
	Agente  string       // "" = AgenteWikimedia en hosts de Wikimedia; si no, agentePorDefecto
	Carpeta string       // DATA_DIR/radio/logos
}

// comprobarEsquema rechaza las URL que no sean http/https.
func comprobarEsquema(direccion string) error {
	u, err := url.Parse(strings.TrimSpace(direccion))
	if err != nil {
		return fmt.Errorf("URL no válida %q: %w", direccion, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("solo se admiten URL http o https: %q", direccion)
	}
	return nil
}

// DireccionesDe reúne, sin repetir y en orden, las direcciones donde puede
// vivir el logo de una web: el favicon del catálogo, los iconos del HTML, los
// del manifest, los ficheros por defecto y, al final, og:image/twitter:image.
func (b *Buscador) DireccionesDe(ctx context.Context, favicon, web string) []string {
	principales, metas := b.direccionesDe(ctx, favicon, web)
	return unicos(append(principales, metas...))
}

// direccionesDe hace el trabajo de DireccionesDe y separa los metas, que en
// Buscar son el último recurso.
func (b *Buscador) direccionesDe(ctx context.Context, favicon, web string) (principales, metas []string) {
	var html []byte
	if strings.TrimSpace(web) != "" {
		if datos, err := b.descargar(ctx, web, topeHTML); err == nil {
			html = datos
		}
	}
	p := analizarHTML(web, html)

	principales = append(principales, absoluta(favicon, p.base))
	principales = append(principales, p.apple...)
	// Los iconos del manifest van justo detrás de los apple-touch-icon.
	if p.manifiesto != "" {
		if datos, err := b.descargar(ctx, p.manifiesto, topeManifiesto); err == nil {
			principales = append(principales, IconosManifest(datos, p.manifiesto)...)
		}
	}
	principales = append(principales, p.iconos...)
	principales = append(principales, p.defecto...)
	return unicos(principales), unicos(p.metas)
}

// Buscar recorre los candidatos (y los iconos del manifest si el HTML enlaza
// uno) y devuelve el de mejor nota con su Color. ErrSinLogo si ninguno llega a
// la nota mínima.
func (b *Buscador) Buscar(ctx context.Context, favicon, web string) (Logo, error) {
	principales, metas := b.direccionesDe(ctx, favicon, web)

	mejor, mejorNota := b.mejorDe(ctx, principales)
	// og:image y twitter:image son el último recurso: solo se prueban si los
	// iconos y favicons no llegan a la nota mínima.
	if mejorNota < notaMinima && len(metas) > 0 {
		mejor, mejorNota = b.mejorDe(ctx, metas)
	}
	if mejorNota < notaMinima {
		if err := ctx.Err(); err != nil {
			return Logo{}, err
		}
		return Logo{}, ErrSinLogo
	}
	mejor.Color = ColorDominante(mejor)
	return mejor, nil
}

// mejorDe descarga las URL en orden y devuelve la de mayor nota (a igualdad, la
// primera), parando en cuanto una llega a la nota de corte.
func (b *Buscador) mejorDe(ctx context.Context, urls []string) (Logo, int) {
	var mejor Logo
	mejorNota := -1
	for _, u := range urls {
		datos, err := b.descargar(ctx, u, TopeBytes)
		if err != nil {
			continue
		}
		l, err := Medir(datos)
		if err != nil {
			continue
		}
		nota := Nota(l)
		if nota > mejorNota {
			mejor, mejorNota = l, nota
		}
		if nota >= notaCorte {
			break
		}
	}
	return mejor, mejorNota
}

// Descargar baja una URL concreta y la mide (para «Desde URL»).
func (b *Buscador) Descargar(ctx context.Context, direccion string) (Logo, error) {
	datos, err := b.descargar(ctx, direccion, TopeBytes)
	if err != nil {
		return Logo{}, err
	}
	l, err := Medir(datos)
	if err != nil {
		return Logo{}, err
	}
	l.Color = ColorDominante(l)
	return l, nil
}

// Guardar escribe Carpeta/<id>.<Ext> de forma atómica, borra otros ficheros
// <id>.* y devuelve el nombre del fichero (sin carpeta).
func (b *Buscador) Guardar(id string, l Logo) (string, error) {
	if !reIdentificador.MatchString(id) {
		return "", fmt.Errorf("id de emisora no válido: %q", id)
	}
	if !extensionesAdmitidas[l.Ext] {
		return "", fmt.Errorf("extensión de logo no válida: %q", l.Ext)
	}
	if err := os.MkdirAll(b.Carpeta, 0700); err != nil {
		return "", err
	}
	nombre := id + "." + l.Ext
	if err := disco.EscribirAtomico(filepath.Join(b.Carpeta, nombre), l.Datos); err != nil {
		return "", err
	}
	restantes, err := filepath.Glob(filepath.Join(b.Carpeta, id+".*"))
	if err != nil {
		return "", err
	}
	for _, ruta := range restantes {
		if filepath.Base(ruta) == nombre {
			continue
		}
		if err := os.Remove(ruta); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return nombre, nil
}

// Borrar quita Carpeta/<id>.* (sin error si no había).
func (b *Buscador) Borrar(id string) error {
	if !reIdentificador.MatchString(id) {
		return fmt.Errorf("id de emisora no válido: %q", id)
	}
	rutas, err := filepath.Glob(filepath.Join(b.Carpeta, id+".*"))
	if err != nil {
		return err
	}
	for _, ruta := range rutas {
		if err := os.Remove(ruta); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// descargar pide la dirección con el agente del buscador y devuelve el cuerpo
// hasta tope bytes. Falla si la respuesta no es 2xx, si supera el tope o si la
// petición no termina a tiempo.
func (b *Buscador) descargar(ctx context.Context, direccion string, tope int64) ([]byte, error) {
	// La guarda de destinos solo se aplica con el cliente por defecto: si quien
	// llama aporta su propio `HTTP`, se confía en su política.
	if b.HTTP == nil {
		if err := comprobarEsquema(direccion); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", b.agentePara(direccion))
	resp, err := b.cliente().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("respuesta %s de %s", resp.Status, direccion)
	}
	datos, err := io.ReadAll(io.LimitReader(resp.Body, tope+1))
	if err != nil {
		return nil, err
	}
	if int64(len(datos)) > tope {
		return nil, fmt.Errorf("%s supera el tope de %d bytes", direccion, tope)
	}
	return datos, nil
}

// cliente devuelve el cliente HTTP configurado, o uno con tiempo límite, el
// guardián de red y la guarda de esquema también en cada redirección.
func (b *Buscador) cliente() *http.Client {
	if b.HTTP != nil {
		return b.HTTP
	}
	return &http.Client{
		Timeout:   tiempoDescarga,
		Transport: transporteGuardado,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirecciones {
				return fmt.Errorf("demasiadas redirecciones")
			}
			return comprobarEsquema(req.URL.String())
		},
	}
}

// agentePara devuelve el User-Agent configurado o, si no hay, el descriptivo
// que Wikimedia exige para sus hosts; el de lauds para el resto.
func (b *Buscador) agentePara(direccion string) string {
	if b.Agente != "" {
		return b.Agente
	}
	if esHostWikimedia(direccion) {
		return AgenteWikimedia
	}
	return agentePorDefecto
}

// esHostWikimedia dice si la dirección es de Wikidata, Wikipedia o Commons.
func esHostWikimedia(direccion string) bool {
	u, err := url.Parse(strings.TrimSpace(direccion))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, dominio := range []string{"wikimedia.org", "wikipedia.org", "wikidata.org"} {
		if host == dominio || strings.HasSuffix(host, "."+dominio) {
			return true
		}
	}
	return false
}
