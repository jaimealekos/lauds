package soulseek

import (
	"context"
	"fmt"
	"time"

	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
	"lauds/modules/lauds/servidor/soulseek/red"
	"lauds/modules/lauds/servidor/soulseek/sesion"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
)

// carpetas pide a un par la lista entera de una carpeta (T49); *descargas.Gestor
// lo cumple y las pruebas lo sustituyen por un par falso.
type carpetas interface {
	FolderContents(ctx context.Context, usuario, carpeta string) ([]protocolo.Carpeta, error)
}

// buscador es lo que se usa de *busqueda.Buscador; las pruebas inyectan uno
// que devuelve resultados fijos.
type buscador interface {
	Lanzar(consulta string) (string, error)
	LanzarLibre(consulta string) (string, error)
	Ver(id string) (busqueda.Instantanea, error)
	Esperar(ctx context.Context, id string) (busqueda.Instantanea, error)
	Activas() int
	Borrar(id string)
	Cerrar()
}

// motor es la parte que habla con Soulseek: existe mientras el módulo está
// encendido y hay cuenta completa.
type motor struct {
	puerto    int            // soulseekPuerto con el que se montó
	cuenta    cuentaSoulseek // la última cuenta dada a la sesión
	sesion    *sesion.Sesion
	red       *red.Red
	buscador  buscador
	descargas *descargas.Gestor
	contenido carpetas // normalmente descargas; inyectable en pruebas
	cancelar  context.CancelFunc

	// Estado del modo Hit&Run, bajo el cerrojo de Rutas.mu.
	modo              string    // último modo aplicado (siempre|hitrun)
	ultimaActividad   time.Time // última petición que necesitó la red
	desconectadoAMano bool      // POST desconectar: no reconectar solo
	// abiertaAMano: la conexión la pidió POST conectar; Hit&Run no la corta por
	// inactividad, solo POST desconectar (tarea 58).
	abiertaAMano bool
}

// adaptadorDescargas pone a *descargas.Gestor la forma de trabajos.Descargas.
type adaptadorDescargas struct {
	gestor *descargas.Gestor
}

// Encolar cumple trabajos.Descargas. Con error devuelve una interfaz nil.
func (a adaptadorDescargas) Encolar(ctx context.Context, usuario, rutaRed, rutaLocal string, tamano int64) (trabajos.Descarga, error) {
	d, err := a.gestor.Encolar(ctx, usuario, rutaRed, rutaLocal, tamano)
	if err != nil {
		return nil, err
	}
	return d, nil
}

// FolderContents cumple trabajos.Descargas.
func (a adaptadorDescargas) FolderContents(ctx context.Context, usuario, carpeta string) ([]protocolo.Carpeta, error) {
	return a.gestor.FolderContents(ctx, usuario, carpeta)
}

// aplicar lleva el motor a lo que piden los ajustes y la cuenta: lo para, lo
// monta o lo remonta si cambió el puerto. No hace nada hasta Arrancar ni tras
// acabar su contexto.
func (r *Rutas) aplicar() {
	r.aplicarMu.Lock()
	defer r.aplicarMu.Unlock()
	r.aplicarConCerrojo()
}

// aplicarConCerrojo es aplicar con aplicarMu ya tomado. Si el motor sigue
// siendo válido pero la cuenta cambió, se la pasa a la sesión.
func (r *Rutas) aplicarConCerrojo() {
	aj := r.ajustes()

	r.mu.Lock()
	ctx := r.ctx
	if ctx == nil || ctx.Err() != nil {
		r.mu.Unlock()
		return
	}
	r.aplicadoActivo, r.aplicadoPuerto = aj.SoulseekActivo, aj.SoulseekPuerto
	cuenta := r.cuenta
	deseado := aj.SoulseekActivo && cuenta.completa()
	actual := r.motor
	r.errMontaje = ""
	if actual != nil && (!deseado || actual.puerto != aj.SoulseekPuerto) {
		r.motor = nil
	} else if actual != nil {
		cambiada := actual.cuenta != cuenta
		actual.cuenta = cuenta
		r.mu.Unlock()
		if cambiada {
			actual.sesion.CambiarCuenta(cuenta.Usuario, cuenta.Contrasena)
		}
		return
	}
	r.mu.Unlock()

	if actual != nil {
		r.pararEste(actual)
	}
	if deseado {
		r.montar(ctx, aj.SoulseekPuerto, cuenta)
	}
}

// montar crea y arranca el motor con el orden de slsk-red: la red antes que la
// sesión. Si no se puede abrir el puerto, guarda el error y no hay motor.
func (r *Rutas) montar(ctx context.Context, puerto int, c cuentaSoulseek) {
	mctx, cancelar := context.WithCancel(ctx)
	modo := r.ajustes().SoulseekModo
	var rd *red.Red
	s := sesion.Nueva(sesion.Opciones{
		Usuario:       c.Usuario,
		Contrasena:    c.Contrasena,
		Direccion:     r.direccion,
		Marcar:        r.marcar,
		PuertoEscucha: func() uint32 { return uint32(rd.Puerto()) },
		// En Hit&Run la sesión nace desconectada: conectará asegurar.
		EmpezarDesconectada: modo == modoHitRun,
		// Cualquier desconexión para los trabajos que necesitan la red y
		// cualquier conexión los vuelve a poner en marcha.
		AlCambiar: func(estado sesion.Conexion, _ string) {
			if estado == sesion.Conectado {
				r.trabajos.ReanudarRed()
				return
			}
			r.trabajos.PausarRed()
		},
	})
	rd = red.Nueva(red.Opciones{Servidor: s, Puerto: puerto, IntentosPuerto: intentosPuerto, Escuchar: r.escuchar})
	if _, err := rd.Arrancar(mctx); err != nil {
		rd.Cerrar()
		cancelar()
		r.mu.Lock()
		r.errMontaje = fmt.Sprintf("No se pudo abrir el puerto de Soulseek (%d–%d): %v", puerto, puerto+intentosPuerto, err)
		r.mu.Unlock()
		return
	}
	s.Arrancar(mctx)
	buscar := busqueda.Nuevo(busqueda.Opciones{Servidor: s, Peers: rd, MaxActivas: maxBusquedas,
		// Los segundos de escucha se leen de los ajustes vivos en cada búsqueda.
		DuracionDe: func() time.Duration {
			return time.Duration(r.ajustes().SoulseekSegundosBusqueda) * time.Second
		}})
	buscar.Arrancar(mctx)
	gestor := descargas.Nuevo(descargas.Opciones{Red: rd, MaxTamanoFichero: r.maxTamanoFichero})
	gestor.Arrancar(mctx)
	// En Hit&Run no hay sesión todavía: los trabajos guardados esperan a que
	// alguien pida la conexión.
	if modo == modoHitRun {
		r.trabajos.PausarRed()
	}
	r.trabajos.Arrancar(mctx, trabajos.Red{
		Descargas: adaptadorDescargas{gestor: gestor},
		Buscador:  buscar,
		Proponer:  r.proponerTrabajo,
	})
	r.mu.Lock()
	r.motor = &motor{puerto: puerto, cuenta: c, sesion: s, red: rd, buscador: buscar, descargas: gestor, contenido: gestor, cancelar: cancelar,
		modo: modo, ultimaActividad: r.ahora()}
	r.mu.Unlock()
}

// pararMotor saca el motor actual (si lo hay) y lo para.
func (r *Rutas) pararMotor() {
	r.aplicarMu.Lock()
	defer r.aplicarMu.Unlock()
	r.mu.Lock()
	m := r.motor
	r.motor = nil
	r.mu.Unlock()
	if m != nil {
		r.pararEste(m)
	}
}

// pararEste para un motor ya sacado de r.motor, en orden inverso al montaje, y
// olvida las pistas de las búsquedas. Sin el cerrojo de mu tomado.
func (r *Rutas) pararEste(m *motor) {
	r.trabajos.Detener()
	m.buscador.Cerrar()
	m.descargas.Cerrar()
	m.sesion.Parar()
	m.red.Cerrar()
	m.cancelar()
	r.mu.Lock()
	r.pistas = map[string][]puntuacion.PistaEsperada{}
	r.mu.Unlock()
}

// desconectar cierra la sesión con el servidor de Soulseek y todas las
// conexiones P de pares, que ya no sirven sin conexión. No toca las F en curso
// (son de las descargas). Es el punto único de desconexión (a mano y Hit&Run).
func (m *motor) desconectar() {
	m.red.CerrarConexionesPares()
	m.sesion.Desconectar()
}

// motorActual devuelve el motor en marcha, o nil.
func (r *Rutas) motorActual() *motor {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.motor
}
