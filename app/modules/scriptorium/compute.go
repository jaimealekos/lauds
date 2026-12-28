// Elección de dónde se calcula la compresión: servidor o estación remota.
package scriptorium

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	computeFileName      = "estacion.json"
	computeTokenFileName = "estacion.token"
	maxComputeBody       = 64 << 10
	maxStationResponse   = 64 << 10
	stationTestTimeout   = 5 * time.Second
)

type computeRequest struct {
	Mode  string `json:"mode"`
	URL   string `json:"url"`
	Token string `json:"token"`
}

type computeTestRequest struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type computeResponse struct {
	Mode       string `json:"mode"`
	URL        string `json:"url"`
	HasToken   bool   `json:"has_token"`
	StationURL string `json:"station_url"`
}

type stationFolder struct {
	Path   string `json:"path"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

type stationTestOK struct {
	OK          bool            `json:"ok"`
	Paused      bool            `json:"paused"`
	Reason      string          `json:"reason"`
	GPU         string          `json:"gpu"`
	Issue       string          `json:"issue"`
	IssueDetail string          `json:"issue_detail"`
	Folders     []stationFolder `json:"folders"`
}

type stationTestError struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

type computeState struct {
	raw     map[string]json.RawMessage
	url     string
	enabled bool
}

func (m *Module) computePath(name string) string {
	return filepath.Join(m.computeDir, name)
}

// readComputeState lee estacion.json conservando las claves desconocidas.
func readComputeState(dir string) (computeState, error) {
	filePath := filepath.Join(dir, computeFileName)
	state := computeState{raw: map[string]json.RawMessage{}, enabled: true}
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return computeState{}, fmt.Errorf(
			"scriptorium: no se pudo leer %s: %v; corrígelo o bórralo", filePath, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return computeState{}, fmt.Errorf(
			"scriptorium: %s no es un fichero de estación válido (%v); corrígelo o bórralo", filePath, err)
	}
	if raw == nil {
		return computeState{}, fmt.Errorf(
			"scriptorium: %s no es un fichero de estación válido (no es un objeto); corrígelo o bórralo", filePath)
	}
	if v, ok := raw["url"]; ok {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return computeState{}, fmt.Errorf(
				"scriptorium: %s no es un fichero de estación válido (url no es texto); corrígelo o bórralo", filePath)
		}
		state.url = s
	}
	if v, ok := raw["enabled"]; ok {
		// Un null cuenta como ausente (true), igual que en el motor.
		b := true
		if err := json.Unmarshal(v, &b); err != nil {
			return computeState{}, fmt.Errorf(
				"scriptorium: %s no es un fichero de estación válido (enabled no es booleano); corrígelo o bórralo", filePath)
		}
		state.enabled = b
	}
	state.raw = raw
	return state, nil
}

func readComputeToken(dir string) (string, error) {
	filePath := filepath.Join(dir, computeTokenFileName)
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf(
			"scriptorium: no se pudo leer %s: %v; corrígelo o bórralo", filePath, err)
	}
	return strings.TrimSpace(string(data)), nil
}

// writeComputeFile guarda con temporal en la misma carpeta, Sync y renombrado.
func writeComputeFile(filePath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("scriptorium: no se pudo crear la carpeta %s: %v", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(filePath)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("scriptorium: no se pudo crear el temporal de %s en %s: %v", filepath.Base(filePath), dir, err)
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		return fail(fmt.Errorf("scriptorium: no se pudieron fijar los permisos de %s: %v", tmpName, err))
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(fmt.Errorf("scriptorium: no se pudo escribir el temporal %s: %v", tmpName, err))
	}
	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("scriptorium: no se pudo volcar a disco el temporal %s: %v", tmpName, err))
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("scriptorium: no se pudo cerrar el temporal %s: %v", tmpName, err)
	}
	if err := os.Rename(tmpName, filePath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("scriptorium: no se pudo guardar %s: %v", filePath, err)
	}
	return nil
}

func writeComputeState(filePath string, raw map[string]json.RawMessage) error {
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("scriptorium: no se pudo serializar %s: %v", filePath, err)
	}
	data = append(data, '\n')
	return writeComputeFile(filePath, data, 0o644)
}

func rawJSONString(s string) json.RawMessage {
	data, _ := json.Marshal(s)
	return data
}

func rawJSONBool(b bool) json.RawMessage {
	if b {
		return json.RawMessage("true")
	}
	return json.RawMessage("false")
}

func validateStationURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("la dirección de la estación es obligatoria")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("la dirección de la estación no es válida: %v", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("la dirección de la estación debe ser http o https con host")
	}
	if u.User != nil {
		return fmt.Errorf("la dirección de la estación no puede llevar usuario")
	}
	if u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "?") {
		return fmt.Errorf("la dirección de la estación no puede llevar consulta")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return fmt.Errorf("la dirección de la estación no puede llevar fragmento")
	}
	return nil
}

func decodeComputeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxComputeBody)
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "el cuerpo de la petición supera el máximo de 64 KiB")
			return false
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "el cuerpo de la petición supera el máximo de 64 KiB")
			return false
		}
		writeError(w, http.StatusBadRequest, "cuerpo JSON no válido: sobran datos tras el objeto")
		return false
	}
	return true
}

func writeComputeResponse(w http.ResponseWriter, state computeState, hasToken bool, stationURL string) {
	mode := "server"
	if state.enabled && strings.TrimSpace(state.url) != "" {
		mode = "station"
	}
	writeJSON(w, http.StatusOK, computeResponse{
		Mode:       mode,
		URL:        state.url,
		HasToken:   hasToken,
		StationURL: stationURL,
	})
}

func (m *Module) handleGetCompute(w http.ResponseWriter, r *http.Request) {
	m.computeMu.Lock()
	state, err := readComputeState(m.computeDir)
	var token string
	if err == nil {
		token, err = readComputeToken(m.computeDir)
	}
	m.computeMu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeComputeResponse(w, state, token != "", m.cfg.StationURL)
}

func (m *Module) handlePutCompute(w http.ResponseWriter, r *http.Request) {
	var req computeRequest
	if !decodeComputeBody(w, r, &req) {
		return
	}
	if req.Mode != "server" && req.Mode != "station" {
		writeError(w, http.StatusBadRequest, "modo no válido: debe ser \"server\" o \"station\"")
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	if req.Mode == "station" {
		if err := validateStationURL(rawURL); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	m.computeMu.Lock()
	defer m.computeMu.Unlock()
	state, err := readComputeState(m.computeDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	token, err := readComputeToken(m.computeDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Mode == "server" {
		state.raw["enabled"] = rawJSONBool(false)
		if err := writeComputeState(m.computePath(computeFileName), state.raw); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		state.enabled = false
		writeComputeResponse(w, state, token != "", m.cfg.StationURL)
		return
	}

	givenToken := strings.TrimSpace(req.Token)
	finalToken := givenToken
	if finalToken == "" {
		if rawURL != strings.TrimSpace(state.url) {
			writeError(w, http.StatusBadRequest, "si cambia la dirección de la estación hay que dar el token")
			return
		}
		finalToken = token
	}
	if finalToken == "" {
		writeError(w, http.StatusBadRequest, "el token de la estación es obligatorio")
		return
	}
	if givenToken != "" {
		if err := writeComputeFile(m.computePath(computeTokenFileName), []byte(givenToken), 0o600); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	state.raw["url"] = rawJSONString(rawURL)
	state.raw["enabled"] = rawJSONBool(true)
	if err := writeComputeState(m.computePath(computeFileName), state.raw); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	state.url = rawURL
	state.enabled = true
	writeComputeResponse(w, state, true, m.cfg.StationURL)
}

func (m *Module) handleTestCompute(w http.ResponseWriter, r *http.Request) {
	var req computeTestRequest
	if !decodeComputeBody(w, r, &req) {
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	if err := validateStationURL(rawURL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		m.computeMu.Lock()
		state, err := readComputeState(m.computeDir)
		var savedToken string
		if err == nil {
			savedToken, err = readComputeToken(m.computeDir)
		}
		m.computeMu.Unlock()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rawURL != strings.TrimSpace(state.url) {
			writeError(w, http.StatusBadRequest, "si cambia la dirección de la estación hay que dar el token")
			return
		}
		token = savedToken
		if token == "" {
			writeError(w, http.StatusBadRequest, "el token de la estación es obligatorio")
			return
		}
	}
	writeJSON(w, http.StatusOK, m.probeStation(r.Context(), rawURL, token))
}

type stationClientFolder struct {
	Path   string `json:"path"`
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

func pathComponents(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
}

func pathHasPrefix(prefix, target []string) bool {
	if len(prefix) > len(target) {
		return false
	}
	for i := range prefix {
		if prefix[i] != target[i] {
			return false
		}
	}
	return true
}

func buildStationFolders(needed []string, hasFolders bool, entries []stationClientFolder) []stationFolder {
	salida := make([]stationFolder, 0, len(needed))
	for _, ruta := range needed {
		item := stationFolder{Path: ruta}
		if !hasFolders {
			item.State = "unknown"
			salida = append(salida, item)
			continue
		}
		target := pathComponents(ruta)
		found := false
		bestLen := -1
		var best stationClientFolder
		for _, entry := range entries {
			if strings.TrimSpace(entry.Path) == "" {
				continue
			}
			prefix := pathComponents(entry.Path)
			if !pathHasPrefix(prefix, target) {
				continue
			}
			if len(prefix) > bestLen {
				found = true
				best = entry
				bestLen = len(prefix)
			}
		}
		if !found {
			item.State = "missing"
		} else if best.OK {
			item.State = "ok"
			item.Reason = best.Reason
		} else {
			item.State = "unreachable"
			item.Reason = best.Reason
		}
		salida = append(salida, item)
	}
	return salida
}

func (m *Module) stationNeededFolders(ctx context.Context) []string {
	if m.compressionBase == nil || m.statusClient == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpointURL(m.compressionBase, "/status"), nil)
	if err != nil {
		return nil
	}
	resp, err := m.statusClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStationResponse+1))
	if err != nil || len(body) > maxStationResponse {
		return nil
	}
	var status struct {
		Folders []string `json:"folders"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		return nil
	}
	return status.Folders
}

func (m *Module) probeStation(ctx context.Context, rawURL, token string) any {
	target := strings.TrimRight(rawURL, "/") + "/v1/station"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return stationTestError{Error: "no es una estación"}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	cliente := &http.Client{
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		Timeout:   stationTestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := cliente.Do(req)
	if err != nil {
		return stationTestError{Error: "la estación no responde"}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return stationTestError{Error: "token rechazado"}
	}
	if resp.StatusCode != http.StatusOK {
		return stationTestError{Error: "no es una estación"}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStationResponse+1))
	if err != nil {
		return stationTestError{Error: "la estación no responde"}
	}
	if len(body) > maxStationResponse {
		return stationTestError{Error: "no es una estación"}
	}
	var datos struct {
		Protocol json.RawMessage `json:"protocol"`
		State    string          `json:"state"`
		Profile  struct {
			Reason string `json:"reason"`
			Paused *bool  `json:"paused"`
		} `json:"profile"`
		GPU struct {
			Name string `json:"name"`
		} `json:"gpu"`
		Executors map[string]struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
			Info      struct {
				NVEnc bool `json:"nvenc"`
			} `json:"info"`
		} `json:"executors"`
		Client struct {
			Folders *[]stationClientFolder `json:"folders"`
		} `json:"client"`
	}
	if err := json.Unmarshal(body, &datos); err != nil {
		return stationTestError{Error: "no es una estación"}
	}
	if len(datos.Protocol) == 0 {
		return stationTestError{Error: "no es una estación"}
	}
	var protocolo int
	if err := json.Unmarshal(datos.Protocol, &protocolo); err != nil || protocolo != 1 {
		return stationTestError{Error: "protocolo distinto de 1"}
	}
	paused := datos.State == "paused"
	if datos.Profile.Paused != nil {
		paused = paused || *datos.Profile.Paused
	}
	issue := ""
	issueDetail := ""
	ejecutor, hayFFmpeg := datos.Executors["ffmpeg"]
	if !hayFFmpeg || !ejecutor.Available {
		issue = "no_ffmpeg"
		issueDetail = ejecutor.Reason
	} else if !ejecutor.Info.NVEnc {
		issue = "no_nvenc"
	}
	needed := m.stationNeededFolders(ctx)
	hasFolders := datos.Client.Folders != nil
	var entries []stationClientFolder
	if hasFolders {
		entries = *datos.Client.Folders
	}
	folders := buildStationFolders(needed, hasFolders, entries)
	if issue == "" {
		for _, folder := range folders {
			if folder.State != "ok" && folder.State != "unknown" {
				issue = "folders"
				break
			}
		}
	}
	return stationTestOK{
		OK:          true,
		Paused:      paused,
		Reason:      datos.Profile.Reason,
		GPU:         datos.GPU.Name,
		Issue:       issue,
		IssueDetail: issueDetail,
		Folders:     folders,
	}
}
