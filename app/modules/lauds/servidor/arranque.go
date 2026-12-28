// El servidor de lauds en Go sustituye al de Node (server/server.js, commit
// 37ba733) sin que el navegador note el cambio. main solo lee el entorno,
// monta los paquetes, escucha y para en orden; el binario para el NAS lo
// produce construir.ps1.
package servidor

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"lauds/modules/lauds/servidor/soulseek"
)

// plazoParadaSoulseek es lo que se espera a que el motor de Soulseek termine
// de cerrar conexiones y ficheros antes de salir.
const plazoParadaSoulseek = 10 * time.Second

// esperarSoulseek espera a que Soulseek acabe tras cancelarse su contexto, con
// plazo: si no acaba, avisa al registro y deja salir al proceso.
func esperarSoulseek(s *soulseek.Rutas) {
	hecho := make(chan struct{})
	go func() {
		s.Esperar()
		close(hecho)
	}()
	select {
	case <-hecho:
	case <-time.After(plazoParadaSoulseek):
		log.Printf("[soulseek] el motor no terminó en %s: se sale sin esperarlo", plazoParadaSoulseek)
	}
}

// Principal es el punto de entrada: sin fecha en el registro (la pone systemd),
// para con SIGINT y SIGTERM, y sale con 1 si arrancar falla. Todo lo demás
// vive en arrancar para poder probarlo.
func Principal() {
	log.SetFlags(0)
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()
	if err := arrancar(ctx); err != nil {
		log.Fatal(err)
	}
}

// montar es Montar y escuchar es Escuchar; las pruebas los sustituyen para
// colar dobles en la aplicación y para quedarse con el oyente y poder matarlo
// (convención 5 de servidor-base).
var (
	montar   = Montar
	escuchar = Escuchar
)

// arrancar encadena la configuración, el montaje, la escucha y el servicio
// hasta que ctx termina, en ese orden y devolviendo el primer error.
func arrancar(ctx context.Context) error {
	ejecutable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("no se pudo averiguar la carpeta del ejecutable: %w", err)
	}
	c, err := LeerConfiguracion(os.Getenv, filepath.Dir(ejecutable))
	if err != nil {
		return err
	}
	app, err := montar(c)
	if err != nil {
		return err
	}
	oyente, err := escuchar(c.Host, c.Puerto)
	if err != nil {
		return err
	}
	return servirAplicacion(ctx, c, app, oyente)
}

// ArrancarBucles arranca la radio, Soulseek, podcasts y el bucle de laudstats
// con ctx, sin escuchar ni esperar. Devuelve esperar, que espera a que vuelvan
// el bucle de laudstats y Soulseek una vez cancelado ctx.
//
// El bucle de laudstats es la única gorrutina que no arranca Montar: la primera
// pasada es completa y se corta cuando termina su contexto. Se espera a que
// vuelva antes de salir, para no dejar una sincronización a medio escribir con
// su fichero temporal suelto. Ese contexto es propio y se cancela al volver del
// servicio: ServirHastaParar también vuelve con ctx vivo si el oyente muere, y
// esperar entonces a un bucle que solo se corta con ctx colgaría el proceso con
// el puerto cogido.
func (c Configuracion) ArrancarBucles(ctx context.Context, app Aplicacion) (esperar func()) {
	// La radio poda su historial y cierra sus flujos con el mismo contexto
	// derivado: se cancela al volver del servicio, no solo al apagar el proceso.
	if app.Radio != nil {
		app.Radio.Arrancar(ctx)
	}
	if app.Soulseek != nil {
		app.Soulseek.Arrancar(ctx)
	}
	if app.Podcasts != nil {
		app.Podcasts.Arrancar(ctx)
	}
	bucle := make(chan struct{})
	// En local, sin base de Plex ni sqlite3 no hay nada que sincronizar: el
	// bucle no gira ni llena el registro.
	if app.Laudstats != nil && c.LaudstatsSync && (!c.ModoLocal || capacidadesDe(c).Laudstats) {
		go func() {
			defer close(bucle)
			app.Laudstats.Bucle(ctx)
		}()
	} else {
		close(bucle)
	}
	return func() {
		<-bucle
		if app.Soulseek != nil {
			esperarSoulseek(app.Soulseek)
		}
	}
}

// servirAplicacion arranca los bucles de la aplicación y atiende en oyente
// hasta que ctx termina. Es la parte de arrancar que comparten el binario del
// servidor y el modo local.
func servirAplicacion(ctx context.Context, c Configuracion, app Aplicacion, oyente net.Listener) error {
	log.Print(LineaDeArranque(c))
	// En local, sin base de Plex lo normal es no tenerla: el aviso no ayuda y
	// llenaría el registro del .exe público.
	if !c.ModoLocal {
		if aviso := avisoBasePlex(c); aviso != "" {
			log.Print(aviso)
		}
	}
	ctxBucle, cancelarBucle := context.WithCancel(ctx)
	defer cancelarBucle()
	esperar := c.ArrancarBucles(ctxBucle, app)
	plazoParada := PlazoParada
	if c.ModoLocal {
		plazoParada = PlazoParadaLocal
	}
	errServicio := ServirHastaParar(ctx, oyente, app, plazoParada)
	cancelarBucle()
	esperar()
	return errServicio
}
