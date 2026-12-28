// Lectura de lauds.json: sección del núcleo, secciones crudas de cada módulo
// y lista de módulos apagados.
package configfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	defaultListen          = ":8097"
	defaultDataDir         = "/volume1/apps/lauds/datos"
	defaultTmpDir          = "/volume1/apps/lauds/tmp"
	defaultWebDir          = "/volume1/apps/lauds/web"
	minPort                = 1
	maxPort                = 65535
	unknownKeyProblem      = "clave desconocida"
	trailingDataProblem    = "datos sobrantes tras el objeto JSON"
	absolutePathProblem    = "debe ser una ruta absoluta"
	legacyModuleEmptyError = "no puede estar vacío"
)

// Core es la sección "core" de lauds.json.
type Core struct {
	Listen          string           `json:"listen"`
	TrustedNetworks []string         `json:"trusted_networks"`
	DataDir         string           `json:"data_dir"`
	TmpDir          string           `json:"tmp_dir"`
	WebDir          string           `json:"web_dir"` // "" = sin web
	LegacyListeners []LegacyListener `json:"legacy_listeners"`
}

// LegacyListener es una escucha HTTP heredada asignada a un módulo.
type LegacyListener struct{ Listen, Module string }

// File es el contenido completo de lauds.json ya leído.
type File struct {
	Core     Core
	Modules  map[string]json.RawMessage
	Disabled []string
}

// DefaultCore devuelve los valores por defecto de la sección del núcleo.
func DefaultCore() Core {
	return Core{
		Listen:          defaultListen,
		TrustedNetworks: []string{"127.0.0.1/32", "::1/128", "192.168.1.0/24", "100.64.0.0/10"},
		DataDir:         defaultDataDir,
		TmpDir:          defaultTmpDir,
		WebDir:          defaultWebDir,
		LegacyListeners: []LegacyListener{},
	}
}

// Load lee y valida lauds.json. Si el fichero no existe devuelve los valores
// por defecto.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return newDefaultFile(), nil
		}
		return nil, configError("", fmt.Sprintf("no se pudo leer %s: %v", path, err))
	}
	return Parse(data)
}

// Parse interpreta el contenido de lauds.json, partiendo de DefaultCore.
func Parse(data []byte) (*File, error) {
	file := newDefaultFile()
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, configError("", fmt.Sprintf("JSON no válido: %v", err))
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, configError("", "se esperaba un objeto JSON")
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, configError("", fmt.Sprintf("JSON no válido: %v", err))
		}
		key, _ := keyTok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, configError(key, fmt.Sprintf("valor no válido: %v", err))
		}
		switch key {
		case "core":
			if isNull(raw) {
				continue
			}
			if err := parseCore(raw, &file.Core); err != nil {
				return nil, err
			}
		case "modules":
			if isNull(raw) {
				continue
			}
			if err := parseModules(raw, file.Modules); err != nil {
				return nil, err
			}
		case "disabled":
			if isNull(raw) {
				file.Disabled = nil
				continue
			}
			if err := json.Unmarshal(raw, &file.Disabled); err != nil {
				return nil, configError("disabled", fmt.Sprintf("lista de módulos no válida: %v", err))
			}
		default:
			return nil, configError(key, unknownKeyProblem)
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, configError("", fmt.Sprintf("JSON no válido: %v", err))
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, configError("raíz", trailingDataProblem)
	}
	if err := validate(file); err != nil {
		return nil, err
	}
	return file, nil
}

// TrustedNets convierte las redes de confianza en CIDR a *net.IPNet.
func (f *File) TrustedNets() ([]*net.IPNet, error) {
	nets := make([]*net.IPNet, 0, len(f.Core.TrustedNetworks))
	for i, cidr := range f.Core.TrustedNetworks {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, configError(fmt.Sprintf("core.trusted_networks[%d]", i),
				fmt.Sprintf("CIDR no válido %q: %v", cidr, err))
		}
		nets = append(nets, network)
	}
	return nets, nil
}

// DecodeSection decodifica la sección cruda de un módulo sobre dst, que ya
// trae sus valores por defecto. raw vacío o null no modifica dst.
func DecodeSection(module string, raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return sectionError(module, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return configError("modules."+module, trailingDataProblem)
	}
	return nil
}

func newDefaultFile() *File {
	return &File{
		Core:    DefaultCore(),
		Modules: make(map[string]json.RawMessage),
	}
}

func parseCore(raw []byte, dst *Core) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := expectObjectStart(dec, ""); err != nil {
		return err
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return configError("core", fmt.Sprintf("JSON no válido: %v", err))
		}
		key, _ := keyTok.(string)
		path := "core." + key
		switch key {
		case "listen":
			if err := decodeField(dec, path, &dst.Listen); err != nil {
				return err
			}
		case "trusted_networks":
			if err := decodeField(dec, path, &dst.TrustedNetworks); err != nil {
				return err
			}
		case "data_dir":
			if err := decodeField(dec, path, &dst.DataDir); err != nil {
				return err
			}
		case "tmp_dir":
			if err := decodeField(dec, path, &dst.TmpDir); err != nil {
				return err
			}
		case "web_dir":
			if err := decodeField(dec, path, &dst.WebDir); err != nil {
				return err
			}
		case "legacy_listeners":
			var rawList json.RawMessage
			if err := dec.Decode(&rawList); err != nil {
				return configError(path, fmt.Sprintf("valor no válido: %v", err))
			}
			listeners, err := parseLegacyListeners(rawList)
			if err != nil {
				return err
			}
			dst.LegacyListeners = listeners
		default:
			return configError(path, unknownKeyProblem)
		}
	}
	if _, err := dec.Token(); err != nil {
		return configError("core", fmt.Sprintf("JSON no válido: %v", err))
	}
	return nil
}

func parseModules(raw []byte, dst map[string]json.RawMessage) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := expectObjectStart(dec, "modules"); err != nil {
		return err
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return configError("modules", fmt.Sprintf("JSON no válido: %v", err))
		}
		key, _ := keyTok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return configError("modules."+key, fmt.Sprintf("valor no válido: %v", err))
		}
		dst[key] = value
	}
	if _, err := dec.Token(); err != nil {
		return configError("modules", fmt.Sprintf("JSON no válido: %v", err))
	}
	return nil
}

func parseLegacyListeners(raw []byte) ([]LegacyListener, error) {
	if isNull(raw) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, configError("core.legacy_listeners", fmt.Sprintf("JSON no válido: %v", err))
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '[' {
		return nil, configError("core.legacy_listeners", "debe ser una lista")
	}
	var listeners []LegacyListener
	for index := 0; dec.More(); index++ {
		var item json.RawMessage
		if err := dec.Decode(&item); err != nil {
			return nil, configError("core.legacy_listeners", fmt.Sprintf("elemento no válido: %v", err))
		}
		listener, err := parseLegacyListener(item, fmt.Sprintf("core.legacy_listeners[%d]", index))
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, listener)
	}
	if _, err := dec.Token(); err != nil {
		return nil, configError("core.legacy_listeners", fmt.Sprintf("JSON no válido: %v", err))
	}
	return listeners, nil
}

func parseLegacyListener(raw []byte, path string) (LegacyListener, error) {
	var listener LegacyListener
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := expectObjectStart(dec, path); err != nil {
		return listener, err
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return listener, configError(path, fmt.Sprintf("JSON no válido: %v", err))
		}
		key, _ := keyTok.(string)
		switch key {
		case "listen":
			if err := decodeField(dec, path+".listen", &listener.Listen); err != nil {
				return listener, err
			}
		case "module":
			if err := decodeField(dec, path+".module", &listener.Module); err != nil {
				return listener, err
			}
		default:
			return listener, configError(path+"."+key, unknownKeyProblem)
		}
	}
	if _, err := dec.Token(); err != nil {
		return listener, configError(path, fmt.Sprintf("JSON no válido: %v", err))
	}
	return listener, nil
}

func expectObjectStart(dec *json.Decoder, path string) error {
	tok, err := dec.Token()
	if err != nil {
		return configError(path, fmt.Sprintf("JSON no válido: %v", err))
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return configError(path, "debe ser un objeto JSON")
	}
	return nil
}

func decodeField(dec *json.Decoder, path string, dst any) error {
	if err := dec.Decode(dst); err != nil {
		return configError(path, fmt.Sprintf("valor no válido: %v", err))
	}
	return nil
}

func isNull(raw []byte) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func validate(file *File) error {
	if err := validateListen("core.listen", file.Core.Listen); err != nil {
		return err
	}
	for i, cidr := range file.Core.TrustedNetworks {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return configError(fmt.Sprintf("core.trusted_networks[%d]", i),
				fmt.Sprintf("CIDR no válido %q: %v", cidr, err))
		}
	}
	if !filepath.IsAbs(file.Core.DataDir) {
		return configError("core.data_dir", absolutePathProblem)
	}
	if !filepath.IsAbs(file.Core.TmpDir) {
		return configError("core.tmp_dir", absolutePathProblem)
	}

	type listenEntry struct {
		path   string
		listen string
		port   int
	}
	entries := make([]listenEntry, 0, 1+len(file.Core.LegacyListeners))
	port, err := listenPort("core.listen", file.Core.Listen)
	if err != nil {
		return err
	}
	entries = append(entries, listenEntry{path: "core.listen", listen: file.Core.Listen, port: port})
	for i, legacy := range file.Core.LegacyListeners {
		base := fmt.Sprintf("core.legacy_listeners[%d]", i)
		if strings.TrimSpace(legacy.Module) == "" {
			return configError(base+".module", legacyModuleEmptyError)
		}
		if err := validateListen(base+".listen", legacy.Listen); err != nil {
			return err
		}
		port, err := listenPort(base+".listen", legacy.Listen)
		if err != nil {
			return err
		}
		entries = append(entries, listenEntry{path: base + ".listen", listen: legacy.Listen, port: port})
	}
	seen := make(map[int]string, len(entries))
	for _, entry := range entries {
		if previous, exists := seen[entry.port]; exists {
			return configError(entry.path,
				fmt.Sprintf("puerto %d repetido (ya usado en %s); cambia una de las escuchas", entry.port, previous))
		}
		seen[entry.port] = entry.path
	}
	return nil
}

func validateListen(path, listen string) error {
	if strings.TrimSpace(listen) == "" {
		return configError(path, "no puede estar vacío; usa host:puerto, p. ej. \":8097\"")
	}
	if _, err := listenPort(path, listen); err != nil {
		return err
	}
	return nil
}

func listenPort(path, listen string) (int, error) {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 0, configError(path, fmt.Sprintf("debe tener la forma host:puerto (p. ej. \":8097\"): %v", err))
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < minPort || number > maxPort {
		return 0, configError(path, fmt.Sprintf("puerto no válido %q; debe ser un número entre %d y %d", port, minPort, maxPort))
	}
	return number, nil
}

func sectionError(module string, err error) error {
	const unknownFieldPrefix = "json: unknown field "
	msg := err.Error()
	if strings.HasPrefix(msg, unknownFieldPrefix) {
		field := strings.Trim(strings.TrimPrefix(msg, unknownFieldPrefix), `"`)
		return configError("modules."+module+"."+field, unknownKeyProblem)
	}
	return configError("modules."+module, err.Error())
}

func configError(path, problem string) error {
	if path == "" {
		return fmt.Errorf("lauds.json: %s; corrígelo y vuelve a arrancar", problem)
	}
	return fmt.Errorf("lauds.json: %s: %s; corrígelo y vuelve a arrancar", path, problem)
}
