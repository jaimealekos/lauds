package ficheros

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// escribir crea los directorios que falten y escribe un fichero de prueba.
func escribir(t *testing.T, ruta, contenido string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatalf("mkdir de %s: %v", filepath.Dir(ruta), err)
	}
	if err := os.WriteFile(ruta, []byte(contenido), 0o644); err != nil {
		t.Fatalf("escribir %s: %v", ruta, err)
	}
}

// leer devuelve el contenido de un fichero de prueba.
func leer(t *testing.T, ruta string) string {
	t.Helper()
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("leer %s: %v", ruta, err)
	}
	return string(datos)
}

// existe dice si algo (fichero o carpeta) está en esa ruta.
func existe(ruta string) bool {
	_, err := os.Lstat(ruta)
	return err == nil
}

// esCarpeta dice si la ruta es una carpeta.
func esCarpeta(ruta string) bool {
	info, err := os.Lstat(ruta)
	return err == nil && info.IsDir()
}

// contieneNombre dice si el directorio lleva una entrada con ese nombre exacto.
// En Windows no vale os.Stat: el sistema no distingue mayúsculas.
func contieneNombre(t *testing.T, dir, nombre string) bool {
	t.Helper()
	entradas, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	for _, entrada := range entradas {
		if entrada.Name() == nombre {
			return true
		}
	}
	return false
}

// Criterio 5: renombrar con choque, cambio solo de mayúsculas y nombre nuevo.
func TestRenombrar(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	for _, n := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(raiz, n), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", n, err)
		}
	}

	if msg := exigirFallo(t, soloErr(g.Renombrar(filepath.Join(raiz, "a"), "B")), 409); msg == "" {
		t.Fatal("renombrar a B debía dar 409")
	}

	nueva, err := g.Renombrar(filepath.Join(raiz, "a"), "A")
	if err != nil {
		t.Fatalf("cambiar solo mayúsculas: %v", err)
	}
	if nueva != filepath.Join(raiz, "A") || !contieneNombre(t, raiz, "A") || contieneNombre(t, raiz, "a") {
		t.Fatalf("el cambio de mayúsculas quedó mal: %q", nueva)
	}

	nueva, err = g.Renombrar(nueva, "c")
	if err != nil {
		t.Fatalf("renombrar a c: %v", err)
	}
	if nueva != filepath.Join(raiz, "c") || !contieneNombre(t, raiz, "c") || contieneNombre(t, raiz, "A") {
		t.Fatalf("renombrar a c quedó mal: %q", nueva)
	}

	exigirFallo(t, soloErr(g.Renombrar(filepath.Join(raiz, "zzz"), "x")), 404)
}

// Criterio 6: si hay choque en el destino, no se mueve ninguna.
func TestMoverConflictoNoMueveNada(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	if err := os.MkdirAll(filepath.Join(raiz, "d", "Y"), 0o755); err != nil {
		t.Fatalf("mkdir destino: %v", err)
	}
	for _, n := range []string{"x", "y"} {
		if err := os.Mkdir(filepath.Join(raiz, n), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", n, err)
		}
	}
	exigirFallo(t, soloErr(g.Mover([]string{filepath.Join(raiz, "x"), filepath.Join(raiz, "y")}, filepath.Join(raiz, "d"))), 409)
	if !esCarpeta(filepath.Join(raiz, "x")) || !esCarpeta(filepath.Join(raiz, "y")) {
		t.Fatal("alguna de las carpetas se movió tras el 409")
	}
	if contieneNombre(t, filepath.Join(raiz, "d"), "x") || contieneNombre(t, filepath.Join(raiz, "d"), "y") {
		t.Fatal("aparecieron carpetas en el destino")
	}
}

// Criterio 7: no se puede mover dentro de sí misma; mover a donde ya está se
// salta.
func TestMoverDentroYDestinoIgual(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	if err := os.MkdirAll(filepath.Join(raiz, "x", "sub"), 0o755); err != nil {
		t.Fatalf("mkdir x/sub: %v", err)
	}
	exigirFallo(t, soloErr(g.Mover([]string{filepath.Join(raiz, "x")}, filepath.Join(raiz, "x", "sub"))), 400)

	if err := os.MkdirAll(filepath.Join(raiz, "d", "z"), 0o755); err != nil {
		t.Fatalf("mkdir d/z: %v", err)
	}
	mov, err := g.Mover([]string{filepath.Join(raiz, "d", "z")}, filepath.Join(raiz, "d"))
	if err != nil {
		t.Fatalf("mover a donde ya está: %v", err)
	}
	if len(mov) != 0 {
		t.Fatalf("se esperaba respuesta vacía: %+v", mov)
	}
	if !esCarpeta(filepath.Join(raiz, "d", "z")) {
		t.Fatal("z desapareció al saltarse el movimiento")
	}
}

// Criterio 8: mover dos carpetas con contenido deja las dos en el destino.
func TestMoverVariasConContenido(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "x", "f.txt"), "contenido x")
	escribir(t, filepath.Join(raiz, "y", "sub", "g.txt"), "contenido y")
	if err := os.Mkdir(filepath.Join(raiz, "d"), 0o755); err != nil {
		t.Fatalf("mkdir d: %v", err)
	}

	destino := filepath.Join(raiz, "d")
	mov, err := g.Mover([]string{filepath.Join(raiz, "x"), filepath.Join(raiz, "y")}, destino)
	if err != nil {
		t.Fatalf("mover: %v", err)
	}
	if len(mov) != 2 {
		t.Fatalf("movimientos = %+v", mov)
	}
	if mov[0] != (Movimiento{De: filepath.Join(raiz, "x"), A: filepath.Join(destino, "x")}) {
		t.Fatalf("primer movimiento = %+v", mov[0])
	}
	if leer(t, filepath.Join(destino, "x", "f.txt")) != "contenido x" {
		t.Fatal("no llegó el contenido de x")
	}
	if leer(t, filepath.Join(destino, "y", "sub", "g.txt")) != "contenido y" {
		t.Fatal("no llegó el contenido de y")
	}
	if esCarpeta(filepath.Join(raiz, "x")) || esCarpeta(filepath.Join(raiz, "y")) {
		t.Fatal("quedó alguna carpeta en el origen")
	}
}

// Criterio 9: copia+verificación+borrado directa, y con verificación forzada a
// fallo (origen intacto, destino limpio).
func TestMoverCopiando(t *testing.T) {
	base := t.TempDir()
	origen := filepath.Join(base, "origen")
	escribir(t, filepath.Join(origen, "a.txt"), "aaa")
	escribir(t, filepath.Join(origen, "sub", "b.txt"), "bbbbbb")
	destino := filepath.Join(base, "destino")

	if err := moverCopiando(origen, destino); err != nil {
		t.Fatalf("moverCopiando: %v", err)
	}
	if leer(t, filepath.Join(destino, "a.txt")) != "aaa" || leer(t, filepath.Join(destino, "sub", "b.txt")) != "bbbbbb" {
		t.Fatal("el contenido copiado no coincide")
	}
	if existe(origen) {
		t.Fatal("el origen no se borró")
	}

	origen2 := filepath.Join(base, "origen2")
	escribir(t, filepath.Join(origen2, "a.txt"), "x")
	destino2 := filepath.Join(base, "destino2")
	original := verificarTamano
	verificarTamano = func(_, _ string) error { return errors.New("tamaño distinto") }
	defer func() { verificarTamano = original }()

	if err := moverCopiando(origen2, destino2); err == nil {
		t.Fatal("moverCopiando debía fallar con la verificación rota")
	}
	if !esCarpeta(origen2) || leer(t, filepath.Join(origen2, "a.txt")) != "x" {
		t.Fatal("el origen no quedó intacto")
	}
	if existe(destino2) {
		t.Fatal("el destino a medias no se limpió")
	}
}

// Criterio 10: crear carpeta choca sin distinguir mayúsculas; nueva, se crea.
func TestCrearCarpeta(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	if err := os.Mkdir(filepath.Join(raiz, "Album"), 0o755); err != nil {
		t.Fatalf("mkdir Album: %v", err)
	}
	exigirFallo(t, soloErr(g.CrearCarpeta(raiz, "album")), 409)

	nueva, err := g.CrearCarpeta(raiz, "Nueva")
	if err != nil {
		t.Fatalf("crear: %v", err)
	}
	if nueva != filepath.Join(raiz, "Nueva") || !esCarpeta(nueva) {
		t.Fatalf("la carpeta nueva no está: %q", nueva)
	}
}

// Criterio 11: una ruta que es fichero aborta el borrado de carpetas.
func TestBorrarCarpetas(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "fichero.txt"), "x")
	if err := os.Mkdir(filepath.Join(raiz, "carpeta"), 0o755); err != nil {
		t.Fatalf("mkdir carpeta: %v", err)
	}
	exigirFallo(t, soloErr(g.BorrarCarpetas([]string{filepath.Join(raiz, "carpeta"), filepath.Join(raiz, "fichero.txt")})), 400)
	if !esCarpeta(filepath.Join(raiz, "carpeta")) {
		t.Fatal("la carpeta se borró pese al 400")
	}

	n, err := g.BorrarCarpetas([]string{filepath.Join(raiz, "carpeta")})
	if err != nil {
		t.Fatalf("borrar carpeta: %v", err)
	}
	if n != 1 || esCarpeta(filepath.Join(raiz, "carpeta")) {
		t.Fatalf("borradas = %d", n)
	}
}

// Criterio 12: los ficheros ausentes no cuentan ni fallan.
func TestBorrarFicheros(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "uno.txt"), "x")
	n, err := g.BorrarFicheros([]string{filepath.Join(raiz, "uno.txt"), filepath.Join(raiz, "ausente.txt")})
	if err != nil {
		t.Fatalf("borrar ficheros: %v", err)
	}
	if n != 1 || existe(filepath.Join(raiz, "uno.txt")) {
		t.Fatalf("borrados = %d", n)
	}

	if err := os.Mkdir(filepath.Join(raiz, "carpeta"), 0o755); err != nil {
		t.Fatalf("mkdir carpeta: %v", err)
	}
	exigirFallo(t, soloErr(g.BorrarFicheros([]string{filepath.Join(raiz, "carpeta")})), 400)
}

// Criterio 13: BorrarSiVacia borra la vacía y rechaza la que tiene algo.
func TestBorrarSiVacia(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	vacia := filepath.Join(raiz, "vacia")
	if err := os.Mkdir(vacia, 0o755); err != nil {
		t.Fatalf("mkdir vacia: %v", err)
	}
	if err := g.BorrarSiVacia(vacia); err != nil {
		t.Fatalf("borrar vacía: %v", err)
	}
	if existe(vacia) {
		t.Fatal("la carpeta vacía no se borró")
	}

	llena := filepath.Join(raiz, "llena")
	escribir(t, filepath.Join(llena, "f.txt"), "x")
	if msg := exigirFallo(t, g.BorrarSiVacia(llena), 409); msg != mensajeNoVacia {
		t.Fatalf("mensaje = %q", msg)
	}
	if !esCarpeta(llena) {
		t.Fatal("la carpeta llena se borró")
	}

	if err := g.BorrarSiVacia(filepath.Join(raiz, "ausente")); err != nil {
		t.Fatalf("ausente debía dar nil: %v", err)
	}
}

// Lista vacía y destino inexistente se rechazan antes de tocar nada.
func TestMoverListaVaciaYDestinoInexistente(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	if msg := exigirFallo(t, soloErr(g.Mover(nil, raiz)), 400); msg != mensajeNadaQueMover {
		t.Fatalf("mensaje lista vacía = %q", msg)
	}

	if err := os.Mkdir(filepath.Join(raiz, "x"), 0o755); err != nil {
		t.Fatalf("mkdir x: %v", err)
	}
	exigirFallo(t, soloErr(g.Mover([]string{filepath.Join(raiz, "x")}, filepath.Join(raiz, "nada"))), 404)
	if !esCarpeta(filepath.Join(raiz, "x")) {
		t.Fatal("x se movió con un destino inexistente")
	}
}

// Si falla la segunda, la primera vuelve a su sitio.
func TestMoverDeshaceSiFallaLaSegunda(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "x", "f.txt"), "x")
	escribir(t, filepath.Join(raiz, "y", "f.txt"), "y")
	if err := os.Mkdir(filepath.Join(raiz, "d"), 0o755); err != nil {
		t.Fatalf("mkdir d: %v", err)
	}

	original := renombrar
	llamadas := 0
	renombrar = func(viejo, nuevo string) error {
		llamadas++
		if llamadas == 2 {
			return errors.New("fallo simulado")
		}
		return original(viejo, nuevo)
	}
	defer func() { renombrar = original }()

	exigirFallo(t, soloErr(g.Mover([]string{filepath.Join(raiz, "x"), filepath.Join(raiz, "y")}, filepath.Join(raiz, "d"))), 500)
	if !esCarpeta(filepath.Join(raiz, "x")) || !esCarpeta(filepath.Join(raiz, "y")) {
		t.Fatal("el rollback no devolvió las carpetas a su sitio")
	}
	if existe(filepath.Join(raiz, "d", "x")) || existe(filepath.Join(raiz, "d", "y")) {
		t.Fatal("quedó algo en el destino tras el rollback")
	}
}

// BorrarSiVacia: una carpeta con un enlace (aunque sea roto) no está vacía.
func TestBorrarSiVaciaConEnlaces(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	conEnlace := filepath.Join(raiz, "conEnlace")
	if err := os.Mkdir(conEnlace, 0o755); err != nil {
		t.Fatalf("mkdir conEnlace: %v", err)
	}
	enlace := filepath.Join(conEnlace, "roto")
	if err := os.Symlink(filepath.Join(raiz, "noexiste"), enlace); err != nil {
		t.Skipf("sin enlaces simbólicos: %v", err)
	}
	if msg := exigirFallo(t, g.BorrarSiVacia(conEnlace), 409); msg != mensajeNoVacia {
		t.Fatalf("mensaje = %q", msg)
	}
	if err := os.Remove(enlace); err != nil {
		t.Fatalf("quitar enlace: %v", err)
	}
	if err := g.BorrarSiVacia(conEnlace); err != nil {
		t.Fatalf("tras quitar el enlace: %v", err)
	}
	if existe(conEnlace) {
		t.Fatal("la carpeta se quedó tras quitar el enlace")
	}
}

// El rollback de un movimiento entre volúmenes copia: no se queda en el rename
// que acaba de fallar con EXDEV.
func TestMoverRollbackEntreVolumenes(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "x", "f.txt"), "x")
	escribir(t, filepath.Join(raiz, "y", "f.txt"), "y")
	destino := filepath.Join(raiz, "d")
	if err := os.Mkdir(destino, 0o755); err != nil {
		t.Fatalf("mkdir d: %v", err)
	}

	original := renombrar
	llamadas := 0
	renombrar = func(viejo, nuevo string) error {
		llamadas++
		switch llamadas {
		case 1:
			return original(viejo, nuevo)
		case 2:
			return errors.New("fallo simulado")
		default:
			return &os.LinkError{Op: "rename", Old: viejo, New: nuevo, Err: syscall.EXDEV}
		}
	}
	defer func() { renombrar = original }()

	exigirFallo(t, soloErr(g.Mover([]string{filepath.Join(raiz, "x"), filepath.Join(raiz, "y")}, destino)), 500)
	if llamadas != 3 {
		t.Fatalf("el rollback no pasó por el rename con caída a copia: %d llamadas", llamadas)
	}
	if leer(t, filepath.Join(raiz, "x", "f.txt")) != "x" || existe(filepath.Join(destino, "x")) {
		t.Fatal("el rollback no devolvió la carpeta copiando")
	}
}

// Lo que no se puede devolver se dice en el error, y lo que haya aparecido en
// su sitio no se pisa.
func TestMoverAvisaDeLoNoDevuelto(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "x", "f.txt"), "x")
	escribir(t, filepath.Join(raiz, "y", "f.txt"), "y")
	destino := filepath.Join(raiz, "d")
	if err := os.Mkdir(destino, 0o755); err != nil {
		t.Fatalf("mkdir d: %v", err)
	}

	original := renombrar
	llamadas := 0
	renombrar = func(viejo, nuevo string) error {
		llamadas++
		if llamadas == 2 {
			escribir(t, filepath.Join(raiz, "x", "nuevo.txt"), "no pisar")
			return errors.New("fallo simulado")
		}
		return original(viejo, nuevo)
	}
	defer func() { renombrar = original }()

	err := soloErr(g.Mover([]string{filepath.Join(raiz, "x"), filepath.Join(raiz, "y")}, destino))
	exigirFallo(t, err, 500)
	if !strings.Contains(err.Error(), "No se pudieron devolver") || !strings.Contains(err.Error(), "x") {
		t.Fatalf("el error no avisa: %v", err)
	}
	if leer(t, filepath.Join(raiz, "x", "nuevo.txt")) != "no pisar" || leer(t, filepath.Join(destino, "x", "f.txt")) != "x" {
		t.Fatal("se pisó algo o se perdió lo movido")
	}
}

// Si la copia no llega al disco, el origen no se borra.
func TestMoverCopiandoSincronizaAntesDeBorrar(t *testing.T) {
	base := t.TempDir()
	origen := filepath.Join(base, "origen")
	escribir(t, filepath.Join(origen, "a.txt"), "aaa")
	destino := filepath.Join(base, "destino")

	original := sincronizarFichero
	sincronizarFichero = func(*os.File) error { return errors.New("disco lleno") }
	defer func() { sincronizarFichero = original }()

	if err := moverCopiando(origen, destino); err == nil {
		t.Fatal("moverCopiando debía fallar sin poder sincronizar")
	}
	if leer(t, filepath.Join(origen, "a.txt")) != "aaa" || existe(destino) {
		t.Fatal("el origen no quedó intacto o el destino a medias no se limpió")
	}
}

// RestaurarNombre admite un nombre que ComprobarNombre rechaza, pero sigue
// exigiendo un nombre dentro del padre y no pisa a un hermano.
func TestRestaurarNombre(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	escribir(t, filepath.Join(raiz, "x", "f.txt"), "x")
	escribir(t, filepath.Join(raiz, "ya", "f.txt"), "y")
	largo := strings.Repeat("n", 210)
	ruta := filepath.Join(raiz, "x")

	exigirFallo(t, soloErr(g.Renombrar(ruta, largo)), 400)
	for _, malo := range []string{"", ".", "..", "a/b", "../fuera"} {
		exigirFallo(t, soloErr(g.RestaurarNombre(ruta, malo)), 400)
	}
	exigirFallo(t, soloErr(g.RestaurarNombre(ruta, "ya")), 409)

	nueva, err := g.RestaurarNombre(ruta, largo)
	if err != nil {
		t.Fatalf("RestaurarNombre: %v", err)
	}
	if nueva != filepath.Join(raiz, largo) || leer(t, filepath.Join(nueva, "f.txt")) != "x" {
		t.Fatalf("quedó %s", nueva)
	}
}

// TestMoverCopiandoSoloDejaElDestinoEntero: la copia va a un temporal; si no se
// puede poner en su sitio, el destino y el origen quedan como estaban.
func TestMoverCopiandoSoloDejaElDestinoEntero(t *testing.T) {
	raiz := t.TempDir()
	origen, destino := filepath.Join(raiz, "A"), filepath.Join(raiz, "B")
	for _, f := range []string{filepath.Join(origen, "01.flac"), filepath.Join(destino, "otro.flac")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := moverCopiando(origen, destino); err == nil {
		t.Fatal("con el destino ocupado debía fallar")
	}
	if _, err := os.Stat(filepath.Join(destino, "01.flac")); err == nil {
		t.Error("la copia se mezcló con el destino")
	}
	if _, err := os.Stat(filepath.Join(origen, "01.flac")); err != nil {
		t.Errorf("el origen debe seguir entero: %v", err)
	}
	if _, err := os.Stat(filepath.Join(raiz, prefijoCopia+"B")); err == nil {
		t.Error("quedó el temporal")
	}
}

// TestMoverCopiandoDescartaUnCorteAnterior: lo que dejó un corte no se mezcla.
func TestMoverCopiandoDescartaUnCorteAnterior(t *testing.T) {
	raiz := t.TempDir()
	origen, destino := filepath.Join(raiz, "A"), filepath.Join(raiz, "B")
	resto := filepath.Join(raiz, prefijoCopia+"B", "resto.flac")
	for _, f := range []string{filepath.Join(origen, "01.flac"), resto} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := moverCopiando(origen, destino); err != nil {
		t.Fatalf("moverCopiando: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destino, "resto.flac")); err == nil {
		t.Error("el destino trae restos de un corte anterior")
	}
	if _, err := os.Stat(filepath.Join(destino, "01.flac")); err != nil {
		t.Errorf("falta la copia: %v", err)
	}
	if _, err := os.Stat(origen); err == nil {
		t.Error("el origen debía borrarse")
	}
}
