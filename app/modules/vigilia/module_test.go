package vigilia

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/modules/vigilia/cine"
)

func TestVigiliaStatusFragments(t *testing.T) {
	snap := &model.Snapshot{ReadAt: time.Now()}
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	}))
	defer srv.Close()

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/core/status = %d: %s", rec.Code, rec.Body.String())
	}
	var status map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("status JSON: %v", err)
	}
	if _, ok := status["cine"]; !ok {
		t.Error("el estado no trae el trozo cine")
	}
	if _, ok := status["play"]; !ok {
		t.Error("el estado no trae el trozo play")
	}
}

func TestVigiliaCineRoutesUseGzipJSON(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildAPICineDB(t, binary)
	var extra strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&extra, "INSERT INTO people VALUES (%d, 'Persona Prueba %02d', 'persona prueba %02d', 1970, NULL, 'actor', 1, NULL, NULL);\n", 5000+i, i, i)
		fmt.Fprintf(&extra, "INSERT INTO words VALUES ('persona', %d);\n", 5000+i)
	}
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(extra.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 no pudo añadir personas: %v: %s", err, out)
	}
	snap := apiCineSnapshot(time.Now(), "tt0133093", "tt0000005")
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = cine.Open(db, binary)
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()

	for _, path := range []string{
		"/api/vigilia/cine/search?q=persona&limit=50",
	} {
		plainReq := httptest.NewRequest(http.MethodGet, path, nil)
		plainReq.RemoteAddr = testRemoteLocal
		plainRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(plainRec, plainReq)
		if plainRec.Code != http.StatusOK {
			t.Fatalf("%s sin gzip: código %d: %s", path, plainRec.Code, plainRec.Body.String())
		}
		if plainRec.Body.Len() <= gzipJSONMinBytes {
			t.Fatalf("%s: respuesta de prueba demasiado corta (%d bytes) para comprimir", path, plainRec.Body.Len())
		}

		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = testRemoteLocal
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s con gzip: código %d: %s", path, rec.Code, rec.Body.String())
		}
		if enc := rec.Header().Get("Content-Encoding"); enc != "gzip" {
			t.Fatalf("%s: Content-Encoding = %q; se esperaba gzip", path, enc)
		}
		if vary := strings.Join(rec.Header().Values("Vary"), ","); !strings.Contains(vary, "Accept-Encoding") {
			t.Fatalf("%s: Vary = %q; falta Accept-Encoding", path, vary)
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("%s: cuerpo no es gzip válido: %v", path, err)
		}
		plain, err := io.ReadAll(zr)
		zr.Close()
		if err != nil {
			t.Fatalf("%s: no se pudo descomprimir: %v", path, err)
		}
		if string(plain) != plainRec.Body.String() {
			t.Fatalf("%s: el cuerpo comprimido no coincide con el sin comprimir", path)
		}
	}
}
