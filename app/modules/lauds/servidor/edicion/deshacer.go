// Deshacer: ejecuta la inversa registrada de una operación como una operación
// nueva (que a su vez no se puede deshacer).
package edicion

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"

	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

const (
	mensajeNoSeDeshace = "Esa operación no se puede deshacer"
	mensajeYaDeshecha  = "Esa operación ya se deshizo"
)

// deshacerRuta atiende POST /api/edicion/operaciones/:id/deshacer.
func (r *Rutas) deshacerRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	id := p["id"]
	// Una operación que aún no terminó no tiene asiento: decide la
	// comprobación que se repite con el turno, cuando ya lo tiene.
	if !r.ops.enCurso(id) {
		if _, err := r.asientoDeshacible(id); err != nil {
			return err
		}
	}
	// El deshacer de mover o renombrar es otra operación de la misma cola: no
	// espera a Plex y deja su propio mapa viejo → nuevo.
	if asiento, ok := r.registro.buscar(id); ok && inversaDeRutas(asiento) {
		if err := r.comprobarInversa(c, asiento.Inversa); err != nil {
			return err
		}
		mapa, err := mapaDeInversa(asiento.Inversa)
		if err != nil {
			return err
		}
		c.mapaInmediato = mapa
		return r.escribirEnCola(w, c, tipoDeshacer, map[string]any{"de": id}, func(ctx context.Context, c contexto) (efecto, error) {
			return r.deshacer(ctx, c, id)
		})
	}
	return r.escribir(w, req, c, tipoDeshacer, func(ctx context.Context) (efecto, error) {
		return r.deshacer(ctx, c, id)
	}, http.StatusAccepted)
}

// inversaDeRutas dice si todos los pasos son mover o renombrar; solo entonces
// el deshacer usa la cola de la edición instantánea.
func inversaDeRutas(asiento Asiento) bool {
	if len(asiento.Inversa) == 0 {
		return false
	}
	for _, paso := range asiento.Inversa {
		if paso.Tipo != pasoRenombrar && paso.Tipo != pasoMover {
			return false
		}
	}
	return true
}

// comprobarInversa comprueba sin tocar nada lo que puede fallar antes de
// encolar un deshacer de rutas: colisiones y orígenes que faltan. Solo el primer
// paso: si falla, la petición responde con su error. Los siguientes se comprueban
// con el turno, ya como operación en curso.
func (r *Rutas) comprobarInversa(c contexto, inversa []Paso) error {
	if len(inversa) == 0 {
		return nil
	}
	paso := inversa[0]
	switch paso.Tipo {
	case pasoRenombrar:
		var cuerpo cuerpoRenombrar
		if err := descodificarPaso(paso, &cuerpo); err != nil {
			return err
		}
		ruta, err := c.guarda.Interior(cuerpo.Ruta)
		if err != nil {
			return err
		}
		if err := ficheros.ComprobarNombreOriginal(cuerpo.Nombre); err != nil {
			return err
		}
		nueva := filepath.Join(filepath.Dir(ruta), cuerpo.Nombre)
		if !mismaRuta(nueva, ruta) && existeRuta(nueva) {
			return fallo.Nuevo(http.StatusConflict,
				fmt.Sprintf("Ya hay algo llamado «%s» en esa carpeta", cuerpo.Nombre))
		}
	case pasoMover:
		var cuerpo cuerpoMover
		if err := descodificarPaso(paso, &cuerpo); err != nil {
			return err
		}
		destino, err := c.guarda.Dentro(cuerpo.Destino)
		if err != nil {
			return err
		}
		for _, ruta := range cuerpo.Rutas {
			limpia, err := c.guarda.Interior(ruta)
			if err != nil {
				return err
			}
			if !existeRuta(limpia) {
				return fallo.Nuevo(http.StatusNotFound, "Esa carpeta ya no existe")
			}
			if existeRuta(filepath.Join(destino, filepath.Base(limpia))) {
				return fallo.Nuevo(http.StatusConflict,
					fmt.Sprintf("Ya hay algo llamado «%s» en el destino", filepath.Base(limpia)))
			}
		}
	}
	return nil
}

// mapaDeInversa calcula el mapa viejo → nuevo que hará el deshacer. Un paso
// ilegible no se ignora: se devuelve el error.
func mapaDeInversa(inversa []Paso) (map[string]string, error) {
	mapa := map[string]string{}
	for _, paso := range inversa {
		switch paso.Tipo {
		case pasoRenombrar:
			var cuerpo cuerpoRenombrar
			if err := descodificarPaso(paso, &cuerpo); err != nil {
				return nil, err
			}
			mapa[cuerpo.Ruta] = filepath.Join(filepath.Dir(cuerpo.Ruta), cuerpo.Nombre)
		case pasoMover:
			var cuerpo cuerpoMover
			if err := descodificarPaso(paso, &cuerpo); err != nil {
				return nil, err
			}
			for _, ruta := range cuerpo.Rutas {
				mapa[ruta] = filepath.Join(cuerpo.Destino, filepath.Base(ruta))
			}
		}
	}
	return mapa, nil
}

// asientoDeshacible busca el asiento de la operación y comprueba que se puede
// deshacer: existe, tiene inversa y no se deshizo ya.
func (r *Rutas) asientoDeshacible(id string) (Asiento, error) {
	if !reIDOperacion.MatchString(id) {
		return Asiento{}, fallo.Nuevo(http.StatusNotFound, mensajeOperacionNoExiste)
	}
	asiento, ok := r.registro.buscar(id)
	if !ok {
		if _, enMemoria := r.ops.obtener(id); enMemoria {
			return Asiento{}, fallo.Nuevo(http.StatusConflict, mensajeNoSeDeshace)
		}
		return Asiento{}, fallo.Nuevo(http.StatusNotFound, mensajeOperacionNoExiste)
	}
	if len(asiento.Inversa) == 0 {
		return Asiento{}, fallo.Nuevo(http.StatusConflict, mensajeNoSeDeshace)
	}
	if r.registro.deshecha(id) {
		return Asiento{}, fallo.Nuevo(http.StatusConflict, mensajeYaDeshecha)
	}
	return asiento, nil
}

// deshacer ejecuta, en orden, los pasos de la inversa con las mismas funciones
// de disco que las rutas. Repite la comprobación de asientoDeshacible ya con
// el turno en la mano, para que dos deshacer a la vez no se pisen. Si falla un
// paso tras otros ya hechos, devuelve su efecto con la causa: hay que asentarlo.
func (r *Rutas) deshacer(ctx context.Context, c contexto, id string) (efecto, error) {
	asiento, err := r.asientoDeshacible(id)
	if err != nil {
		return efecto{}, err
	}
	c.deshaciendo = true
	c.fotoPrevia = r.cola.fotoDe(id)
	total := efecto{detalle: map[string]any{"de": id}}
	for i, paso := range asiento.Inversa {
		ef, err := r.ejecutarPaso(ctx, c, paso)
		if err != nil {
			if i == 0 {
				return efecto{}, err
			}
			total.causa = fmt.Errorf("Solo se deshicieron %d de %d pasos: %w", i, len(asiento.Inversa), err)
			return total, nil
		}
		total.unir(ef)
	}
	return total, nil
}

// ejecutarPaso hace el trabajo de disco de un paso de inversa.
func (r *Rutas) ejecutarPaso(ctx context.Context, c contexto, paso Paso) (efecto, error) {
	switch paso.Tipo {
	case pasoEditar:
		var cuerpo cuerpoEditar
		if err := descodificarPaso(paso, &cuerpo); err != nil {
			return efecto{}, err
		}
		return r.editarDisco(ctx, c, paso.Clave, cuerpo)
	case pasoRenombrar:
		var cuerpo cuerpoRenombrar
		if err := descodificarPaso(paso, &cuerpo); err != nil {
			return efecto{}, err
		}
		return r.renombrar(ctx, c, cuerpo)
	case pasoMover:
		var cuerpo cuerpoMover
		if err := descodificarPaso(paso, &cuerpo); err != nil {
			return efecto{}, err
		}
		return r.mover(ctx, c, cuerpo)
	case pasoBorrarCarpetaVacia:
		var cuerpo cuerpoRuta
		if err := descodificarPaso(paso, &cuerpo); err != nil {
			return efecto{}, err
		}
		return borrarSiVacia(c, cuerpo)
	default:
		return efecto{}, fallo.Nuevo(http.StatusInternalServerError,
			fmt.Sprintf("El registro trae un paso desconocido: «%s»", paso.Tipo))
	}
}

// descodificarPaso lee el cuerpo de un paso del registro.
func descodificarPaso(paso Paso, destino any) error {
	if err := json.Unmarshal(paso.Cuerpo, destino); err != nil {
		return fallo.Nuevo(http.StatusInternalServerError,
			fmt.Sprintf("El registro trae un paso «%s» ilegible: %s", paso.Tipo, err.Error()))
	}
	return nil
}
