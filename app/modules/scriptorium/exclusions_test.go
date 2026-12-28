package scriptorium

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/core/configfile"
	"lauds/core/events"
	"lauds/core/registry"
	"lauds/core/server"
	"lauds/modules/scriptorium/compression"
)

func servidorConCarpeta(t *testing.T, base string, snap *model.Snapshot) *testServer {
	t.Helper()
	logger := log.New(io.Discard, "", 0)
	file := &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: []string{"127.0.0.0/8", "100.64.0.0/10"},
			DataDir:         base,
			TmpDir:          t.TempDir(),
		},
		Modules: map[string]json.RawMessage{},
	}
	bus := events.NewBus(logger)
	reg := registry.New(registry.Options{Config: file, Bus: bus, Logger: logger})
	cat := catalog.New()
	fake := &fakeBiblioteca{
		cat: cat,
		read: func(context.Context) (*model.Snapshot, error) {
			return snap, nil
		},
	}
	if err := reg.Register(fake); err != nil {
		t.Fatalf("Register biblioteca: %v", err)
	}
	mod := &Module{
		injected:       true,
		compressionURL: "http://127.0.0.1:1",
		params:         testCompressionParams(),
		logger:         logger,
	}
	if err := reg.Register(mod); err != nil {
		t.Fatalf("Register scriptorium: %v", err)
	}
	if err := reg.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv, err := server.New(server.Options{Config: file, Registry: reg, Bus: bus, Logger: logger})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := reg.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	s := &testServer{Module: mod, reg: reg, srv: srv, bus: bus}
	if snap != nil {
		if err := s.Refresh(context.Background()); err != nil {
			t.Fatalf("Refresh: %v", err)
		}
	}
	return s
}

func TestExclusionsHTTPRoundTripAndReload(t *testing.T) {
	base := t.TempDir()
	snap := compressionSnapshot(time.Now())
	srv := servidorConCarpeta(t, base, snap)
	defer srv.Close()

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/exclusions", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET inicial: código %d: %s", rec.Code, rec.Body.String())
	}
	var inicial compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &inicial); err != nil {
		t.Fatalf("GET inicial JSON: %v", err)
	}
	if inicial.Libraries == nil || inicial.Folders == nil || inicial.Names == nil {
		t.Fatalf("GET inicial trae listas nulas: %s", rec.Body.String())
	}
	if len(inicial.Libraries) != 0 || len(inicial.Folders) != 0 || len(inicial.Names) != 0 {
		t.Fatalf("GET inicial inesperado: %+v", inicial)
	}

	cuerpo := `{"libraries":[" lib1 ","lib1"],"folders":[" /v/PELIS/ ","/v/otro",""],"names":[" El Padrino ","","El Padrino"]}`
	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/exclusions", cuerpo, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: código %d: %s", rec.Code, rec.Body.String())
	}
	var guardado compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &guardado); err != nil {
		t.Fatalf("PUT JSON: %v", err)
	}
	want := compression.Exclusions{
		Libraries: []string{"lib1"},
		Folders:   []string{"/v/PELIS", "/v/otro"},
		Names:     []string{"El Padrino"},
	}
	if !reflect.DeepEqual(guardado, want) {
		t.Fatalf("PUT devolvió %+v, se esperaba %+v", guardado, want)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/exclusions", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET tras PUT: código %d", rec.Code)
	}
	var leido compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &leido); err != nil {
		t.Fatalf("GET tras PUT JSON: %v", err)
	}
	if !reflect.DeepEqual(leido, want) {
		t.Fatalf("GET tras PUT = %+v, se esperaba %+v", leido, want)
	}

	nuevo := servidorConCarpeta(t, base, snap)
	defer nuevo.Close()
	rec = doRequest(t, nuevo.Handler(), http.MethodGet, "/api/scriptorium/exclusions", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET módulo nuevo: código %d: %s", rec.Code, rec.Body.String())
	}
	var recuperado compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &recuperado); err != nil {
		t.Fatalf("GET módulo nuevo JSON: %v", err)
	}
	if !reflect.DeepEqual(recuperado, want) {
		t.Fatalf("módulo nuevo recuperó %+v, se esperaba %+v", recuperado, want)
	}
}

func TestExclusionsPUTInvalidKeepsPrevious(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/exclusions",
		`{"libraries":["lib1"],"folders":["/v/PELIS"],"names":["El Padrino"]}`, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT inicial: código %d: %s", rec.Code, rec.Body.String())
	}
	var antes compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &antes); err != nil {
		t.Fatalf("PUT inicial JSON: %v", err)
	}

	invalidos := []struct {
		nombre   string
		cuerpo   string
		status   int
		contiene string
	}{
		{"clave desconocida", `{"libraries":[],"folders":[],"names":[],"extra":1}`, http.StatusBadRequest, ""},
		{"carpeta relativa", `{"libraries":[],"folders":["PELIS"],"names":[]}`, http.StatusBadRequest, "absoluta"},
		{"carpeta raíz", `{"libraries":[],"folders":["/"],"names":[]}`, http.StatusBadRequest, ""},
		{"nombre de puntos", `{"libraries":[],"folders":[],"names":["..."]}`, http.StatusBadRequest, ""},
		{"json roto", `{`, http.StatusBadRequest, ""},
		{"cuerpo grande", `{"libraries":[],"folders":[],"names":["` + strings.Repeat("a", maxExclusionsBody+10) + `"]}`, http.StatusRequestEntityTooLarge, "1 MiB"},
	}
	for _, tc := range invalidos {
		t.Run(tc.nombre, func(t *testing.T) {
			rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/exclusions", tc.cuerpo, testRemoteLocal)
			if rec.Code != tc.status {
				t.Fatalf("código %d, se esperaba %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			msg := decodeError(t, rec)
			if tc.contiene != "" && !strings.Contains(msg, tc.contiene) {
				t.Fatalf("mensaje %q no contiene %q", msg, tc.contiene)
			}

			rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/exclusions", "", testRemoteLocal)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET tras PUT inválido: código %d", rec.Code)
			}
			var actual compression.Exclusions
			if err := json.Unmarshal(rec.Body.Bytes(), &actual); err != nil {
				t.Fatalf("GET tras PUT inválido JSON: %v", err)
			}
			if !reflect.DeepEqual(actual, antes) {
				t.Fatalf("tras PUT inválido cambió a %+v, se esperaba %+v", actual, antes)
			}
		})
	}
}

func TestExclusionsPUTWriteFailureKeepsPrevious(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/exclusions",
		`{"libraries":["lib1"],"folders":["/v/PELIS"],"names":["El Padrino"]}`, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT inicial: código %d: %s", rec.Code, rec.Body.String())
	}
	var antes compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &antes); err != nil {
		t.Fatalf("PUT inicial JSON: %v", err)
	}

	filePath := filepath.Join(base, "scriptorium", exclusionsFileName)
	if err := os.Remove(filePath); err != nil {
		t.Fatalf("Remove(%s): %v", filePath, err)
	}
	if err := os.Mkdir(filePath, 0o755); err != nil {
		t.Fatalf("Mkdir(%s): %v", filePath, err)
	}

	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/exclusions",
		`{"libraries":["lib2"],"folders":[],"names":[]}`, testRemoteLocal)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("PUT con escritura fallida: código %d, se esperaba 500: %s", rec.Code, rec.Body.String())
	}
	decodeError(t, rec)

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/exclusions", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET tras fallo: código %d", rec.Code)
	}
	var actual compression.Exclusions
	if err := json.Unmarshal(rec.Body.Bytes(), &actual); err != nil {
		t.Fatalf("GET tras fallo JSON: %v", err)
	}
	if !reflect.DeepEqual(actual, antes) {
		t.Fatalf("tras fallo de escritura cambió a %+v, se esperaba %+v", actual, antes)
	}
}

func TestExclusionsPUTInvalidatesCandidatesAnalysis(t *testing.T) {
	base := t.TempDir()
	snap := compressionSnapshot(time.Now())
	srv := servidorConCarpeta(t, base, snap)
	defer srv.Close()
	genAntes := srv.catalog.Generation()

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates inicial: código %d: %s", rec.Code, rec.Body.String())
	}
	var inicial candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &inicial); err != nil {
		t.Fatalf("candidates inicial JSON: %v", err)
	}
	if inicial.Total != 2 || len(inicial.Candidates) != 2 {
		t.Fatalf("candidates inicial = %d, se esperaban 2", inicial.Total)
	}

	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/exclusions",
		`{"libraries":["lib1"],"folders":[],"names":[]}`, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: código %d: %s", rec.Code, rec.Body.String())
	}
	if srv.catalog.Generation() != genAntes {
		t.Fatalf("el catálogo cambió de generación: %d -> %d", genAntes, srv.catalog.Generation())
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates tras PUT: código %d: %s", rec.Code, rec.Body.String())
	}
	var despues candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &despues); err != nil {
		t.Fatalf("candidates tras PUT JSON: %v", err)
	}
	if despues.Total != 1 || len(despues.Candidates) != 1 || despues.Candidates[0].LibraryID != "lib2" {
		t.Fatalf("candidates tras PUT inesperado: %+v", despues)
	}
	if despues.Examined != inicial.Examined {
		t.Errorf("Examined = %d, se esperaba %d", despues.Examined, inicial.Examined)
	}
	if despues.Discarded["excluded"] != 4 {
		t.Errorf("Discarded = %v, se esperaba excluded=4", despues.Discarded)
	}
}

func TestPrepareCorruptExclusionsFile(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "scriptorium")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	filePath := filepath.Join(dir, exclusionsFileName)
	if err := os.WriteFile(filePath, []byte("{no es json"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	logger := log.New(io.Discard, "", 0)
	file := &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: []string{"127.0.0.0/8", "100.64.0.0/10"},
			DataDir:         base,
			TmpDir:          t.TempDir(),
		},
		Modules: map[string]json.RawMessage{},
	}
	bus := events.NewBus(logger)
	reg := registry.New(registry.Options{Config: file, Bus: bus, Logger: logger})
	cat := catalog.New()
	fake := &fakeBiblioteca{
		cat: cat,
		read: func(context.Context) (*model.Snapshot, error) {
			return basicSnapshot(time.Now()), nil
		},
	}
	if err := reg.Register(fake); err != nil {
		t.Fatalf("Register biblioteca: %v", err)
	}
	mod := &Module{
		injected:       true,
		compressionURL: "http://127.0.0.1:1",
		params:         testCompressionParams(),
		logger:         logger,
	}
	if err := reg.Register(mod); err != nil {
		t.Fatalf("Register scriptorium: %v", err)
	}
	if err := reg.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare del registro: %v", err)
	}
	var motivo string
	for _, status := range reg.Statuses() {
		if status.Module == "scriptorium" {
			motivo = status.Reason
		}
	}
	if !strings.Contains(motivo, filePath) || !strings.Contains(motivo, "corrígelo o bórralo") {
		t.Fatalf("Prepare falló con motivo %q; se esperaba el fichero y que se corrija o borre", motivo)
	}
}

func TestReadExclusionsFileRejectsInvalidRules(t *testing.T) {
	for _, content := range []string{
		`null`,
		`{"folders":["PELIS"]}`,
		`{"folders":["/"]}`,
		`{"names":["..."]}`,
		`{"otra":[]}`,
	} {
		filePath := filepath.Join(t.TempDir(), exclusionsFileName)
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := readExclusionsFile(filePath); err == nil || !strings.Contains(err.Error(), filePath) {
			t.Errorf("%s: error = %v; se esperaba uno que nombre el fichero", content, err)
		}
	}
}
