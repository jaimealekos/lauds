// Los ajustes de toda la instalación, validados y fundidos sin tocar disco.
//
// lauds tiene una sola cuenta de Plex, así que los ajustes son uno para toda la
// instalación y no por usuario. El almacén es `DATA_DIR/ajustes.json`: lo lee
// `CargarAlArrancar` al arrancar y lo escribe el `Almacen`; aquí viven las
// operaciones puras que deciden QUÉ se guarda y qué se carga al arrancar.
//
// `Fundir` es la única puerta de entrada al fichero: valida TODAS las claves de
// golpe y, si algo no vale, devuelve error sin tocar los actuales. Así el `PUT`
// no puede guardar a medias —ni media clave ni un valor a medio validar—.
// Tampoco muta `actuales`: devuelve un objeto nuevo. Un cuerpo vacío es error,
// no una operación que no hace nada. Porta server/ajustes.js.
package ajustes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
)

// Ajustes es el objeto entero de la instalación, en el orden de la tabla de
// ajustes.js.
type Ajustes struct {
	SiempreEncima               bool `json:"siempreEncima"`
	BuscarMusicaNuevaAlArrancar bool `json:"buscarMusicaNuevaAlArrancar"`
	// BandejaSistema es la opción de la carcasa de Windows «Funcionar en la
	// bandeja del sistema»: con ella puesta, cerrar la ventana la oculta junto
	// al reloj en vez de terminar. En el navegador y en el móvil no se usa.
	BandejaSistema             bool   `json:"bandejaSistema"`
	RadioActivo                bool   `json:"radioActivo"`
	RadioMinutosDirecto        int    `json:"radioMinutosDirecto"`
	RadioDiasHistorial         int    `json:"radioDiasHistorial"`
	RadioEnInicio              bool   `json:"radioEnInicio"`
	RadioTiempoEnLaudstats     bool   `json:"radioTiempoEnLaudstats"`
	EdicionActivo              bool   `json:"edicionActivo"`
	SoulseekActivo             bool   `json:"soulseekActivo"`
	SoulseekPuerto             int    `json:"soulseekPuerto"`
	SoulseekCalidad            string `json:"soulseekCalidad"`
	SoulseekModo               string `json:"soulseekModo"`
	SoulseekMinutosInactividad int    `json:"soulseekMinutosInactividad"`
	SoulseekEtiquetar          bool   `json:"soulseekEtiquetar"`
	SoulseekCarpetaDescargas   string `json:"soulseekCarpetaDescargas"`
	SoulseekSegundosBusqueda   int    `json:"soulseekSegundosBusqueda"`
	// Apuntes es el módulo opcional «Apuntes» (playlists de trabajo aparte).
	// ApuntesActivo es su interruptor y ApuntesClaves la lista de ratingKeys de
	// las playlists marcadas; la marca vive en lauds, no en Plex.
	ApuntesActivo bool    `json:"apuntesActivo"`
	ApuntesClaves []int64 `json:"apuntesClaves"`
	// Podcasts es el módulo opcional «Podcasts». PodcastsActivo es su
	// interruptor; PodcastsMinutosRefresco cada cuántos minutos se leen los
	// feeds; PodcastsCarpetaDescargas es la carpeta de descargas ("" = la de
	// por defecto del módulo); PodcastsEnInicio, PodcastsCuentaEnMenu y
	// PodcastsTiempoEnLaudstats deciden si aparece en Inicio, si el menú
	// muestra el globo de episodios nuevos y si sus horas cuentan en laudstats.
	PodcastsActivo            bool   `json:"podcastsActivo"`
	PodcastsMinutosRefresco   int    `json:"podcastsMinutosRefresco"`
	PodcastsCarpetaDescargas  string `json:"podcastsCarpetaDescargas"`
	PodcastsEnInicio          bool   `json:"podcastsEnInicio"`
	PodcastsCuentaEnMenu      bool   `json:"podcastsCuentaEnMenu"`
	PodcastsTiempoEnLaudstats bool   `json:"podcastsTiempoEnLaudstats"`
	// MostrarReproducciones añade a toda tabla de pistas la columna con las
	// veces que se ha oído cada una. Apagada por defecto.
	MostrarReproducciones bool `json:"mostrarReproducciones"`
	// CheatCodes deja cambiar el número de oídas de una pista desde la tabla;
	// el cambio vive en lauds y no toca Plex. Apagada por defecto.
	CheatCodes bool `json:"cheatCodes"`
	// EdicionCarpetas asocia cada carpeta de música tal como la dice Plex con
	// la misma carpeta vista desde este equipo. Nunca es nil.
	EdicionCarpetas []carpetas.Par `json:"edicionCarpetas"`
	// OrdenInicio es el orden de los grupos del Inicio; lista vacía es el orden
	// por defecto. Solo admite podcasts, recientes, radio y armario. Nunca es
	// nil.
	OrdenInicio []string `json:"ordenInicio"`
	// AtajoVentana es el atajo global de la carcasa para mostrar u ocultar la
	// ventana del .exe, como «Ctrl+Alt+L». "" es sin atajo. Se valida con
	// atajoVentana; solo lo aplica la carcasa de Windows.
	AtajoVentana string `json:"atajoVentana"`
}

// Traductor devuelve el traductor de rutas de Edición construido con las
// carpetas guardadas.
func (a Ajustes) Traductor() carpetas.Traductor {
	return carpetas.Nuevo(a.EdicionCarpetas)
}

// PuertoSoulseekMinimo y PuertoSoulseekMaximo acotan el puerto de escucha del
// módulo Soulseek. Exportadas: las usa soulseek-rutas.
const (
	PuertoSoulseekMinimo = 1024
	PuertoSoulseekMaximo = 65535
)

// CalidadesSoulseek son las calidades admitidas, en el orden de los mensajes de
// error. Exportada: la usa soulseek-opciones.
var CalidadesSoulseek = []string{"flac", "flacPreferido", "cualquiera"}

// ModosSoulseek son los modos de conexión admitidos. Exportada: la usa
// soulseek-rutas para decidir cuándo conectar.
var ModosSoulseek = []string{"siempre", "hitrun"}

// MinutosInactividadMinimo y MinutosInactividadMaximo acotan los minutos sin
// actividad del modo «hitrun» antes de desconectar.
const (
	MinutosInactividadMinimo = 1
	MinutosInactividadMaximo = 120
)

// SegundosBusquedaMinimo y SegundosBusquedaMaximo acotan los segundos que una
// búsqueda de disco escucha respuestas.
const (
	SegundosBusquedaMinimo = 5
	SegundosBusquedaMaximo = 120
)

// MinutosDirectoValidos son los minutos de búfer que admite la pausa en
// directo. Exportada porque radio-rutas la usa para validar por su cuenta.
var MinutosDirectoValidos = []int{5, 10, 15, 30, 45, 60, 90, 120}

// DiasHistorialValidos son los días de retención que admite el historial.
var DiasHistorialValidos = []int{3, 7, 14, 30, 60, 90, 180, 365}

// PodcastsMinutosRefrescoMinimo y PodcastsMinutosRefrescoMaximo acotan cada
// cuántos minutos se leen los feeds de podcasts. Exportadas: las usa
// podcasts-rutas para decidir el bucle de refresco.
const (
	PodcastsMinutosRefrescoMinimo = 15
	PodcastsMinutosRefrescoMaximo = 1440
)

// AvisoCola es la cola común de todos los avisos de carga: qué se hace y cuándo
// se corrige solo. Delante va siempre `ajustes.json:`.
const AvisoCola = "; se usan los valores por defecto hasta que se guarde un ajuste desde la pantalla de configuración, que reescribe el fichero"

// clavesValidas es la lista de claves válidas, en un solo sitio, para los
// mensajes de error.
const clavesValidas = "siempreEncima, buscarMusicaNuevaAlArrancar, bandejaSistema, atajoVentana, radioActivo, radioMinutosDirecto, radioDiasHistorial, radioEnInicio, radioTiempoEnLaudstats, edicionActivo, soulseekActivo, soulseekPuerto, soulseekCalidad, soulseekModo, soulseekMinutosInactividad, soulseekEtiquetar, soulseekCarpetaDescargas, soulseekSegundosBusqueda, apuntesActivo, apuntesClaves, podcastsActivo, podcastsMinutosRefresco, podcastsCarpetaDescargas, podcastsEnInicio, podcastsCuentaEnMenu, podcastsTiempoEnLaudstats, mostrarReproducciones, cheatCodes, edicionCarpetas, ordenInicio"

// maxIndice es el mayor entero que JavaScript trata como índice de lista en
// Object.keys (2^32 - 2); a partir de ahí la clave va en el orden de inserción.
const maxIndice = 4294967294

// PorDefecto equivale a porDefecto(): una copia nueva con los ajustes de
// arranque (radio apagado, 30 minutos de directo, 14 días de historial, radio
// visible en Inicio y en laudstats, Edición apagada, Soulseek apagado en el
// puerto 2234, calidad flacPreferido, etiquetado activo y descargas
// automáticas; Podcasts apagado, refresco cada 60 minutos, carpeta de
// descargas por defecto, visible en Inicio, con contador en el menú y en
// laudstats).
func PorDefecto() Ajustes {
	return Ajustes{
		RadioMinutosDirecto:        30,
		RadioDiasHistorial:         14,
		RadioEnInicio:              true,
		RadioTiempoEnLaudstats:     true,
		SoulseekPuerto:             2234,
		SoulseekCalidad:            "flacPreferido",
		SoulseekModo:               "siempre",
		SoulseekMinutosInactividad: 5,
		SoulseekEtiquetar:          true,
		SoulseekCarpetaDescargas:   "",
		SoulseekSegundosBusqueda:   20,
		ApuntesClaves:              []int64{},
		EdicionCarpetas:            []carpetas.Par{},
		OrdenInicio:                []string{},
		PodcastsMinutosRefresco:    60,
		PodcastsEnInicio:           true,
		PodcastsCuentaEnMenu:       true,
		PodcastsTiempoEnLaudstats:  true,
	}
}

// Fundir equivale a fundir(actuales, JSON.parse(recibido)). recibido es texto
// JSON válido (quien llama ya lo comprobó). No modifica actuales. Reproduce el
// orden de Object.keys, porque el primer error que se encuentra es el que se
// devuelve.
func Fundir(actuales Ajustes, recibido []byte) (Ajustes, error) {
	decodificador := json.NewDecoder(bytes.NewReader(recibido))

	// Un cuerpo que no sea un objeto JSON es error antes de mirar claves.
	primer, err := decodificador.Token()
	if err != nil {
		return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
	}
	if delim, ok := primer.(json.Delim); !ok || delim != '{' {
		return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
	}

	// Los pares, en orden de primera aparición; una clave repetida se queda en
	// su posición con el valor de la última.
	pares := make([]par, 0)
	posicion := make(map[string]int)
	for decodificador.More() {
		token, err := decodificador.Token()
		if err != nil {
			return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
		}
		clave, ok := token.(string)
		if !ok {
			return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
		}
		var crudo json.RawMessage
		if err := decodificador.Decode(&crudo); err != nil {
			return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
		}
		var valor any
		if err := json.Unmarshal(crudo, &valor); err != nil {
			return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
		}
		if i, existe := posicion[clave]; existe {
			pares[i].valor = valor
		} else {
			posicion[clave] = len(pares)
			pares = append(pares, par{clave: clave, valor: valor})
		}
	}
	if token, err := decodificador.Token(); err != nil {
		return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
	} else if delim, ok := token.(json.Delim); !ok || delim != '}' {
		return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
	}
	// El cuerpo entero tiene que ser el objeto: nada detrás.
	if _, err := decodificador.Token(); err != io.EOF {
		return Ajustes{}, errors.New("Los ajustes tienen que ser un objeto JSON")
	}

	if len(pares) == 0 {
		return Ajustes{}, fmt.Errorf("No llega ninguna clave; las válidas son: %s", clavesValidas)
	}

	resultado := actuales
	for _, i := range ordenDeClaves(pares) {
		p := pares[i]
		switch p.clave {
		case "siempreEncima":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.SiempreEncima = valor
		case "buscarMusicaNuevaAlArrancar":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.BuscarMusicaNuevaAlArrancar = valor
		case "bandejaSistema":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.BandejaSistema = valor
		case "atajoVentana":
			valor, err := atajoVentana(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.AtajoVentana = valor
		case "radioActivo":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.RadioActivo = valor
		case "radioMinutosDirecto":
			valor, err := enteroDeLista(p.clave, p.valor, MinutosDirectoValidos)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.RadioMinutosDirecto = valor
		case "radioDiasHistorial":
			valor, err := enteroDeLista(p.clave, p.valor, DiasHistorialValidos)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.RadioDiasHistorial = valor
		case "radioEnInicio":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.RadioEnInicio = valor
		case "radioTiempoEnLaudstats":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.RadioTiempoEnLaudstats = valor
		case "edicionActivo":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.EdicionActivo = valor
		case "soulseekActivo":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.SoulseekActivo = valor
		case "soulseekPuerto":
			valor, err := puertoSoulseek(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.SoulseekPuerto = valor
		case "soulseekCalidad":
			valor, err := calidadSoulseek(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.SoulseekCalidad = valor
		case "soulseekModo":
			valor, err := modoSoulseek(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.SoulseekModo = valor
		case "soulseekMinutosInactividad":
			valor, err := minutosInactividad(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.SoulseekMinutosInactividad = valor
		case "soulseekEtiquetar":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.SoulseekEtiquetar = valor
		case "soulseekCarpetaDescargas":
			valor, err := rutaDescargas(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.SoulseekCarpetaDescargas = valor
		case "soulseekSegundosBusqueda":
			valor, err := segundosBusqueda(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.SoulseekSegundosBusqueda = valor
		case "apuntesActivo":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.ApuntesActivo = valor
		case "apuntesClaves":
			valor, err := clavesApuntes(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.ApuntesClaves = valor
		case "podcastsActivo":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.PodcastsActivo = valor
		case "podcastsMinutosRefresco":
			valor, err := minutosRefresco(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.PodcastsMinutosRefresco = valor
		case "podcastsCarpetaDescargas":
			valor, err := rutaDescargas(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.PodcastsCarpetaDescargas = valor
		case "podcastsEnInicio":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.PodcastsEnInicio = valor
		case "podcastsCuentaEnMenu":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.PodcastsCuentaEnMenu = valor
		case "podcastsTiempoEnLaudstats":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.PodcastsTiempoEnLaudstats = valor
		case "mostrarReproducciones":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.MostrarReproducciones = valor
		case "cheatCodes":
			valor, ok := p.valor.(bool)
			if !ok {
				return Ajustes{}, fmt.Errorf("«%s» tiene que ser booleano, no %s", p.clave, tipoDe(p.valor))
			}
			resultado.CheatCodes = valor
		case "edicionCarpetas":
			valor, err := paresCarpetas(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.EdicionCarpetas = valor
		case "ordenInicio":
			valor, err := ordenInicio(p.clave, p.valor)
			if err != nil {
				return Ajustes{}, err
			}
			resultado.OrdenInicio = valor
		default:
			return Ajustes{}, fmt.Errorf("La clave «%s» no existe; las válidas son: %s", p.clave, clavesValidas)
		}
	}
	return resultado, nil
}

// DesdeFichero equivale a desdeFichero(texto): existe=false es el null de
// JavaScript (no hay fichero). Devuelve el aviso o "" si no hay. Nunca falla:
// sin fichero, o con uno que no cuadra, devuelve los valores por defecto.
func DesdeFichero(texto []byte, existe bool) (Ajustes, string) {
	if !existe {
		return PorDefecto(), ""
	}

	var v any
	if err := json.Unmarshal(texto, &v); err != nil {
		return PorDefecto(), fmt.Sprintf("ajustes.json: no es JSON válido (%s)%s", err.Error(), AvisoCola)
	}
	if _, ok := v.(map[string]any); !ok {
		return PorDefecto(), fmt.Sprintf("ajustes.json: no contiene un objeto sino %s%s", tipoDe(v), AvisoCola)
	}
	objeto := v.(map[string]any)
	if len(objeto) == 0 {
		// Un fichero con `{}` significa «todo por defecto»: la regla de Fundir
		// —un PUT sin claves es error— no aplica al cargar del disco.
		return PorDefecto(), ""
	}
	// Un ajustes.json viejo puede traer `arranqueWindows`; se quita al cargar para que Fundir no lo rechace y se pierdan todos los ajustes.
	if _, hay := objeto["arranqueWindows"]; hay {
		delete(objeto, "arranqueWindows")
		if len(objeto) == 0 {
			return PorDefecto(), ""
		}
		limpio, err := json.Marshal(objeto)
		if err != nil {
			return PorDefecto(), fmt.Sprintf("ajustes.json: %s%s", err.Error(), AvisoCola)
		}
		texto = limpio
	}

	nuevos, err := Fundir(PorDefecto(), texto)
	if err != nil {
		return PorDefecto(), fmt.Sprintf("ajustes.json: %s%s", err.Error(), AvisoCola)
	}
	// Edición sin carpetas no tiene nada que hacer: se apaga al cargar para no
	// dejar la instalación con un módulo encendido que no puede funcionar.
	if nuevos.EdicionActivo && len(nuevos.EdicionCarpetas) == 0 {
		nuevos.EdicionActivo = false
		return nuevos, "ajustes.json: Edición se apaga porque no tiene carpetas de música; indícalas en Ajustes › Sonido › Módulos › Edición"
	}
	return nuevos, ""
}

// CargarAlArrancar equivale a cargarAlArrancar con la lectura de server.js: lee
// ruta, registra los avisos y nunca falla.
func CargarAlArrancar(ruta string) Ajustes {
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			ajustes, _ := DesdeFichero(nil, false)
			return ajustes
		}
		log.Printf("ajustes.json: no se pudo leer (%s); se usan los valores por defecto", err.Error())
		return PorDefecto()
	}

	ajustes, aviso := DesdeFichero(datos, true)
	if aviso != "" {
		log.Print(aviso)
	}
	return ajustes
}

// Almacen guarda los ajustes en memoria y en ruta (ajustes.json). El mutex
// protege los actuales y la escritura: dos PUT seguidos no se pisan en disco.
type Almacen struct {
	mu       sync.Mutex
	ruta     string
	actuales Ajustes
}

// NuevoAlmacen crea el almacén con la ruta del fichero y los ajustes leídos al
// arrancar.
func NuevoAlmacen(ruta string, iniciales Ajustes) *Almacen {
	return &Almacen{ruta: ruta, actuales: iniciales}
}

// Leer devuelve los ajustes actuales (GET /api/ajustes).
func (a *Almacen) Leer() Ajustes {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.actuales
}

// Cambiar funde recibido sobre los actuales, los guarda y devuelve los nuevos
// (PUT /api/ajustes). Con datos inválidos devuelve un fallo 400 y no toca nada;
// con un error de escritura, el error tal cual (acaba en 500).
func (a *Almacen) Cambiar(recibido []byte) (Ajustes, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	nuevos, err := Fundir(a.actuales, recibido)
	if err != nil {
		return Ajustes{}, fallo.Nuevo(400, err.Error())
	}
	nuevos, err = comprobarEdicion(a.actuales, nuevos)
	if err != nil {
		return Ajustes{}, err
	}
	// Validado: solo ahora pasan a ser los actuales, antes de escribir, como
	// Node.
	a.actuales = nuevos
	if err := disco.GuardarJSON(a.ruta, nuevos); err != nil {
		return Ajustes{}, err
	}
	return nuevos, nil
}

// comprobarEdicion valida las carpetas nuevas de Edición y decide si el
// interruptor puede quedar encendido. Si el usuario acaba de quitar todas las
// carpetas, lo apaga sin error; encenderlo sin ninguna es un 400.
func comprobarEdicion(actuales, nuevos Ajustes) (Ajustes, error) {
	for _, par := range nuevos.EdicionCarpetas {
		if localYaGuardado(actuales.EdicionCarpetas, par.Local) {
			continue
		}
		info, err := os.Stat(par.Local)
		if err != nil || !info.IsDir() {
			return Ajustes{}, fallo.Nuevo(400, fmt.Sprintf("La carpeta «%s» no existe o no se puede leer desde este equipo", par.Local))
		}
	}
	if nuevos.EdicionActivo && len(nuevos.EdicionCarpetas) == 0 {
		if actuales.EdicionActivo && len(actuales.EdicionCarpetas) > 0 {
			nuevos.EdicionActivo = false
		} else {
			return Ajustes{}, fallo.Nuevo(400, "Para activar Edición, indica antes tus carpetas de música")
		}
	}
	return nuevos, nil
}

// localYaGuardado dice si la ruta local ya estaba entre las carpetas guardadas.
func localYaGuardado(pares []carpetas.Par, local string) bool {
	for _, par := range pares {
		if par.Local == local {
			return true
		}
	}
	return false
}

// paresCarpetas valida la lista de carpetas de Edición: objetos con
// exactamente las claves «plex» y «local», y luego Validar.
func paresCarpetas(clave string, valor any) ([]carpetas.Par, error) {
	lista, ok := valor.([]any)
	if !ok {
		return nil, fmt.Errorf("«%s» tiene que ser una lista, no %s", clave, tipoDe(valor))
	}
	salida := make([]carpetas.Par, 0, len(lista))
	for _, elemento := range lista {
		objeto, ok := elemento.(map[string]any)
		if !ok || len(objeto) != 2 {
			return nil, fmt.Errorf("Cada elemento de «%s» tiene que llevar «plex» y «local», y nada más", clave)
		}
		plex, okPlex := objeto["plex"].(string)
		local, okLocal := objeto["local"].(string)
		if !okPlex || !okLocal {
			return nil, fmt.Errorf("Cada elemento de «%s» tiene que llevar «plex» y «local», y nada más", clave)
		}
		salida = append(salida, carpetas.Par{Plex: plex, Local: local})
	}
	return carpetas.Validar(salida)
}

// par es una clave del objeto recibido con su valor ya analizado.
type par struct {
	clave string
	valor any
}

// ordenDeClaves reproduce Object.keys: primero las claves con forma de índice
// de lista (cifras ASCII sin ceros a la izquierda, hasta 4294967294) en orden
// numérico ascendente; después el resto, en orden de primera aparición.
func ordenDeClaves(pares []par) []int {
	indices := make([]int, 0, len(pares))
	otros := make([]int, 0, len(pares))
	for i, p := range pares {
		if esIndice(p.clave) {
			indices = append(indices, i)
		} else {
			otros = append(otros, i)
		}
	}
	sort.Slice(indices, func(x, y int) bool {
		a, _ := strconv.ParseUint(pares[indices[x]].clave, 10, 64)
		b, _ := strconv.ParseUint(pares[indices[y]].clave, 10, 64)
		return a < b
	})
	return append(indices, otros...)
}

// esIndice indica si la clave tiene la forma que JavaScript considera índice de
// lista: cifras ASCII sin ceros a la izquierda y valor como mucho 4294967294.
func esIndice(clave string) bool {
	if clave == "" || clave[0] == '0' && len(clave) > 1 {
		return false
	}
	for i := 0; i < len(clave); i++ {
		if clave[i] < '0' || clave[i] > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(clave, 10, 64)
	return err == nil && n <= maxIndice
}

// enteroDeLista valida un valor JSON contra una lista de enteros admitidos:
// tiene que ser número, sin parte decimal y estar en la lista. El mensaje de
// tipo usa tipoDe y el de lista enumera los valores admitidos.
func enteroDeLista(clave string, valor any, validos []int) (int, error) {
	numero, ok := valor.(float64)
	if !ok {
		return 0, fmt.Errorf("«%s» tiene que ser número, no %s", clave, tipoDe(valor))
	}
	if numero != math.Trunc(numero) {
		return 0, fmt.Errorf("«%s» tiene que ser uno de %s", clave, listaEnteros(validos))
	}
	for _, admitido := range validos {
		if numero == float64(admitido) {
			return admitido, nil
		}
	}
	return 0, fmt.Errorf("«%s» tiene que ser uno de %s", clave, listaEnteros(validos))
}

// listaEnteros da los valores de una lista separados por coma, como aparecen en
// los mensajes de error.
func listaEnteros(validos []int) string {
	partes := make([]string, len(validos))
	for i, valor := range validos {
		partes[i] = strconv.Itoa(valor)
	}
	return strings.Join(partes, ", ")
}

// puertoSoulseek valida el puerto de escucha: número JSON, entero sin decimales
// y dentro del rango admitido.
func puertoSoulseek(clave string, valor any) (int, error) {
	numero, ok := valor.(float64)
	if !ok {
		return 0, fmt.Errorf("«%s» tiene que ser número, no %s", clave, tipoDe(valor))
	}
	if numero != math.Trunc(numero) || numero < PuertoSoulseekMinimo || numero > PuertoSoulseekMaximo {
		return 0, fmt.Errorf("«%s» tiene que ser un entero entre %d y %d", clave, PuertoSoulseekMinimo, PuertoSoulseekMaximo)
	}
	return int(numero), nil
}

// calidadSoulseek valida que el valor sea uno de los textos admitidos,
// distinguiendo mayúsculas.
func calidadSoulseek(clave string, valor any) (string, error) {
	texto, ok := valor.(string)
	if !ok {
		return "", fmt.Errorf("«%s» tiene que ser texto, no %s", clave, tipoDe(valor))
	}
	for _, admitido := range CalidadesSoulseek {
		if texto == admitido {
			return texto, nil
		}
	}
	return "", fmt.Errorf("«%s» tiene que ser uno de %s", clave, strings.Join(CalidadesSoulseek, ", "))
}

// modoSoulseek valida que el valor sea uno de los modos admitidos, distinguiendo
// mayúsculas.
func modoSoulseek(clave string, valor any) (string, error) {
	texto, ok := valor.(string)
	if !ok {
		return "", fmt.Errorf("«%s» tiene que ser texto, no %s", clave, tipoDe(valor))
	}
	for _, admitido := range ModosSoulseek {
		if texto == admitido {
			return texto, nil
		}
	}
	return "", fmt.Errorf("«%s» tiene que ser uno de %s", clave, strings.Join(ModosSoulseek, ", "))
}

// minutosInactividad valida los minutos sin actividad del modo «hitrun»: número
// JSON, entero sin decimales y dentro del rango admitido.
func minutosInactividad(clave string, valor any) (int, error) {
	numero, ok := valor.(float64)
	if !ok {
		return 0, fmt.Errorf("«%s» tiene que ser número, no %s", clave, tipoDe(valor))
	}
	if numero != math.Trunc(numero) || numero < MinutosInactividadMinimo || numero > MinutosInactividadMaximo {
		return 0, fmt.Errorf("«%s» tiene que ser un entero entre %d y %d", clave, MinutosInactividadMinimo, MinutosInactividadMaximo)
	}
	return int(numero), nil
}

// segundosBusqueda valida los segundos que escucha respuestas una búsqueda:
// número JSON, entero sin decimales y dentro del rango.
func segundosBusqueda(clave string, valor any) (int, error) {
	numero, ok := valor.(float64)
	if !ok {
		return 0, fmt.Errorf("«%s» tiene que ser número, no %s", clave, tipoDe(valor))
	}
	if numero != math.Trunc(numero) || numero < SegundosBusquedaMinimo || numero > SegundosBusquedaMaximo {
		return 0, fmt.Errorf("«%s» tiene que ser un entero entre %d y %d", clave, SegundosBusquedaMinimo, SegundosBusquedaMaximo)
	}
	return int(numero), nil
}

// clavesApuntes valida la lista de claves de playlist marcadas como apuntes:
// una lista de enteros no negativos. Se deduplica conservando el primer sitio,
// porque una playlist o está marcada o no lo está. Nunca devuelve nil para una
// lista vacía, para que el JSON guardado siga siendo `[]` y no `null`.
func clavesApuntes(clave string, valor any) ([]int64, error) {
	lista, ok := valor.([]any)
	if !ok {
		return nil, fmt.Errorf("«%s» tiene que ser una lista, no %s", clave, tipoDe(valor))
	}
	salida := make([]int64, 0, len(lista))
	vistas := make(map[int64]bool, len(lista))
	for _, elemento := range lista {
		numero, ok := elemento.(float64)
		/* `numero >= 1<<63` y no `numero > math.MaxInt64`: MaxInt64 como float es
		 * 2^63 exacto, así que `>` dejaba pasar 2^63, que al convertirlo a int64
		 * desborda. */
		if !ok || numero != math.Trunc(numero) || numero < 0 || numero >= 1<<63 {
			return nil, fmt.Errorf("«%s» tiene que ser una lista de claves de playlist (números enteros)", clave)
		}
		entero := int64(numero)
		if vistas[entero] {
			continue
		}
		vistas[entero] = true
		salida = append(salida, entero)
	}
	return salida, nil
}

// gruposInicio son los ids que admite ordenInicio, en el orden del mensaje de
// error y de los grupos por defecto.
var gruposInicio = []string{"podcasts", "recientes", "radio", "armario"}

// ordenInicio valida el orden de los grupos del Inicio: lista de textos con
// ids conocidos, sin repetidos (se queda la primera aparición).
func ordenInicio(clave string, valor any) ([]string, error) {
	lista, ok := valor.([]any)
	if !ok {
		return nil, fmt.Errorf("«%s» tiene que ser una lista, no %s", clave, tipoDe(valor))
	}
	validos := make(map[string]bool, len(gruposInicio))
	for _, id := range gruposInicio {
		validos[id] = true
	}
	salida := make([]string, 0, len(lista))
	vistos := make(map[string]bool, len(lista))
	for _, elemento := range lista {
		id, ok := elemento.(string)
		if !ok || !validos[id] {
			return nil, fmt.Errorf("«%s» solo admite estos grupos: podcasts, recientes, radio, armario", clave)
		}
		if vistos[id] {
			continue
		}
		vistos[id] = true
		salida = append(salida, id)
	}
	return salida, nil
}

// formatoAtajo es la ayuda del formato que se repite en el error de
// atajoVentana, para que el mensaje diga cómo corregirlo.
const formatoAtajo = "usa Ctrl, Alt, Shift o Win con una letra, un número o una tecla de F1 a F24"

// atajoVentana valida el atajo global de la ventana: texto vacío (sin atajo) o
// una combinación de uno o más modificadores y una única tecla. Los
// modificadores no distinguen mayúsculas y no se repiten.
func atajoVentana(clave string, valor any) (string, error) {
	texto, ok := valor.(string)
	if !ok {
		return "", fmt.Errorf("«%s» tiene que ser texto, no %s", clave, tipoDe(valor))
	}
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return "", nil
	}
	if !atajoValido(texto) {
		return "", fmt.Errorf("«%s» no vale «%s»: %s", clave, texto, formatoAtajo)
	}
	return texto, nil
}

// atajoValido comprueba la gramática de un atajo no vacío: uno o más
// modificadores (Ctrl/Control, Alt, Shift o Win/Windows, sin repetir) y una
// tecla (letra A-Z, dígito 0-9 o F1-F24), separados por «+».
func atajoValido(texto string) bool {
	partes := strings.Split(texto, "+")
	if len(partes) < 2 {
		return false
	}
	if !teclaDeAtajo(partes[len(partes)-1]) {
		return false
	}
	vistos := make(map[string]bool, len(partes)-1)
	for _, parte := range partes[:len(partes)-1] {
		var canon string
		switch strings.ToLower(strings.TrimSpace(parte)) {
		case "ctrl", "control":
			canon = "ctrl"
		case "alt":
			canon = "alt"
		case "shift":
			canon = "shift"
		case "win", "windows":
			canon = "win"
		default:
			return false
		}
		if vistos[canon] {
			return false
		}
		vistos[canon] = true
	}
	return true
}

// teclaDeAtajo dice si el texto es una tecla admitida: una letra A-Z, un dígito
// 0-9 o una tecla de función de F1 a F24.
func teclaDeAtajo(texto string) bool {
	texto = strings.TrimSpace(texto)
	if len(texto) == 1 {
		c := texto[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		return (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
	}
	if len(texto) >= 2 && (texto[0] == 'F' || texto[0] == 'f') {
		n, err := strconv.Atoi(texto[1:])
		return err == nil && n >= 1 && n <= 24
	}
	return false
}

// minutosRefresco valida cada cuántos minutos se leen los feeds de podcasts:
// número JSON, entero sin decimales y dentro del rango admitido.
func minutosRefresco(clave string, valor any) (int, error) {
	numero, ok := valor.(float64)
	if !ok {
		return 0, fmt.Errorf("«%s» tiene que ser número, no %s", clave, tipoDe(valor))
	}
	if numero != math.Trunc(numero) || numero < PodcastsMinutosRefrescoMinimo || numero > PodcastsMinutosRefrescoMaximo {
		return 0, fmt.Errorf("«%s» tiene que ser un entero entre %d y %d", clave, PodcastsMinutosRefrescoMinimo, PodcastsMinutosRefrescoMaximo)
	}
	return int(numero), nil
}

// rutaDescargas valida la carpeta de descargas: texto; vacío vale (automática);
// si no, sin caracteres de control y absoluta para la plataforma. Las rutas de
// barra inicial se limpian con path (las del NAS, aunque la prueba corra en
// Windows); las demás, con filepath (C:\... en la versión de Windows).
func rutaDescargas(clave string, valor any) (string, error) {
	texto, ok := valor.(string)
	if !ok {
		return "", fmt.Errorf("«%s» tiene que ser texto, no %s", clave, tipoDe(valor))
	}
	if texto == "" {
		return "", nil
	}
	if tieneControl(texto) {
		return "", fmt.Errorf("«%s» tiene que ser una ruta absoluta o estar vacía", clave)
	}
	if strings.HasPrefix(texto, "/") {
		return path.Clean(texto), nil
	}
	if !filepath.IsAbs(texto) {
		return "", fmt.Errorf("«%s» tiene que ser una ruta absoluta o estar vacía", clave)
	}
	return filepath.Clean(texto), nil
}

// tieneControl indica si el texto lleva algún carácter de control.
func tieneControl(texto string) bool {
	for _, r := range texto {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// tipoDe devuelve el nombre en castellano del tipo de un valor JSON, para los
// mensajes de error.
func tipoDe(valor any) string {
	switch valor.(type) {
	case nil:
		return "nulo"
	case []any:
		return "lista"
	case string:
		return "texto"
	case float64:
		return "número"
	case bool:
		return "booleano"
	default:
		return "objeto"
	}
}
