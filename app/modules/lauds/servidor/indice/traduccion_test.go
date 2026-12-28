// Pruebas de la traducción de rutas en el índice: lo publicado lleva rutas de
// este equipo y la caché en disco se separa por los pares configurados.
package indice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/modelo"
)

// fuenteCon arma una Fuente con los pares dados.
func fuenteCon(pares ...carpetas.Par) carpetas.Fuente {
	return carpetas.Fuente(func() carpetas.Traductor { return carpetas.Nuevo(pares) })
}

// primerFichero devuelve la ruta "f" de la primera pista del índice.
func primerFichero(t *testing.T, gz []byte) string {
	t.Helper()
	pistas, ok := cargaDe(t, gz)["tracks"].([]any)
	if !ok || len(pistas) == 0 {
		t.Fatal("el índice no tiene pistas")
	}
	fichero, _ := pistas[0].(map[string]any)["f"].(string)
	return fichero
}

// TestIndicePublicaRutasLocales cubre el criterio 4: las pistas y las
// ubicaciones del índice salen traducidas.
func TestIndicePublicaRutasLocales(t *testing.T) {
	local := t.TempDir()
	p := plexFalso(t)
	p.paginas("10", `{"MediaContainer":{"totalSize":1,"Metadata":[{
		"ratingKey":1,"title":"Uno","parentTitle":"Disco","grandparentTitle":"Artista",
		"Media":[{"Part":[{"file":"/plex/m/a/01.flac"}]}]
	}]}}`)
	a, _ := almacenDePrueba(t)
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: local})
	seccion := Seccion{ID: 1, Titulo: "Música", Ubicaciones: []string{"/plex/m"}}

	publicado, err := a.Obtener(context.Background(), p.servidor, seccion, false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	var carga map[string]any
	if err := json.Unmarshal([]byte(descomprimido(t, publicado.GZ)), &carga); err != nil {
		t.Fatalf("el índice no es JSON: %v", err)
	}
	pistas := carga["tracks"].([]any)
	if len(pistas) != 1 {
		t.Fatalf("pistas = %d; se esperaba 1", len(pistas))
	}
	esperado := filepath.Join(local, "a", "01.flac")
	if f := pistas[0].(map[string]any)["f"]; f != esperado {
		t.Errorf("f = %v; se esperaba %q", f, esperado)
	}
	ubicaciones := carga["section"].(map[string]any)["locations"].([]any)
	if len(ubicaciones) != 1 || ubicaciones[0] != local {
		t.Errorf("locations = %v; se esperaba [%q]", ubicaciones, local)
	}
}

// TestHuellaDelIndice cubre el criterio 8: un par no identidad cambia el
// fichero del índice; los pares identidad usan el nombre de siempre.
func TestHuellaDelIndice(t *testing.T) {
	a, _ := almacenDePrueba(t)
	servidor := plexFalso(t).servidor

	local := t.TempDir()
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: local})
	primera := a.rutaFichero(servidor, 1, a.huella())
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	segunda := a.rutaFichero(servidor, 1, a.huella())
	if primera == segunda {
		t.Fatalf("dos pares no identidad dieron el mismo fichero: %q", primera)
	}
	if !strings.HasPrefix(filepath.Base(primera), "index-m1-1-") {
		t.Errorf("el fichero no lleva la huella: %q", primera)
	}

	local = t.TempDir()
	a.Traductor = fuenteCon(carpetas.Par{Plex: local, Local: local})
	if got := filepath.Base(a.rutaFichero(servidor, 1, a.huella())); got != "index-m1-1.json.gz" {
		t.Errorf("los pares identidad dieron %q; se esperaba el nombre de siempre", got)
	}
}

// TestCambiarParesCambiaElIndice: la clave de la caché lleva la huella, así que
// cambiar los pares hace que Obtener construya otro índice con rutas nuevas.
func TestCambiarParesCambiaElIndice(t *testing.T) {
	localA := t.TempDir()
	localB := t.TempDir()
	pagina := `{"MediaContainer":{"totalSize":1,"Metadata":[{
		"ratingKey":1,"title":"Uno","parentTitle":"Disco","grandparentTitle":"Artista",
		"Media":[{"Part":[{"file":"/plex/m/a/01.flac"}]}]
	}]}}`
	p := plexFalso(t)
	p.paginas("10", pagina, pagina)
	a, _ := almacenDePrueba(t)
	seccion := Seccion{ID: 1, Titulo: "Música", Ubicaciones: []string{"/plex/m"}}

	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: localA})
	primera, err := a.Obtener(context.Background(), p.servidor, seccion, false)
	if err != nil {
		t.Fatalf("Obtener con los primeros pares: %v", err)
	}
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: localB})
	segunda, err := a.Obtener(context.Background(), p.servidor, seccion, false)
	if err != nil {
		t.Fatalf("Obtener con los segundos pares: %v", err)
	}

	if f := primerFichero(t, primera.GZ); f != filepath.Join(localA, "a", "01.flac") {
		t.Errorf("primer f = %q; se esperaba la ruta de los primeros pares", f)
	}
	segundoFichero := primerFichero(t, segunda.GZ)
	if esperado := filepath.Join(localB, "a", "01.flac"); segundoFichero != esperado {
		t.Errorf("segundo f = %q; se esperaba %q (la clave no lleva la huella)", segundoFichero, esperado)
	}
	// Lo publicado ya viene traducido; volver a traducirlo no lo cambia.
	if dos := carpetas.Nuevo([]carpetas.Par{{Plex: "/plex/m", Local: localB}}).LocalOIgual(segundoFichero); dos != segundoFichero {
		t.Errorf("LocalOIgual(%q) = %q sobre el índice publicado", segundoFichero, dos)
	}
}

// TestConstruccionEscribeConLaHuellaDeLaEntrada: una construcción de los pares
// viejos no escribe en el fichero de los pares nuevos.
func TestConstruccionEscribeConLaHuellaDeLaEntrada(t *testing.T) {
	a, _ := almacenDePrueba(t)
	servidor := plexFalso(t).servidor

	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	vieja := a.huella()
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	nueva := a.huella()

	gz := comprimido(t, `{"builtAt":1,"totalSize":1,"tracks":[]}`)
	a.publicarConstruccion(servidor, Seccion{ID: 1}, &entrada{huella: vieja}, gz, 1, 1, 0, nil, 0)

	if _, err := os.Stat(a.rutaFichero(servidor, 1, vieja)); err != nil {
		t.Errorf("la construcción no escribió con la huella de su entrada: %v", err)
	}
	if _, err := os.Stat(a.rutaFichero(servidor, 1, nueva)); !os.IsNotExist(err) {
		t.Errorf("la construcción escribió en el fichero de los pares nuevos: %v", err)
	}
}

// TestParcheEscribeConLaHuellaDeLaEntrada: un parche de una entrada vieja no
// escribe en el fichero de los pares nuevos.
func TestParcheEscribeConLaHuellaDeLaEntrada(t *testing.T) {
	a, _ := almacenDePrueba(t)
	servidor := plexFalso(t).servidor

	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	vieja := a.huella()
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	nueva := a.huella()

	gz := comprimido(t, `{"builtAt":1,"totalSize":1,"tracks":[{"k":1,"t":"Uno"}]}`)
	k := clave{maquina: servidor.MachineID, seccion: 1, huella: vieja}
	e := &entrada{huella: vieja, base: gz, gz: gz, etag: etagDe(gz)}
	a.mu.Lock()
	a.entradas[k] = e
	a.notasDe(servidor.MachineID)[1] = modelo.NotaReciente{Nota: conNota(5), En: T0}
	a.mu.Unlock()

	if err := a.parchearUnaVez(servidor, k, e); err != nil {
		t.Fatalf("parchearUnaVez devolvió error: %v", err)
	}
	if _, err := os.Stat(a.rutaFichero(servidor, 1, vieja)); err != nil {
		t.Errorf("el parche no escribió con la huella de su entrada: %v", err)
	}
	if _, err := os.Stat(a.rutaFichero(servidor, 1, nueva)); !os.IsNotExist(err) {
		t.Errorf("el parche escribió en el fichero de los pares nuevos: %v", err)
	}
}

// TestCargarDeDiscoUsaLaHuella: la carga lee el fichero de la huella que se le
// pasa, no el de los ajustes del momento.
func TestCargarDeDiscoUsaLaHuella(t *testing.T) {
	a, _ := almacenDePrueba(t)
	servidor := plexFalso(t).servidor

	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	vieja := a.huella()
	a.Traductor = fuenteCon(carpetas.Par{Plex: "/plex/m", Local: t.TempDir()})
	nueva := a.huella()

	gz := comprimido(t, `{"builtAt":1,"totalSize":1,"tracks":[]}`)
	if err := os.WriteFile(a.rutaFichero(servidor, 1, vieja), gz, 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero: %v", err)
	}
	if e := a.cargarDeDisco(servidor, 1, vieja); e == nil {
		t.Error("cargarDeDisco no encontró el fichero de su huella")
	}
	if e := a.cargarDeDisco(servidor, 1, nueva); e != nil {
		t.Errorf("cargarDeDisco leyó el fichero de los pares nuevos: %v", e)
	}
}

// TestTraducirDosVecesEsInocuo cubre el criterio 10.
func TestTraducirDosVecesEsInocuo(t *testing.T) {
	local := t.TempDir()
	traductor := carpetas.Nuevo([]carpetas.Par{{Plex: "/plex/m", Local: local}})
	for _, ruta := range []string{"/plex/m", "/plex/m/a/01.flac", "/otra/cosa"} {
		una := traductor.LocalOIgual(ruta)
		if dos := traductor.LocalOIgual(una); dos != una {
			t.Errorf("LocalOIgual(%q) = %q y otra vez %q", ruta, una, dos)
		}
	}
}
