// Módulo de música (id «lauds») del programa lauds: envuelve su servidor como host.Module.
package lauds

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"lauds/core/host"
	"lauds/modules/lauds/servidor"
	"lauds/modules/lauds/servidor/version"
)

const (
	moduleID   = "lauds"
	moduleName = "lauds"
	apiPrefix  = "/api/lauds"
	statusPath = "lauds"
)

// Config es la sección modules.lauds de lauds.json. Los valores por defecto
// (LyricsOnline y LaudstatsSync a true) los pone Prepare antes de decodificar.
type Config struct {
	PlexDB        string `json:"plex_db"`             // GB_PLEX_DB
	SQLite        string `json:"sqlite"`              // GB_SQLITE
	LyricsOnline  bool   `json:"lyrics_online"`       // GB_LETRAS_FUERA != "0" (por defecto true)
	LaudstatsTZ   string `json:"laudstats_tz"`        // GB_LAUDSTATS_TZ
	LaudstatsSync bool   `json:"laudstats_sync"`      // GB_LAUDSTATS_SYNC != "0" (por defecto true)
	PortTestURL   string `json:"port_test_url"`       // GB_SOULSEEK_PRUEBA_PUERTO
	SecureCookie  bool   `json:"secure_cookie"`       // GB_COOKIE_SEGURA == "1"
	RadioLocalNet bool   `json:"radio_local_network"` // GB_RADIO_RED_LOCAL == "1"
	// Topes de Soulseek leídos fuera de LeerConfiguracion; 0 usa el valor por
	// defecto de soulseek.
	SoulseekMaxFileMiB     int `json:"soulseek_max_file_mib"`     // GB_SOULSEEK_MAX_FICHERO_MIB
	SoulseekMaxFilesFolder int `json:"soulseek_max_files_folder"` // GB_SOULSEEK_MAX_FICHEROS_CARPETA
}

// estado es el trozo de /api/core/status que aporta el módulo.
type estado struct {
	PlexDB    bool `json:"plex_db"`
	Laudstats bool `json:"laudstats"`
	Soulseek  bool `json:"soulseek"`
}

// Module implementa host.Module envolviendo el servidor de lauds.
type Module struct {
	app     servidor.Aplicacion
	conf    servidor.Configuracion
	hasPlex bool

	mu      sync.Mutex
	cancel  context.CancelFunc
	esperar func()
}

// New crea el módulo lauds sin preparar.
func New() *Module { return &Module{} }

// Info describe el módulo lauds.
func (m *Module) Info() host.Info {
	return host.Info{
		ID:      moduleID,
		Name:    moduleName,
		Version: version.Numero,
		HasWeb:  true,
	}
}

// Prepare lee la configuración, monta la aplicación de lauds con sus datos en
// el DataDir del núcleo y deja registrado su trozo de estado.
func (m *Module) Prepare(ctx context.Context, h *host.Host) error {
	cfg := Config{LyricsOnline: true, LaudstatsSync: true}
	if err := h.Config(&cfg); err != nil {
		return err
	}
	conf := servidor.Configuracion{
		CarpetaDatos:           h.DataDir(),
		CarpetaPublica:         h.WebDir(),
		BasePlex:               cfg.PlexDB,
		Sqlite:                 cfg.SQLite,
		LetrasFuera:            cfg.LyricsOnline,
		LaudstatsZona:          cfg.LaudstatsTZ,
		LaudstatsSync:          cfg.LaudstatsSync,
		URLPruebaPuerto:        cfg.PortTestURL,
		CookieSegura:           cfg.SecureCookie,
		RadioLocalRed:          cfg.RadioLocalNet,
		SoulseekMaxFileMiB:     cfg.SoulseekMaxFileMiB,
		SoulseekMaxFilesFolder: cfg.SoulseekMaxFilesFolder,
	}
	app, err := servidor.Montar(conf)
	if err != nil {
		return err
	}
	m.app = app
	m.conf = conf
	m.hasPlex = cfg.PlexDB != ""
	h.StatusFragment(statusPath, func(context.Context) any {
		return estado{
			PlexDB:    m.hasPlex,
			Laudstats: m.app.Laudstats != nil,
			Soulseek:  m.app.Soulseek != nil,
		}
	})
	return nil
}

// Mount registra el manejador completo en la escucha heredada y su API bajo
// /api/lauds/ en la escucha principal.
func (m *Module) Mount(r *host.Router) {
	r.HandleOwnListener("/", m.app.Manejador)
	r.Handle("/", bajoPrefijo(m.app.Manejador))
}

// bajoPrefijo reescribe /api/lauds/<resto> a /api/<resto> antes de pasarlo al
// manejador de lauds, conservando la consulta.
func bajoPrefijo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resto := strings.TrimPrefix(r.URL.Path, apiPrefix)
		copia := new(http.Request)
		*copia = *r
		u := new(url.URL)
		*u = *r.URL
		u.Path = "/api" + resto
		u.RawPath = ""
		copia.URL = u
		copia.RequestURI = u.RequestURI()
		next.ServeHTTP(w, copia)
	})
}

// Start arranca los bucles de lauds con un contexto propio y la vigilancia de
// sesiones.
func (m *Module) Start(ctx context.Context) error {
	ctxBucles, cancelar := context.WithCancel(ctx)
	esperarBucles := m.conf.ArrancarBucles(ctxBucles, m.app)
	sesionesHechas := make(chan struct{})
	if m.app.Sesiones != nil {
		go func() {
			defer close(sesionesHechas)
			m.app.Sesiones.Vigilar(ctxBucles)
		}()
	} else {
		close(sesionesHechas)
	}
	m.mu.Lock()
	m.cancel = cancelar
	m.esperar = func() {
		esperarBucles()
		<-sesionesHechas
		if m.app.Edicion != nil {
			m.app.Edicion.Cerrar()
		}
	}
	m.mu.Unlock()
	return nil
}

// Stop cancela los bucles y espera a que terminen dentro del plazo de ctx.
func (m *Module) Stop(ctx context.Context) error {
	m.mu.Lock()
	cancelar := m.cancel
	esperar := m.esperar
	m.mu.Unlock()
	if cancelar != nil {
		cancelar()
	}
	if esperar == nil {
		if m.app.Edicion != nil {
			m.app.Edicion.Cerrar()
		}
		return nil
	}
	hecho := make(chan struct{})
	go func() {
		esperar()
		close(hecho)
	}()
	select {
	case <-hecho:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("lauds: los bucles no terminaron al parar: %w", ctx.Err())
	}
}
