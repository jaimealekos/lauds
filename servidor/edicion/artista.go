// El artista de un disco en Plex tras editarlo. Plex no cambia de padre a un
// disco ya importado ni deja fijarle parentTitle (responde 400), así que se
// cambia el artista entero (fusión o renombrado) cuando el disco es lo único
// que cuelga de él, y se reimporta el disco cuando el artista tiene más.
package edicion

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
)

// sufijoReimportar es lo que se añade al nombre de la carpeta mientras Plex
// la ve con otro nombre para reimportarla.
const sufijoReimportar = ".lauds-reimportar"

// asentarArtista deja en Plex el artista que se escribió en los ficheros. No
// hace nada si el plan no cambia el artista o Plex ya lo tiene. `disco` es la
// clave que Plex tiene ahora del disco (ya resuelta). Si reimporta el disco,
// suma a claves las claves nuevas que Plex le dé.
func (r *Rutas) asentarArtista(ctx context.Context, c contexto, plan planEditar, disco int64, claves map[int64]int64) error {
	// ALBUMARTIST vacío no nombra a nadie: Plex tomaría el artista de las pistas.
	if plan.artista == nil || *plan.artista == "" {
		return nil
	}
	nuevo := *plan.artista
	actual, err := r.plex.Disco(ctx, c.srv, disco)
	if err != nil {
		return err
	}
	if actual.Artista == nuevo {
		return nil
	}
	if actual.ClaveArtista == 0 {
		return fmt.Errorf("Plex no dice de qué artista cuelga el disco %d", disco)
	}
	hermanos, err := r.plex.DiscosDeArtista(ctx, c.srv, actual.ClaveArtista)
	if err != nil {
		return err
	}
	if len(hermanos) != 1 || hermanos[0].Clave != disco {
		return r.reimportarDisco(ctx, c, plan, actual.Seccion, claves)
	}
	existente, hay, err := r.plex.BuscarArtista(ctx, c.srv, actual.Seccion, nuevo)
	if err != nil {
		return err
	}
	if hay && existente.Clave != actual.ClaveArtista {
		return r.plex.FusionarArtistas(ctx, c.srv, existente.Clave, actual.ClaveArtista)
	}
	return r.plex.RenombrarArtista(ctx, c.srv, actual.Seccion, actual.ClaveArtista, nuevo)
}

// reimportarDisco hace que Plex vuelva a importar la carpeta del disco, para
// que lo cuelgue del artista que ahora dicen sus ficheros: la renombra a un
// nombre temporal, escanea, le devuelve su nombre, escanea, vacía la papelera
// y reasigna la identidad. Si no puede renombrarla, la deja como estaba.
func (r *Rutas) reimportarDisco(ctx context.Context, c contexto, plan planEditar, seccion int64, claves map[int64]int64) error {
	if !plan.refrescar {
		return fmt.Errorf("el artista tiene más discos y este no tiene ficheros editables que Plex pueda releer")
	}
	carpeta := plan.carpeta
	foto, err := r.fotografiar(ctx, c, []string{carpeta})
	if err != nil {
		return err
	}
	nombre := filepath.Base(carpeta)
	temporal, err := c.guarda.Renombrar(carpeta, nombre+sufijoReimportar)
	if err != nil {
		return fmt.Errorf("no se pudo renombrar «%s» para reimportarla (la carpeta queda como estaba): %w", nombre, err)
	}
	padre := filepath.Dir(carpeta)
	terminado, errEscaneo := r.plex.EscanearCarpeta(ctx, c.srv, seccion, padre)
	// Devuelve el nombre que ya tenía: puede no pasar la validación de uno nuevo.
	if _, err := c.guarda.RestaurarNombre(temporal, nombre); err != nil {
		return fmt.Errorf("la carpeta se quedó llamada «%s»; devuélvele a mano el nombre «%s»: %w",
			filepath.Base(temporal), nombre, err)
	}
	if errEscaneo != nil {
		return fmt.Errorf("escanear «%s»: %w", padre, errEscaneo)
	}
	// Desde aquí la carpeta ya tiene su nombre: se sigue con lo que quede aunque
	// un paso falle, y se devuelven todos los errores juntos.
	var errs []error
	terminadoFinal, err := r.plex.EscanearCarpeta(ctx, c.srv, seccion, padre)
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("escanear «%s»: %w", padre, err))
	case !terminado || !terminadoFinal:
		errs = append(errs, fmt.Errorf("Plex no acabó a tiempo de escanear «%s»", padre))
	}
	// Una foto sin pistas (carpeta que Plex no tenía) no tiene identidad que
	// reasignar.
	if foto != nil && len(foto.Pistas) > 0 {
		nuevas, avisos, err := r.reasignar(ctx, c, *foto, map[string]string{carpeta: carpeta})
		if err != nil {
			errs = append(errs, fmt.Errorf("reasignar la identidad: %w", err))
		} else {
			componerClaves(claves, nuevas)
			if len(avisos) > 0 {
				errs = append(errs, errors.New(strings.Join(avisos, "; ")))
			}
		}
	}
	// La papelera guarda lo que aún no se ha casado: solo se vacía si todo ha ido
	// bien, y por eso va después de reasignar.
	if len(errs) > 0 {
		return errors.Join(append(errs, errors.New(mensajeSinVaciar))...)
	}
	// Lo que hay en la cola, lote en curso incluido, aún puede necesitar la papelera.
	if r.cola.hayTrabajoEnCola() {
		log.Printf("[edicion] sección %d: %s", seccion, mensajeSinVaciar)
		return nil
	}
	if err := r.plex.VaciarPapelera(ctx, c.srv, seccion); err != nil {
		return fmt.Errorf("vaciar la papelera de Plex: %w", err)
	}
	return nil
}

// componerClaves suma a claves (clave vieja → clave actual) los cambios
// posteriores de nuevas, encadenándolos.
func componerClaves(claves, nuevas map[int64]int64) {
	for vieja, intermedia := range claves {
		if nueva, ok := nuevas[intermedia]; ok {
			claves[vieja] = nueva
		}
	}
	for vieja, nueva := range nuevas {
		if _, ok := claves[vieja]; !ok {
			claves[vieja] = nueva
		}
	}
}
