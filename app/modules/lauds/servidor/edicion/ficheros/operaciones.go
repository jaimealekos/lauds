// Operaciones de escritura sobre carpetas y ficheros de la biblioteca:
// renombrar, mover, crear, borrar y borrar-si-vacía. Todas pasan por la guarda
// de `guarda.go`; ninguna toca nada hasta haber comprobado todo lo que puede
// fallar.
package ficheros

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"lauds/modules/lauds/servidor/fallo"
)

// Mensajes exactos de las operaciones (los ve quien usa lauds).
const (
	mensajeNoExiste        = "Esa carpeta ya no existe"
	mensajeNadaQueMover    = "No hay nada que mover"
	mensajeDestinoNoExiste = "La carpeta de destino ya no existe"
	mensajeNoVacia         = "La carpeta ya no está vacía: no se deshace para no perder nada"
	mensajeMoverRepetida   = "No se puede mover la misma carpeta dos veces"
)

// Plantillas de los fallos que nombran una carpeta o un fichero.
const (
	plantillaYaHay         = "Ya hay algo llamado «%s» en esa carpeta"
	plantillaYaHayDestino  = "Ya hay algo llamado «%s» en el destino"
	plantillaDentroDeSi    = "No se puede mover «%s» dentro de sí misma"
	plantillaNoEsCarpeta   = "«%s» no es una carpeta"
	plantillaNoEsFichero   = "«%s» no es un fichero"
	plantillaNoSePudoMover = "No se pudo mover «%s»: %s"
	plantillaSinDevolver   = "%s. No se pudieron devolver a su sitio, siguen en el destino: %s"
)

// errorNoMismoDispositivo es ERROR_NOT_SAME_DEVICE de Windows (17): el rename
// entre volúmenes falla con él, envuelto en un *os.LinkError.
const errorNoMismoDispositivo = syscall.Errno(17)

// Movimiento es el resultado de mover una carpeta: de dónde a dónde.
type Movimiento struct {
	De string `json:"de"`
	A  string `json:"a"`
}

// Renombrar cambia el nombre de `ruta` por `nombre` en el mismo padre. Sirve
// también para ficheros sueltos. Si el nombre es exactamente el mismo, no hace
// nada; cambiar solo mayúsculas sí se permite.
func (g *Guarda) Renombrar(ruta, nombre string) (string, error) {
	limpia, err := g.Interior(ruta)
	if err != nil {
		return "", err
	}
	if err := ComprobarNombre(nombre); err != nil {
		return "", err
	}
	return renombrarComprobado(limpia, nombre)
}

// RestaurarNombre es Renombrar para devolver a `ruta` un nombre que ya tuvo:
// solo exige que sea un nombre (ComprobarNombreOriginal), porque pudo crearse
// fuera de lauds sin pasar ComprobarNombre.
func (g *Guarda) RestaurarNombre(ruta, nombre string) (string, error) {
	limpia, err := g.Interior(ruta)
	if err != nil {
		return "", err
	}
	if err := ComprobarNombreOriginal(nombre); err != nil {
		return "", err
	}
	return renombrarComprobado(limpia, nombre)
}

// renombrarComprobado hace el renombrado con la ruta y el nombre ya validados.
func renombrarComprobado(limpia, nombre string) (string, error) {
	if _, err := os.Lstat(limpia); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fallo.Nuevo(404, mensajeNoExiste)
		}
		return "", fallo.Nuevo(500, fmt.Sprintf("No se pudo consultar «%s»: %s", filepath.Base(limpia), err.Error()))
	}
	actual := filepath.Base(limpia)
	if nombre == actual {
		return limpia, nil
	}
	padre := filepath.Dir(limpia)
	otro, err := existeSinDistinguir(padre, nombre, actual)
	if err != nil {
		return "", fallo.Nuevo(500, fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(padre), err.Error()))
	}
	if otro {
		return "", fallo.Nuevo(409, fmt.Sprintf(plantillaYaHay, nombre))
	}
	nueva := filepath.Join(padre, nombre)
	if err := os.Rename(limpia, nueva); err != nil {
		return "", fallo.Nuevo(500, fmt.Sprintf("No se pudo renombrar «%s»: %s", actual, err.Error()))
	}
	return nueva, nil
}

// traslado es una ruta que se va a mover a un destino, con su nombre final.
type traslado struct {
	origen string
	nombre string
}

// renombrar es os.Rename. Es una variable para que las pruebas puedan forzar un
// fallo en el k-ésimo movimiento y comprobar el deshacer.
var renombrar = os.Rename

// Mover pasa cada ruta a `destino/<su nombre>`. Comprueba todo antes de mover
// nada; si falla la k-ésima, deshace las k−1 anteriores.
func (g *Guarda) Mover(rutas []string, destino string) ([]Movimiento, error) {
	pendientes, destinoLimpio, err := g.validarMovimientos(rutas, destino)
	if err != nil {
		return nil, err
	}
	movimientos := make([]Movimiento, 0, len(pendientes))
	for _, p := range pendientes {
		nueva := filepath.Join(destinoLimpio, p.nombre)
		err := renombrar(p.origen, nueva)
		if err != nil && esCruceDispositivo(err) {
			err = moverCopiando(p.origen, nueva)
		}
		if err != nil {
			mensaje := fmt.Sprintf(plantillaNoSePudoMover, p.nombre, err.Error())
			if sinDevolver := deshacerMovimientos(movimientos); len(sinDevolver) > 0 {
				mensaje = fmt.Sprintf(plantillaSinDevolver, mensaje, strings.Join(sinDevolver, ", "))
			}
			return nil, fallo.Nuevo(500, mensaje)
		}
		movimientos = append(movimientos, Movimiento{De: p.origen, A: nueva})
	}
	return movimientos, nil
}

// validarMovimientos comprueba todo lo que puede fallar antes de mover nada y
// devuelve los traslados pendientes y el destino ya limpio.
func (g *Guarda) validarMovimientos(rutas []string, destino string) ([]traslado, string, error) {
	if len(rutas) == 0 {
		return nil, "", fallo.Nuevo(400, mensajeNadaQueMover)
	}
	destinoLimpio, err := g.Dentro(destino)
	if err != nil {
		return nil, "", err
	}
	infoDestino, err := os.Stat(destinoLimpio)
	if err != nil || !infoDestino.IsDir() {
		return nil, "", fallo.Nuevo(404, mensajeDestinoNoExiste)
	}
	destinoResuelto, ok := resolverSymlinks(destinoLimpio)
	if !ok {
		destinoResuelto = destinoLimpio
	}

	pendientes := make([]traslado, 0, len(rutas))
	vistas := make(map[string]bool, len(rutas))
	for _, ruta := range rutas {
		limpia, err := g.Interior(ruta)
		if err != nil {
			return nil, "", err
		}
		if vistas[limpia] {
			return nil, "", fallo.Nuevo(400, mensajeMoverRepetida)
		}
		vistas[limpia] = true
		if _, err := os.Lstat(limpia); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, "", fallo.Nuevo(404, mensajeNoExiste)
			}
			return nil, "", fallo.Nuevo(500, fmt.Sprintf("No se pudo consultar «%s»: %s", filepath.Base(limpia), err.Error()))
		}
		origenResuelto, ok := resolverSymlinks(limpia)
		if !ok {
			origenResuelto = limpia
		}
		if _, dentro := dentroDeRuta(origenResuelto, destinoResuelto); dentro {
			return nil, "", fallo.Nuevo(400, fmt.Sprintf(plantillaDentroDeSi, filepath.Base(limpia)))
		}
		// Ya está donde se quiere mover: se salta sin error ni respuesta.
		if filepath.Dir(limpia) == destinoLimpio {
			continue
		}
		pendientes = append(pendientes, traslado{origen: limpia, nombre: filepath.Base(limpia)})
	}

	// Nombres ya presentes en el destino o repetidos entre las rutas.
	nombresDestino, err := nombresDeDirectorio(destinoLimpio)
	if err != nil {
		return nil, "", fallo.Nuevo(500, fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(destinoLimpio), err.Error()))
	}
	vistosNombres := make([]string, 0, len(pendientes))
	for _, p := range pendientes {
		if nombreEnLista(vistosNombres, p.nombre) || nombreEnLista(nombresDestino, p.nombre) {
			return nil, "", fallo.Nuevo(409, fmt.Sprintf(plantillaYaHayDestino, p.nombre))
		}
		vistosNombres = append(vistosNombres, p.nombre)
	}
	return pendientes, destinoLimpio, nil
}

// CrearCarpeta crea `nombre` dentro de `padre` (0o755) y devuelve la ruta nueva.
func (g *Guarda) CrearCarpeta(padre, nombre string) (string, error) {
	limpio, err := g.Dentro(padre)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(limpio)
	if err != nil || !info.IsDir() {
		return "", fallo.Nuevo(404, mensajeNoExiste)
	}
	if err := ComprobarNombre(nombre); err != nil {
		return "", err
	}
	ya, err := existeSinDistinguir(limpio, nombre, "")
	if err != nil {
		return "", fallo.Nuevo(500, fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(limpio), err.Error()))
	}
	if ya {
		return "", fallo.Nuevo(409, fmt.Sprintf(plantillaYaHay, nombre))
	}
	nueva := filepath.Join(limpio, nombre)
	if err := os.Mkdir(nueva, 0o755); err != nil {
		return "", fallo.Nuevo(500, fmt.Sprintf("No se pudo crear la carpeta «%s»: %s", nombre, err.Error()))
	}
	return nueva, nil
}

// BorrarCarpetas borra cada ruta con os.RemoveAll. Comprueba todas antes de
// borrar ninguna, descarta las repetidas o anidadas en otra y cuenta solo las
// que existían de verdad al borrarlas.
func (g *Guarda) BorrarCarpetas(rutas []string) (int, error) {
	limpias := make([]string, 0, len(rutas))
	vistas := make(map[string]bool, len(rutas))
	for _, ruta := range rutas {
		limpia, err := g.Interior(ruta)
		if err != nil {
			return 0, err
		}
		if vistas[limpia] {
			continue
		}
		vistas[limpia] = true
		info, err := os.Lstat(limpia)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return 0, fallo.Nuevo(404, mensajeNoExiste)
			}
			return 0, fallo.Nuevo(500, fmt.Sprintf("No se pudo consultar «%s»: %s", filepath.Base(limpia), err.Error()))
		}
		if !info.IsDir() {
			return 0, fallo.Nuevo(400, fmt.Sprintf(plantillaNoEsCarpeta, filepath.Base(limpia)))
		}
		limpias = append(limpias, limpia)
	}

	// Una ruta dentro de otra que también se borra sobra: se quita el ancestro
	// de fuera y la anidada se va con él.
	raices := make([]string, 0, len(limpias))
	for i, limpia := range limpias {
		anidada := false
		for j, otra := range limpias {
			if i == j {
				continue
			}
			if rel, ok := dentroDeRuta(otra, limpia); ok && rel != "." {
				anidada = true
				break
			}
		}
		if !anidada {
			raices = append(raices, limpia)
		}
	}

	borradas := 0
	for _, limpia := range raices {
		if _, err := os.Lstat(limpia); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return borradas, fallo.Nuevo(500, fmt.Sprintf("No se pudo consultar «%s»: %s", filepath.Base(limpia), err.Error()))
		}
		if err := os.RemoveAll(limpia); err != nil {
			return borradas, fallo.Nuevo(500, fmt.Sprintf("No se pudo borrar «%s»: %s", filepath.Base(limpia), err.Error()))
		}
		borradas++
	}
	return borradas, nil
}

// BorrarFicheros borra cada ruta con os.Remove. Las ausentes cuentan como ya
// borradas; las carpetas dan 400. Devuelve los borrados de verdad.
func (g *Guarda) BorrarFicheros(rutas []string) (int, error) {
	limpias := make([]string, 0, len(rutas))
	for _, ruta := range rutas {
		limpia, err := g.Interior(ruta)
		if err != nil {
			return 0, err
		}
		info, err := os.Lstat(limpia)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return 0, fallo.Nuevo(500, fmt.Sprintf("No se pudo consultar «%s»: %s", filepath.Base(limpia), err.Error()))
		}
		if info.IsDir() {
			return 0, fallo.Nuevo(400, fmt.Sprintf(plantillaNoEsFichero, filepath.Base(limpia)))
		}
		limpias = append(limpias, limpia)
	}

	borrados := 0
	for _, limpia := range limpias {
		if err := os.Remove(limpia); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return borrados, fallo.Nuevo(500, fmt.Sprintf("No se pudo borrar «%s»: %s", filepath.Base(limpia), err.Error()))
		}
		borrados++
	}
	return borrados, nil
}

// BorrarSiVacia borra una carpeta solo si no tiene nada (inversa de crear). Una
// carpeta ausente se da por borrada.
func (g *Guarda) BorrarSiVacia(ruta string) error {
	limpia, err := g.Interior(ruta)
	if err != nil {
		return err
	}
	entradas, err := os.ReadDir(limpia)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fallo.Nuevo(500, fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(limpia), err.Error()))
	}
	if len(entradas) > 0 {
		return fallo.Nuevo(409, mensajeNoVacia)
	}
	if err := os.Remove(limpia); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fallo.Nuevo(500, fmt.Sprintf("No se pudo borrar «%s»: %s", filepath.Base(limpia), err.Error()))
	}
	return nil
}

// moverCopiando copia `origen` en un temporal junto a `destino`, comprueba el
// tamaño de cada fichero copiado, lo renombra a `destino` y solo entonces borra el
// origen. Sirve para mover entre volúmenes distintos: `destino` solo aparece
// entero, así que tras un corte no se confunde una copia a medias con lo ya movido.
// Si falla la copia, deja el origen intacto y limpia el temporal; si falla el
// borrado del origen, la copia se queda completa en el destino y se avisa.
func moverCopiando(origen, destino string) error {
	temporal := filepath.Join(filepath.Dir(destino), prefijoCopia+filepath.Base(destino))
	limpiar := func() {
		if errLimpieza := os.RemoveAll(temporal); errLimpieza != nil {
			log.Printf("[edicion] no se pudo limpiar la copia a medias %s: %v", temporal, errLimpieza)
		}
	}
	// Lo que dejara un corte anterior no vale: se copia desde cero.
	limpiar()
	if err := copiaRecursiva(origen, temporal); err != nil {
		limpiar()
		return err
	}
	if err := os.Rename(temporal, destino); err != nil {
		limpiar()
		return fallo.Nuevo(500, fmt.Sprintf("No se pudo poner la copia en %s: %s", destino, err.Error()))
	}
	if err := os.RemoveAll(origen); err != nil {
		return fallo.Nuevo(500, fmt.Sprintf(
			"la copia en %s está completa, pero no se pudo borrar el origen %s: %s",
			destino, origen, err.Error()))
	}
	return nil
}

// prefijoCopia marca la copia temporal de un traslado entre volúmenes: empieza por
// punto para que Plex no la indexe.
const prefijoCopia = ".lauds-copia-"

// verificarTamano comprueba que la copia tiene el mismo tamaño que el original.
// Es una variable para que las pruebas puedan forzar un tamaño distinto.
var verificarTamano = func(original, copia string) error {
	infoOriginal, err := os.Stat(original)
	if err != nil {
		return err
	}
	infoCopia, err := os.Stat(copia)
	if err != nil {
		return err
	}
	if infoOriginal.Size() != infoCopia.Size() {
		return fmt.Errorf("el tamaño de la copia (%d) no cuadra con el original (%d)", infoCopia.Size(), infoOriginal.Size())
	}
	return nil
}

// copiaRecursiva copia ficheros, carpetas y enlaces, conservando los permisos
// de cada fichero y carpeta.
func copiaRecursiva(origen, destino string) error {
	info, err := os.Lstat(origen)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		objetivo, err := os.Readlink(origen)
		if err != nil {
			return err
		}
		return os.Symlink(objetivo, destino)
	case info.IsDir():
		if err := os.MkdirAll(destino, info.Mode().Perm()); err != nil {
			return err
		}
		entradas, err := os.ReadDir(origen)
		if err != nil {
			return err
		}
		for _, entrada := range entradas {
			if err := copiaRecursiva(filepath.Join(origen, entrada.Name()), filepath.Join(destino, entrada.Name())); err != nil {
				return err
			}
		}
		return nil
	default:
		return copiaFichero(origen, destino, info.Mode().Perm())
	}
}

// sincronizarFichero lleva a disco lo escrito. Es una variable para que las
// pruebas puedan forzar un fallo.
var sincronizarFichero = (*os.File).Sync

// copiaFichero copia un fichero normal con io.Copy, lo lleva a disco (el origen
// se va a borrar) y verifica su tamaño.
func copiaFichero(origen, destino string, perm os.FileMode) error {
	entrada, err := os.Open(origen)
	if err != nil {
		return err
	}
	defer entrada.Close()

	salida, err := os.OpenFile(destino, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(salida, entrada); err != nil {
		salida.Close()
		return err
	}
	if err := sincronizarFichero(salida); err != nil {
		salida.Close()
		return err
	}
	if err := salida.Close(); err != nil {
		return err
	}
	return verificarTamano(origen, destino)
}

// esCruceDispositivo dice si un error de os.Rename es un enlace entre
// dispositivos: EXDEV, y en Windows además ERROR_NOT_SAME_DEVICE envuelto en un
// *os.LinkError. Cualquier otro fallo no se copia: se devuelve.
func esCruceDispositivo(err error) bool {
	if errors.Is(err, syscall.EXDEV) {
		return true
	}
	if runtime.GOOS == "windows" {
		var enlace *os.LinkError
		if errors.As(err, &enlace) {
			return errors.Is(enlace.Err, errorNoMismoDispositivo)
		}
	}
	return false
}

// deshacerMovimientos devuelve a su sitio los movimientos hechos, en orden
// inverso. Es mejor esfuerzo: lo que no se pueda, se registra y su nombre se
// devuelve para avisar.
func deshacerMovimientos(movimientos []Movimiento) []string {
	var sinDevolver []string
	for i := len(movimientos) - 1; i >= 0; i-- {
		m := movimientos[i]
		if err := devolverMovimiento(m); err != nil {
			log.Printf("[edicion] no se pudo deshacer el movimiento de %s a %s: %v", m.A, m.De, err)
			sinDevolver = append(sinDevolver, filepath.Base(m.De))
		}
	}
	return sinDevolver
}

// devolverMovimiento lleva m.A a m.De, copiando si son volúmenes distintos.
// Nunca pisa lo que haya aparecido en m.De.
func devolverMovimiento(m Movimiento) error {
	if _, err := os.Lstat(m.De); err == nil {
		return fmt.Errorf("ya hay algo en %s", m.De)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err := renombrar(m.A, m.De)
	if err != nil && esCruceDispositivo(err) {
		return moverCopiando(m.A, m.De)
	}
	return err
}

// existeSinDistinguir dice si en `padre` hay una entrada que case con `nombre`
// sin distinguir mayúsculas. `excepto` (nombre exacto) se ignora, para permitir
// cambiar solo las mayúsculas de una carpeta.
func existeSinDistinguir(padre, nombre, excepto string) (bool, error) {
	entradas, err := os.ReadDir(padre)
	if err != nil {
		return false, err
	}
	for _, entrada := range entradas {
		if entrada.Name() != excepto && strings.EqualFold(entrada.Name(), nombre) {
			return true, nil
		}
	}
	return false, nil
}

// nombresDeDirectorio devuelve los nombres de las entradas de una carpeta, o el
// error de ReadDir.
func nombresDeDirectorio(carpeta string) ([]string, error) {
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		return nil, err
	}
	nombres := make([]string, len(entradas))
	for i, entrada := range entradas {
		nombres[i] = entrada.Name()
	}
	return nombres, nil
}

// nombreEnLista dice si `nombre` ya está en la lista sin distinguir mayúsculas.
func nombreEnLista(nombres []string, nombre string) bool {
	for _, n := range nombres {
		if strings.EqualFold(n, nombre) {
			return true
		}
	}
	return false
}
