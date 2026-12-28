package ajustes

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/fallo"
)

// mensajeSinClaves es el error exacto de un cuerpo sin claves.
const mensajeSinClaves = "No llega ninguna clave; las válidas son: siempreEncima, buscarMusicaNuevaAlArrancar, bandejaSistema, atajoVentana, radioActivo, radioMinutosDirecto, radioDiasHistorial, radioEnInicio, radioTiempoEnLaudstats, edicionActivo, soulseekActivo, soulseekPuerto, soulseekCalidad, soulseekModo, soulseekMinutosInactividad, soulseekEtiquetar, soulseekCarpetaDescargas, soulseekSegundosBusqueda, apuntesActivo, apuntesClaves, podcastsActivo, podcastsMinutosRefresco, podcastsCarpetaDescargas, podcastsEnInicio, podcastsCuentaEnMenu, podcastsTiempoEnLaudstats, mostrarReproducciones, cheatCodes, edicionCarpetas, ordenInicio"

// casoFundir es un caso de `fundir`: lleva `salida` o `error`.
type casoFundir struct {
	Actuales Ajustes  `json:"actuales"`
	Recibido string   `json:"recibido"`
	Salida   *Ajustes `json:"salida"`
	Error    string   `json:"error"`
}

// salidaDesdeFichero es la salida de un caso de `desdeFichero`.
type salidaDesdeFichero struct {
	Ajustes      Ajustes `json:"ajustes"`
	Aviso        *string `json:"aviso"`
	AvisoEmpieza string  `json:"avisoEmpieza"`
	AvisoTermina string  `json:"avisoTermina"`
}

// casoDesdeFichero es un caso de `desdeFichero`; `texto` null es existe=false.
type casoDesdeFichero struct {
	Texto  *string            `json:"texto"`
	Salida salidaDesdeFichero `json:"salida"`
}

// vectoresAjustes es el contenido de servidor/testdata/ajustes.json.
type vectoresAjustes struct {
	PorDefecto   json.RawMessage    `json:"porDefecto"`
	Fundir       []casoFundir       `json:"fundir"`
	DesdeFichero []casoDesdeFichero `json:"desdeFichero"`
}

// leerVectores carga los vectores generados por herramientas/vectores.js.
func leerVectores(t *testing.T) vectoresAjustes {
	t.Helper()
	datos, err := os.ReadFile(filepath.Join("..", "testdata", "ajustes.json"))
	if err != nil {
		t.Fatalf("no se pudieron leer los vectores: %v", err)
	}
	var v vectoresAjustes
	if err := json.Unmarshal(datos, &v); err != nil {
		t.Fatalf("los vectores no son JSON válido: %v", err)
	}
	return v
}

// capturarRegistro redirige el registro a un buffer y quita las banderas para
// poder comparar líneas exactas; lo restaura al terminar la prueba.
func capturarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(anterior)
		log.SetFlags(log.LstdFlags)
	})
	return &buf
}

// normalizarApuntes deja la lista de claves como lista vacía cuando viene nil:
// los vectores antiguos no traen el campo y `PorDefecto` sí, y nil y [] son lo
// mismo para lo que se guarda. Sin esto la comparación con reflect.DeepEqual
// distinguiría dos estados iguales.
func normalizarApuntes(a Ajustes) Ajustes {
	if a.ApuntesClaves == nil {
		a.ApuntesClaves = []int64{}
	}
	if len(a.EdicionCarpetas) == 0 {
		a.EdicionCarpetas = nil
	}
	if len(a.OrdenInicio) == 0 {
		a.OrdenInicio = nil
	}
	return a
}

// TestPorDefecto comprueba contra el vector que los valores de arranque son los
// que dice el JavaScript.
func TestPorDefecto(t *testing.T) {
	v := leerVectores(t)
	obtenido, err := json.Marshal(PorDefecto())
	if err != nil {
		t.Fatalf("json.Marshal(PorDefecto()) devolvió error: %v", err)
	}
	var esperado bytes.Buffer
	if err := json.Compact(&esperado, v.PorDefecto); err != nil {
		t.Fatalf("el vector porDefecto no es JSON válido: %v", err)
	}
	if !bytes.Equal(obtenido, esperado.Bytes()) {
		t.Errorf("PorDefecto() = %s, se esperaba %s", obtenido, esperado.Bytes())
	}
}

// TestVectoresFundir comprueba todos los casos de `fundir` y que nunca muta los
// actuales.
func TestVectoresFundir(t *testing.T) {
	for i, caso := range leerVectores(t).Fundir {
		antes := caso.Actuales
		obtenido, err := Fundir(caso.Actuales, []byte(caso.Recibido))
		if caso.Error != "" {
			if err == nil {
				t.Errorf("caso %d (%s): se esperaba error %q", i, caso.Recibido, caso.Error)
			} else if err.Error() != caso.Error {
				t.Errorf("caso %d (%s): error = %q, se esperaba %q", i, caso.Recibido, err.Error(), caso.Error)
			}
			if !reflect.DeepEqual(obtenido, Ajustes{}) {
				t.Errorf("caso %d (%s): con error se esperaba Ajustes{}, no %+v", i, caso.Recibido, obtenido)
			}
		} else {
			if err != nil {
				t.Errorf("caso %d (%s) devolvió error: %v", i, caso.Recibido, err)
			} else if caso.Salida == nil {
				t.Fatalf("caso %d (%s): ni error ni salida en el vector", i, caso.Recibido)
			} else if !reflect.DeepEqual(normalizarApuntes(obtenido), normalizarApuntes(*caso.Salida)) {
				t.Errorf("caso %d (%s) = %+v, se esperaba %+v", i, caso.Recibido, obtenido, *caso.Salida)
			}
		}
		if !reflect.DeepEqual(caso.Actuales, antes) {
			t.Errorf("caso %d (%s): Fundir modificó los actuales", i, caso.Recibido)
		}
	}
}

// TestVectoresDesdeFichero comprueba todos los casos de `desdeFichero`. Los
// avisos que incluyen el mensaje de JSON.parse de Node solo fijan el principio
// y el final.
func TestVectoresDesdeFichero(t *testing.T) {
	for i, caso := range leerVectores(t).DesdeFichero {
		var texto []byte
		existe := caso.Texto != nil
		if existe {
			texto = []byte(*caso.Texto)
		}
		ajustes, aviso := DesdeFichero(texto, existe)
		if !reflect.DeepEqual(normalizarApuntes(ajustes), normalizarApuntes(caso.Salida.Ajustes)) {
			t.Errorf("caso %d: ajustes = %+v, se esperaba %+v", i, ajustes, caso.Salida.Ajustes)
		}
		switch {
		case caso.Salida.Aviso != nil:
			if aviso != *caso.Salida.Aviso {
				t.Errorf("caso %d: aviso = %q, se esperaba %q", i, aviso, *caso.Salida.Aviso)
			}
		case caso.Salida.AvisoEmpieza != "":
			if !strings.HasPrefix(aviso, caso.Salida.AvisoEmpieza) {
				t.Errorf("caso %d: aviso = %q, se esperaba que empezara por %q", i, aviso, caso.Salida.AvisoEmpieza)
			}
			if !strings.HasSuffix(aviso, finalReproducible(caso.Salida.AvisoTermina)) {
				t.Errorf("caso %d: aviso = %q, se esperaba que terminara en %q", i, aviso, finalReproducible(caso.Salida.AvisoTermina))
			}
		default:
			if aviso != "" {
				t.Errorf("caso %d: aviso = %q, se esperaba vacío", i, aviso)
			}
		}
	}
}

// finalReproducible devuelve el final del aviso que Go sí puede reproducir:
// desde el `)` que cierra el mensaje de JSON.parse de Node hasta la cola común.
// El mensaje de dentro de los paréntesis es de Node y no se imita, pero el
// fichero de vectores lo incluye en avisoTermina.
func finalReproducible(avisoTermina string) string {
	if i := strings.Index(avisoTermina, AvisoCola); i > 0 && avisoTermina[i-1] == ')' {
		return avisoTermina[i-1:]
	}
	return avisoTermina
}

// TestFundirOrdenClaves refuerza el orden de Object.keys: las claves con forma
// de índice van primero, y la primera que falla es la que se devuelve.
func TestFundirOrdenClaves(t *testing.T) {
	casos := []struct {
		recibido string
		error    string
	}{
		{`{"1":true,"siempreEncima":"x"}`, "La clave «1» no existe; las válidas son: " + clavesValidas},
		{`{"siempreEncima":"x","01":true}`, "«siempreEncima» tiene que ser booleano, no texto"},
		{`{"4294967295":true,"4294967294":true}`, "La clave «4294967294» no existe; las válidas son: " + clavesValidas},
	}
	for _, caso := range casos {
		_, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err == nil {
			t.Errorf("Fundir(%s): se esperaba el error %q", caso.recibido, caso.error)
		} else if err.Error() != caso.error {
			t.Errorf("Fundir(%s): err = %q, se esperaba %q", caso.recibido, err.Error(), caso.error)
		}
	}
}

// TestCargarAlArrancar cubre el fichero ausente, el válido, el JSON roto y la
// carpeta en lugar de fichero, y lo que queda en el registro.
func TestCargarAlArrancar(t *testing.T) {
	carpeta := t.TempDir()

	t.Run("ausente", func(t *testing.T) {
		buf := capturarRegistro(t)
		ajustes := CargarAlArrancar(filepath.Join(carpeta, "no-existe.json"))
		if !reflect.DeepEqual(ajustes, PorDefecto()) {
			t.Errorf("ajustes = %+v, se esperaba %+v", ajustes, PorDefecto())
		}
		if buf.Len() != 0 {
			t.Errorf("registro = %q, se esperaba vacío", buf.String())
		}
	})

	t.Run("valido", func(t *testing.T) {
		buf := capturarRegistro(t)
		ruta := filepath.Join(carpeta, "valido.json")
		if err := os.WriteFile(ruta, []byte(`{"siempreEncima":true}`), 0600); err != nil {
			t.Fatalf("no se pudo preparar el fichero: %v", err)
		}
		ajustes := CargarAlArrancar(ruta)
		esperado := Ajustes{
			SiempreEncima:              true,
			RadioMinutosDirecto:        30,
			RadioDiasHistorial:         14,
			RadioEnInicio:              true,
			RadioTiempoEnLaudstats:     true,
			SoulseekPuerto:             2234,
			SoulseekCalidad:            "flacPreferido",
			SoulseekModo:               "siempre",
			SoulseekMinutosInactividad: 5,
			SoulseekSegundosBusqueda:   20,
			SoulseekEtiquetar:          true,
			ApuntesClaves:              []int64{},
			EdicionCarpetas:            []carpetas.Par{},
			OrdenInicio:                []string{},
			PodcastsMinutosRefresco:    60,
			PodcastsEnInicio:           true,
			PodcastsCuentaEnMenu:       true,
			PodcastsTiempoEnLaudstats:  true,
		}
		if !reflect.DeepEqual(ajustes, esperado) {
			t.Errorf("ajustes = %+v, se esperaba %+v", ajustes, esperado)
		}
		if buf.Len() != 0 {
			t.Errorf("registro = %q, se esperaba vacío", buf.String())
		}
	})

	t.Run("json roto", func(t *testing.T) {
		buf := capturarRegistro(t)
		ruta := filepath.Join(carpeta, "roto.json")
		if err := os.WriteFile(ruta, []byte("{mal"), 0600); err != nil {
			t.Fatalf("no se pudo preparar el fichero: %v", err)
		}
		ajustes := CargarAlArrancar(ruta)
		if !reflect.DeepEqual(ajustes, PorDefecto()) {
			t.Errorf("ajustes = %+v, se esperaba %+v", ajustes, PorDefecto())
		}
		linea := strings.TrimSuffix(buf.String(), "\n")
		if !strings.HasPrefix(linea, "ajustes.json: no es JSON válido (") {
			t.Errorf("registro = %q, se esperaba que empezara por el aviso de JSON inválido", linea)
		}
		if !strings.HasSuffix(linea, AvisoCola) {
			t.Errorf("registro = %q, se esperaba que terminara en la cola del aviso", linea)
		}
	})

	t.Run("carpeta", func(t *testing.T) {
		buf := capturarRegistro(t)
		sub := filepath.Join(carpeta, "una-carpeta")
		if err := os.Mkdir(sub, 0700); err != nil {
			t.Fatalf("no se pudo crear la carpeta: %v", err)
		}
		ajustes := CargarAlArrancar(sub)
		if !reflect.DeepEqual(ajustes, PorDefecto()) {
			t.Errorf("ajustes = %+v, se esperaba %+v", ajustes, PorDefecto())
		}
		linea := strings.TrimSuffix(buf.String(), "\n")
		if !strings.HasPrefix(linea, "ajustes.json: no se pudo leer (") {
			t.Errorf("registro = %q, se esperaba el aviso de lectura fallida", linea)
		}
	})
}

// TestAlmacen cubre el ciclo válido, el 400 que no toca nada y el error de
// escritura que no es *fallo.Error.
func TestAlmacen(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "ajustes.json")
	almacen := NuevoAlmacen(ruta, PorDefecto())

	nuevos, err := almacen.Cambiar([]byte(`{"siempreEncima":true}`))
	if err != nil {
		t.Fatalf("Cambiar devolvió error: %v", err)
	}
	if !nuevos.SiempreEncima || !almacen.Leer().SiempreEncima {
		t.Errorf("Cambiar no dejó siempreEncima a true: devuelve %+v, Leer %+v", nuevos, almacen.Leer())
	}
	contenidoEsperado := `{"siempreEncima":true,"buscarMusicaNuevaAlArrancar":false,"bandejaSistema":false,"radioActivo":false,"radioMinutosDirecto":30,"radioDiasHistorial":14,"radioEnInicio":true,"radioTiempoEnLaudstats":true,"edicionActivo":false,"soulseekActivo":false,"soulseekPuerto":2234,"soulseekCalidad":"flacPreferido","soulseekModo":"siempre","soulseekMinutosInactividad":5,"soulseekEtiquetar":true,"soulseekCarpetaDescargas":"","soulseekSegundosBusqueda":20,"apuntesActivo":false,"apuntesClaves":[],"podcastsActivo":false,"podcastsMinutosRefresco":60,"podcastsCarpetaDescargas":"","podcastsEnInicio":true,"podcastsCuentaEnMenu":true,"podcastsTiempoEnLaudstats":true,"mostrarReproducciones":false,"cheatCodes":false,"edicionCarpetas":[],"ordenInicio":[],"atajoVentana":""}`
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if string(datos) != contenidoEsperado {
		t.Errorf("fichero = %q, se esperaba %q", datos, contenidoEsperado)
	}

	var falloError *fallo.Error
	if _, err := almacen.Cambiar([]byte(`{}`)); !errors.As(err, &falloError) {
		t.Fatalf("Cambiar({}) err = %v, se esperaba *fallo.Error", err)
	}
	if falloError.Estado != 400 {
		t.Errorf("estado = %d, se esperaba 400", falloError.Estado)
	}
	if falloError.Mensaje != mensajeSinClaves {
		t.Errorf("mensaje = %q, se esperaba %q", falloError.Mensaje, mensajeSinClaves)
	}
	if !almacen.Leer().SiempreEncima {
		t.Errorf("Cambiar({}) tocó la memoria: %+v", almacen.Leer())
	}
	datos, err = os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if string(datos) != contenidoEsperado {
		t.Errorf("Cambiar({}) tocó el fichero: %q", datos)
	}

	roto := NuevoAlmacen(filepath.Join(carpeta, "no-existe", "ajustes.json"), PorDefecto())
	if _, err := roto.Cambiar([]byte(`{"siempreEncima":true}`)); err == nil {
		t.Fatal("se esperaba error de escritura")
	} else if errors.As(err, &falloError) {
		t.Errorf("err = %v, no debería ser *fallo.Error", err)
	}
}

// TestAlmacenConcurrencia lanza veinte gorrutinas alternando Cambiar y Leer y
// comprueba que no hay pánico y que al final el fichero y la memoria coinciden.
func TestAlmacenConcurrencia(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "ajustes.json")
	almacen := NuevoAlmacen(ruta, PorDefecto())

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		valor := i%2 == 0
		wg.Add(1)
		go func(valor bool) {
			defer wg.Done()
			cuerpo := []byte(`{"siempreEncima":false}`)
			if valor {
				cuerpo = []byte(`{"siempreEncima":true}`)
			}
			for j := 0; j < 20; j++ {
				if _, err := almacen.Cambiar(cuerpo); err != nil {
					t.Errorf("Cambiar devolvió error: %v", err)
					return
				}
				almacen.Leer()
			}
		}(valor)
	}
	wg.Wait()

	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	var enFichero Ajustes
	if err := json.Unmarshal(datos, &enFichero); err != nil {
		t.Fatalf("el fichero no es JSON válido: %v", err)
	}
	if !reflect.DeepEqual(enFichero, almacen.Leer()) {
		t.Errorf("fichero = %+v, Leer = %+v; deberían coincidir", enFichero, almacen.Leer())
	}
}

// TestRadioPorDefecto cubre el criterio 1: los cinco ajustes de Radio y sus
// valores de la tabla.
func TestRadioPorDefecto(t *testing.T) {
	ajustes := PorDefecto()
	if ajustes.RadioActivo {
		t.Errorf("RadioActivo = true, se esperaba false")
	}
	if ajustes.RadioMinutosDirecto != 30 {
		t.Errorf("RadioMinutosDirecto = %d, se esperaba 30", ajustes.RadioMinutosDirecto)
	}
	if ajustes.RadioDiasHistorial != 14 {
		t.Errorf("RadioDiasHistorial = %d, se esperaba 14", ajustes.RadioDiasHistorial)
	}
	if !ajustes.RadioEnInicio {
		t.Errorf("RadioEnInicio = false, se esperaba true")
	}
	if !ajustes.RadioTiempoEnLaudstats {
		t.Errorf("RadioTiempoEnLaudstats = false, se esperaba true")
	}
}

// TestFundirRadioActivo cubre el criterio 2: encender Radio no toca el resto.
func TestFundirRadioActivo(t *testing.T) {
	nuevos, err := Fundir(PorDefecto(), []byte(`{"radioActivo":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.RadioActivo = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
}

// TestFundirRadioEnterosValidos cubre los valores admitidos de los criterios 3
// y 4.
func TestFundirRadioEnterosValidos(t *testing.T) {
	nuevos, err := Fundir(PorDefecto(), []byte(`{"radioMinutosDirecto":60}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.RadioMinutosDirecto = 60
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}

	nuevos, err = Fundir(PorDefecto(), []byte(`{"radioDiasHistorial":365}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado = PorDefecto()
	esperado.RadioDiasHistorial = 365
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
}

// TestFundirRadioEnterosInvalidos cubre los rechazos de los criterios 3 y 4:
// fuera de lista, con decimales o de otro tipo.
func TestFundirRadioEnterosInvalidos(t *testing.T) {
	const errorMinutos = "«radioMinutosDirecto» tiene que ser uno de 5, 10, 15, 30, 45, 60, 90, 120"
	const errorDias = "«radioDiasHistorial» tiene que ser uno de 3, 7, 14, 30, 60, 90, 180, 365"
	casos := []struct {
		recibido string
		error    string
	}{
		{`{"radioMinutosDirecto":31}`, errorMinutos},
		{`{"radioMinutosDirecto":30.5}`, errorMinutos},
		{`{"radioMinutosDirecto":"30"}`, "«radioMinutosDirecto» tiene que ser número, no texto"},
		{`{"radioMinutosDirecto":null}`, "«radioMinutosDirecto» tiene que ser número, no nulo"},
		{`{"radioDiasHistorial":0}`, errorDias},
		{`{"radioDiasHistorial":-1}`, errorDias},
		{`{"radioDiasHistorial":true}`, "«radioDiasHistorial» tiene que ser número, no booleano"},
		{`{"radioActivo":"sí"}`, "«radioActivo» tiene que ser booleano, no texto"},
		{`{"radioEnInicio":1}`, "«radioEnInicio» tiene que ser booleano, no número"},
		{`{"radioTiempoEnLaudstats":[]}`, "«radioTiempoEnLaudstats» tiene que ser booleano, no lista"},
	}
	for _, caso := range casos {
		obtenido, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err == nil {
			t.Errorf("Fundir(%s): se esperaba error", caso.recibido)
			continue
		}
		if err.Error() != caso.error {
			t.Errorf("Fundir(%s): err = %q, se esperaba %q", caso.recibido, err.Error(), caso.error)
		}
		if !reflect.DeepEqual(obtenido, Ajustes{}) {
			t.Errorf("Fundir(%s): con error se esperaba Ajustes{}, no %+v", caso.recibido, obtenido)
		}
	}
}

// TestDesdeFicheroAntiguoSinRadio cubre el criterio 5: un fichero sin las
// claves nuevas carga sin aviso y deja los valores por defecto.
func TestDesdeFicheroAntiguoSinRadio(t *testing.T) {
	ajustes, aviso := DesdeFichero([]byte(`{"siempreEncima":true}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if !ajustes.SiempreEncima {
		t.Errorf("SiempreEncima = false, se esperaba true")
	}
	if ajustes.RadioMinutosDirecto != 30 {
		t.Errorf("RadioMinutosDirecto = %d, se esperaba 30", ajustes.RadioMinutosDirecto)
	}
	if !ajustes.RadioEnInicio {
		t.Errorf("RadioEnInicio = false, se esperaba true")
	}
}

// TestFundirClaveDesconocidaListaTrece cubre el criterio 7.
func TestFundirClaveDesconocidaListaTrece(t *testing.T) {
	_, err := Fundir(PorDefecto(), []byte(`{"desconocida":1}`))
	if err == nil {
		t.Fatal("se esperaba error")
	}
	esperado := "La clave «desconocida» no existe; las válidas son: " + clavesValidas
	if err.Error() != esperado {
		t.Errorf("err = %q, se esperaba %q", err.Error(), esperado)
	}
}

// TestLeerSerializaClaves cubre el criterio 7: el orden del struct.
func TestLeerSerializaClaves(t *testing.T) {
	almacen := NuevoAlmacen(filepath.Join(t.TempDir(), "ajustes.json"), PorDefecto())
	datos, err := json.Marshal(almacen.Leer())
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	esperado := `{"siempreEncima":false,"buscarMusicaNuevaAlArrancar":false,"bandejaSistema":false,"radioActivo":false,"radioMinutosDirecto":30,"radioDiasHistorial":14,"radioEnInicio":true,"radioTiempoEnLaudstats":true,"edicionActivo":false,"soulseekActivo":false,"soulseekPuerto":2234,"soulseekCalidad":"flacPreferido","soulseekModo":"siempre","soulseekMinutosInactividad":5,"soulseekEtiquetar":true,"soulseekCarpetaDescargas":"","soulseekSegundosBusqueda":20,"apuntesActivo":false,"apuntesClaves":[],"podcastsActivo":false,"podcastsMinutosRefresco":60,"podcastsCarpetaDescargas":"","podcastsEnInicio":true,"podcastsCuentaEnMenu":true,"podcastsTiempoEnLaudstats":true,"mostrarReproducciones":false,"cheatCodes":false,"edicionCarpetas":[],"ordenInicio":[],"atajoVentana":""}`
	if string(datos) != esperado {
		t.Errorf("Leer() = %s, se esperaba %s", datos, esperado)
	}
}

// casoErrorFundir es un cuerpo recibido por Fundir y el error exacto que debe
// devolver.
type casoErrorFundir struct {
	recibido string
	error    string
}

// comprobarErroresFundir comprueba que cada caso falla con su mensaje y que no
// devuelve ajustes.
func comprobarErroresFundir(t *testing.T, casos []casoErrorFundir) {
	t.Helper()
	for _, caso := range casos {
		obtenido, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err == nil {
			t.Errorf("Fundir(%s): se esperaba error", caso.recibido)
			continue
		}
		if err.Error() != caso.error {
			t.Errorf("Fundir(%s): err = %q, se esperaba %q", caso.recibido, err.Error(), caso.error)
		}
		if !reflect.DeepEqual(obtenido, Ajustes{}) {
			t.Errorf("Fundir(%s): con error se esperaba Ajustes{}, no %+v", caso.recibido, obtenido)
		}
	}
}

// TestModulosPorDefecto cubre los valores de arranque de Edición y Soulseek.
func TestModulosPorDefecto(t *testing.T) {
	ajustes := PorDefecto()
	if ajustes.EdicionActivo {
		t.Errorf("EdicionActivo = true, se esperaba false")
	}
	if ajustes.SoulseekActivo {
		t.Errorf("SoulseekActivo = true, se esperaba false")
	}
	if ajustes.SoulseekPuerto != 2234 {
		t.Errorf("SoulseekPuerto = %d, se esperaba 2234", ajustes.SoulseekPuerto)
	}
	if ajustes.SoulseekCalidad != "flacPreferido" {
		t.Errorf("SoulseekCalidad = %q, se esperaba %q", ajustes.SoulseekCalidad, "flacPreferido")
	}
	if !ajustes.SoulseekEtiquetar {
		t.Errorf("SoulseekEtiquetar = false, se esperaba true")
	}
	if ajustes.SoulseekCarpetaDescargas != "" {
		t.Errorf("SoulseekCarpetaDescargas = %q, se esperaba vacío", ajustes.SoulseekCarpetaDescargas)
	}
}

// TestFundirEdicionActivo cubre el criterio 2: encender Edición no toca el resto.
func TestFundirEdicionActivo(t *testing.T) {
	nuevos, err := Fundir(PorDefecto(), []byte(`{"edicionActivo":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.EdicionActivo = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
}

// TestFundirSoulseekActivo cubre el booleano de encender Soulseek.
func TestFundirSoulseekActivo(t *testing.T) {
	nuevos, err := Fundir(PorDefecto(), []byte(`{"soulseekActivo":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.SoulseekActivo = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
}

// TestFundirPuertoSoulseek cubre el criterio 3: el puerto entero y su rango.
func TestFundirPuertoSoulseek(t *testing.T) {
	validos := []struct {
		recibido string
		puerto   int
	}{
		{`{"soulseekPuerto":1024}`, 1024},
		{`{"soulseekPuerto":2235}`, 2235},
		{`{"soulseekPuerto":65535}`, 65535},
	}
	for _, caso := range validos {
		nuevos, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err != nil {
			t.Fatalf("Fundir(%s) devolvió error: %v", caso.recibido, err)
		}
		esperado := PorDefecto()
		esperado.SoulseekPuerto = caso.puerto
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%s) = %+v, se esperaba %+v", caso.recibido, nuevos, esperado)
		}
	}

	const errorRango = "«soulseekPuerto» tiene que ser un entero entre 1024 y 65535"
	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"soulseekPuerto":1023}`, errorRango},
		{`{"soulseekPuerto":65536}`, errorRango},
		{`{"soulseekPuerto":2234.5}`, errorRango},
		{`{"soulseekPuerto":"2234"}`, "«soulseekPuerto» tiene que ser número, no texto"},
		{`{"soulseekPuerto":null}`, "«soulseekPuerto» tiene que ser número, no nulo"},
	})
}

// TestFundirCalidadSoulseek cubre el criterio 4: la lista de calidades.
func TestFundirCalidadSoulseek(t *testing.T) {
	validos := []string{"flac", "flacPreferido", "cualquiera"}
	for _, calidad := range validos {
		nuevos, err := Fundir(PorDefecto(), []byte(`{"soulseekCalidad":"`+calidad+`"}`))
		if err != nil {
			t.Fatalf("Fundir(%q) devolvió error: %v", calidad, err)
		}
		esperado := PorDefecto()
		esperado.SoulseekCalidad = calidad
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%q) = %+v, se esperaba %+v", calidad, nuevos, esperado)
		}
	}

	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"soulseekCalidad":"FLAC"}`, "«soulseekCalidad» tiene que ser uno de flac, flacPreferido, cualquiera"},
		{`{"soulseekCalidad":"otra"}`, "«soulseekCalidad» tiene que ser uno de flac, flacPreferido, cualquiera"},
		{`{"soulseekCalidad":5}`, "«soulseekCalidad» tiene que ser texto, no número"},
		{`{"soulseekCalidad":null}`, "«soulseekCalidad» tiene que ser texto, no nulo"},
	})
}

// TestFundirModoSoulseek cubre los dos modos de conexión admitidos.
func TestFundirModoSoulseek(t *testing.T) {
	for _, modo := range ModosSoulseek {
		nuevos, err := Fundir(PorDefecto(), []byte(`{"soulseekModo":"`+modo+`"}`))
		if err != nil {
			t.Fatalf("Fundir(%q) devolvió error: %v", modo, err)
		}
		esperado := PorDefecto()
		esperado.SoulseekModo = modo
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%q) = %+v, se esperaba %+v", modo, nuevos, esperado)
		}
	}

	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"soulseekModo":"HITRUN"}`, "«soulseekModo» tiene que ser uno de siempre, hitrun"},
		{`{"soulseekModo":"otro"}`, "«soulseekModo» tiene que ser uno de siempre, hitrun"},
		{`{"soulseekModo":5}`, "«soulseekModo» tiene que ser texto, no número"},
		{`{"soulseekModo":null}`, "«soulseekModo» tiene que ser texto, no nulo"},
	})
}

// TestFundirMinutosInactividad cubre el rango entero de minutos del modo hitrun.
func TestFundirMinutosInactividad(t *testing.T) {
	validos := []int{1, 5, 120}
	for _, minutos := range validos {
		nuevos, err := Fundir(PorDefecto(), []byte(`{"soulseekMinutosInactividad":`+strconv.Itoa(minutos)+`}`))
		if err != nil {
			t.Fatalf("Fundir(%d) devolvió error: %v", minutos, err)
		}
		esperado := PorDefecto()
		esperado.SoulseekMinutosInactividad = minutos
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%d) = %+v, se esperaba %+v", minutos, nuevos, esperado)
		}
	}

	const errorRango = "«soulseekMinutosInactividad» tiene que ser un entero entre 1 y 120"
	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"soulseekMinutosInactividad":0}`, errorRango},
		{`{"soulseekMinutosInactividad":121}`, errorRango},
		{`{"soulseekMinutosInactividad":5.5}`, errorRango},
		{`{"soulseekMinutosInactividad":"5"}`, "«soulseekMinutosInactividad» tiene que ser número, no texto"},
		{`{"soulseekMinutosInactividad":null}`, "«soulseekMinutosInactividad» tiene que ser número, no nulo"},
	})
}

// TestFundirSegundosBusqueda cubre el rango de segundos de escucha de la búsqueda.
func TestFundirSegundosBusqueda(t *testing.T) {
	for _, segundos := range []int{5, 20, 120} {
		nuevos, err := Fundir(PorDefecto(), []byte(`{"soulseekSegundosBusqueda":`+strconv.Itoa(segundos)+`}`))
		if err != nil {
			t.Fatalf("Fundir(%d) devolvió error: %v", segundos, err)
		}
		esperado := PorDefecto()
		esperado.SoulseekSegundosBusqueda = segundos
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%d) = %+v, se esperaba %+v", segundos, nuevos, esperado)
		}
	}

	const errorRango = "«soulseekSegundosBusqueda» tiene que ser un entero entre 5 y 120"
	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"soulseekSegundosBusqueda":4}`, errorRango},
		{`{"soulseekSegundosBusqueda":121}`, errorRango},
		{`{"soulseekSegundosBusqueda":20.5}`, errorRango},
		{`{"soulseekSegundosBusqueda":"20"}`, "«soulseekSegundosBusqueda» tiene que ser número, no texto"},
	})
}

// TestFundirCarpetaDescargas cubre el criterio 5: ruta absoluta, limpieza y
// rechazo de lo que no lo es.
func TestFundirCarpetaDescargas(t *testing.T) {
	validos := []struct {
		recibido string
		salida   string
	}{
		{`{"soulseekCarpetaDescargas":"/datos/x/../descargas/"}`, "/datos/descargas"},
		{`{"soulseekCarpetaDescargas":""}`, ""},
		{`{"soulseekCarpetaDescargas":"/datos/descargas"}`, "/datos/descargas"},
	}
	for _, caso := range validos {
		nuevos, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err != nil {
			t.Fatalf("Fundir(%s) devolvió error: %v", caso.recibido, err)
		}
		esperado := PorDefecto()
		esperado.SoulseekCarpetaDescargas = caso.salida
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%s) = %+v, se esperaba %+v", caso.recibido, nuevos, esperado)
		}
	}

	const errorRuta = "«soulseekCarpetaDescargas» tiene que ser una ruta absoluta o estar vacía"
	casosError := []casoErrorFundir{
		{`{"soulseekCarpetaDescargas":"descargas"}`, errorRuta},
		{`{"soulseekCarpetaDescargas":"/a\nb"}`, errorRuta},
		{`{"soulseekCarpetaDescargas":5}`, "«soulseekCarpetaDescargas» tiene que ser texto, no número"},
	}
	if runtime.GOOS != "windows" {
		casosError = append(casosError, casoErrorFundir{`{"soulseekCarpetaDescargas":"C:\\x"}`, errorRuta})
	}
	comprobarErroresFundir(t, casosError)
}

// TestFundirCarpetaDescargasDeLaPlataforma cubre que en Windows se acepta una
// ruta absoluta con unidad y que las relativas siguen rechazándose.
func TestFundirCarpetaDescargasDeLaPlataforma(t *testing.T) {
	ruta, salida := "/datos/descargas", "/datos/descargas"
	if runtime.GOOS == "windows" {
		ruta, salida = `C:\descargas`, `C:\descargas`
	}
	nuevos, err := Fundir(PorDefecto(), []byte(`{"soulseekCarpetaDescargas":"`+strings.ReplaceAll(ruta, `\`, `\\`)+`"}`))
	if err != nil {
		t.Fatalf("Fundir(%s) devolvió error: %v", ruta, err)
	}
	if nuevos.SoulseekCarpetaDescargas != salida {
		t.Errorf("SoulseekCarpetaDescargas = %q, se esperaba %q", nuevos.SoulseekCarpetaDescargas, salida)
	}
	if _, err := Fundir(PorDefecto(), []byte(`{"soulseekCarpetaDescargas":"descargas"}`)); err == nil {
		t.Error("una ruta relativa no puede aceptarse")
	}
}

// TestFundirEtiquetarSoulseek cubre el criterio 6: etiquetar es booleano.
func TestFundirEtiquetarSoulseek(t *testing.T) {
	_, err := Fundir(PorDefecto(), []byte(`{"soulseekEtiquetar":"sí"}`))
	if err == nil {
		t.Fatal("se esperaba error")
	}
	esperado := "«soulseekEtiquetar» tiene que ser booleano, no texto"
	if err.Error() != esperado {
		t.Errorf("err = %q, se esperaba %q", err.Error(), esperado)
	}
}

// TestDesdeFicheroAntiguoSinModulos cubre el criterio 8: un fichero sin las
// claves nuevas carga sin aviso y deja los valores por defecto.
func TestDesdeFicheroAntiguoSinModulos(t *testing.T) {
	ajustes, aviso := DesdeFichero([]byte(`{"radioActivo":true}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if !ajustes.RadioActivo {
		t.Errorf("RadioActivo = false, se esperaba true")
	}
	if ajustes.SoulseekPuerto != 2234 {
		t.Errorf("SoulseekPuerto = %d, se esperaba 2234", ajustes.SoulseekPuerto)
	}
	if !ajustes.SoulseekEtiquetar {
		t.Errorf("SoulseekEtiquetar = false, se esperaba true")
	}
	if ajustes.SoulseekCalidad != "flacPreferido" {
		t.Errorf("SoulseekCalidad = %q, se esperaba %q", ajustes.SoulseekCalidad, "flacPreferido")
	}
}

// TestFundirApuntesActivo cubre el interruptor del módulo «Apuntes», apagado
// por defecto, sin tocar el resto.
func TestFundirApuntesActivo(t *testing.T) {
	ajustes := PorDefecto()
	if ajustes.ApuntesActivo {
		t.Errorf("ApuntesActivo = true, se esperaba false")
	}

	nuevos, err := Fundir(PorDefecto(), []byte(`{"apuntesActivo":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.ApuntesActivo = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}

	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"apuntesActivo":"sí"}`, "«apuntesActivo» tiene que ser booleano, no texto"},
	})
}

// TestFundirApuntesClaves cubre la lista de claves de playlist marcadas: lista
// válida, vacía y con duplicados (que se quedan una sola vez).
func TestFundirApuntesClaves(t *testing.T) {
	validos := []struct {
		recibido string
		claves   []int64
	}{
		{`{"apuntesClaves":[5,7]}`, []int64{5, 7}},
		{`{"apuntesClaves":[]}`, []int64{}},
		{`{"apuntesClaves":[5,5,7,5]}`, []int64{5, 7}},
	}
	for _, caso := range validos {
		nuevos, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err != nil {
			t.Fatalf("Fundir(%s) devolvió error: %v", caso.recibido, err)
		}
		esperado := PorDefecto()
		esperado.ApuntesClaves = caso.claves
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%s) = %+v, se esperaba %+v", caso.recibido, nuevos, esperado)
		}
	}

	const errorLista = "«apuntesClaves» tiene que ser una lista de claves de playlist (números enteros)"
	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"apuntesClaves":5}`, "«apuntesClaves» tiene que ser una lista, no número"},
		{`{"apuntesClaves":null}`, "«apuntesClaves» tiene que ser una lista, no nulo"},
		{`{"apuntesClaves":{"a":1}}`, "«apuntesClaves» tiene que ser una lista, no objeto"},
		{`{"apuntesClaves":[5,"7"]}`, errorLista},
		{`{"apuntesClaves":[-1]}`, errorLista},
		{`{"apuntesClaves":[5.5]}`, errorLista},
		// 2^63 cabe en float64 sin perder precisión y desbordaría int64.
		{`{"apuntesClaves":[9223372036854775808]}`, errorLista},
	})
}

// TestPodcastsPorDefecto cubre los cinco ajustes de Podcasts y sus valores de
// la tabla de la arquitectura.
func TestPodcastsPorDefecto(t *testing.T) {
	ajustes := PorDefecto()
	if ajustes.PodcastsActivo {
		t.Errorf("PodcastsActivo = true, se esperaba false")
	}
	if ajustes.PodcastsMinutosRefresco != 60 {
		t.Errorf("PodcastsMinutosRefresco = %d, se esperaba 60", ajustes.PodcastsMinutosRefresco)
	}
	if ajustes.PodcastsCarpetaDescargas != "" {
		t.Errorf("PodcastsCarpetaDescargas = %q, se esperaba vacío", ajustes.PodcastsCarpetaDescargas)
	}
	if !ajustes.PodcastsEnInicio {
		t.Errorf("PodcastsEnInicio = false, se esperaba true")
	}
	if !ajustes.PodcastsTiempoEnLaudstats {
		t.Errorf("PodcastsTiempoEnLaudstats = false, se esperaba true")
	}
}

// TestFundirPodcastsActivo cubre encender Podcasts sin tocar el resto.
func TestFundirPodcastsActivo(t *testing.T) {
	nuevos, err := Fundir(PorDefecto(), []byte(`{"podcastsActivo":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.PodcastsActivo = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
}

// TestFundirMostrarReproducciones cubre el interruptor: apagado por defecto,
// se guarda al encenderlo y rechaza lo que no es booleano.
func TestFundirMostrarReproducciones(t *testing.T) {
	if PorDefecto().MostrarReproducciones {
		t.Errorf("MostrarReproducciones = true por defecto, se esperaba false")
	}
	nuevos, err := Fundir(PorDefecto(), []byte(`{"mostrarReproducciones":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.MostrarReproducciones = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
	if _, err := Fundir(PorDefecto(), []byte(`{"mostrarReproducciones":"si"}`)); err == nil {
		t.Errorf("Fundir aceptó un valor no booleano")
	}
}

// TestFundirCheatCodes cubre el interruptor: apagado por defecto, se guarda al
// encenderlo y rechaza lo que no es booleano.
func TestFundirCheatCodes(t *testing.T) {
	if PorDefecto().CheatCodes {
		t.Errorf("CheatCodes = true por defecto, se esperaba false")
	}
	nuevos, err := Fundir(PorDefecto(), []byte(`{"cheatCodes":true}`))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.CheatCodes = true
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}
	if _, err := Fundir(PorDefecto(), []byte(`{"cheatCodes":"si"}`)); err == nil {
		t.Errorf("Fundir aceptó un valor no booleano")
	}
}

// TestFundirPodcastsMinutosRefresco cubre el rango entero del refresco.
func TestFundirPodcastsMinutosRefresco(t *testing.T) {
	for _, minutos := range []int{15, 60, 1440} {
		nuevos, err := Fundir(PorDefecto(), []byte(`{"podcastsMinutosRefresco":`+strconv.Itoa(minutos)+`}`))
		if err != nil {
			t.Fatalf("Fundir(%d) devolvió error: %v", minutos, err)
		}
		esperado := PorDefecto()
		esperado.PodcastsMinutosRefresco = minutos
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%d) = %+v, se esperaba %+v", minutos, nuevos, esperado)
		}
	}

	const errorRango = "«podcastsMinutosRefresco» tiene que ser un entero entre 15 y 1440"
	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"podcastsMinutosRefresco":14}`, errorRango},
		{`{"podcastsMinutosRefresco":1441}`, errorRango},
		{`{"podcastsMinutosRefresco":60.5}`, errorRango},
		{`{"podcastsMinutosRefresco":"60"}`, "«podcastsMinutosRefresco» tiene que ser número, no texto"},
		{`{"podcastsMinutosRefresco":null}`, "«podcastsMinutosRefresco» tiene que ser número, no nulo"},
	})
}

// TestFundirPodcastsCarpetaDescargas cubre la misma regla que la carpeta de
// descargas de Soulseek: absoluta o vacía, y se guarda limpia.
func TestFundirPodcastsCarpetaDescargas(t *testing.T) {
	validos := []struct {
		recibido string
		salida   string
	}{
		{`{"podcastsCarpetaDescargas":"/datos/x/../podcasts/"}`, "/datos/podcasts"},
		{`{"podcastsCarpetaDescargas":""}`, ""},
		{`{"podcastsCarpetaDescargas":"/datos/podcasts"}`, "/datos/podcasts"},
	}
	for _, caso := range validos {
		nuevos, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err != nil {
			t.Fatalf("Fundir(%s) devolvió error: %v", caso.recibido, err)
		}
		esperado := PorDefecto()
		esperado.PodcastsCarpetaDescargas = caso.salida
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%s) = %+v, se esperaba %+v", caso.recibido, nuevos, esperado)
		}
	}

	const errorRuta = "«podcastsCarpetaDescargas» tiene que ser una ruta absoluta o estar vacía"
	casosError := []casoErrorFundir{
		{`{"podcastsCarpetaDescargas":"descargas"}`, errorRuta},
		{`{"podcastsCarpetaDescargas":"/a\nb"}`, errorRuta},
		{`{"podcastsCarpetaDescargas":5}`, "«podcastsCarpetaDescargas» tiene que ser texto, no número"},
	}
	if runtime.GOOS != "windows" {
		casosError = append(casosError, casoErrorFundir{`{"podcastsCarpetaDescargas":"C:\\x"}`, errorRuta})
	}
	comprobarErroresFundir(t, casosError)
}

// TestFundirPodcastsBooleanos cubre los booleanos de visibilidad y el del
// contador del menú.
func TestFundirPodcastsBooleanos(t *testing.T) {
	for _, clave := range []string{"podcastsEnInicio", "podcastsCuentaEnMenu", "podcastsTiempoEnLaudstats"} {
		nuevos, err := Fundir(PorDefecto(), []byte(`{"`+clave+`":false}`))
		if err != nil {
			t.Fatalf("Fundir(%s) devolvió error: %v", clave, err)
		}
		esperado := PorDefecto()
		switch clave {
		case "podcastsEnInicio":
			esperado.PodcastsEnInicio = false
		case "podcastsCuentaEnMenu":
			esperado.PodcastsCuentaEnMenu = false
		default:
			esperado.PodcastsTiempoEnLaudstats = false
		}
		if !reflect.DeepEqual(nuevos, esperado) {
			t.Errorf("Fundir(%s) = %+v, se esperaba %+v", clave, nuevos, esperado)
		}
	}

	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"podcastsEnInicio":"sí"}`, "«podcastsEnInicio» tiene que ser booleano, no texto"},
		{`{"podcastsCuentaEnMenu":"sí"}`, "«podcastsCuentaEnMenu» tiene que ser booleano, no texto"},
		{`{"podcastsTiempoEnLaudstats":1}`, "«podcastsTiempoEnLaudstats» tiene que ser booleano, no número"},
	})
}

// TestDesdeFicheroArranqueWindowsViejo cubre el ajuste de la carcasa que ya no
// vive en el servidor: un fichero viejo con la clave carga sin aviso y sin
// perder los demás ajustes.
func TestDesdeFicheroArranqueWindowsViejo(t *testing.T) {
	ajustes, aviso := DesdeFichero([]byte(`{"arranqueWindows":true,"siempreEncima":true}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if !ajustes.SiempreEncima {
		t.Errorf("SiempreEncima = false, se esperaba true")
	}
}

// TestDesdeFicheroSoloArranqueWindows cubre que un fichero viejo con solo la
// clave retirada se queda en los valores por defecto y sin aviso.
func TestDesdeFicheroSoloArranqueWindows(t *testing.T) {
	ajustes, aviso := DesdeFichero([]byte(`{"arranqueWindows":true}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if !reflect.DeepEqual(ajustes, PorDefecto()) {
		t.Errorf("ajustes = %+v, se esperaba PorDefecto()", ajustes)
	}
}

// TestFundirRechazaArranqueWindows cubre que el PUT sigue rechazando la clave
// retirada como cualquier otra desconocida.
func TestFundirRechazaArranqueWindows(t *testing.T) {
	_, err := Fundir(PorDefecto(), []byte(`{"arranqueWindows":true}`))
	if err == nil {
		t.Fatal("se esperaba error")
	}
	esperado := "La clave «arranqueWindows» no existe; las válidas son: " + clavesValidas
	if err.Error() != esperado {
		t.Errorf("err = %q, se esperaba %q", err.Error(), esperado)
	}
}

// TestDesdeFicheroAntiguoSinPodcasts cubre que un fichero sin las claves nuevas
// carga sin aviso y deja los valores por defecto.
func TestDesdeFicheroAntiguoSinPodcasts(t *testing.T) {
	ajustes, aviso := DesdeFichero([]byte(`{"apuntesActivo":true}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if !ajustes.ApuntesActivo {
		t.Errorf("ApuntesActivo = false, se esperaba true")
	}
	if ajustes.PodcastsMinutosRefresco != 60 {
		t.Errorf("PodcastsMinutosRefresco = %d, se esperaba 60", ajustes.PodcastsMinutosRefresco)
	}
	if !ajustes.PodcastsEnInicio {
		t.Errorf("PodcastsEnInicio = false, se esperaba true")
	}
}

// TestDesdeFicheroApuntes cubre que la marca sobrevive a un fichero con las
// claves nuevas y que un fichero antiguo deja la lista vacía.
func TestDesdeFicheroApuntes(t *testing.T) {
	ajustes, aviso := DesdeFichero([]byte(`{"apuntesActivo":true,"apuntesClaves":[9,14]}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if !ajustes.ApuntesActivo {
		t.Errorf("ApuntesActivo = false, se esperaba true")
	}
	if !reflect.DeepEqual(ajustes.ApuntesClaves, []int64{9, 14}) {
		t.Errorf("ApuntesClaves = %v, se esperaba [9 14]", ajustes.ApuntesClaves)
	}

	antiguo, aviso := DesdeFichero([]byte(`{"siempreEncima":true}`), true)
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if len(antiguo.ApuntesClaves) != 0 {
		t.Errorf("ApuntesClaves = %v, se esperaba vacía", antiguo.ApuntesClaves)
	}
}

// TestEdicionCarpetasPorDefecto cubre el valor de arranque: lista vacía, nunca
// nil, y un traductor sin pares.
func TestEdicionCarpetasPorDefecto(t *testing.T) {
	ajustes := PorDefecto()
	if ajustes.EdicionCarpetas == nil {
		t.Fatal("EdicionCarpetas = nil, se esperaba lista vacía")
	}
	if len(ajustes.EdicionCarpetas) != 0 {
		t.Errorf("EdicionCarpetas = %v, se esperaba vacía", ajustes.EdicionCarpetas)
	}
	if ajustes.Traductor().Hay() {
		t.Errorf("Traductor().Hay() = true sin pares")
	}
	ajustes.EdicionCarpetas = []carpetas.Par{{Plex: "/m", Local: "/l"}}
	if !ajustes.Traductor().Hay() {
		t.Errorf("Traductor().Hay() = false con un par")
	}
}

// TestFundirEdicionCarpetas cubre la lista de pares: limpieza, claves exactas y
// propagación de los errores de Validar.
func TestFundirEdicionCarpetas(t *testing.T) {
	base := t.TempDir()
	local := base + string(filepath.Separator) + "."
	cuerpo := `{"edicionCarpetas":[{"plex":" /m/ ","local":` + strconv.Quote(local) + `}]}`
	nuevos, err := Fundir(PorDefecto(), []byte(cuerpo))
	if err != nil {
		t.Fatalf("Fundir devolvió error: %v", err)
	}
	esperado := PorDefecto()
	esperado.EdicionCarpetas = []carpetas.Par{{Plex: "/m", Local: filepath.Clean(local)}}
	if !reflect.DeepEqual(nuevos, esperado) {
		t.Errorf("Fundir = %+v, se esperaba %+v", nuevos, esperado)
	}

	const errorElemento = "Cada elemento de «edicionCarpetas» tiene que llevar «plex» y «local», y nada más"
	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"edicionCarpetas":5}`, "«edicionCarpetas» tiene que ser una lista, no número"},
		{`{"edicionCarpetas":[{"plex":"/m"}]}`, errorElemento},
		{`{"edicionCarpetas":[{"plex":"/m","local":"x","otra":1}]}`, errorElemento},
		{`{"edicionCarpetas":[{"plex":5,"local":"x"}]}`, errorElemento},
		{`{"edicionCarpetas":[{"plex":"","local":"x"}]}`, "Cada carpeta necesita su ruta en Plex y su ruta en este equipo"},
		{`{"edicionCarpetas":[{"plex":"m","local":` + strconv.Quote(local) + `}]}`, "La ruta de Plex «m» no es absoluta"},
	})
}

// TestCambiarEdicionActivo cubre el criterio 10: encender Edición sin pares es
// 400, y con pares válidos en el mismo cuerpo se enciende.
func TestCambiarEdicionActivo(t *testing.T) {
	almacen := NuevoAlmacen(filepath.Join(t.TempDir(), "ajustes.json"), PorDefecto())

	var falloError *fallo.Error
	if _, err := almacen.Cambiar([]byte(`{"edicionActivo":true}`)); !errors.As(err, &falloError) {
		t.Fatalf("Cambiar sin pares err = %v, se esperaba *fallo.Error", err)
	}
	if falloError.Estado != 400 {
		t.Errorf("estado = %d, se esperaba 400", falloError.Estado)
	}
	if falloError.Mensaje != "Para activar Edición, indica antes tus carpetas de música" {
		t.Errorf("mensaje = %q", falloError.Mensaje)
	}
	if almacen.Leer().EdicionActivo {
		t.Errorf("Cambiar con error encendió Edición")
	}

	local := t.TempDir()
	cuerpo := `{"edicionActivo":true,"edicionCarpetas":[{"plex":"/m","local":` + strconv.Quote(local) + `}]}`
	nuevos, err := almacen.Cambiar([]byte(cuerpo))
	if err != nil {
		t.Fatalf("Cambiar con pares devolvió error: %v", err)
	}
	if !nuevos.EdicionActivo || len(nuevos.EdicionCarpetas) != 1 {
		t.Errorf("Cambiar con pares = %+v, se esperaba Edición encendida con un par", nuevos)
	}
	if !almacen.Leer().EdicionActivo {
		t.Errorf("Edición no quedó encendida en memoria")
	}
}

// TestCambiarQuitarTodasLasCarpetas cubre el criterio 11: quitarlas todas con
// Edición encendida apaga el módulo y no es error.
func TestCambiarQuitarTodasLasCarpetas(t *testing.T) {
	actuales := PorDefecto()
	actuales.EdicionActivo = true
	actuales.EdicionCarpetas = []carpetas.Par{{Plex: "/m", Local: t.TempDir()}}
	almacen := NuevoAlmacen(filepath.Join(t.TempDir(), "ajustes.json"), actuales)

	nuevos, err := almacen.Cambiar([]byte(`{"edicionCarpetas":[]}`))
	if err != nil {
		t.Fatalf("Cambiar devolvió error: %v", err)
	}
	if nuevos.EdicionActivo {
		t.Errorf("EdicionActivo = true, se esperaba false")
	}
	if len(nuevos.EdicionCarpetas) != 0 {
		t.Errorf("EdicionCarpetas = %v, se esperaba vacía", nuevos.EdicionCarpetas)
	}
	if almacen.Leer().EdicionActivo {
		t.Errorf("Edición siguió encendida en memoria")
	}
}

// TestCargarAlArrancarApagaEdicion cubre el criterio 12: un fichero con Edición
// encendida y sin pares se apaga al cargar, avisa y no pierde el resto.
func TestCargarAlArrancarApagaEdicion(t *testing.T) {
	buf := capturarRegistro(t)
	ruta := filepath.Join(t.TempDir(), "ajustes.json")
	if err := os.WriteFile(ruta, []byte(`{"edicionActivo":true,"radioActivo":true}`), 0600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}

	ajustes := CargarAlArrancar(ruta)
	if ajustes.EdicionActivo {
		t.Errorf("EdicionActivo = true, se esperaba false")
	}
	if !ajustes.RadioActivo {
		t.Errorf("RadioActivo = false, se esperaba true")
	}
	if ajustes.RadioMinutosDirecto != 30 {
		t.Errorf("RadioMinutosDirecto = %d, se esperaba 30", ajustes.RadioMinutosDirecto)
	}
	const aviso = "ajustes.json: Edición se apaga porque no tiene carpetas de música; indícalas en Ajustes › Sonido › Módulos › Edición"
	if linea := strings.TrimSuffix(buf.String(), "\n"); linea != aviso {
		t.Errorf("registro = %q, se esperaba %q", linea, aviso)
	}
}

// TestCambiarCarpetaLocalInexistente cubre el criterio 13: una carpeta nueva
// que no existe es 400, pero una ya guardada (unidad caída) no impide cambiar
// otras claves.
func TestCambiarCarpetaLocalInexistente(t *testing.T) {
	inexistente := filepath.Join(t.TempDir(), "no-existe")
	cuerpo := `{"edicionCarpetas":[{"plex":"/m","local":` + strconv.Quote(inexistente) + `}]}`
	almacen := NuevoAlmacen(filepath.Join(t.TempDir(), "ajustes.json"), PorDefecto())

	var falloError *fallo.Error
	if _, err := almacen.Cambiar([]byte(cuerpo)); !errors.As(err, &falloError) {
		t.Fatalf("Cambiar err = %v, se esperaba *fallo.Error", err)
	}
	if falloError.Estado != 400 {
		t.Errorf("estado = %d, se esperaba 400", falloError.Estado)
	}
	esperado := "La carpeta «" + inexistente + "» no existe o no se puede leer desde este equipo"
	if falloError.Mensaje != esperado {
		t.Errorf("mensaje = %q, se esperaba %q", falloError.Mensaje, esperado)
	}

	actuales := PorDefecto()
	actuales.EdicionCarpetas = []carpetas.Par{{Plex: "/m", Local: inexistente}}
	otro := NuevoAlmacen(filepath.Join(t.TempDir(), "ajustes.json"), actuales)
	nuevos, err := otro.Cambiar([]byte(`{"siempreEncima":true}`))
	if err != nil {
		t.Fatalf("Cambiar otra clave devolvió error: %v", err)
	}
	if !nuevos.SiempreEncima {
		t.Errorf("SiempreEncima = false, se esperaba true")
	}
}

// TestFundirOrdenInicio cubre el criterio de la clave nueva: lista de grupos
// conocidos, sin repetidos, y los dos errores de validación.
func TestFundirOrdenInicio(t *testing.T) {
	valido, err := Fundir(PorDefecto(), []byte(`{"ordenInicio":["radio","recientes","radio"]}`))
	if err != nil {
		t.Fatalf("Fundir válido devolvió error: %v", err)
	}
	esperado := []string{"radio", "recientes"}
	if !reflect.DeepEqual(valido.OrdenInicio, esperado) {
		t.Errorf("OrdenInicio = %v, se esperaba %v", valido.OrdenInicio, esperado)
	}

	if PorDefecto().OrdenInicio == nil {
		t.Error("PorDefecto().OrdenInicio es nil, se esperaba lista vacía")
	}
	if ajustes, _ := DesdeFichero([]byte(`{}`), true); ajustes.OrdenInicio == nil {
		t.Error("DesdeFichero sin la clave deja OrdenInicio nil, se esperaba lista vacía")
	}

	casos := []struct {
		recibido string
		error    string
	}{
		{`{"ordenInicio":"x"}`, "«ordenInicio» tiene que ser una lista, no texto"},
		{`{"ordenInicio":["pez"]}`, "«ordenInicio» solo admite estos grupos: podcasts, recientes, radio, armario"},
		{`{"ordenInicio":[1]}`, "«ordenInicio» solo admite estos grupos: podcasts, recientes, radio, armario"},
	}
	for _, caso := range casos {
		_, err := Fundir(PorDefecto(), []byte(caso.recibido))
		if err == nil {
			t.Errorf("Fundir(%s): se esperaba el error %q", caso.recibido, caso.error)
		} else if err.Error() != caso.error {
			t.Errorf("Fundir(%s): err = %q, se esperaba %q", caso.recibido, err.Error(), caso.error)
		}
	}
}

// TestFundirAtajoVentana cubre el atajo global de la ventana: combinación
// válida, vacío (sin atajo), no-texto y los formatos rechazados.
func TestFundirAtajoVentana(t *testing.T) {
	valido, err := Fundir(PorDefecto(), []byte(`{"atajoVentana":"Ctrl+Alt+L"}`))
	if err != nil {
		t.Fatalf("Fundir válido devolvió error: %v", err)
	}
	if valido.AtajoVentana != "Ctrl+Alt+L" {
		t.Errorf("AtajoVentana = %q, se esperaba %q", valido.AtajoVentana, "Ctrl+Alt+L")
	}

	vacio, err := Fundir(PorDefecto(), []byte(`{"atajoVentana":""}`))
	if err != nil {
		t.Fatalf("Fundir vacío devolvió error: %v", err)
	}
	if vacio.AtajoVentana != "" {
		t.Errorf("AtajoVentana = %q, se esperaba vacío", vacio.AtajoVentana)
	}

	comprobarErroresFundir(t, []casoErrorFundir{
		{`{"atajoVentana":5}`, "«atajoVentana» tiene que ser texto, no número"},
		{`{"atajoVentana":null}`, "«atajoVentana» tiene que ser texto, no nulo"},
	})
	for _, recibido := range []string{
		`{"atajoVentana":"L"}`,
		`{"atajoVentana":"Ctrl+"}`,
		`{"atajoVentana":"Ctrl+L+M"}`,
		`{"atajoVentana":"Ctrl+F25"}`,
		`{"atajoVentana":"Ctrl+Ctrl+L"}`,
	} {
		_, err := Fundir(PorDefecto(), []byte(recibido))
		if err == nil {
			t.Errorf("Fundir(%s): se esperaba error", recibido)
			continue
		}
		if !strings.Contains(err.Error(), "atajoVentana") {
			t.Errorf("Fundir(%s): el error debería nombrar atajoVentana y fue: %v", recibido, err)
		}
		if !strings.Contains(err.Error(), formatoAtajo) {
			t.Errorf("Fundir(%s): el error debería explicar el formato y fue: %v", recibido, err)
		}
	}
}
