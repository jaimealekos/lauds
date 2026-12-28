// Las rutas de carpetas: listar (GET), crear, renombrar, mover y borrar. El
// trabajo de disco de cada una vive en una función aparte que también usa el
// deshacer.
package edicion

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/web"
)

// Tipos de los pasos de inversa de carpetas.
const (
	pasoRenombrar          = "renombrar"
	pasoMover              = "mover"
	pasoBorrarCarpetaVacia = "borrarCarpetaVacia"
)

// cuerpoCrear es el cuerpo de POST carpetas.
type cuerpoCrear struct {
	Padre  string `json:"padre"`
	Nombre string `json:"nombre"`
}

// cuerpoRenombrar es el cuerpo de PUT carpetas/renombrar y de su inversa.
type cuerpoRenombrar struct {
	Ruta   string `json:"ruta"`
	Nombre string `json:"nombre"`
}

// cuerpoMover es el cuerpo de PUT carpetas/mover y de su inversa.
type cuerpoMover struct {
	Rutas   []string `json:"rutas"`
	Destino string   `json:"destino"`
}

// cuerpoBorrar es el cuerpo de POST carpetas/borrar.
type cuerpoBorrar struct {
	Rutas []string `json:"rutas"`
}

// cuerpoRuta es el cuerpo del paso borrarCarpetaVacia.
type cuerpoRuta struct {
	Ruta string `json:"ruta"`
}

// listarCarpetasRuta atiende GET /api/edicion/carpetas?ruta=. No exige turno.
func (r *Rutas) listarCarpetasRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	ruta := req.URL.Query().Get("ruta")
	if ruta == "" {
		web.EnviarJSON(w, http.StatusOK, c.guarda.ListarRaices(), nil)
		return nil
	}
	listado, err := c.guarda.ListarCarpetas(ruta)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, listado, nil)
	return nil
}

// crearCarpetaRuta atiende POST /api/edicion/carpetas.
func (r *Rutas) crearCarpetaRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	var cuerpo cuerpoCrear
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	return r.escribir(w, req, c, tipoCrearCarpeta, func(context.Context) (efecto, error) {
		return crearCarpeta(c, cuerpo)
	}, http.StatusCreated)
}

// crearCarpeta crea la carpeta; su inversa la borra si sigue vacía.
func crearCarpeta(c contexto, cuerpo cuerpoCrear) (efecto, error) {
	ruta, err := c.guarda.CrearCarpeta(cuerpo.Padre, cuerpo.Nombre)
	if err != nil {
		return efecto{}, err
	}
	return efecto{
		detalle:    map[string]any{"ruta": ruta},
		respuesta:  map[string]any{"ruta": ruta},
		inversa:    []Paso{{Tipo: pasoBorrarCarpetaVacia, Cuerpo: aCrudo(cuerpoRuta{Ruta: ruta})}},
		sinAsentar: true,
	}, nil
}

// renombrarRuta atiende PUT /api/edicion/carpetas/renombrar.
func (r *Rutas) renombrarRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	var cuerpo cuerpoRenombrar
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	// Lo que puede fallar sin tocar el disco se comprueba antes de responder:
	// el 202 no puede tapar una ruta de fuera o un nombre inválido.
	ruta, err := c.guarda.Interior(cuerpo.Ruta)
	if err != nil {
		return err
	}
	if err := ficheros.ComprobarNombre(cuerpo.Nombre); err != nil {
		return err
	}
	nueva := filepath.Join(filepath.Dir(ruta), cuerpo.Nombre)
	if existeRuta(nueva) && !mismaRuta(nueva, ruta) {
		return fallo.Nuevo(http.StatusConflict, "Ya hay algo llamado «"+cuerpo.Nombre+"» en esa carpeta")
	}
	c.mapaInmediato = map[string]string{ruta: nueva}
	return r.escribirEnCola(w, c, tipoRenombrar, map[string]any{"ruta": nueva}, func(ctx context.Context, c contexto) (efecto, error) {
		return r.renombrar(ctx, c, cuerpo)
	})
}

// renombrar toma la foto de la identidad, apunta el cambio en la capa y
// renombra. La capa y la cola se escriben antes del disco: si éste falla, se
// descartan y la operación no deja rastro.
func (r *Rutas) renombrar(ctx context.Context, c contexto, cuerpo cuerpoRenombrar) (efecto, error) {
	ruta, err := c.guarda.Interior(cuerpo.Ruta)
	if err != nil {
		return efecto{}, err
	}
	inicio := time.Now()
	foto, err := r.fotografiar(ctx, c, []string{ruta})
	if err != nil {
		return efecto{}, err
	}
	medida := time.Since(inicio).Milliseconds()

	nueva := filepath.Join(filepath.Dir(ruta), cuerpo.Nombre)
	conCapa, seccion := r.rutasConCapa(c, []string{ruta, nueva})
	cambios := []indice.CambioRuta{{Operacion: c.id, De: ruta, A: nueva}}
	p := &pendiente{
		ID: c.id, Tipo: c.tipo, Usuario: c.usuario, Seccion: seccion,
		Maquina: c.srv.MachineID, Foto: foto, Mapa: map[string]string{ruta: nueva},
		Carpetas: []string{filepath.Dir(ruta)},
	}
	if err := r.apuntarAntesDelDisco(c, p, conCapa, cambios); err != nil {
		return efecto{}, err
	}

	real, err := c.cambiarNombre(ruta, cuerpo.Nombre)
	if err != nil {
		return efecto{}, r.retirarApunte(c, conCapa, seccion, err)
	}
	inversa := cuerpoRenombrar{Ruta: real, Nombre: filepath.Base(ruta)}
	return efecto{
		detalle:   map[string]any{"ruta": ruta, "nueva": real, "foto_ms": medida},
		respuesta: map[string]any{"ruta": real},
		inversa:   []Paso{{Tipo: pasoRenombrar, Cuerpo: aCrudo(inversa)}},
		carpetas:  []string{filepath.Dir(ruta)},
		foto:      foto,
		mapa:      map[string]string{ruta: real},
		seccion:   seccion,
	}, nil
}

// moverRuta atiende PUT /api/edicion/carpetas/mover.
func (r *Rutas) moverRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	var cuerpo cuerpoMover
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	rutas := make([]string, 0, len(cuerpo.Rutas))
	for _, ruta := range cuerpo.Rutas {
		limpia, err := c.guarda.Interior(ruta)
		if err != nil {
			return err
		}
		rutas = append(rutas, limpia)
	}
	destino, err := c.guarda.Dentro(cuerpo.Destino)
	if err != nil {
		return err
	}
	movidas := movimientosPrevistos(rutas, destino)
	c.mapaInmediato = mapaDeMovimientos(movidas)
	return r.escribirEnCola(w, c, tipoMover, map[string]any{"movidas": movidas}, func(ctx context.Context, c contexto) (efecto, error) {
		return r.mover(ctx, c, cuerpo)
	})
}

// mover toma la foto, apunta los cambios y mueve. La capa y la cola se
// escriben antes del disco; si éste falla, se descartan.
func (r *Rutas) mover(ctx context.Context, c contexto, cuerpo cuerpoMover) (efecto, error) {
	rutas := make([]string, 0, len(cuerpo.Rutas))
	for _, ruta := range cuerpo.Rutas {
		limpia, err := c.guarda.Interior(ruta)
		if err != nil {
			return efecto{}, err
		}
		rutas = append(rutas, limpia)
	}
	destino, err := c.guarda.Dentro(cuerpo.Destino)
	if err != nil {
		return efecto{}, err
	}
	inicio := time.Now()
	foto, err := r.fotografiar(ctx, c, rutas)
	if err != nil {
		return efecto{}, err
	}
	medida := time.Since(inicio).Milliseconds()

	previstos := movimientosPrevistos(rutas, destino)
	mapa := mapaDeMovimientos(previstos)
	conCapa, seccion := r.rutasConCapa(c, append(append([]string{}, rutas...), destino))
	cambios := make([]indice.CambioRuta, 0, len(previstos))
	for _, m := range previstos {
		cambios = append(cambios, indice.CambioRuta{Operacion: c.id, De: m.De, A: m.A})
	}
	carpetas := []string{destino}
	for _, m := range previstos {
		carpetas = append(carpetas, filepath.Dir(m.De))
	}
	p := &pendiente{
		ID: c.id, Tipo: c.tipo, Usuario: c.usuario, Seccion: seccion,
		Maquina: c.srv.MachineID, Foto: foto, Mapa: mapa, Carpetas: carpetas,
	}
	if err := r.apuntarAntesDelDisco(c, p, conCapa, cambios); err != nil {
		return efecto{}, err
	}

	movimientos, err := c.guarda.Mover(rutas, cuerpo.Destino)
	if err != nil {
		return efecto{}, r.retirarApunte(c, conCapa, seccion, err)
	}
	ef := efecto{
		detalle:   map[string]any{"movidas": movimientos, "foto_ms": medida},
		respuesta: map[string]any{"movidas": movimientos},
		carpetas:  carpetas,
		foto:      foto,
		mapa:      make(map[string]string, len(movimientos)),
		seccion:   seccion,
	}
	var padres []string
	nuevasDe := map[string][]string{}
	for _, m := range movimientos {
		ef.mapa[m.De] = m.A
		padre := filepath.Dir(m.De)
		if _, visto := nuevasDe[padre]; !visto {
			padres = append(padres, padre)
		}
		nuevasDe[padre] = append(nuevasDe[padre], m.A)
	}
	for _, padre := range padres {
		ef.inversa = append(ef.inversa, Paso{
			Tipo:   pasoMover,
			Cuerpo: aCrudo(cuerpoMover{Rutas: nuevasDe[padre], Destino: padre}),
		})
	}
	return ef, nil
}

// apuntarAntesDelDisco guarda la operación en la cola y luego en la capa. En ese
// orden: si el proceso muere entre las dos, al arrancar se ve el disco intacto y
// se descarta; al revés quedaría un cambio en la capa sin nadie que lo recuerde.
// El flujo sin cola (c.id vacío) no anota nada.
func (r *Rutas) apuntarAntesDelDisco(c contexto, p *pendiente, conCapa bool, cambios []indice.CambioRuta) error {
	if c.id == "" {
		return nil
	}
	if err := r.cola.anotar(p); err != nil {
		return err
	}
	if conCapa {
		if err := r.capa.ApuntarRutas(c.srv, p.Seccion, cambios); err != nil {
			r.cola.quitar(c.id)
			return err
		}
	}
	return nil
}

// retirarApunte deshace apuntarAntesDelDisco tras un fallo del disco y devuelve
// la causa. Si la capa no deja retirarlo, la operación se conserva marcada para
// retirarla al arrancar y el error lo dice.
func (r *Rutas) retirarApunte(c contexto, conCapa bool, seccion int64, causa error) error {
	if conCapa {
		if err := r.capa.DescartarRutas(c.srv, seccion, []string{c.id}); err != nil {
			errGuardar := r.cola.marcarDescartar(c.id)
			return errors.Join(causa, fmt.Errorf("No se pudo retirar el cambio del índice, se reintentará al arrancar: %w", err), errGuardar)
		}
	}
	r.cola.quitar(c.id)
	return causa
}

// movimientosPrevistos calcula los traslados que hará Mover, sin tocar el
// disco: se salta lo que ya está en el destino.
func movimientosPrevistos(rutas []string, destino string) []ficheros.Movimiento {
	movidas := make([]ficheros.Movimiento, 0, len(rutas))
	for _, ruta := range rutas {
		if filepath.Dir(ruta) == destino {
			continue
		}
		movidas = append(movidas, ficheros.Movimiento{De: ruta, A: filepath.Join(destino, filepath.Base(ruta))})
	}
	return movidas
}

// mapaDeMovimientos pasa los traslados a un mapa viejo → nuevo.
func mapaDeMovimientos(movidas []ficheros.Movimiento) map[string]string {
	mapa := make(map[string]string, len(movidas))
	for _, m := range movidas {
		mapa[m.De] = m.A
	}
	return mapa
}

// rutasConCapa dice si todas las rutas caen en la misma sección y devuelve su
// id. Sin capa (o con orígenes y destinos en secciones distintas) no se usa el
// camino rápido.
func (r *Rutas) rutasConCapa(c contexto, rutas []string) (bool, int64) {
	if r.capa == nil || c.id == "" {
		if s, ok := primeraSeccion(c.secciones, rutas); ok {
			return false, s.ID
		}
		return false, 0
	}
	s, ok := seccionDeRutas(c.secciones, rutas)
	if !ok {
		return false, 0
	}
	return true, s.ID
}

// primeraSeccion devuelve la primera sección que contiene alguna ruta.
func primeraSeccion(secciones []plexed.Seccion, rutas []string) (plexed.Seccion, bool) {
	for _, ruta := range rutas {
		if s, ok := plexed.SeccionDeRuta(secciones, ruta); ok {
			return s, true
		}
	}
	return plexed.Seccion{}, false
}

// borrarCarpetasRuta atiende POST /api/edicion/carpetas/borrar.
func (r *Rutas) borrarCarpetasRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	c, err := r.comprobar(req)
	if err != nil {
		return err
	}
	var cuerpo cuerpoBorrar
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	return r.escribirEnFondo(w, c, tipoBorrarCarpetas, func(context.Context) (efecto, error) {
		return borrarCarpetas(c, cuerpo)
	}, http.StatusAccepted)
}

// borrarCarpetas borra cada carpeta. Sin inversa.
func borrarCarpetas(c contexto, cuerpo cuerpoBorrar) (efecto, error) {
	borradas, err := c.guarda.BorrarCarpetas(cuerpo.Rutas)
	if err != nil {
		return efecto{}, err
	}
	ef := efecto{
		detalle:   map[string]any{"rutas": cuerpo.Rutas, "borradas": borradas},
		respuesta: map[string]any{"borradas": borradas},
		vaciar:    true,
	}
	for _, ruta := range cuerpo.Rutas {
		ef.carpetas = append(ef.carpetas, filepath.Dir(filepath.Clean(ruta)))
	}
	return ef, nil
}

// borrarSiVacia es el paso borrarCarpetaVacia del deshacer.
func borrarSiVacia(c contexto, cuerpo cuerpoRuta) (efecto, error) {
	if err := c.guarda.BorrarSiVacia(cuerpo.Ruta); err != nil {
		return efecto{}, err
	}
	return efecto{carpetas: []string{filepath.Dir(filepath.Clean(cuerpo.Ruta))}}, nil
}

// fotografiar toma la foto de identidad de las rutas, en la sección de la
// primera.
func (r *Rutas) fotografiar(ctx context.Context, c contexto, rutas []string) (*identidad.Foto, error) {
	if c.fotoPrevia != nil {
		return c.fotoPrevia, nil
	}
	if len(rutas) == 0 {
		return nil, nil
	}
	seccion, err := c.seccionDe(rutas[0])
	if err != nil {
		return nil, err
	}
	foto, err := r.identidad.Fotografiar(ctx, c.srv, seccionIndice(seccion), rutas)
	if err != nil {
		return nil, err
	}
	return &foto, nil
}
