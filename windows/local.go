// Arranque local del .exe: sin «url» en lauds.ini, la carcasa extrae la web que
// lleva dentro, abre su registro, levanta el servidor en este proceso y navega
// contra él. Así el ejecutable público funciona sin NAS ni otro servidor.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"lauds/publica"
	"lauds/servidor"
)

// Valores del arranque local. El puerto es distinto del 32500 del servidor
// Linux para que el .exe público no choque con un servidor ya instalado.
const (
	puertoLocalPorDefecto = 32517
	carpetaAplicacion     = "lauds"
	prefijoPublica        = "public-"
	marcaCompleta         = ".completa"
	ficheroRegistro       = "lauds.log"
	topeRegistroBytes     = 5 << 20
)

// rutasLocales son las dos carpetas del arranque local: la base y la de datos
// que el servidor usa para el índice y la configuración.
type rutasLocales struct {
	Base  string
	Datos string
}

// calcularRutasLocales cuelga todo de %LOCALAPPDATA%\lauds y crea las dos
// carpetas. Sin LOCALAPPDATA no hay sitio donde guardar nada, así que es un
// error y no una carpeta inventada.
func calcularRutasLocales(getenv func(string) string) (rutasLocales, error) {
	local := getenv("LOCALAPPDATA")
	if local == "" {
		return rutasLocales{}, fmt.Errorf("No se encuentra la carpeta de datos del usuario (LOCALAPPDATA). lauds no puede guardar nada sin ella")
	}
	base := filepath.Join(local, carpetaAplicacion)
	datos := filepath.Join(base, "data")
	for _, carpeta := range []string{base, datos} {
		if err := os.MkdirAll(carpeta, 0o755); err != nil {
			return rutasLocales{}, fmt.Errorf("No se pudo preparar la carpeta %s: %v", carpeta, err)
		}
	}
	return rutasLocales{Base: base, Datos: datos}, nil
}

// extraerPublica deja la web incrustada en <base>\public-<hash> y devuelve esa
// carpeta. El hash incluye rutas y contenido, así que una versión nueva del
// .exe estrena carpeta en vez de mezclarse con la anterior. La marca .completa
// distingue una extracción terminada de una a medias.
func extraerPublica(ficheros fs.FS, base string) (string, error) {
	hash, err := hashPublica(ficheros)
	if err != nil {
		return "", errorInterfaz(base, err)
	}
	destino := filepath.Join(base, prefijoPublica+hash)
	if _, err := os.Stat(filepath.Join(destino, marcaCompleta)); err == nil {
		// Aunque no haya que extraer, el arranque limpia las versiones viejas:
		// es el camino normal del segundo arranque en adelante.
		borrarPublicasViejas(base, destino)
		return destino, nil
	}

	temporal := destino + ".tmp"
	if err := os.RemoveAll(temporal); err != nil {
		return "", errorInterfaz(base, err)
	}
	if err := extraerEn(ficheros, temporal); err != nil {
		return "", errorInterfaz(base, err)
	}
	if err := os.WriteFile(filepath.Join(temporal, marcaCompleta), nil, 0o644); err != nil {
		return "", errorInterfaz(base, err)
	}
	// Un destino sin .completa es una extracción a medias: se borra para que el
	// renombrado no choque con él en Windows.
	if err := os.RemoveAll(destino); err != nil {
		return "", errorInterfaz(base, err)
	}
	if err := os.Rename(temporal, destino); err != nil {
		return "", errorInterfaz(base, err)
	}
	borrarPublicasViejas(base, destino)
	return destino, nil
}

// hashPublica recorre la web en el orden de fs.WalkDir y hashea cada ruta y su
// contenido. Se queda con los 16 primeros hex: basta para distinguir versiones
// y el nombre de la carpeta no se hace eterno.
func hashPublica(ficheros fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(ficheros, ".", func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if _, err := io.WriteString(h, ruta); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		datos, err := fs.ReadFile(ficheros, ruta)
		if err != nil {
			return err
		}
		_, err = h.Write(datos)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// extraerEn vuelca el árbol en la carpeta indicada, creando las subcarpetas.
func extraerEn(ficheros fs.FS, destino string) error {
	return fs.WalkDir(ficheros, ".", func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		objetivo := filepath.Join(destino, filepath.FromSlash(ruta))
		if d.IsDir() {
			return os.MkdirAll(objetivo, 0o755)
		}
		datos, err := fs.ReadFile(ficheros, ruta)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(objetivo), 0o755); err != nil {
			return err
		}
		return os.WriteFile(objetivo, datos, 0o644)
	})
}

// borrarPublicasViejas quita las demás carpetas public-* de base. Un borrado
// que falla se registra y no impide arrancar; nunca se sale de base porque los
// nombres salen de su propio listado.
func borrarPublicasViejas(base, conservar string) {
	entradas, err := os.ReadDir(base)
	if err != nil {
		log.Printf("no se pudo revisar la carpeta de la interfaz «%s»: %v", base, err)
		return
	}
	for _, entrada := range entradas {
		if !strings.HasPrefix(entrada.Name(), prefijoPublica) {
			continue
		}
		ruta := filepath.Join(base, entrada.Name())
		if ruta == conservar {
			continue
		}
		if err := os.RemoveAll(ruta); err != nil {
			log.Printf("no se pudo borrar la carpeta vieja «%s»: %v", ruta, err)
		}
	}
}

// errorInterfaz envuelve los fallos de extracción con el texto que ve el
// usuario, que no puede hacer nada más que mirar el disco.
func errorInterfaz(base string, err error) error {
	return fmt.Errorf("No se pudo preparar la interfaz en %s: %v. Comprueba que hay espacio en el disco", base, err)
}

// abrirRegistro abre lauds.log en modo añadir. Si supera el tope, lo gira a
// lauds.log.1 sustituyendo el anterior para que el registro no crezca sin fin.
func abrirRegistro(carpeta string) (io.WriteCloser, error) {
	ruta := filepath.Join(carpeta, ficheroRegistro)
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

// arrancarLocal prepara las rutas, el registro, la web extraída y el servidor,
// en ese orden. Si algo falla, cierra lo que ya estaba abierto; si todo va
// bien, devuelve la URL con secreto y la función que para el servidor y el
// registro al cerrar la ventana.
func arrancarLocal(cfg Configuracion) (string, func(), error) {
	rutas, err := calcularRutasLocales(os.Getenv)
	if err != nil {
		return "", nil, err
	}
	registro, err := abrirRegistro(rutas.Base)
	if err != nil {
		return "", nil, err
	}
	log.SetOutput(registro)
	log.SetFlags(log.LstdFlags)

	web, err := fs.Sub(publica.Ficheros, "public")
	if err != nil {
		registro.Close()
		log.SetOutput(os.Stderr)
		return "", nil, errorInterfaz(rutas.Base, err)
	}
	carpetaPublica, err := extraerPublica(web, rutas.Base)
	if err != nil {
		registro.Close()
		log.SetOutput(os.Stderr)
		return "", nil, err
	}
	local, err := servidor.ArrancarLocal(context.Background(), servidor.OpcionesLocal{
		Puerto:         cfg.Puerto,
		CarpetaDatos:   rutas.Datos,
		CarpetaPublica: carpetaPublica,
		BasePlex:       cfg.BasePlex,
		Sqlite:         cfg.Sqlite,
	})
	if err != nil {
		registro.Close()
		log.SetOutput(os.Stderr)
		return "", nil, err
	}
	parar := func() {
		local.Parar()
		registro.Close()
	}
	return local.URL, parar, nil
}
