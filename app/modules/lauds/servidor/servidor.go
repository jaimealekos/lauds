package servidor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/apuntes"
	"lauds/modules/lauds/servidor/biblioteca"
	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/colecciones"
	"lauds/modules/lauds/servidor/cuenta"
	"lauds/modules/lauds/servidor/edicion"
	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/estatico"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/fechas"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/detalle"
	"lauds/modules/lauds/servidor/laudstats/inspiracion"
	"lauds/modules/lauds/servidor/laudstats/metricas"
	"lauds/modules/lauds/servidor/laudstats/periodos"
	"lauds/modules/lauds/servidor/laudstats/plexsql"
	"lauds/modules/lauds/servidor/laudstats/registro"
	laudstats "lauds/modules/lauds/servidor/laudstats/rutas"
	"lauds/modules/lauds/servidor/laudstats/sincro"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
	"lauds/modules/lauds/servidor/laudstats/tiempo"
	"lauds/modules/lauds/servidor/letras"
	"lauds/modules/lauds/servidor/listas"
	"lauds/modules/lauds/servidor/medios"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/oidas"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/plexdb"
	"lauds/modules/lauds/servidor/podcasts"
	"lauds/modules/lauds/servidor/radio"
	"lauds/modules/lauds/servidor/radio/origen"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/soulseek"
	"lauds/modules/lauds/servidor/version"
	"lauds/modules/lauds/servidor/web"
)

const (
	ficheroAjustes   = "ajustes.json"
	ficheroSesiones  = "sessions.json"
	ficheroLaudstats = "laudstats.json.gz" // el almacén de laudstats
	ficheroTiempo    = "lauds-tiempo.json" // el tiempo oído en lauds
	ficheroOidas     = "oidas.json"        // los ajustes de oídas (cheat codes)
	permisoCarpeta   = 0o777               // el de fs.mkdirSync; lo recorta la umask
	bytesPorMiB      = 1 << 20
)

// Sincronizador es lo que arrancar necesita del bucle de laudstats. Lo cumple
// *sincro.Sincronizador; las pruebas lo sustituyen por un doble (convención 5
// de servidor-base).
type Sincronizador interface {
	Bucle(ctx context.Context)
}

// Aplicacion es el servidor ya montado, todavía sin escuchar.
type Aplicacion struct {
	Manejador http.Handler      // el de NuevoManejador, con todas las partes
	Sesiones  *sesiones.Almacen // el mismo que usan las rutas
	// Radio es la API de radio y sus bucles; arrancar le pone Arrancar en
	// marcha. nil solo si Montar falló.
	Radio *radio.Rutas
	// Soulseek es la API de Soulseek y su motor; arrancar le pone Arrancar en
	// marcha. nil solo si Montar falló.
	Soulseek *soulseek.Rutas
	// Podcasts es la API de podcasts y sus bucles (el actualizador de feeds y
	// la cola de descargas); arrancar le pone Arrancar en marcha. nil solo si
	// Montar falló.
	Podcasts *podcasts.Rutas
	// Laudstats es el sincronizador de laudstats, para que arrancar le ponga
	// el bucle en marcha. nil si el almacén de laudstats no se pudo cargar.
	Laudstats Sincronizador
	// MusicBrainz es el cliente compartido por Edición y Soulseek.
	MusicBrainz *musicbrainz.Cliente
	// Edicion es la API de Edición; al parar se cierra su cola de Plex.
	Edicion *edicion.Rutas
}

// Montar prepara, en el orden de server.js, la carpeta de datos, config.json,
// ajustes.json, sessions.json, el cliente de Plex, las rutas de la API y los
// estáticos. No escucha, no arranca gorrutinas y no habla con nadie por la red.
func Montar(c Configuracion) (Aplicacion, error) {
	if err := os.MkdirAll(c.CarpetaDatos, permisoCarpeta); err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo crear la carpeta de datos %s: %w", c.CarpetaDatos, err)
	}
	idCliente, err := plex.CargarIDCliente(c.CarpetaDatos)
	if err != nil {
		return Aplicacion{}, err
	}
	rutaAjustes := filepath.Join(c.CarpetaDatos, ficheroAjustes)
	almacenAjustes := ajustes.NuevoAlmacen(rutaAjustes, ajustes.CargarAlArrancar(rutaAjustes))
	fuente := carpetas.Fuente(func() carpetas.Traductor { return almacenAjustes.Leer().Traductor() })
	almacenSesiones := sesiones.Cargar(filepath.Join(c.CarpetaDatos, ficheroSesiones))
	almacenSesiones.CookieSegura = c.CookieSegura
	propietario, err := cuenta.CargarPropietario(filepath.Join(c.CarpetaDatos, cuenta.FicheroPropietario))
	if err != nil {
		return Aplicacion{}, err
	}
	log.Printf("[sesiones] descartadas %d sesiones sin cuenta verificada", almacenSesiones.DescartarSinCuenta())
	if dueno := propietario.UUID(); dueno != "" {
		log.Printf("[sesiones] descartadas %d sesiones de otras cuentas", almacenSesiones.DescartarAjenas(dueno))
	}
	almacenTiempo, err := tiempo.Cargar(filepath.Join(c.CarpetaDatos, ficheroTiempo))
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo preparar el tiempo de escucha: %w", err)
	}
	almacenOidas, err := oidas.Cargar(filepath.Join(c.CarpetaDatos, ficheroOidas))
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudieron preparar los ajustes de oídas: %w", err)
	}

	clientePlex := plex.Nuevo(idCliente)
	basePlex := plexdb.Nueva(sqlite.Nuevo(c.Sqlite), c.BasePlex)
	lectorFechas := fechas.Nuevo(basePlex)
	almacenIndice := indice.Nuevo(clientePlex, c.CarpetaDatos)
	almacenIndice.Traductor = fuente
	// En modo local (app de Windows) manda GB_RADIO_RED_LOCAL, como siempre.
	if !c.ModoLocal {
		origen.ConfigurarRedLocal(c.RadioLocalRed)
	}

	enrutador := web.NuevoEnrutador()
	rutasRadio, err := radio.Nuevo(almacenSesiones, almacenAjustes.Leer, c.CarpetaDatos)
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo preparar la radio: %w", err)
	}
	rutasRadio.Registrar(enrutador)
	(&cuenta.Rutas{
		Plex:        clientePlex,
		Sesiones:    almacenSesiones,
		Ajustes:     almacenAjustes,
		Propietario: propietario,
		SoloPIN:     c.ModoLocal,
		Capacidades: capacidadesDe(c),
	}).Registrar(enrutador)
	// biblioteca va antes que apuntes: su Registrar crea el programador de
	// reindexados al que llama el método Reindexar que recibe apuntes.
	biblio := &biblioteca.Rutas{Plex: clientePlex, Sesiones: almacenSesiones, Indice: almacenIndice}
	biblio.Registrar(enrutador)
	rutasApuntes(almacenSesiones, clientePlex, biblio).Registrar(enrutador)
	(&listas.Rutas{Plex: clientePlex, Sesiones: almacenSesiones, Fechas: lectorFechas, Traductor: fuente}).Registrar(enrutador)
	(&colecciones.Rutas{Plex: clientePlex, Sesiones: almacenSesiones}).Registrar(enrutador)
	(&medios.Rutas{Plex: clientePlex, Sesiones: almacenSesiones, Ficheros: almacenIndice, Traductor: fuente}).Registrar(enrutador)
	rutasLetras := letras.Nuevo(almacenSesiones, clientePlex, c.LetrasFuera)
	rutasLetras.Traductor = fuente
	rutasLetras.Registrar(enrutador)
	// Fuera de montarLaudstats a propósito: la escucha tiene que funcionar
	// aunque el almacén de laudstats no cargue.
	rutasRegistro := registro.Nuevo(clientePlex, almacenSesiones)
	rutasRegistro.Indice = almacenIndice
	rutasRegistro.Tiempo = almacenTiempo
	rutasRegistro.Registrar(enrutador)
	(&oidas.Rutas{
		Almacen:  almacenOidas,
		Sesiones: almacenSesiones,
		Ajustes:  almacenAjustes.Leer,
	}).Registrar(enrutador)
	sincronizador, err := montarLaudstats(c, basePlex, enrutador, almacenSesiones, clientePlex, almacenTiempo)
	if err != nil {
		return Aplicacion{}, err
	}
	clienteMB, err := musicbrainz.Nuevo(c.CarpetaDatos)
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo preparar MusicBrainz: %w", err)
	}
	musicbrainz.NuevasRutas(clienteMB, almacenSesiones, clientePlex, almacenAjustes.Leer).Registrar(enrutador)
	rutasCaratulas := caratulas.Nuevo(caratulas.Dependencias{
		CarpetaDatos: c.CarpetaDatos,
		MusicBrainz:  clienteMB,
		Sesiones:     almacenSesiones,
		Ajustes:      almacenAjustes.Leer,
	})
	rutasCaratulas.Registrar(enrutador)
	escuchas, _ := sincronizador.(identidad.Escuchas) // nil si laudstats no cargó
	rutasEdicion, err := edicion.Nuevo(edicion.Dependencias{
		Sesiones:     almacenSesiones,
		Ajustes:      almacenAjustes.Leer,
		CarpetaDatos: c.CarpetaDatos,
		Plex:         clientePlex,
		Indice:       almacenIndice,
		Caratulas:    rutasCaratulas,
		Escuchas:     escuchas,
	})
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo preparar la edición: %w", err)
	}
	rutasEdicion.Registrar(enrutador)
	rutasSoulseek, err := soulseek.Nuevo(soulseek.Dependencias{
		Sesiones: almacenSesiones, Ajustes: almacenAjustes.Leer, CarpetaDatos: c.CarpetaDatos,
		Plex: clientePlex, Indice: almacenIndice, MusicBrainz: clienteMB,
		Caratulas:          rutasCaratulas,
		URLPruebaPuerto:    c.URLPruebaPuerto,
		MaxTamanoFichero:   int64(c.SoulseekMaxFileMiB) * bytesPorMiB,
		MaxFicherosCarpeta: c.SoulseekMaxFilesFolder,
	})
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo preparar Soulseek: %w", err)
	}
	rutasSoulseek.Registrar(enrutador)

	rutasPodcasts, err := podcasts.Nuevo(podcasts.Dependencias{
		Sesiones:     almacenSesiones,
		Ajustes:      almacenAjustes.Leer,
		CarpetaDatos: c.CarpetaDatos,
	})
	if err != nil {
		return Aplicacion{}, fmt.Errorf("no se pudo preparar los podcasts: %w", err)
	}
	rutasPodcasts.Registrar(enrutador)

	ficheros := estatico.Nuevo(c.CarpetaPublica)
	return Aplicacion{
		Manejador:   NuevoManejador(Partes{API: enrutador, Estaticos: ficheros}),
		Sesiones:    almacenSesiones,
		Radio:       rutasRadio,
		Soulseek:    rutasSoulseek,
		Podcasts:    rutasPodcasts,
		Laudstats:   sincronizador,
		MusicBrainz: clienteMB,
		Edicion:     rutasEdicion,
	}, nil
}

// rutasApuntes cablea PUT /api/apuntes/:key con el aviso de reindexado de
// biblioteca: es el método público que agrupa las reconstrucciones aplazadas,
// y biblio tiene que venir ya registrado, que es cuando existe su programador.
func rutasApuntes(almacenSesiones *sesiones.Almacen, cliente *plex.Cliente, biblio *biblioteca.Rutas) *apuntes.Rutas {
	return &apuntes.Rutas{Sesiones: almacenSesiones, Plex: cliente, Reindexar: biblio.Reindexar}
}

// montarLaudstats construye las piezas de laudstats y registra sus rutas.
// Devuelve el sincronizador para que arrancar le ponga el bucle en marcha.
//
// Si el almacén no se puede leer, laudstats DEGRADA en vez de tumbar el
// reproductor (contrato laudstats-almacen): se registra el fallo, todo
// /api/laudstats/ responde 503 y el resto de lauds arranca igual. Solo
// devuelve error lo que es un fallo de configuración y hay que corregir a
// mano.
func montarLaudstats(c Configuracion, basePlex *plexdb.Base, enrutador *web.Enrutador, almacenSesiones *sesiones.Almacen, cliente *plex.Cliente, almacenTiempo *tiempo.Almacen) (Sincronizador, error) {
	zona, err := zonaLaudstats(c.LaudstatsZona)
	if err != nil {
		return nil, err
	}
	datos, err := almacen.Cargar(filepath.Join(c.CarpetaDatos, ficheroLaudstats))
	if err != nil {
		log.Printf("[laudstats] no se pudo cargar el almacén: %v", err)
		registrarLaudstatsCaido(enrutador)
		return nil, nil
	}

	sincronizador := sincro.Nuevo(datos, plexsql.Nuevo(basePlex))
	calculadora := metricas.Nueva(zona)
	calculadora.TiempoLauds = almacenTiempo.Filas
	laudstats.Nuevo(laudstats.Dependencias{
		Almacen:        datos,
		Metricas:       calculadora,
		Detalle:        detalle.Nueva(calculadora, zona),
		Inspiracion:    inspiracion.Nueva(zona),
		Periodos:       periodos.Nueva(zona),
		Sincro:         sincronizador,
		Sesiones:       almacenSesiones,
		Loc:            zona,
		Cliente:        cliente,
		Arranque:       time.Now(),
		EstadoBasePlex: basePlex.Estado,
	}).Registrar(enrutador)
	return sincronizador, nil
}

// registrarLaudstatsCaido deja todo /api/laudstats/ respondiendo 503
// «laudstats no disponible» mientras el almacén no cargue (contrato
// laudstats-almacen): la pantalla puede decir que todavía no hay datos, cosa
// que un 404 de ruta inexistente no distingue de un fallo de programación. GET
// y POST son los únicos métodos que usa laudstats.
func registrarLaudstatsCaido(enrutador *web.Enrutador) {
	for _, metodo := range []string{http.MethodGet, http.MethodPost} {
		enrutador.Registrar(metodo, "/api/laudstats/:resto", laudstatsNoDisponible)
	}
}

// laudstatsNoDisponible es el manejador de ese 503.
func laudstatsNoDisponible(w http.ResponseWriter, r *http.Request, p web.Params) error {
	return fallo.Nuevo(http.StatusServiceUnavailable, "laudstats no disponible")
}

// zonaLaudstats resuelve GB_LAUDSTATS_TZ: vacía es la del sistema y un nombre
// que la base de zonas no conozca es un error de configuración.
func zonaLaudstats(nombre string) (*time.Location, error) {
	if nombre == "" {
		return time.Local, nil
	}
	zona, err := time.LoadLocation(nombre)
	if err != nil {
		return nil, fmt.Errorf("GB_LAUDSTATS_TZ=%q no es una zona horaria conocida: pon un nombre IANA como Europe/Madrid o déjala sin poner para usar la del sistema: %w", nombre, err)
	}
	return zona, nil
}

// Plazos y topes del http.Server: los valores por defecto del servidor HTTP de
// Node 22 que tienen equivalente en Go, y la espera de la parada.
const (
	PlazoCabeceras = 60 * time.Second // ReadHeaderTimeout: headersTimeout
	PlazoInactiva  = 5 * time.Second  // IdleTimeout: keepAliveTimeout
	TopeCabeceras  = 16 << 10         // MaxHeaderBytes: maxHeaderSize
	PlazoParada    = 5 * time.Second  // espera a las peticiones al parar

	// PlazoParadaLocal es lo que espera el modo local a las peticiones en curso
	// al parar. Hay un solo usuario en la máquina y el audio en streaming es
	// una petición que no termina: cortarlo al salir es lo esperado, y esperar
	// PlazoParada retrasaría el cierre varios segundos.
	PlazoParadaLocal = 300 * time.Millisecond
)

// NuevoServidor crea el http.Server que atiende con manejador.
func NuevoServidor(manejador http.Handler) *http.Server {
	return &http.Server{
		Handler:           manejador,
		ReadHeaderTimeout: PlazoCabeceras,
		IdleTimeout:       PlazoInactiva,
		MaxHeaderBytes:    TopeCabeceras,
	}
}

// Escuchar abre host:puerto. Con una IPv4 literal (0.0.0.0 incluida) escucha
// solo en IPv4, como server.listen de Node.
func Escuchar(host string, puerto int) (net.Listener, error) {
	return net.Listen(redPara(host), net.JoinHostPort(host, strconv.Itoa(puerto)))
}

// redPara elige la red de net.Listen: "tcp4" con una IPv4 literal y "tcp" en
// cualquier otro caso. Con un nombre o "::" deja que Go elija, como el
// dns.lookup de Node.
func redPara(host string) string {
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		return "tcp4"
	}
	return "tcp"
}

// LineaDeArranque es lo que server.js registra al empezar a escuchar.
func LineaDeArranque(c Configuracion) string {
	return fmt.Sprintf("%s v%s escuchando en http://%s:%d  (datos en %s)",
		version.Nombre, version.Numero, c.Host, c.Puerto, c.CarpetaDatos)
}

// ServirHastaParar atiende en oyente con app.Manejador, y guarda las sesiones
// cada sesiones.IntervaloGuardado, hasta que ctx termina; entonces deja de
// aceptar, espera a las peticiones en curso como mucho plazoParada, corta las
// que queden y guarda las sesiones por última vez. Devuelve nil si paró por
// ctx y un error si el servidor dejó de atender por otra causa.
func ServirHastaParar(ctx context.Context, oyente net.Listener, app Aplicacion, plazoParada time.Duration) error {
	servidor := NuevoServidor(app.Manejador)

	vigilancia, pararVigilancia := context.WithCancel(context.Background())
	var espera sync.WaitGroup
	espera.Add(1)
	go func() {
		defer espera.Done()
		app.Sesiones.Vigilar(vigilancia)
	}()

	resultado := make(chan error, 1)
	go func() {
		resultado <- servidor.Serve(oyente)
	}()

	select {
	case err := <-resultado:
		pararVigilancia()
		espera.Wait()
		if app.Edicion != nil {
			app.Edicion.Cerrar()
		}
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	fin, cancelar := context.WithTimeout(context.Background(), plazoParada)
	defer cancelar()
	if err := servidor.Shutdown(fin); err != nil {
		log.Printf("parada: las peticiones en curso no terminaron en %s; se cortan", plazoParada)
		servidor.Close()
	}
	pararVigilancia()
	espera.Wait()
	if app.Edicion != nil {
		app.Edicion.Cerrar()
	}
	return nil
}
