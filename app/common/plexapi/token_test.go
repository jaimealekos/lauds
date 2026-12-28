package plexapi

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestReadToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Preferences.xml")
	if err := os.WriteFile(path, []byte(`<Preferences ServerName="NAS" PlexOnlineToken="abc"/>`), 0o600); err != nil {
		t.Fatalf("no se pudo escribir Preferences.xml: %v", err)
	}

	token, err := ReadToken(path)
	if err != nil {
		t.Fatalf("ReadToken falló: %v", err)
	}
	if token != "abc" {
		t.Fatalf("ReadToken = %q; se esperaba %q", token, "abc")
	}
}

func TestReadTokenNoToken(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "sin atributo", content: `<Preferences ServerName="NAS"/>`},
		{name: "vacío", content: `<Preferences PlexOnlineToken=""/>`},
		{name: "xml no válido", content: `<Preferences PlexOnlineToken="abc"`},
		{name: "raíz distinta", content: `<OtraCosa PlexOnlineToken="abc"/>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "Preferences.xml")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("no se pudo escribir Preferences.xml: %v", err)
			}
			token, err := ReadToken(path)
			if !errors.Is(err, ErrNoToken) {
				t.Fatalf("ReadToken = (%q, %v); se esperaba ErrNoToken", token, err)
			}
		})
	}
}

func TestReadTokenMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-existe.xml")
	token, err := ReadToken(path)
	if token != "" {
		t.Fatalf("ReadToken devolvió token %q con fichero inexistente", token)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v; se esperaba que envuelva fs.ErrNotExist", err)
	}
}
