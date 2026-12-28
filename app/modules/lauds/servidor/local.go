package servidor

import (
	"context"
	"fmt"
	"log"
	"time"

	"lauds/modules/lauds/servidor/guardia"
)

// plazoParadaLocal es lo que Parar espera a que el servidor local termine.
const plazoParadaLocal = 15 * time.Second

// OpcionesLocal es lo que la carcasa pasa para arrancar el servidor en su
// propio proceso.
type OpcionesLocal struct {
	Puerto         int
	CarpetaDatos   string
	CarpetaPublica string
	BasePlex       string // "" = sin base
	Sqlite         string // "" = sqlite3 del PATH
}

// Local es el servidor arrancado dentro de la carcasa. URL lleva el secreto de
// arranque; no se registra.
type Local struct {
	URL         string // http://127.0.0.1:<puerto>/?lauds_secreto=<secreto>
	cancelar    context.CancelFunc
	hecho       chan struct{}
	errServicio error
}

// ArrancarLocal monta la aplicación, la envuelve en la guardia y la sirve en
// 127.0.0.1:o.Puerto. Vuelve con el oyente ya abierto.
func ArrancarLocal(ctx context.Context, o OpcionesLocal) (*Local, error) {
	c := Configuracion{
		ModoLocal:      true,
		Host:           "127.0.0.1",
		Puerto:         o.Puerto,
		CarpetaDatos:   o.CarpetaDatos,
		CarpetaPublica: o.CarpetaPublica,
		BasePlex:       o.BasePlex,
		Sqlite:         o.Sqlite,
		LetrasFuera:    true,
		LaudstatsSync:  true,
	}
	secreto, err := guardia.NuevoSecreto()
	if err != nil {
		return nil, err
	}
	app, err := montar(c)
	if err != nil {
		return nil, err
	}
	app.Manejador = guardia.Nuevo(o.Puerto, secreto, app.Manejador)
	oyente, err := escuchar(c.Host, c.Puerto)
	if err != nil {
		return nil, fmt.Errorf("No se pudo abrir el puerto %d de esta máquina (%v). Otro programa puede estar usándolo: cambia «puerto» en lauds.ini", o.Puerto, err)
	}
	ctxLocal, cancelar := context.WithCancel(ctx)
	hecho := make(chan struct{})
	local := &Local{
		URL:      fmt.Sprintf("http://127.0.0.1:%d/?%s=%s", o.Puerto, guardia.ParametroSecreto, secreto),
		cancelar: cancelar,
		hecho:    hecho,
	}
	go func() {
		defer close(hecho)
		if err := servirAplicacion(ctxLocal, c, app, oyente); err != nil {
			log.Printf("servidor local: %v", err)
			local.errServicio = err
		}
	}()
	return local, nil
}

// Parar cancela el servidor y espera a que termine. Devuelve el error con el
// que dejó de servir, si lo hubo. Si vence el plazo, avisa y deja salir al
// proceso.
func (l *Local) Parar() error {
	l.cancelar()
	select {
	case <-l.hecho:
		return l.errServicio
	case <-time.After(plazoParadaLocal):
		log.Printf("parada local: el servidor no terminó en %s; se sale sin esperarlo", plazoParadaLocal)
	}
	return nil
}
