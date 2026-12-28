// Pruebas de arranque.go con un espejo falso y la ventana sustituida por una
// función. No tocan la red ni abren ventanas.
package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/escritorio/espejo"
)

type espejoFalso struct {
	opts      espejo.Options
	direccion string
	fallo     error
	errCierre error
	arrancado bool
	cerrado   bool
}

func (f *espejoFalso) Start(context.Context) (string, error) {
	f.arrancado = true
	return f.direccion, f.fallo
}

func (f *espejoFalso) Close() error {
	f.cerrado = true
	return f.errCierre
}

type ventanaLlamada struct {
	cfg         Configuracion
	arranque    arranqueVentana
	estado      EstadoVentana
	hayEstado   bool
	err         error
	seLlamo     bool
	ultimoError error
}

func prepararArranque(t *testing.T) (string, *espejoFalso, *ventanaLlamada, *[]error) {
	t.Helper()
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	configUsuario := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configUsuario)
	t.Setenv("AppData", configUsuario)
	carpetaExe := t.TempDir()

	falso := &espejoFalso{direccion: "http://127.0.0.1:43210"}
	llamada := &ventanaLlamada{}
	avisos := &[]error{}

	anteriorNuevo := nuevoEspejo
	anteriorAbrir := abrirVentana
	anteriorAvisar := avisarEstado
	t.Cleanup(func() {
		nuevoEspejo = anteriorNuevo
		abrirVentana = anteriorAbrir
		avisarEstado = anteriorAvisar
	})

	nuevoEspejo = func(opts espejo.Options) (espejoAbierto, error) {
		falso.opts = opts
		return falso, nil
	}
	abrirVentana = func(cfg Configuracion, p arranqueVentana) (EstadoVentana, bool, error) {
		llamada.seLlamo = true
		llamada.cfg = cfg
		llamada.arranque = p
		return llamada.estado, llamada.hayEstado, llamada.err
	}
	avisarEstado = func(err error) { *avisos = append(*avisos, err) }
	return carpetaExe, falso, llamada, avisos
}

func TestArrancarPasaLaDireccionDelEspejoALaVentana(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	llamada.estado = EstadoVentana{Ancho: 1000, Alto: 700, X: 12, Y: 34}
	llamada.hayEstado = true

	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if !falso.arrancado {
		t.Error("el espejo debería haberse arrancado")
	}
	if !falso.cerrado {
		t.Error("el espejo debería cerrarse al salir de la ventana")
	}
	if !llamada.seLlamo {
		t.Fatal("debería haberse abierto la ventana")
	}
	if llamada.arranque.Destino != "http://127.0.0.1:43210" {
		t.Errorf("la ventana debería recibir la dirección devuelta por Start y recibió %q", llamada.arranque.Destino)
	}
	if llamada.arranque.Motivo != "" {
		t.Errorf("sin fallo del espejo no debería haber motivo y llegó %q", llamada.arranque.Motivo)
	}

	if falso.opts.NASURL != PorDefecto().NAS {
		t.Errorf("NASURL: se esperaba %q y llegó %q", PorDefecto().NAS, falso.opts.NASURL)
	}
	if falso.opts.Listen != "127.0.0.1:32519" {
		t.Errorf("Listen: se esperaba 127.0.0.1:32519 y llegó %q", falso.opts.Listen)
	}
	esperadoEspejo := filepath.Join(carpetaExe, "datos", "espejo")
	if falso.opts.DataDir != esperadoEspejo {
		t.Errorf("DataDir: se esperaba %q y llegó %q", esperadoEspejo, falso.opts.DataDir)
	}
	if llamada.cfg.Ancho != 1440 || llamada.cfg.Alto != 900 || llamada.cfg.Puerto != 32519 {
		t.Errorf("configuración inesperada en la ventana: %+v", llamada.cfg)
	}
	esperadoWebView := filepath.Join(carpetaExe, "datos", "webview2")
	if llamada.cfg.DatosWebView != esperadoWebView {
		t.Errorf("DatosWebView: se esperaba %q y llegó %q", esperadoWebView, llamada.cfg.DatosWebView)
	}

	leido, hay, err := LeerEstado(filepath.Join(carpetaExe, nombreFicheroEstado))
	if err != nil || !hay {
		t.Fatalf("debería haberse guardado el estado: hay=%v err=%v", hay, err)
	}
	if leido != llamada.estado {
		t.Errorf("estado guardado %+v, se esperaba %+v", leido, llamada.estado)
	}
	if _, err := os.Stat(filepath.Join(carpetaExe, "datos", "registro.txt")); err != nil {
		t.Errorf("debería existir el registro: %v", err)
	}
}

func TestArrancarLeeElIniYSusArgumentos(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	contenido := "nas = https://otro.example:9443\nancho = 1200\nalto = 800\npuerto = 33000\n"
	if err := os.WriteFile(filepath.Join(carpetaExe, nombreFicheroConfig), []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := arrancarAplicacion(carpetaExe, []string{"--minimizado"}); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if falso.opts.NASURL != "https://otro.example:9443" || falso.opts.Listen != "127.0.0.1:33000" {
		t.Errorf("opciones del espejo inesperadas: %+v", falso.opts)
	}
	if llamada.cfg.Ancho != 1200 || llamada.cfg.Alto != 800 || llamada.cfg.Puerto != 33000 {
		t.Errorf("configuración inesperada: %+v", llamada.cfg)
	}
	if !llamada.arranque.Minimizada {
		t.Error("--minimizado debería llegar a la ventana")
	}
}

func TestArrancarSinEspejoAbreLaPaginaConElMotivo(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	falso.direccion = ""
	falso.fallo = context.DeadlineExceeded

	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if !llamada.seLlamo {
		t.Fatal("debería abrirse la ventana aunque el espejo no arranque")
	}
	if llamada.arranque.Destino != "" {
		t.Errorf("sin espejo no debería haber destino y llegó %q", llamada.arranque.Destino)
	}
	if !strings.Contains(llamada.arranque.Motivo, context.DeadlineExceeded.Error()) {
		t.Errorf("el motivo debería llevar el fallo del espejo y fue %q", llamada.arranque.Motivo)
	}
	if !falso.cerrado {
		t.Error("el espejo debería cerrarse tras el fallo de arranque")
	}
}

func TestArrancarConfigMalaNoAbreNada(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	if err := os.WriteFile(filepath.Join(carpetaExe, nombreFicheroConfig), []byte("color = rojo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := arrancarAplicacion(carpetaExe, nil)
	if err == nil {
		t.Fatal("una configuración mala debería devolver error")
	}
	if !strings.Contains(err.Error(), "línea 1") {
		t.Errorf("el error debería llevar la línea y fue: %v", err)
	}
	if falso.arrancado || llamada.seLlamo {
		t.Error("con la configuración mala no debería arrancarse el espejo ni abrir la ventana")
	}
}

func TestArrancarEstadoRotoAvisaYSigue(t *testing.T) {
	carpetaExe, _, llamada, avisos := prepararArranque(t)
	if err := os.WriteFile(filepath.Join(carpetaExe, nombreFicheroEstado), []byte("no es estado\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if len(*avisos) != 1 {
		t.Fatalf("debería avisarse una vez del estado roto y hubo %d avisos", len(*avisos))
	}
	if llamada.arranque.HayGuardado {
		t.Error("un estado roto no debería llegar como guardado")
	}
	if !llamada.seLlamo {
		t.Error("un estado roto no debería impedir abrir la ventana")
	}
}

func TestCalcularRutasDatos(t *testing.T) {
	carpetaExe := t.TempDir()
	rutas, err := calcularRutas(carpetaExe)
	if err != nil {
		t.Fatalf("no se esperaba error: %v", err)
	}
	base := filepath.Join(carpetaExe, "datos")
	if rutas.Base != base {
		t.Errorf("Base: se esperaba %q y llegó %q", base, rutas.Base)
	}
	if rutas.Espejo != filepath.Join(base, "espejo") {
		t.Errorf("Espejo: se esperaba %q y llegó %q", filepath.Join(base, "espejo"), rutas.Espejo)
	}
	if rutas.WebView2 != filepath.Join(base, "webview2") {
		t.Errorf("WebView2: se esperaba %q y llegó %q", filepath.Join(base, "webview2"), rutas.WebView2)
	}
	if rutas.Registro != filepath.Join(base, "registro.txt") {
		t.Errorf("Registro: se esperaba %q y llegó %q", filepath.Join(base, "registro.txt"), rutas.Registro)
	}
	if info, err := os.Stat(base); err != nil || !info.IsDir() {
		t.Errorf("calcularRutas debería crear la carpeta base: info=%v err=%v", info, err)
	}
}

func TestCalcularRutasErrorSiDatosOcupadoPorUnFichero(t *testing.T) {
	carpetaExe := t.TempDir()
	base := filepath.Join(carpetaExe, "datos")
	escribirFicheroPrueba(t, base, "no soy una carpeta")

	rutas, err := calcularRutas(carpetaExe)
	if err == nil {
		t.Fatal("si «datos» es un fichero debería devolver error")
	}
	if rutas != (rutasDatos{}) {
		t.Errorf("con error no debería devolver rutas y devolvió %+v", rutas)
	}
	if !strings.Contains(err.Error(), base) {
		t.Errorf("el error debería nombrar la carpeta %q y fue: %v", base, err)
	}
	if !strings.Contains(err.Error(), "permiso de escritura") {
		t.Errorf("el error debería explicar que hace falta permiso de escritura y fue: %v", err)
	}
}

func TestAbrirRegistroRotaSiPasaDelTope(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, ficheroRegistro)
	viejo := make([]byte, topeRegistroBytes+1)
	if err := os.WriteFile(ruta, viejo, 0o600); err != nil {
		t.Fatal(err)
	}
	registro, err := abrirRegistro(ruta)
	if err != nil {
		t.Fatalf("abrirRegistro no debería fallar y falló: %v", err)
	}
	if _, err := registro.Write([]byte("nueva línea\n")); err != nil {
		t.Fatalf("escribiendo el registro: %v", err)
	}
	if err := registro.Close(); err != nil {
		t.Fatalf("cerrando el registro: %v", err)
	}
	if _, err := os.Stat(ruta + ".1"); err != nil {
		t.Errorf("debería existir la copia rotada %s.1: %v", ruta, err)
	}
	informacion, err := os.Stat(ruta)
	if err != nil {
		t.Fatalf("debería existir el registro nuevo: %v", err)
	}
	if informacion.Size() != int64(len("nueva línea\n")) {
		t.Errorf("el registro nuevo debería tener %d bytes y tiene %d", len("nueva línea\n"), informacion.Size())
	}
}

func TestArrancarRegistraElFalloAlCerrarElEspejo(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	falso.errCierre = context.Canceled

	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if !llamada.seLlamo {
		t.Fatal("debería haberse abierto la ventana")
	}
	registro, err := os.ReadFile(filepath.Join(carpetaExe, "datos", "registro.txt"))
	if err != nil {
		t.Fatalf("no se pudo leer el registro: %v", err)
	}
	if !strings.Contains(string(registro), "no se pudo cerrar el espejo") {
		t.Errorf("el fallo de Close debería quedar en el registro y fue: %q", registro)
	}
}

func TestPideMinimizado(t *testing.T) {
	if !pideMinimizado([]string{"--otra", argumentoMinimizado}) {
		t.Error("debería detectar --minimizado")
	}
	if pideMinimizado(nil) || pideMinimizado([]string{"--minimizado2"}) {
		t.Error("no debería detectar minimizado sin el argumento exacto")
	}
}

func TestArrancarUsaConfigViejaJuntoAlExe(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	contenido := "nas = https://viejo.example:9443\nancho = 1100\nalto = 750\npuerto = 34000\n"
	if err := os.WriteFile(filepath.Join(carpetaExe, nombreFicheroConfigAnterior), []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if falso.opts.NASURL != "https://viejo.example:9443" || falso.opts.Listen != "127.0.0.1:34000" {
		t.Errorf("opciones del espejo con el ini viejo: %+v", falso.opts)
	}
	if llamada.cfg.Ancho != 1100 || llamada.cfg.Alto != 750 {
		t.Errorf("configuración con el ini viejo: %+v", llamada.cfg)
	}
	datos, err := os.ReadFile(filepath.Join(carpetaExe, nombreFicheroConfig))
	if err != nil {
		t.Fatalf("lauds.ini debería haberse copiado del ini viejo: %v", err)
	}
	if string(datos) != contenido {
		t.Errorf("lauds.ini migrado %q, se esperaba %q", datos, contenido)
	}
}

func TestArrancarMigraDatosDeLocalAppDataALaCarpetaDelExe(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	local := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("AppData")
	vieja := filepath.Join(local, carpetaAnterior)
	escribirFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca"), "espejo viejo")
	escribirFicheroPrueba(t, filepath.Join(vieja, "webview2", "perfil"), "webview viejo")

	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("arrancarAplicacion: %v", err)
	}
	esperadoEspejo := filepath.Join(carpetaExe, "datos", "espejo")
	if falso.opts.DataDir != esperadoEspejo {
		t.Errorf("DataDir: se esperaba %q y llegó %q", esperadoEspejo, falso.opts.DataDir)
	}
	esperadoWebView := filepath.Join(carpetaExe, "datos", "webview2")
	if llamada.cfg.DatosWebView != esperadoWebView {
		t.Errorf("DatosWebView: se esperaba %q y llegó %q", esperadoWebView, llamada.cfg.DatosWebView)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(esperadoEspejo, "marca")); obtenido != "espejo viejo" {
		t.Errorf("el espejo viejo debería estar en %s y quedó %q", esperadoEspejo, obtenido)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(esperadoWebView, "perfil")); obtenido != "webview viejo" {
		t.Errorf("webview2 viejo debería estar en %s y quedó %q", esperadoWebView, obtenido)
	}
	if _, err := os.Stat(vieja); !os.IsNotExist(err) {
		t.Errorf("la carpeta vieja de LOCALAPPDATA debería desaparecer (err=%v)", err)
	}
	if entradas, err := os.ReadDir(local); err != nil {
		t.Fatalf("no se pudo leer LOCALAPPDATA: %v", err)
	} else if len(entradas) != 0 {
		t.Errorf("no debería crearse nada en LOCALAPPDATA y hay %v", entradas)
	}
	if entradas, err := os.ReadDir(appData); err != nil {
		t.Fatalf("no se pudo leer AppData: %v", err)
	} else if len(entradas) != 0 {
		t.Errorf("no debería crearse nada en AppData y hay %v", entradas)
	}
}

func TestArrancarNoArrancaSiFallaLaMigracionDeDatos(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	local := os.Getenv("LOCALAPPDATA")
	escribirFicheroPrueba(t, filepath.Join(local, carpetaAnterior, "espejo", "marca"), "contenido")

	anteriorRenombrar := renombrarCarpeta
	anteriorEsperar := esperarReintento
	anteriorVolumen := mismoVolumen
	t.Cleanup(func() {
		renombrarCarpeta = anteriorRenombrar
		esperarReintento = anteriorEsperar
		mismoVolumen = anteriorVolumen
	})
	mismoVolumen = func(string, string) bool { return true }
	esperarReintento = func(time.Duration) {}
	renombrarCarpeta = func(string, string) error { return errors.New("ocupado") }

	err := arrancarAplicacion(carpetaExe, nil)
	if err == nil {
		t.Fatal("si la migración falla no debería arrancar")
	}
	if falso.arrancado || llamada.seLlamo {
		t.Error("con la migración fallada no debería arrancarse el espejo ni abrirse la ventana")
	}
}

func TestAlTerminarSesionGuardaEstadoYCierraEspejo(t *testing.T) {
	carpetaExe, falso, llamada, _ := prepararArranque(t)
	llamada.hayEstado = false
	anteriorEstado := estadoVentanaActual
	anteriorGuardar := guardarEstadoVentana
	anteriorTerminar := alTerminarSesion
	t.Cleanup(func() {
		estadoVentanaActual = anteriorEstado
		guardarEstadoVentana = anteriorGuardar
		alTerminarSesion = anteriorTerminar
	})
	if err := arrancarAplicacion(carpetaExe, nil); err != nil {
		t.Fatalf("arrancarAplicacion: %v", err)
	}
	if alTerminarSesion == nil {
		t.Fatal("arrancarAplicacion debe instalar alTerminarSesion")
	}
	falso.cerrado = false
	deseado := EstadoVentana{Ancho: 1234, Alto: 777, X: 5, Y: 6, Maximizada: true}
	estadoVentanaActual = func() (EstadoVentana, bool) { return deseado, true }

	alTerminarSesion()
	if !falso.cerrado {
		t.Error("al terminar la sesión debe cerrarse el espejo")
	}
	leido, hay, err := LeerEstado(filepath.Join(carpetaExe, nombreFicheroEstado))
	if err != nil || !hay {
		t.Fatalf("al terminar la sesión debe guardarse el estado: hay=%v err=%v", hay, err)
	}
	if leido != deseado {
		t.Errorf("estado guardado %+v, se esperaba %+v", leido, deseado)
	}
}
