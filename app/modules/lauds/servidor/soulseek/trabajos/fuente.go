package trabajos

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// entradaRed es un fichero de la lista de la carpeta, antes de filtrarlo.
type entradaRed struct {
	rutaRed string
	tamano  int64
}

// separadorRed separa los tramos de una ruta de Soulseek.
const separadorRed = `\`

// listarFuente prepara la carpeta del trabajo y obtiene la lista de ficheros
// que hay que bajar (pasos 1 a 3). Devuelve *abandono si la carpeta no tiene audio.
func (g *Gestor) listarFuente(ctx context.Context, v registro, red Red) ([]ficheroLista, error) {
	carpeta := carpetaTrabajo(&v)
	if err := os.RemoveAll(carpeta); err != nil {
		return nil, fmt.Errorf("No se pudo limpiar la carpeta de descarga %s: %w", carpeta, err)
	}
	if err := os.MkdirAll(carpeta, 0o755); err != nil {
		return nil, fmt.Errorf("No se pudo crear la carpeta de descarga %s: %w", carpeta, err)
	}

	var entradas []entradaRed
	if v.UnFichero {
		// Suelto de una sola pista: la lista es justo la que pidió el usuario,
		// sin pedirle la carpeta entera al par.
		for _, f := range v.Fuente.Ficheros {
			entradas = append(entradas, entradaRed{f.Ruta, f.Tamano})
		}
	} else {
		cctx, cancelar := context.WithTimeout(ctx, g.o.EsperaCarpeta)
		carpetas, err := red.Descargas.FolderContents(cctx, v.Fuente.Usuario, v.Fuente.Carpeta)
		cancelar()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		if err != nil {
			log.Printf("soulseek: %q no devolvió la carpeta %q (%v): se usan los ficheros de la búsqueda",
				v.Fuente.Usuario, v.Fuente.Carpeta, err)
		}
		for _, c := range carpetas {
			if c.Nombre != v.Fuente.Carpeta && !strings.HasPrefix(c.Nombre, v.Fuente.Carpeta+separadorRed) {
				continue
			}
			for _, f := range c.Ficheros {
				entradas = append(entradas, entradaRed{c.Nombre + separadorRed + f.Ruta, f.Tamano})
			}
		}
		if len(entradas) == 0 {
			for _, f := range v.Fuente.Ficheros {
				entradas = append(entradas, entradaRed{f.Ruta, f.Tamano})
			}
		}
	}

	lista, hayAudio := filtrar(entradas, v.Fuente.Carpeta, carpeta, !v.UnFichero)
	// La carpeta entera necesita al menos un audio; la pista pedida a mano
	// (UnFichero) se baja aunque no sea audio (un .nfo o un .jpg de la lista).
	if !v.UnFichero && !hayAudio {
		return nil, &abandono{fmt.Sprintf("La carpeta de %s no tiene audio", v.Fuente.Usuario)}
	}
	if err := g.comprobarTopes(lista, v.Fuente.Usuario, carpeta); err != nil {
		return nil, err
	}
	return lista, nil
}

// comprobarTopes abandona la fuente que anuncia demasiados ficheros o alguno
// con un tamaño ilegible (u64 que no cabe en int64) o que pasa del tope, y falla
// el trabajo si la lista entera no cabe en el disco: otra fuente no lo arreglaría.
func (g *Gestor) comprobarTopes(lista []ficheroLista, usuario, carpeta string) error {
	if len(lista) > g.o.MaxFicherosCarpeta {
		return &abandono{fmt.Sprintf("La carpeta de %s tiene %d ficheros y el tope es %d", usuario, len(lista), g.o.MaxFicherosCarpeta)}
	}
	var total int64
	for _, f := range lista {
		if f.Tamano < 0 || f.Tamano > g.o.MaxTamanoFichero {
			return &abandono{fmt.Sprintf("%s anuncia %s con un tamaño fuera del tope de %d bytes", usuario, ultimoTramo(f.RutaRed), g.o.MaxTamanoFichero)}
		}
		total += f.Tamano
	}
	libre, err := g.o.EspacioLibre(carpeta)
	if err != nil {
		// Sin saber el espacio se sigue: si falta, fallará la escritura.
		log.Printf("soulseek: no se pudo medir el espacio libre de %s: %v", carpeta, err)
		return nil
	}
	if uint64(total) > libre {
		return fmt.Errorf("No hay espacio en %s: la carpeta de %s ocupa %d bytes y quedan %d", carpeta, usuario, total, libre)
	}
	return nil
}

// filtrar deja los ficheros que se descargan (paso 2) con su ruta local (paso
// 3). La carpeta entera se queda con audio, imagen, cue y log (deja fuera
// ejecutables, enlaces y bases de datos); una pista pedida a mano no pasa por
// ese filtro de extensión, porque el usuario la eligió expresamente. En los dos
// casos se ignoran los ficheros anunciados con tamaño 0.
func filtrar(entradas []entradaRed, carpetaRed, carpetaLocal string, exigirAudio bool) (lista []ficheroLista, hayAudio bool) {
	vistas := map[string]bool{}
	for _, e := range entradas {
		ext := puntuacion.Extension(ultimoTramo(e.rutaRed))
		if e.tamano == 0 {
			continue
		}
		if exigirAudio && !(puntuacion.EsAudio(ext) || puntuacion.EsImagen(ext) || ext == "cue" || ext == "log") {
			continue
		}
		local, ok := rutaLocal(e.rutaRed, carpetaRed, carpetaLocal)
		if !ok || vistas[local] {
			continue
		}
		vistas[local] = true
		lista = append(lista, ficheroLista{RutaRed: e.rutaRed, RutaLocal: local, Tamano: e.tamano})
		if puntuacion.EsAudio(ext) {
			hayAudio = true
		}
	}
	return lista, hayAudio
}

func ultimoTramo(rutaRed string) string {
	return rutaRed[strings.LastIndex(rutaRed, separadorRed)+1:]
}

// rutaLocal traduce una ruta de red a una ruta dentro de carpetaLocal: quita
// los tramos vacíos, «.» y «..» y neutraliza «/» y NUL en cada tramo.
func rutaLocal(rutaRed, carpetaRed, carpetaLocal string) (string, bool) {
	rel := ultimoTramo(rutaRed)
	if strings.HasPrefix(rutaRed, carpetaRed+separadorRed) {
		rel = rutaRed[len(carpetaRed)+len(separadorRed):]
	}
	var tramos []string
	for _, t := range strings.Split(rel, separadorRed) {
		if t == "" || t == "." || t == ".." {
			continue
		}
		t = strings.NewReplacer("/", "_", "\x00", "_").Replace(t)
		tramos = append(tramos, t)
	}
	if len(tramos) == 0 {
		return "", false
	}
	return filepath.Join(append([]string{carpetaLocal}, tramos...)...), true
}

// candidatas son las fuentes que pueden sustituir a la actual: las de
// Puntuar sobre la búsqueda si sigue viva, o las guardadas si no. Un trabajo
// suelto es una carpeta concreta y no tiene alternativas.
func (g *Gestor) candidatas(v registro, red Red, hist map[string]puntuacion.Historial) []puntuacion.Fuente {
	if v.Trabajo.Suelto {
		return nil
	}
	lista := v.Alternativas
	if red.Buscador != nil && v.Busqueda != "" {
		inst, err := red.Buscador.Ver(v.Busqueda)
		if err == nil {
			lista = puntuacion.Puntuar(inst.Resultados, puntuacion.Opciones{
				Esperadas: v.Pistas,
				Calidad:   g.ajustes().SoulseekCalidad,
				Historial: hist,
			}).Fuentes
		}
	}
	return puntuacion.Alternativas(lista, v.Fuente, v.Descartadas)
}

// borrarCarpeta borra una carpeta de trabajo; un fallo va al log.
func borrarCarpeta(ruta string) {
	if err := os.RemoveAll(ruta); err != nil {
		log.Printf("soulseek: no se pudo borrar %s: %v", ruta, err)
	}
}
