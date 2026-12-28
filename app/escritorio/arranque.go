// Arranque del escritorio de lauds: lee la configuración, abre el
// registro, arranca el espejo local y abre la ventana en la dirección que
// devuelve el espejo. Si el espejo no puede escuchar en ningún puerto, la
// ventana enseña la página de caída con el motivo.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"lauds/escritorio/espejo"
)

const (
	carpetaAnterior             = "horae"
	carpetaDatos                = "datos"
	nombreFicheroConfig         = "lauds.ini"
	nombreFicheroConfigAnterior = "horae.ini"
	nombreFicheroEstado         = "lauds-estado.ini"
	nombreFicheroEstadoAnterior = "horae-estado.ini"
	ficheroRegistro             = "registro.txt"
	topeRegistroBytes           = 5 << 20
	argumentoMinimizado         = "--minimizado"
)

// espejoAbierto es lo que el arranque necesita del espejo local; en las pruebas
// se sustituye por un espejo falso.
type espejoAbierto interface {
	Start(context.Context) (string, error)
	Close() error
}

// arranqueVentana son los datos con los que se abre la ventana tras arrancar el
// espejo.
type arranqueVentana struct {
	Destino     string
	Motivo      string
	Guardado    EstadoVentana
	HayGuardado bool
	Minimizada  bool
}

type abrirVentanaFuncion func(Configuracion, arranqueVentana) (EstadoVentana, bool, error)

// Se sustituyen en las pruebas. ventana.go (Windows) pone abrirVentana al
// archivo real en su init.
var (
	nuevoEspejo                      = func(opts espejo.Options) (espejoAbierto, error) { return espejo.New(opts) }
	abrirVentana abrirVentanaFuncion = func(Configuracion, arranqueVentana) (EstadoVentana, bool, error) {
		return EstadoVentana{}, false, fmt.Errorf("la ventana no está disponible en esta plataforma")
	}
	avisarEstado         = func(err error) { fmt.Fprintln(os.Stderr, err) }
	estadoVentanaActual  = func() (EstadoVentana, bool) { return EstadoVentana{}, false }
	guardarEstadoVentana func()
	alTerminarSesion     func()
)

// rutasDatos son las carpetas y el registro que cuelgan de
// <carpetaExe>/datos.
type rutasDatos struct {
	Base     string
	Espejo   string
	WebView2 string
	Registro string
}

// calcularRutas cuelga todo de <carpetaExe>/datos y crea la carpeta base.
// Si no se puede crear no hay alternativa: lauds tiene que estar en una
// carpeta con permiso de escritura.
func calcularRutas(carpetaExe string) (rutasDatos, error) {
	base := filepath.Join(carpetaExe, carpetaDatos)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return rutasDatos{}, fmt.Errorf("no se pudo crear la carpeta de datos «%s»: %w; lauds tiene que estar en una carpeta con permiso de escritura (no en «Archivos de programa»)", base, err)
	}
	return rutasDatos{
		Base:     base,
		Espejo:   filepath.Join(base, "espejo"),
		WebView2: filepath.Join(base, "webview2"),
		Registro: filepath.Join(base, ficheroRegistro),
	}, nil
}

// pideMinimizado dice si los argumentos traen el argumento de arranque
// minimizado.
func pideMinimizado(args []string) bool {
	for _, a := range args {
		if a == argumentoMinimizado {
			return true
		}
	}
	return false
}

// abrirRegistro abre registro.txt en modo añadir. Si supera el tope, lo gira a
// registro.txt.1 sustituyendo el anterior para que el registro no crezca sin
// fin.
func abrirRegistro(ruta string) (io.WriteCloser, error) {
	if info, err := os.Stat(ruta); err == nil && info.Size() > topeRegistroBytes {
		rotado := ruta + ".1"
		if err := os.Remove(rotado); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no se pudo sustituir el registro viejo «%s»: %w", rotado, err)
		}
		if err := os.Rename(ruta, rotado); err != nil {
			return nil, fmt.Errorf("no se pudo rotar el registro «%s»: %w", ruta, err)
		}
	}
	registro, err := os.OpenFile(ruta, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir el registro «%s»: %w", ruta, err)
	}
	return registro, nil
}

// leerEstadoOAvisar lee la geometría guardada. Es un dato prescindible: si el
// fichero no se entiende, avisa de qué pasa y sigue sin estado en vez de impedir
// que lauds arranque; al cerrar se vuelve a escribir bien.
func leerEstadoOAvisar(ruta string) (EstadoVentana, bool) {
	estado, hay, err := LeerEstado(ruta)
	if err != nil {
		avisarEstado(err)
		return EstadoVentana{}, false
	}
	return estado, hay
}

// arrancarAplicacion encadena la configuración, el registro, el espejo y la
// ventana, en ese orden. Devuelve el primer fallo antes de abrir. Al terminar
// la ventana guarda la geometría muestreada y cierra el espejo.
func arrancarAplicacion(carpetaExe string, args []string) error {
	if err := migrarInstalacionAnterior(carpetaExe); err != nil {
		return err
	}
	if err := migrarConfigJuntoAlExe(carpetaExe); err != nil {
		return err
	}
	cfg, err := Leer(filepath.Join(carpetaExe, nombreFicheroConfig))
	if err != nil {
		return err
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		if err := migrarDatosUsuario(filepath.Join(local, carpetaAnterior), filepath.Join(carpetaExe, carpetaDatos)); err != nil {
			return err
		}
	}
	rutas, err := calcularRutas(carpetaExe)
	if err != nil {
		return err
	}
	cfg.DatosWebView = rutas.WebView2

	registro, err := abrirRegistro(rutas.Registro)
	if err != nil {
		return err
	}
	defer func() {
		if err := registro.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "lauds: no se pudo cerrar el registro: %v\n", err)
		}
	}()
	anterior := log.Writer()
	log.SetOutput(registro)
	log.SetFlags(log.LstdFlags)
	defer log.SetOutput(anterior)
	logger := log.New(registro, "", log.LstdFlags)

	opciones := espejo.Options{
		NASURL:  cfg.NAS,
		DataDir: rutas.Espejo,
		Listen:  fmt.Sprintf("127.0.0.1:%d", cfg.Puerto),
		Logger:  logger,
	}
	espejoLocal, err := nuevoEspejo(opciones)
	if err != nil {
		return err
	}
	direccion, errArranque := espejoLocal.Start(context.Background())
	motivo := ""
	if errArranque != nil {
		motivo = errArranque.Error()
		if err := espejoLocal.Close(); err != nil {
			logger.Printf("no se pudo cerrar el espejo tras el fallo de arranque: %v", err)
		}
	} else {
		defer func() {
			if err := espejoLocal.Close(); err != nil {
				logger.Printf("no se pudo cerrar el espejo al salir: %v", err)
			}
		}()
	}

	if err := migrarEstadoJuntoAlExe(carpetaExe); err != nil {
		avisarEstado(err)
	}
	rutaEstado := filepath.Join(carpetaExe, nombreFicheroEstado)
	guardarEstadoVentana = func() {
		estado, hay := estadoVentanaActual()
		if !hay {
			return
		}
		if err := EscribirEstado(rutaEstado, estado); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	alTerminarSesion = func() {
		guardarEstadoVentana()
		if err := espejoLocal.Close(); err != nil {
			logger.Printf("no se pudo cerrar el espejo al terminar la sesión: %v", err)
		}
	}
	guardado, hayGuardado := leerEstadoOAvisar(rutaEstado)
	estado, hayEstado, err := abrirVentana(cfg, arranqueVentana{
		Destino:     direccion,
		Motivo:      motivo,
		Guardado:    guardado,
		HayGuardado: hayGuardado,
		Minimizada:  pideMinimizado(args),
	})
	if err != nil {
		return err
	}
	if hayEstado {
		if err := EscribirEstado(rutaEstado, estado); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	return nil
}
