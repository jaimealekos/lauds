package servidor

import (
	"os"
	"path/filepath"
	"testing"
)

// sqliteFalso deja un sqlite3 ejecutable en una carpeta temporal y la pone la
// primera en PATH. Se crean los dos nombres para que funcione en Windows y en
// Unix.
func sqliteFalso(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, nombre := range []string{"sqlite3", "sqlite3.exe"} {
		ruta := filepath.Join(dir, nombre)
		if err := os.WriteFile(ruta, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("creando %s: %v", nombre, err)
		}
		if err := os.Chmod(ruta, 0o755); err != nil {
			t.Fatalf("dando permiso a %s: %v", nombre, err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// baseFalsa deja un fichero que hace de base de Plex.
func baseFalsa(t *testing.T) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "com.plexapp.plugins.library.db")
	if err := os.WriteFile(ruta, []byte("no es una base de verdad"), 0o600); err != nil {
		t.Fatalf("creando la base de Plex: %v", err)
	}
	return ruta
}

// TestCapacidadesSinBase comprueba el criterio 5: sin base no hay laudstats ni
// fechas de alta, y el modo servidor sí ofrece contraseña.
func TestCapacidadesSinBase(t *testing.T) {
	c := capacidadesDe(Configuracion{})
	if c.Laudstats || c.FechasAlta {
		t.Errorf("sin base: %+v, quería laudstats y fechasAlta false", c)
	}
	if !c.Contrasena {
		t.Errorf("sin ModoLocal: contrasena = false, quería true")
	}
	if c.Local {
		t.Errorf("sin ModoLocal: local = true, quería false")
	}
}

// TestCapacidadesBaseInexistente comprueba el criterio 5: una ruta de base que
// no existe no habilita nada.
func TestCapacidadesBaseInexistente(t *testing.T) {
	// Con sqlite3 presente, lo único que puede apagar las capacidades es que
	// la base no exista.
	sqliteFalso(t)
	c := capacidadesDe(Configuracion{BasePlex: filepath.Join(t.TempDir(), "no-existe.db")})
	if c.Laudstats || c.FechasAlta {
		t.Errorf("base inexistente: %+v, quería laudstats y fechasAlta false", c)
	}
}

// TestCapacidadesSqliteInexistente comprueba el criterio 5: con base pero sin
// el sqlite3 indicado tampoco hay laudstats ni fechas de alta.
func TestCapacidadesSqliteInexistente(t *testing.T) {
	c := capacidadesDe(Configuracion{
		BasePlex: baseFalsa(t),
		Sqlite:   filepath.Join(t.TempDir(), "sqlite3-que-no-existe"),
	})
	if c.Laudstats || c.FechasAlta {
		t.Errorf("sqlite inexistente: %+v, quería laudstats y fechasAlta false", c)
	}
}

// TestCapacidadesConBaseYSqlite comprueba el criterio 5: con la base y un
// sqlite3 local se encienden laudstats y fechas de alta; en modo local se
// apaga la contraseña y se enciende local.
func TestCapacidadesConBaseYSqlite(t *testing.T) {
	base := baseFalsa(t)
	sqliteFalso(t)

	servidor := capacidadesDe(Configuracion{BasePlex: base})
	if !servidor.Laudstats || !servidor.FechasAlta {
		t.Errorf("con base y sqlite3: %+v, quería laudstats y fechasAlta true", servidor)
	}
	if !servidor.Contrasena || servidor.Local {
		t.Errorf("sin ModoLocal: %+v, quería contrasena true y local false", servidor)
	}

	local := capacidadesDe(Configuracion{BasePlex: base, ModoLocal: true})
	if !local.Laudstats || !local.FechasAlta {
		t.Errorf("local con base y sqlite3: %+v, quería laudstats y fechasAlta true", local)
	}
	if local.Contrasena || !local.Local {
		t.Errorf("con ModoLocal: %+v, quería contrasena false y local true", local)
	}
}
