package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"lauds/cmd/lauds/internal/config"
	"lauds/common/model"
	"lauds/common/plexapi"
	"lauds/common/webstatic"
	"lauds/core/configfile"
	"lauds/core/engines"
	"lauds/core/events"
	"lauds/core/host"
	"lauds/core/i18n"
	"lauds/core/registry"
	"lauds/core/server"
	"lauds/modules/biblioteca"
	"lauds/modules/lauds"
	"lauds/modules/scriptorium"
	"lauds/modules/vespers"
	"lauds/modules/vigilia"
)

const (
	defaultConfig   = "config.json"
	shutdownTimeout = 10 * time.Second
	cineWaitDelay   = 5 * time.Second
	cineLogInitBuf  = 64 * 1024
	cineLogMaxLine  = 1024 * 1024
)

// servirOptions agrupa las dependencias internas inyectables en las pruebas.
type servirOptions struct {
	read func(ctx context.Context) (*model.Snapshot, error)
	plex *plexapi.Client
}

// runServir ejecuta la orden servir completa con el contexto dado.
func runServir(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runServirWith(ctx, args, stdout, stderr, servirOptions{})
}

// optionalModules devuelve los módulos que solo entran si lauds.json tiene su
// sección: descargas (vespers), apagado de serie, y música (lauds), cuya carpeta
// de datos no debe crearse sin haberlo pedido.
func optionalModules(file *configfile.File) []host.Module {
	var modules []host.Module
	if _, ok := file.Modules["vespers"]; ok {
		modules = append(modules, vespers.New())
	}
	if _, ok := file.Modules["lauds"]; ok {
		modules = append(modules, lauds.New())
	}
	return modules
}

// runServirWith ejecuta la orden servir con dependencias internas opcionales.
func runServirWith(ctx context.Context, args []string, stdout, stderr io.Writer, opts servirOptions) int {
	file, oldCfg, configPath, code, ok := parseServirArgs(args, stderr)
	if !ok {
		return code
	}
	logger := log.New(stderr, "", log.LstdFlags)
	if oldCfg != nil && oldCfg.Cine.Enabled {
		logger.Printf("cine: dir=%s tmdb=%s", oldCfg.Cine.Dir, tmdbStartupState(*oldCfg))
	}
	web, err := newWebSite(file.Core.WebDir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	shell := http.Handler(nil)
	if web != nil {
		shell = web.Handler()
	}
	resolvedListen, err := resolveZeroPort(file.Core.Listen)
	if err != nil {
		fmt.Fprintf(stderr, "error: no se pudo escuchar en %s: %v\n", file.Core.Listen, err)
		return 1
	}
	file.Core.Listen = resolvedListen

	bus := events.NewBus(logger)
	var reg *registry.Registry
	monitor := engines.NewMonitor(nil, engines.DefaultInterval, func(state engines.State) {
		if reg != nil {
			reg.OnEngineChange(state)
		}
	})
	reg = registry.New(registry.Options{Config: file, Bus: bus, Monitor: monitor, Logger: logger})

	bib := biblioteca.New()
	if opts.read != nil {
		bib.SetRead(opts.read)
	}
	vig := vigilia.New()
	if opts.plex != nil {
		vig.SetPlex(opts.plex)
	}
	if fn := cineUpdater(file, oldCfg, configPath, logger); fn != nil {
		vig.SetCineUpdate(fn)
	}
	modules := append([]host.Module{bib, vig, scriptorium.New()}, optionalModules(file)...)
	moduleIDs := make([]string, 0, len(modules))
	for _, mod := range modules {
		moduleIDs = append(moduleIDs, mod.Info().ID)
		if err := reg.Register(mod); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}
	if err := reg.Prepare(ctx); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	i18nCatalog := loadI18n(file.Core.WebDir, file.Core.DataDir, moduleIDs, logger)
	srv, err := server.New(server.Options{
		Config:   file,
		Registry: reg,
		Bus:      bus,
		Monitor:  monitor,
		I18n:     i18nCatalog,
		Shell:    shell,
		Logger:   logger,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	// La escucha se abre antes de arrancar módulos y de anunciar la dirección:
	// con el puerto ocupado no se empieza ningún trabajo ni se anuncia nada.
	if err := srv.Listen(); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := reg.Start(ctx); err != nil {
		// Cierra las escuchas ya abiertas (Serve con el contexto cancelado las
		// apaga sin atender peticiones) y para lo que haya arrancado.
		closedCtx, cancelClosed := context.WithCancel(context.Background())
		cancelClosed()
		_ = srv.Serve(closedCtx)
		reg.Stop(context.Background())
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	go monitor.Run(ctx)

	done := make(chan struct{})
	defer close(done)
	stopReload := startWebReload(web, logger, done)
	defer stopReload()

	fmt.Fprintf(stdout, "lauds: escuchando en %s\n", file.Core.Listen)
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ctx)
	}()

	exitCode := 0
	serveFinished := false
	var serveFailure error
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		serveFinished = true
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveFailure = err
			exitCode = 1
		}
	}
	// Primero se drenan las escuchas (las peticiones en vuelo terminan con sus
	// módulos aún en marcha) y después se paran los módulos, que guardan su
	// estado al final (las sesiones de lauds, por ejemplo).
	if !serveFinished {
		select {
		case <-serveErr:
		case <-time.After(shutdownTimeout):
		}
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	reg.Stop(stopCtx)
	cancel()
	bus.Close()
	// El error se escribe cuando ya no queda ningún módulo escribiendo en stderr.
	if serveFailure != nil {
		fmt.Fprintf(stderr, "error: servidor HTTP: %v\n", serveFailure)
	}
	return exitCode
}

// parseServirArgs lee los argumentos y la configuración (lauds.json o el
// config.json viejo convertido en memoria).
func parseServirArgs(args []string, stderr io.Writer) (*configfile.File, *config.Config, string, int, bool) {
	fs := flag.NewFlagSet("servir", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }

	configPath := fs.String("config", defaultConfig, "fichero de configuración JSON")
	copyPath := fs.String("copia", "", "pisa plex_copy de la configuración")
	listenAddr := fs.String("escuchar", "", "pisa listen de la configuración")
	webDir := fs.String("web", "", "pisa web_dir de la configuración")
	portadasDir := fs.String("portadas", "", "pisa plex_data_dir de la configuración")

	if err := fs.Parse(args); err != nil {
		return nil, nil, "", 2, false
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "argumento sobrante: %s\n", fs.Arg(0))
		fs.Usage()
		return nil, nil, "", 2, false
	}
	data, err := os.ReadFile(*configPath)
	isNew := false
	if err == nil {
		var top map[string]json.RawMessage
		if json.Unmarshal(data, &top) == nil {
			_, isNew = top["core"]
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(stderr, "error: no se pudo leer %s: %v\n", *configPath, err)
		return nil, nil, "", 2, false
	}
	if isNew {
		file, err := configfile.Parse(data)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return nil, nil, "", 2, false
		}
		if *listenAddr != "" {
			file.Core.Listen = *listenAddr
		}
		if *webDir != "" {
			file.Core.WebDir = *webDir
		}
		if *copyPath != "" {
			if err := setSectionString(file, "biblioteca", "plex_copy", *copyPath); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return nil, nil, "", 2, false
			}
		}
		if *portadasDir != "" {
			if err := setSectionString(file, "biblioteca", "plex_data_dir", *portadasDir); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return nil, nil, "", 2, false
			}
		}
		return file, nil, *configPath, 0, true
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return nil, nil, "", 2, false
	}
	if *copyPath != "" {
		cfg.PlexCopy = *copyPath
	}
	if *listenAddr != "" {
		cfg.Listen = *listenAddr
	}
	if *webDir != "" {
		cfg.WebDir = *webDir
	}
	if *portadasDir != "" {
		cfg.PlexDataDir = *portadasDir
	}
	file, err := Convert(&cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return nil, nil, "", 2, false
	}
	return file, &cfg, *configPath, 0, true
}

func setSectionString(file *configfile.File, module, key, value string) error {
	section := map[string]json.RawMessage{}
	if raw := file.Modules[module]; len(raw) > 0 && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &section); err != nil {
			return fmt.Errorf("lauds.json: modules.%s no es un objeto: %w", module, err)
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	section[key] = encoded
	raw, err := json.Marshal(section)
	if err != nil {
		return err
	}
	if file.Modules == nil {
		file.Modules = map[string]json.RawMessage{}
	}
	file.Modules[module] = raw
	return nil
}

func cineUpdater(file *configfile.File, oldCfg *config.Config, configPath string, logger *log.Logger) func(context.Context) error {
	nice := 19
	enabled := false
	if oldCfg != nil {
		nice = oldCfg.Cine.Nice
		enabled = oldCfg.Cine.Enabled
	} else {
		cfg := vigilia.DefaultConfig()
		if err := configfile.DecodeSection("vigilia", file.Modules["vigilia"], &cfg); err != nil {
			logger.Printf("cine: no se pudo leer la configuración de vigilia; no se actualizará el cine: %v", err)
		} else {
			nice = cfg.Cine.Nice
			enabled = cfg.Cine.Enabled
		}
	}
	if !enabled {
		return nil
	}
	return newCineUpdate("", configPath, nice, logger)
}

func resolveZeroPort(addr string) (string, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port != "0" {
		return addr, nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	resolved := ln.Addr().String()
	_ = ln.Close()
	return resolved, nil
}

func loadI18n(webDir, dataDir string, modules []string, logger *log.Logger) *i18n.Catalog {
	if webDir == "" {
		return nil
	}
	catalog, err := i18n.Load(webDir, filepath.Join(dataDir, "core", "i18n"), modules)
	if err != nil {
		logger.Printf("servir: no se pudieron cargar los textos de idioma: %v", err)
		return nil
	}
	return catalog
}

// startWebReload recarga la web ante SIGHUP hasta que se cierra done; sin web
// ignora la señal para no morir al recibirla. La función devuelta deja de
// escuchar la señal.
func startWebReload(web *webstatic.Site, logger *log.Logger, done <-chan struct{}) func() {
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for {
			select {
			case <-hup:
				if web == nil {
					logger.Printf("servir: SIGHUP sin web; se ignora")
					continue
				}
				if err := web.Reload(); err != nil {
					logger.Printf("servir: no se pudo recargar la web: %v", err)
				} else {
					logger.Printf("servir: web recargada")
				}
			case <-done:
				return
			}
		}
	}()
	return func() { signal.Stop(hup) }
}

// tmdbStartupState resume el estado de TMDb para la línea de arranque:
// «sí», «no» o «sin token».
func tmdbStartupState(cfg config.Config) string {
	if !cfg.Cine.TMDb.Enabled {
		return "no"
	}
	data, err := os.ReadFile(cfg.Cine.TMDbTokenPath())
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return "sin token"
	}
	return "sí"
}

// newCineUpdate devuelve la función que lanza el binario indicado (o el
// propio binario si exe está vacío) en la orden cine-actualizar, baja su
// prioridad y copia su salida al registro del núcleo.
func newCineUpdate(exe, configPath string, nice int, logger *log.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		binary := exe
		if binary == "" {
			resolved, err := os.Executable()
			if err != nil {
				return fmt.Errorf("no se pudo resolver el binario del núcleo: %w", err)
			}
			binary = resolved
		}
		args := []string{"cine-actualizar", "-config", configPath}
		usedNice := false
		var cmd *exec.Cmd
		if nicePath, err := exec.LookPath("nice"); err == nil {
			niceArgs := append([]string{"-n", strconv.Itoa(nice), binary}, args...)
			cmd = exec.CommandContext(ctx, nicePath, niceArgs...)
			usedNice = true
		} else {
			cmd = exec.CommandContext(ctx, binary, args...)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return os.ErrProcessDone
			}
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		cmd.WaitDelay = cineWaitDelay
		stdout := newCineLogWriter(logger)
		stderr := newCineLogWriter(logger)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("no se pudo lanzar cine-actualizar: %w", err)
		}
		if !usedNice {
			if err := syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, nice); err != nil {
				logger.Printf("cine: no se pudo bajar la prioridad de cine-actualizar (nice %d): %v", nice, err)
			}
		}
		err := cmd.Wait()
		stdout.flush()
		stderr.flush()
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("cine-actualizar: %w", ctx.Err())
			}
			if stderr.last != "" {
				return fmt.Errorf("cine-actualizar: %w: %s", err, stderr.last)
			}
			return fmt.Errorf("cine-actualizar: %w", err)
		}
		return nil
	}
}

// cineLogWriter copia las líneas de la salida de cine-actualizar al registro
// del núcleo con el prefijo «cine: » y recuerda la última línea.
type cineLogWriter struct {
	logger  *log.Logger
	buf     []byte
	tooLong bool
	last    string
}

func newCineLogWriter(logger *log.Logger) *cineLogWriter {
	return &cineLogWriter{logger: logger, buf: make([]byte, 0, cineLogInitBuf)}
}

func (w *cineLogWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			w.appendPart(p)
			break
		}
		w.appendPart(p[:i])
		w.emitLine()
		p = p[i+1:]
	}
	return n, nil
}

func (w *cineLogWriter) appendPart(part []byte) {
	if w.tooLong {
		return
	}
	if len(w.buf)+len(part) > cineLogMaxLine {
		w.tooLong = true
		w.buf = w.buf[:0]
		return
	}
	w.buf = append(w.buf, part...)
}

func (w *cineLogWriter) flush() {
	if len(w.buf) > 0 || w.tooLong {
		w.emitLine()
	}
}

func (w *cineLogWriter) emitLine() {
	if w.tooLong {
		w.tooLong = false
		w.buf = w.buf[:0]
		w.logger.Printf("cine: error leyendo la salida de cine-actualizar: línea demasiado larga")
		return
	}
	line := strings.TrimRight(string(w.buf), "\r")
	w.buf = w.buf[:0]
	if line == "" {
		return
	}
	w.last = line
	w.logger.Printf("cine: %s", line)
}

// newWebSite sirve la web desde dir; sin dir no hay web (nil, nil).
func newWebSite(dir string) (*webstatic.Site, error) {
	if dir == "" {
		return nil, nil
	}
	return webstatic.New(dir)
}
