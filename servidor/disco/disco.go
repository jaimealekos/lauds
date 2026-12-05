// Escritura y lectura de los ficheros JSON del servidor.
//
// Los datos de lauds (configuración, sesiones, cachés) se reescriben a menudo en
// disco. Guardar directamente sobre el fichero lo dejaría a medias si el proceso
// muere en mitad de la escritura, así que todo se escribe primero en un temporal
// de la misma carpeta y se renombra al final, que dentro del mismo sistema de
// ficheros es atómico.
package disco

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// LeerJSON lee el fichero de la ruta y descodifica su JSON en destino. Devuelve
// el error de lectura o el de análisis, para que quien llama decida qué hacer
// con cada uno: un fichero ausente cumple errors.Is(err, fs.ErrNotExist).
func LeerJSON(ruta string, destino any) error {
	datos, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	return json.Unmarshal(datos, destino)
}

// GuardarJSON codifica v en JSON compacto, sin escapar <, > y & y sin salto de
// línea final, y lo escribe con EscribirAtomico.
func GuardarJSON(ruta string, v any) error {
	var buf bytes.Buffer
	codificador := json.NewEncoder(&buf)
	codificador.SetEscapeHTML(false)
	if err := codificador.Encode(v); err != nil {
		return err
	}
	// Encode siempre añade un salto de línea; el JSON del servidor no lo lleva.
	datos := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return EscribirAtomico(ruta, datos)
}

// Permisos de los ficheros que escribe lauds. Los datos propios (sesiones,
// ajustes, cachés) solo los lee el servidor; los ficheros que deja dentro de la
// biblioteca de música (carátulas) los lee además Plex, que corre con otro
// usuario: con 0600 no puede abrirlos y el disco se queda sin carátula.
const (
	permisoPrivado = 0600
	permisoLegible = 0644
)

// EscribirAtomico escribe datos en un temporal de la misma carpeta que ruta y
// lo renombra encima, con permisos solo para el dueño. El temporal lleva un
// sufijo único, de modo que dos escrituras a la vez no comparten fichero; si
// algo falla, se borra antes de devolver el error.
func EscribirAtomico(ruta string, datos []byte) error {
	return escribirAtomicoCon(ruta, datos, permisoPrivado)
}

// EscribirAtomicoLegible es EscribirAtomico con permisos de lectura para todos:
// para los ficheros de la biblioteca de música, que Plex lee con otro usuario.
func EscribirAtomicoLegible(ruta string, datos []byte) error {
	return escribirAtomicoCon(ruta, datos, permisoLegible)
}

func escribirAtomicoCon(ruta string, datos []byte, permiso os.FileMode) error {
	carpeta := filepath.Dir(ruta)
	base := filepath.Base(ruta)
	temporal, err := os.CreateTemp(carpeta, base+".*.tmp")
	if err != nil {
		return err
	}
	nombre := temporal.Name()
	if _, err := temporal.Write(datos); err != nil {
		temporal.Close()
		os.Remove(nombre)
		return err
	}
	// Sync antes de cerrar y renombrar: sin él, un apagón tras el rename puede
	// dejar el fichero nuevo vacío o a medias (el rename es atómico, pero los
	// datos pueden seguir solo en la caché del sistema de ficheros).
	if err := temporal.Sync(); err != nil {
		temporal.Close()
		os.Remove(nombre)
		return err
	}
	if err := temporal.Close(); err != nil {
		os.Remove(nombre)
		return err
	}
	if err := os.Chmod(nombre, permiso); err != nil {
		os.Remove(nombre)
		return err
	}
	if err := os.Rename(nombre, ruta); err != nil {
		os.Remove(nombre)
		return err
	}
	return nil
}
