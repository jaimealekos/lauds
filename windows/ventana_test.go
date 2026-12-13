// Pruebas de ventana.go. No abren ninguna ventana ni tocan la red: Accion se
// comprueba contra una ventana de mentira metida en ventanaActiva, que solo
// apunta a qué método la llaman. Cada prueba la restaura con defer.
package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// ventanaFalsa cumple Ventana apuntando cada llamada, para poder exigir que un
// nombre llame a su método y solo al suyo.
type ventanaFalsa struct {
	recargas        int
	reintentos      int
	pantallas       int
	minimizadas     int
	maximizadas     int
	movidas         int
	cierres         int
	salidas         int
	siempreEncima   []bool
	redimensionados []uintptr
	chincheta       bool
	chinchetas      []bool
	bandejas        []bool
	atajos          []string
}

func (v *ventanaFalsa) Recargar()                 { v.recargas++ }
func (v *ventanaFalsa) ReintentarServidor()       { v.reintentos++ }
func (v *ventanaFalsa) AlternarPantallaCompleta() { v.pantallas++ }
func (v *ventanaFalsa) Minimizar()                { v.minimizadas++ }
func (v *ventanaFalsa) AlternarMaximizada()       { v.maximizadas++ }
func (v *ventanaFalsa) MoverConElRaton()          { v.movidas++ }
func (v *ventanaFalsa) PonerSiempreEncima(activo bool) {
	v.siempreEncima = append(v.siempreEncima, activo)
}
func (v *ventanaFalsa) ChinchetaPuesta() bool { return v.chincheta }
func (v *ventanaFalsa) PonerChincheta(activo bool) {
	v.chincheta = activo
	v.chinchetas = append(v.chinchetas, activo)
}
func (v *ventanaFalsa) RedimensionarConElRaton(borde uintptr) {
	v.redimensionados = append(v.redimensionados, borde)
}
func (v *ventanaFalsa) PonerBandeja(activo bool) { v.bandejas = append(v.bandejas, activo) }
func (v *ventanaFalsa) PonerAtajo(texto string) error {
	v.atajos = append(v.atajos, texto)
	return nil
}
func (v *ventanaFalsa) Cerrar() { v.cierres++ }
func (v *ventanaFalsa) Salir()  { v.salidas++ }

// montarVentanaFalsa deja una ventana de mentira en ventanaActiva y devuelve la
// función que repone la anterior. Cada prueba la aplaza nada más montarla.
func montarVentanaFalsa() (*ventanaFalsa, func()) {
	anterior := ventanaActiva
	falsa := &ventanaFalsa{}
	ventanaActiva = falsa
	return falsa, func() { ventanaActiva = anterior }
}

// El JavaScript de los atajos tiene que enganchar keydown en fase de captura,
// llamar al puente por su nombre literal «laudsVentana» y ligar cada tecla a su
// acción. Si se pierde la captura, se intercambian las acciones o se cuela una
// tecla de la web (F5 a secas, Ctrl+T), se pone roja.
func TestAtajosJSContieneLasTeclasYElPuente(t *testing.T) {
	js := AtajosJS()

	if !strings.Contains(js, "laudsVentana") {
		t.Error("AtajosJS debería llamar al puente «laudsVentana» y no aparece")
	}

	// En fase de captura (tercer argumento true) las teclas llegan antes que a
	// la página; con false, Ctrl+F5 y F11 se los quedaría el navegador.
	captura := regexp.MustCompile(`addEventListener\('keydown',[\s\S]*\}, true\);`)
	if !captura.MatchString(js) {
		t.Errorf("AtajosJS debería enganchar keydown en fase de captura (true) y fue:\n%s", js)
	}

	// Cada tecla con su acción y su preventDefault delante.
	casos := []struct {
		tecla  string
		patron string
	}{
		{"Ctrl+F5", `evento\.ctrlKey && evento\.key === 'F5'\)\s*\{\s*evento\.preventDefault\(\);\s*window\.laudsVentana\('recargar'\);`},
		{"F11", `evento\.key === 'F11'\)\s*\{\s*evento\.preventDefault\(\);\s*window\.laudsVentana\('pantalla-completa'\);`},
		{"Ctrl+Q", `evento\.ctrlKey && evento\.code === 'KeyQ'\)\s*\{\s*evento\.preventDefault\(\);\s*window\.laudsVentana\('salir'\);`},
	}
	for _, caso := range casos {
		if !regexp.MustCompile(caso.patron).MatchString(js) {
			t.Errorf("AtajosJS debería ligar %s a su acción con preventDefault y no lo hace:\n%s", caso.tecla, js)
		}
	}

	// preventDefault solo en las tres teclas, ni una rama de más.
	if n := strings.Count(js, "preventDefault"); n != 3 {
		t.Errorf("AtajosJS debería llamar a preventDefault exactamente 3 veces y lo hace %d", n)
	}

	/* F5 a secas lo resuelve la web (refresco suave) y Ctrl+T, el «siempre
	 * encima»: la carcasa no puede capturarlos, o habría dos manejadores. Se
	 * exige que toda aparición de la condición de F5 lleve Ctrl delante y que
	 * no haya un KeyT. */
	ctrlF5 := strings.Count(js, "evento.ctrlKey && evento.key === 'F5'")
	f5 := strings.Count(js, "evento.key === 'F5'")
	if ctrlF5 == 0 || ctrlF5 != f5 {
		t.Errorf("AtajosJS debería atender F5 solo con Ctrl (Ctrl+F5) y hubo %d con Ctrl de %d apariciones:\n%s", ctrlF5, f5, js)
	}
	if strings.Contains(js, "KeyT") {
		t.Errorf("AtajosJS no debe capturar Ctrl+T, que lo resuelve la web:\n%s", js)
	}
}

// TestPausaCierreJSPausaAudioYVideo comprueba que el JavaScript del cierre
// pausa todos los medios: si se pierde el pause o el selector, el audio podría
// seguir sonando hasta que WebView2 se destruya.
func TestPausaCierreJSPausaAudioYVideo(t *testing.T) {
	for _, medio := range []string{"audio", "video"} {
		if !strings.Contains(pausaCierreJS, medio) {
			t.Errorf("pausaCierreJS debería incluir <%s> y no aparece: %s", medio, pausaCierreJS)
		}
	}
	if !strings.Contains(pausaCierreJS, "pause") {
		t.Errorf("pausaCierreJS debería llamar a pause: %s", pausaCierreJS)
	}
	if !strings.Contains(pausaCierreJS, "querySelectorAll") {
		t.Errorf("pausaCierreJS debería recorrer los medios con querySelectorAll: %s", pausaCierreJS)
	}
}

// «recargar» llama a Recargar y a nada más.
func TestAccionRecargarLlamaSoloARecargar(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionRecargar); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionRecargar, err)
	}
	if falsa.recargas != 1 || falsa.pantallas != 0 || falsa.cierres != 0 {
		t.Errorf("se esperaba una recarga y nada más, y hubo recargas=%d, pantallas=%d, cierres=%d", falsa.recargas, falsa.pantallas, falsa.cierres)
	}
}

// «reintentar» llama a ReintentarServidor y a nada más: es el botón de la
// página de caída.
func TestAccionReintentarLlamaSoloAReintentarServidor(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionReintentar); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionReintentar, err)
	}
	if falsa.reintentos != 1 || falsa.recargas != 0 || falsa.salidas != 0 || falsa.cierres != 0 {
		t.Errorf("se esperaba un reintento y nada más, y hubo reintentos=%d, recargas=%d, salidas=%d, cierres=%d",
			falsa.reintentos, falsa.recargas, falsa.salidas, falsa.cierres)
	}
}

// «pantalla-completa» llama a AlternarPantallaCompleta y a nada más.
func TestAccionPantallaCompletaLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionPantallaCompleta); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionPantallaCompleta, err)
	}
	if falsa.recargas != 0 || falsa.pantallas != 1 || falsa.cierres != 0 {
		t.Errorf("se esperaba una pantalla completa y nada más, y hubo recargas=%d, pantallas=%d, cierres=%d", falsa.recargas, falsa.pantallas, falsa.cierres)
	}
}

// «salir» llama a Salir (cierre de verdad) y a nada más: es lo de Ctrl+Q.
func TestAccionSalirLlamaSoloASalir(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionSalir); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionSalir, err)
	}
	if falsa.salidas != 1 || falsa.cierres != 0 || falsa.recargas != 0 || falsa.pantallas != 0 {
		t.Errorf("se esperaba una salida y nada más, y hubo salidas=%d, cierres=%d, recargas=%d, pantallas=%d",
			falsa.salidas, falsa.cierres, falsa.recargas, falsa.pantallas)
	}
}

// «cerrar-ventana» llama a Cerrar y a nada más: es la X de la barra de lauds,
// que con la bandeja puesta oculta en vez de terminar.
func TestAccionCerrarVentanaLlamaSoloACerrar(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionCerrarVentana); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionCerrarVentana, err)
	}
	if falsa.cierres != 1 || falsa.salidas != 0 || falsa.recargas != 0 || falsa.pantallas != 0 {
		t.Errorf("se esperaba un cierre y nada más, y hubo cierres=%d, salidas=%d, recargas=%d, pantallas=%d",
			falsa.cierres, falsa.salidas, falsa.recargas, falsa.pantallas)
	}
}

// «minimizar» llama a Minimizar y a nada más.
func TestAccionMinimizarLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionMinimizar); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionMinimizar, err)
	}
	if falsa.minimizadas != 1 || falsa.maximizadas != 0 || falsa.movidas != 0 || falsa.cierres != 0 {
		t.Errorf("se esperaba minimizar una vez y nada más, y hubo minimizadas=%d, maximizadas=%d, movidas=%d, cierres=%d", falsa.minimizadas, falsa.maximizadas, falsa.movidas, falsa.cierres)
	}
}

// «maximizar» llama a AlternarMaximizada y a nada más.
func TestAccionMaximizarLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionMaximizar); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionMaximizar, err)
	}
	if falsa.maximizadas != 1 || falsa.minimizadas != 0 || falsa.movidas != 0 || falsa.cierres != 0 {
		t.Errorf("se esperaba alternar la maximización una vez y nada más, y hubo minimizadas=%d, maximizadas=%d, movidas=%d, cierres=%d", falsa.minimizadas, falsa.maximizadas, falsa.movidas, falsa.cierres)
	}
}

// «mover» llama a MoverConElRaton y a nada más.
func TestAccionMoverLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := Accion(accionMover); err != nil {
		t.Fatalf("Accion(%q) no debería devolver error y llegó: %v", accionMover, err)
	}
	if falsa.movidas != 1 || falsa.minimizadas != 0 || falsa.maximizadas != 0 || falsa.cierres != 0 {
		t.Errorf("se esperaba mover una vez y nada más, y hubo minimizadas=%d, maximizadas=%d, movidas=%d, cierres=%d", falsa.minimizadas, falsa.maximizadas, falsa.movidas, falsa.cierres)
	}
}

// Los tres nombres de redimensionar llaman a RedimensionarConElRaton con el
// código de borde de Win32 que fija el contrato —arriba (12), arriba-izquierda
// (13) y arriba-derecha (14)— y a ningún otro método.
func TestAccionRedimensionarLlamaSoloASuMetodo(t *testing.T) {
	casos := []struct {
		accion string
		borde  uintptr
	}{
		{accionRedimensionarArriba, 12},          // HTTOP
		{accionRedimensionarArribaIzquierda, 13}, // HTTOPLEFT
		{accionRedimensionarArribaDerecha, 14},   // HTTOPRIGHT
	}
	for _, caso := range casos {
		falsa, restaurar := montarVentanaFalsa()

		if err := Accion(caso.accion); err != nil {
			t.Errorf("Accion(%q) no debería devolver error y llegó: %v", caso.accion, err)
		}
		if len(falsa.redimensionados) != 1 || falsa.redimensionados[0] != caso.borde {
			t.Errorf("Accion(%q) debería llamar a RedimensionarConElRaton(%d) y llamó con %v",
				caso.accion, caso.borde, falsa.redimensionados)
		}
		if falsa.minimizadas != 0 || falsa.maximizadas != 0 || falsa.movidas != 0 || falsa.cierres != 0 {
			t.Errorf("Accion(%q) no debería llamar a ningún otro método, y hubo minimizadas=%d, maximizadas=%d, movidas=%d, cierres=%d",
				caso.accion, falsa.minimizadas, falsa.maximizadas, falsa.movidas, falsa.cierres)
		}

		restaurar()
	}
}

// Sin ventana montada, los tres nombres de redimensionar devuelven error en vez
// de reventar, igual que las acciones de siempre.
func TestAccionRedimensionarSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	for _, accion := range []string{accionRedimensionarArriba, accionRedimensionarArribaIzquierda, accionRedimensionarArribaDerecha} {
		if err := Accion(accion); err == nil {
			t.Errorf("Accion(%q) con ventanaActiva a nil debería devolver error y no devolvió ninguno", accion)
		} else if !strings.Contains(err.Error(), "ventana") {
			t.Errorf("el error de Accion(%q) debería decir que todavía no hay ventana y fue: %v", accion, err)
		}
	}
}

// El criterio del contrato: con marco, sin barra de título y sin maximizar, el
// área de cliente sube hasta el borde de arriba de la ventana y la franja
// blanca desaparece.
func TestArribaAreaClienteSubeHastaElBorde(t *testing.T) {
	if obtenido := arribaAreaCliente(100, 108, 0x000F0000); obtenido != 100 {
		t.Errorf("arribaAreaCliente(100, 108, 0x000F0000) debería dar 100 y dio %d", obtenido)
	}
}

// Maximizada, sin WS_THICKFRAME (pantalla completa) o con barra de título se
// devuelve lo que calculó Windows: el área de cliente no se toca.
func TestArribaAreaClienteRespetaLoQueCalculaWindows(t *testing.T) {
	casos := []struct {
		arribaVentana    int32
		arribaPorDefecto int32
		estilo           uintptr
		esperado         int32
	}{
		{-8, 0, 0x010F0000, 0},      // maximizada (WS_MAXIMIZE)
		{100, 104, 0x00000000, 104}, // sin WS_THICKFRAME (pantalla completa)
		{100, 131, 0x00CF0000, 131}, // con barra de título (WS_CAPTION)
	}
	for _, caso := range casos {
		if obtenido := arribaAreaCliente(caso.arribaVentana, caso.arribaPorDefecto, caso.estilo); obtenido != caso.esperado {
			t.Errorf("arribaAreaCliente(%d, %d, %#08x) debería dar %d y dio %d",
				caso.arribaVentana, caso.arribaPorDefecto, caso.estilo, caso.esperado, obtenido)
		}
	}
}

// Las tres acciones nuevas, sin ventana montada, devuelven error en vez de
// reventar; es el mismo contrato que las de siempre.
func TestAccionDeVentanaSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	for _, accion := range []string{accionMinimizar, accionMaximizar, accionMover} {
		if err := Accion(accion); err == nil {
			t.Errorf("Accion(%q) con ventanaActiva a nil debería devolver error y no devolvió ninguno", accion)
		} else if !strings.Contains(err.Error(), "ventana") {
			t.Errorf("el error de Accion(%q) debería decir que todavía no hay ventana y fue: %v", accion, err)
		}
	}
}

// URLConMarca añade app=windows e idioma a una URL sin query; query.Encode()
// deja las claves en orden alfabético, así que app=windows va antes de idioma.
func TestURLConMarcaAnadeLaQuery(t *testing.T) {
	const entrada = "http://mi-servidor:32500"
	const esperada = "http://mi-servidor:32500?app=windows&idioma=es"
	if obtenida := URLConMarca(entrada, "es"); obtenida != esperada {
		t.Errorf("URLConMarca(%q) debería dar %q y dio %q", entrada, esperada, obtenida)
	}
}

// URLConMarca respeta la query que ya trae y el fragmento.
func TestURLConMarcaRespetaQueryYFragmento(t *testing.T) {
	const entrada = "http://x/?a=1#/inicio"
	const esperada = "http://x/?a=1&app=windows&idioma=en#/inicio"
	if obtenida := URLConMarca(entrada, "en"); obtenida != esperada {
		t.Errorf("URLConMarca(%q) debería dar %q y dio %q", entrada, esperada, obtenida)
	}
}

// URLConMarca no duplica app=windows si ya está: la query se reescribe
// siempre, así que aun así llega el idioma.
func TestURLConMarcaNoDuplicaElMarcador(t *testing.T) {
	const entrada = "http://x/?app=windows"
	const esperada = "http://x/?app=windows&idioma=es"
	if obtenida := URLConMarca(entrada, "es"); obtenida != esperada {
		t.Errorf("URLConMarca(%q) debería dar %q y dio %q", entrada, esperada, obtenida)
	}
}

// El idioma que manda es el de Windows, no el que ya trajera la URL.
func TestURLConMarcaSustituyeElIdiomaQueYaTraeLaURL(t *testing.T) {
	const entrada = "http://x/?idioma=fr"
	const esperada = "http://x/?app=windows&idioma=es"
	if obtenida := URLConMarca(entrada, "es"); obtenida != esperada {
		t.Errorf("URLConMarca(%q) debería dar %q y dio %q", entrada, esperada, obtenida)
	}
}

// Una URL que no se puede analizar se devuelve tal cual: la validación es cosa
// de abrirVentana.
func TestURLConMarcaConUrlInvalidaLaDevuelveIgual(t *testing.T) {
	const entrada = "://esto no es una url"
	if obtenida := URLConMarca(entrada, "es"); obtenida != entrada {
		t.Errorf("URLConMarca(%q) debería devolver la entrada y devolvió %q", entrada, obtenida)
	}
}

// El criterio del contrato: de 0x00CF0000 se va WS_CAPTION (0x00C00000) y se
// quedan WS_THICKFRAME, WS_MINIMIZEBOX, WS_MAXIMIZEBOX y WS_SYSMENU (0x000F0000).
func TestQuitarBarraTituloDejaElRestoDelEstilo(t *testing.T) {
	if obtenido := quitarBarraTitulo(0x00CF0000); obtenido != 0x000F0000 {
		t.Errorf("quitarBarraTitulo(0x00CF0000) debería dar 0x000F0000 y dio %#08x", obtenido)
	}
}

// Un nombre inventado devuelve error con ese nombre y no llama a nada.
func TestAccionDesconocidaDevuelveErrorYSinLlamadas(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	const inventada = "bailar"
	err := Accion(inventada)
	if err == nil {
		t.Fatalf("Accion(%q) debería devolver error y no devolvió ninguno", inventada)
	}
	if !strings.Contains(err.Error(), inventada) {
		t.Errorf("el error debería nombrar «%s» y fue: %v", inventada, err)
	}
	for _, valida := range []string{accionRecargar, accionReintentar, accionPantallaCompleta, accionSalir, accionCerrarVentana, accionMinimizar, accionMaximizar, accionMover, accionRedimensionarArriba, accionRedimensionarArribaIzquierda, accionRedimensionarArribaDerecha} {
		if !strings.Contains(err.Error(), valida) {
			t.Errorf("el error debería listar «%s» entre las acciones válidas y fue: %v", valida, err)
		}
	}
	if falsa.recargas != 0 || falsa.pantallas != 0 || falsa.cierres != 0 {
		t.Errorf("con un nombre desconocido no se debería llamar a ningún método, y hubo recargas=%d, pantallas=%d, cierres=%d", falsa.recargas, falsa.pantallas, falsa.cierres)
	}
}

// Sin ventana montada se devuelve error en vez de reventar.
func TestAccionSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	err := Accion(accionRecargar)
	if err == nil {
		t.Fatal("con ventanaActiva a nil se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "ventana") {
		t.Errorf("el error debería decir que todavía no hay ventana y fue: %v", err)
	}
}

// 5. «reintentar» sin ventana activa da el mismo error que las demás acciones.
func TestAccionReintentarSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	err := Accion(accionReintentar)
	if err == nil {
		t.Fatalf("Accion(%q) con ventanaActiva a nil debería devolver error y no devolvió ninguno", accionReintentar)
	}
	if !strings.Contains(err.Error(), "ventana") {
		t.Errorf("el error debería decir que todavía no hay ventana y fue: %v", err)
	}
}

// El marcador devuelve exactamente la cadena del contrato, con el punto y coma,
// que es lo que permite a la web saber que la abre el .exe y no un navegador.
func TestMarcadorJSMarcaLaCarcasa(t *testing.T) {
	const esperado = "window.laudsCarcasa = true;"
	if js := MarcadorJS(); js != esperado {
		t.Errorf("MarcadorJS debería devolver exactamente %q y devolvió: %q", esperado, js)
	}
}

// Encender el siempre encima llama a PonerSiempreEncima(true) una vez y a nada
// más.
func TestSiempreEncimaActivoLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := SiempreEncima(true); err != nil {
		t.Fatalf("SiempreEncima(true) no debería devolver error y llegó: %v", err)
	}
	if len(falsa.siempreEncima) != 1 || falsa.siempreEncima[0] != true {
		t.Errorf("se esperaba una llamada a PonerSiempreEncima(true) y hubo %v", falsa.siempreEncima)
	}
	if falsa.recargas != 0 || falsa.pantallas != 0 || falsa.cierres != 0 {
		t.Errorf("SiempreEncima(true) no debería llamar a ningún otro método, y hubo recargas=%d, pantallas=%d, cierres=%d", falsa.recargas, falsa.pantallas, falsa.cierres)
	}
}

// Apagar el siempre encima llama a PonerSiempreEncima(false).
func TestSiempreEncimaInactivoLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := SiempreEncima(false); err != nil {
		t.Fatalf("SiempreEncima(false) no debería devolver error y llegó: %v", err)
	}
	if len(falsa.siempreEncima) != 1 || falsa.siempreEncima[0] != false {
		t.Errorf("se esperaba una llamada a PonerSiempreEncima(false) y hubo %v", falsa.siempreEncima)
	}
	if falsa.recargas != 0 || falsa.pantallas != 0 || falsa.cierres != 0 {
		t.Errorf("SiempreEncima(false) no debería llamar a ningún otro método, y hubo recargas=%d, pantallas=%d, cierres=%d", falsa.recargas, falsa.pantallas, falsa.cierres)
	}
}

// Sin ventana montada se devuelve error en vez de reventar.
func TestSiempreEncimaSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	if err := SiempreEncima(true); err == nil {
		t.Fatal("con ventanaActiva a nil se esperaba error y no hubo ninguno")
	} else if !strings.Contains(err.Error(), "ventana") {
		t.Errorf("el error debería decir que todavía no hay ventana y fue: %v", err)
	}
}

// AtajoVentana pasa el texto a PonerAtajo y a nada más; la ventana de mentira
// solo apunta lo que le piden.
func TestAtajoVentanaLlamaSoloASuMetodo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := AtajoVentana("Ctrl+Alt+L"); err != nil {
		t.Fatalf("AtajoVentana no debería devolver error y llegó: %v", err)
	}
	if len(falsa.atajos) != 1 || falsa.atajos[0] != "Ctrl+Alt+L" {
		t.Errorf("se esperaba una llamada a PonerAtajo(%q) y hubo %v", "Ctrl+Alt+L", falsa.atajos)
	}
	if falsa.recargas != 0 || falsa.pantallas != 0 || falsa.cierres != 0 {
		t.Errorf("AtajoVentana no debería llamar a ningún otro método, y hubo recargas=%d, pantallas=%d, cierres=%d", falsa.recargas, falsa.pantallas, falsa.cierres)
	}
}

// Sin ventana montada, AtajoVentana devuelve error en vez de reventar.
func TestAtajoVentanaSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	if err := AtajoVentana("Ctrl+Alt+L"); err == nil {
		t.Fatal("con ventanaActiva a nil se esperaba error y no hubo ninguno")
	} else if !strings.Contains(err.Error(), "ventana") {
		t.Errorf("el error debería decir que todavía no hay ventana y fue: %v", err)
	}
}

// Sin HWND no hay nada que aplicar: no se llama a SetWindowPos.
func TestOrdenSiempreEncimaSinHwndNoAplica(t *testing.T) {
	for _, activo := range []bool{true, false} {
		posicion, banderas, aplicar := ordenSiempreEncima(0, activo)
		if aplicar {
			t.Errorf("ordenSiempreEncima(0, %v) no debería aplicar y devolvió aplicar=true", activo)
		}
		if posicion != 0 || banderas != 0 {
			t.Errorf("ordenSiempreEncima(0, %v) no debería devolver posición ni banderas y devolvió posicion=%#x banderas=%#x", activo, posicion, banderas)
		}
	}
}

// Con HWND y activo se aplica HWND_TOPMOST (-1) sin mover ni redimensionar: las
// banderas son SWP_NOMOVE (0x0002), SWP_NOSIZE (0x0001) y SWP_NOACTIVATE
// (0x0010). Los valores van escritos como números de Win32 y no con las
// constantes del código, para que la prueba vigile de verdad.
func TestOrdenSiempreEncimaActivoUsaTopmostYNoMueve(t *testing.T) {
	const hwnd = 0x1234
	posicion, banderas, aplicar := ordenSiempreEncima(hwnd, true)
	if !aplicar {
		t.Fatalf("ordenSiempreEncima(%#x, true) debería aplicar", hwnd)
	}
	const topmost = ^uintptr(0) // -1 de HWND_TOPMOST
	if posicion != topmost {
		t.Errorf("se esperaba HWND_TOPMOST (-1) y llegó posicion=%#x", posicion)
	}
	const noMoveNoSizeNoActivate = uintptr(0x0002 | 0x0001 | 0x0010) // SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE
	if banderas != noMoveNoSizeNoActivate {
		t.Errorf("se esperaban SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE (0x0002|0x0001|0x0010) y llegaron banderas=%#x", banderas)
	}
}

// Con HWND y sin activo se aplica HWND_NOTOPMOST (-2) con las mismas banderas.
func TestOrdenSiempreEncimaInactivoUsaNotopmostYNoMueve(t *testing.T) {
	const hwnd = 0x1234
	posicion, banderas, aplicar := ordenSiempreEncima(hwnd, false)
	if !aplicar {
		t.Fatalf("ordenSiempreEncima(%#x, false) debería aplicar", hwnd)
	}
	const notopmost = ^uintptr(1) // -2 de HWND_NOTOPMOST
	if posicion != notopmost {
		t.Errorf("se esperaba HWND_NOTOPMOST (-2) y llegó posicion=%#x", posicion)
	}
	const noMoveNoSizeNoActivate = uintptr(0x0002 | 0x0001 | 0x0010) // SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE
	if banderas != noMoveNoSizeNoActivate {
		t.Errorf("se esperaban SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE (0x0002|0x0001|0x0010) y llegaron banderas=%#x", banderas)
	}
}

// El criterio del contrato: quedaPorAplicar solo mira el bit WS_EX_TOPMOST del
// estilo extendido. Con activo y sin el bit, o sin activo y con el bit, hay que
// repetir. Los valores van en números de Win32, no con las constantes del
// código, y se prueba con otros bits alrededor para vigilar que no mire de más.
func TestQuedaPorAplicarMiraSoloElBitTopmost(t *testing.T) {
	const topmost = uintptr(0x00000008) // WS_EX_TOPMOST
	// WS_EX_WINDOWEDGE (0x0100) y WS_EX_LAYERED (0x80000): bits que no son suyos.
	const otros = uintptr(0x00000100 | 0x00080000)

	casos := []struct {
		estilo   uintptr
		activo   bool
		esperado bool
	}{
		{0, true, true},                // activo y sin el bit: falta por aplicar
		{topmost, true, false},         // activo y con el bit: ya está
		{topmost, false, true},         // sin activo y con el bit: sobra
		{0, false, false},              // sin activo y sin el bit: nada que hacer
		{otros, true, true},            // otros bits no cuentan
		{topmost | otros, true, false}, // el suyo manda aunque haya otros
		{otros, false, false},          // otros bits sin el suyo no piden nada
	}
	for _, caso := range casos {
		if obtenido := quedaPorAplicar(caso.estilo, caso.activo); obtenido != caso.esperado {
			t.Errorf("quedaPorAplicar(%#x, %v) debería dar %v y dio %v",
				caso.estilo, caso.activo, caso.esperado, obtenido)
		}
	}
}

// El criterio del contrato: con la chincheta puesta se va WS_MINIMIZEBOX
// (0x00020000) y con la chincheta quitada se vuelve a poner; los demás bits del
// estilo no se tocan. El caso con barra de título vigila justo eso: WS_CAPTION
// (0x00C00000), WS_THICKFRAME, WS_MAXIMIZEBOX y WS_SYSMENU siguen ahí.
func TestEstiloConChinchetaQuitaYPoneSoloElBitDeMinimizar(t *testing.T) {
	const minimizar = uintptr(0x00020000) // WS_MINIMIZEBOX
	casos := []struct {
		estilo   uintptr
		activo   bool
		esperado uintptr
	}{
		{0x00CF0000, true, 0x00CD0000}, // 0x00CF0000 &^ 0x00020000
		{0x00CD0000, false, 0x00CF0000},
		{0x000F0000, true, 0x000D0000},
		{0x000D0000, false, 0x000F0000},
		{0x000F0000, false, 0x000F0000}, // ya estaba puesto
		{0x000D0000, true, 0x000D0000},  // ya estaba quitado
	}
	for _, caso := range casos {
		if obtenido := estiloConChincheta(caso.estilo, caso.activo); obtenido != caso.esperado {
			t.Errorf("estiloConChincheta(%#08x, %v) debería dar %#08x y dio %#08x",
				caso.estilo, caso.activo, caso.esperado, obtenido)
		}
	}

	// Sin tocar otros bits: el resultado solo puede diferir en WS_MINIMIZEBOX.
	const completo = uintptr(0x00CF0000)
	if obtenido := estiloConChincheta(completo, true); obtenido|minimizar != completo {
		t.Errorf("estiloConChincheta(%#08x, true) cambió bits de más: %#08x", completo, obtenido)
	}
	if obtenido := estiloConChincheta(completo&^minimizar, false); obtenido != completo {
		t.Errorf("estiloConChincheta sin el bit y activo=false no repuso WS_MINIMIZEBOX: %#08x", obtenido)
	}
}

// «leer» devuelve el estado actual sin tocarlo ni llamar a PonerChincheta.
func TestChinchetaLeerDevuelveElEstadoSinCambiarlo(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()
	falsa.chincheta = true

	activa, err := Chincheta(chinchetaLeer)
	if err != nil {
		t.Fatalf("Chincheta(%q) no debería devolver error y llegó: %v", chinchetaLeer, err)
	}
	if !activa {
		t.Error("Chincheta(\"leer\") debería devolver el estado actual (true) sin tocarlo")
	}
	if len(falsa.chinchetas) != 0 {
		t.Errorf("Chincheta(\"leer\") no debería aplicar nada y aplicó: %v", falsa.chinchetas)
	}
}

// «alternar» invierte el estado, lo aplica y devuelve el nuevo: dos veces
// seguidas vuelve al punto de partida.
func TestChinchetaAlternarInvierteYAplica(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	primera, err := Chincheta(chinchetaAlternar)
	if err != nil {
		t.Fatalf("Chincheta(%q) no debería devolver error y llegó: %v", chinchetaAlternar, err)
	}
	if !primera {
		t.Error("la primera alternancia debería poner la chincheta en true")
	}
	if len(falsa.chinchetas) != 1 || falsa.chinchetas[0] != true {
		t.Errorf("se esperaba aplicar PonerChincheta(true) una vez y hubo %v", falsa.chinchetas)
	}

	segunda, err := Chincheta(chinchetaAlternar)
	if err != nil {
		t.Fatalf("la segunda alternancia no debería devolver error y llegó: %v", err)
	}
	if segunda {
		t.Error("la segunda alternancia debería volver a false")
	}
	if len(falsa.chinchetas) != 2 || falsa.chinchetas[1] != false {
		t.Errorf("se esperaba aplicar PonerChincheta(false) después y hubo %v", falsa.chinchetas)
	}
	if falsa.chincheta {
		t.Error("el estado de la ventana de mentira debería quedar en false tras dos alternancias")
	}
}

// Una acción inventada devuelve error que la nombra y lista las válidas, sin
// aplicar nada.
func TestChinchetaAccionDesconocidaDevuelveError(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	const inventada = "bailar"
	_, err := Chincheta(inventada)
	if err == nil {
		t.Fatalf("Chincheta(%q) debería devolver error y no devolvió ninguno", inventada)
	}
	if !strings.Contains(err.Error(), inventada) {
		t.Errorf("el error debería nombrar «%s» y fue: %v", inventada, err)
	}
	for _, valida := range []string{chinchetaLeer, chinchetaAlternar} {
		if !strings.Contains(err.Error(), valida) {
			t.Errorf("el error debería listar «%s» entre las acciones válidas y fue: %v", valida, err)
		}
	}
	if len(falsa.chinchetas) != 0 {
		t.Errorf("con una acción desconocida no se debería aplicar nada y se aplicó: %v", falsa.chinchetas)
	}
}

// Sin ventana montada se devuelve error en vez de reventar, como SiempreEncima.
func TestChinchetaSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	if _, err := Chincheta(chinchetaLeer); err == nil {
		t.Fatal("con ventanaActiva a nil se esperaba error y no hubo ninguno")
	} else if !strings.Contains(err.Error(), "ventana") {
		t.Errorf("el error debería decir que todavía no hay ventana y fue: %v", err)
	}
}

// El JavaScript de los enlaces externos engancha click y auxclick en fase de
// captura, llama al puente «laudsNavegador» con la URL y cancela el clic para
// que WebView2 no abra una ventana propia.
func TestNavegadorJSContieneElPuenteYLaCaptura(t *testing.T) {
	js := NavegadorJS()

	if !strings.Contains(js, nombrePuenteNavegador) {
		t.Errorf("NavegadorJS debería llamar al puente «%s» y no aparece:\n%s", nombrePuenteNavegador, js)
	}
	if !strings.Contains(js, "preventDefault") {
		t.Errorf("NavegadorJS debería cancelar el clic del enlace externo:\n%s", js)
	}
	// Cada escuchador se comprueba por separado y troceando el texto hasta el
	// siguiente `document.addEventListener`: si no, el `}, true);` de auxclick
	// taparía un click que hubiera perdido la captura.
	for _, tipo := range []string{"click", "auxclick"} {
		marca := "addEventListener('" + tipo + "',"
		ini := strings.Index(js, marca)
		if ini < 0 {
			t.Errorf("NavegadorJS debería enganchar %s y no lo hace:\n%s", tipo, js)
			continue
		}
		segmento := js[ini:]
		if siguiente := strings.Index(segmento[len(marca):], "document.addEventListener"); siguiente >= 0 {
			segmento = segmento[:len(marca)+siguiente]
		}
		if !strings.Contains(segmento, "}, true);") {
			t.Errorf("NavegadorJS debería enganchar %s en fase de captura (true) y fue:\n%s", tipo, segmento)
		}
	}
	if !strings.Contains(js, "target === '_blank'") {
		t.Errorf("NavegadorJS debería reconocer los enlaces con target=_blank:\n%s", js)
	}
	if !strings.Contains(js, "new URL(a.href).origin !== location.origin") {
		t.Errorf("NavegadorJS debería comparar orígenes con URL y no por prefijo:\n%s", js)
	}
}

// Comprobar un enlace externo: solo http y https con host.
func TestComprobarEnlaceExternoSoloAceptaHttpConHost(t *testing.T) {
	validos := []string{"https://github.com/jaimealekos/lauds", "http://x:32500/", "https://example.com/lauds"}
	for _, enlace := range validos {
		if err := comprobarEnlaceExterno(enlace); err != nil {
			t.Errorf("comprobarEnlaceExterno(%q) no debería devolver error y llegó: %v", enlace, err)
		}
	}
	invalidos := []string{"", "javascript:alert(1)", "file:///C:/x", "#/config", "/ruta", "https://", "mailto:x@y"}
	for _, enlace := range invalidos {
		if err := comprobarEnlaceExterno(enlace); err == nil {
			t.Errorf("comprobarEnlaceExterno(%q) debería devolver error y no lo hizo", enlace)
		}
	}
}

// AbrirEnNavegador rechaza lo que no sea un enlace http(s) sin lanzar nada; es
// la guarda que protege la URL que llega desde la página.
func TestAbrirEnNavegadorRechazaEsquemasRaros(t *testing.T) {
	for _, enlace := range []string{"javascript:alert(1)", "file:///C:/x", ""} {
		if err := AbrirEnNavegador(enlace); err == nil {
			t.Errorf("AbrirEnNavegador(%q) debería devolver error y no lo hizo", enlace)
		}
	}
}

// Una ventana minimizada que volverá maximizada cuenta como maximizada, para
// que un arranque minimizado no borre el maximizado guardado.
func TestEstaMaximizada(t *testing.T) {
	casos := []struct {
		nombre   string
		c        colocacionVentana
		esperado bool
	}{
		{"normal", colocacionVentana{MostrarComando: swShow}, false},
		{"maximizada", colocacionVentana{MostrarComando: swMaximize}, true},
		{"minimizada", colocacionVentana{MostrarComando: swShowMinimized}, false},
		{"minimizada desde maximizada", colocacionVentana{MostrarComando: swShowMinimized, Banderas: wpfRestoreToMaximized}, true},
	}
	for _, caso := range casos {
		if obtenido := estaMaximizada(caso.c); obtenido != caso.esperado {
			t.Errorf("%s: estaMaximizada = %v, se esperaba %v", caso.nombre, obtenido, caso.esperado)
		}
	}
}

// El argumento --minimizado se reconoce entre los demás y su ausencia no cuenta.
func TestPideMinimizado(t *testing.T) {
	if !pideMinimizado([]string{"--minimizado"}) {
		t.Error("--minimizado debería pedir arranque minimizado")
	}
	if !pideMinimizado([]string{"otro", "--minimizado"}) {
		t.Error("--minimizado entre otros argumentos debería contar")
	}
	if pideMinimizado(nil) || pideMinimizado([]string{"--otro"}) {
		t.Error("sin --minimizado no debería pedir arranque minimizado")
	}
}

// comprobarURLWeb solo deja pasar http o https con host.
func TestComprobarURLWeb(t *testing.T) {
	for _, valida := range []string{"http://127.0.0.1:32500", "https://mi-servidor", "HTTPS://mi-servidor:32500/ruta?a=1"} {
		if err := comprobarURLWeb(valida); err != nil {
			t.Errorf("%q debería valer y llegó: %v", valida, err)
		}
	}
	for _, mala := range []string{"", "   ", "mi-servidor:32500", "mi-servidor", "http://", "http://:32500", "ftp://mi-servidor", "file:///C:/lauds.html", "javascript:alert(1)", "http://%zz"} {
		if err := comprobarURLWeb(mala); err == nil {
			t.Errorf("%q no debería valer", mala)
		} else if !strings.Contains(err.Error(), "url = ") {
			t.Errorf("el error de %q debería enseñar la forma de la clave, y fue: %v", mala, err)
		}
	}
}

// La ventana no puede pasar del área de trabajo, y lo que cabe no se toca.
func TestLimitarAlArea(t *testing.T) {
	area := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1024, Abajo: 728}
	cfg := limitarAlArea(Configuracion{URL: "http://a", Ancho: 1280, Alto: 860}, area)
	if cfg.Ancho != 1024 || cfg.Alto != 728 {
		t.Errorf("debería recortarse a 1024×728 y queda en %d×%d", cfg.Ancho, cfg.Alto)
	}
	if cfg.URL != "http://a" {
		t.Errorf("la URL no debería cambiar y es %q", cfg.URL)
	}
	cfg = limitarAlArea(Configuracion{Ancho: 800, Alto: 600}, area)
	if cfg.Ancho != 800 || cfg.Alto != 600 {
		t.Errorf("lo que cabe no se toca, y queda en %d×%d", cfg.Ancho, cfg.Alto)
	}
}

// Se centra en el área de trabajo, respetando su origen: con la barra de tareas
// arriba o a la izquierda, el área no empieza en cero.
func TestPosicionCentrada(t *testing.T) {
	x, y := posicionCentrada(800, 600, rectangulo{Izquierda: 100, Arriba: 40, Derecha: 1100, Abajo: 1040})
	if x != 200 || y != 240 {
		t.Errorf("se esperaba (200, 240) y llegó (%d, %d)", x, y)
	}
}

// window.open se redirige al puente, y solo con http o https.
func TestNavegadorJSRedirigeWindowOpen(t *testing.T) {
	js := NavegadorJS()
	if !strings.Contains(js, "window.open = function") {
		t.Fatalf("no sustituye window.open: %s", js)
	}
	if !strings.Contains(js, "window."+nombrePuenteNavegador+"(enlace.href)") {
		t.Errorf("window.open debería acabar en el puente %s: %s", nombrePuenteNavegador, js)
	}
	if !strings.Contains(js, "https?:$") {
		t.Errorf("window.open debería filtrar los esquemas: %s", js)
	}
	if strings.Contains(js, "%!") {
		t.Errorf("la plantilla no casa con sus marcadores: %s", js)
	}
}

// Soltar un fichero o un enlace no navega, y las zonas de la web siguen
// recibiendo el evento: escucha en window, en burbuja y sin cortar la propagación.
func TestSoltarJSEvitaLaNavegacionSinCortarLasZonas(t *testing.T) {
	js := SoltarJS()
	for _, fragmento := range []string{
		"window.addEventListener('dragover', evitarNavegacion);",
		"window.addEventListener('drop', evitarNavegacion);",
		"preventDefault()",
		"'Files'",
		"'text/uri-list'",
	} {
		if !strings.Contains(js, fragmento) {
			t.Errorf("falta %q en: %s", fragmento, js)
		}
	}
	if strings.Contains(js, "stopPropagation") {
		t.Errorf("no debe cortar la propagación: %s", js)
	}
}

// Los mensajes de la ventana llevan solo el origen de la URL: en modo local la
// URL completa lleva el secreto de arranque y no debe acabar en la página de
// caída ni en el cuadro de error de un enganche.
func TestMensajesDeVentanaNoLlevanElSecreto(t *testing.T) {
	fuente, err := os.ReadFile("ventana.go")
	if err != nil {
		t.Fatalf("no se pudo leer ventana.go: %v", err)
	}
	codigo := string(fuente)
	if strings.Contains(codigo, "PaginaCaida(cfg.URL") {
		t.Error("la página de caída no debe recibir la URL completa")
	}
	if !strings.Contains(codigo, "PaginaCaida(OrigenDe(cfg.URL)") {
		t.Error("la página de caída debería recibir OrigenDe(cfg.URL)")
	}

	enganches := []struct {
		funcion string
		param   string
	}{
		{"engancharAtajos", "url"},
		{"engancharNavegador", "urlDestino"},
		{"engancharSiempreEncima", "url"},
		{"engancharChincheta", "url"},
		{"engancharBandeja", "url"},
		{"engancharAtajo", "url"},
		{"engancharArranque", "url"},
	}
	for _, enganche := range enganches {
		inicio := strings.Index(codigo, "func (v *ventanaWebView) "+enganche.funcion+"(")
		if inicio < 0 {
			t.Errorf("no se encontró %s en ventana.go", enganche.funcion)
			continue
		}
		fin := strings.Index(codigo[inicio:], "\n}\n")
		if fin < 0 {
			t.Errorf("no se pudo delimitar el cuerpo de %s", enganche.funcion)
			continue
		}
		cuerpo := codigo[inicio : inicio+fin]
		if !strings.Contains(cuerpo, "OrigenDe("+enganche.param+")") {
			t.Errorf("%s debería usar OrigenDe(%s) en su error", enganche.funcion, enganche.param)
		}
		if strings.Contains(cuerpo, ", "+enganche.param+", err)") {
			t.Errorf("%s pasa la URL completa al error y lleva el secreto", enganche.funcion)
		}
	}
}

// La guarda se instala en abrirVentana después de los enganches, que son los
// que hacen los Bind de los puentes, y antes del marcador. Sin esa instalación
// una página ajena se queda con los puentes de la carcasa.
func TestAbrirVentanaInstalaLaGuardaTrasLosBindYAntesDelMarcador(t *testing.T) {
	fuente, err := os.ReadFile("ventana.go")
	if err != nil {
		t.Fatalf("no se pudo leer ventana.go: %v", err)
	}
	codigo := string(fuente)
	inicio := strings.Index(codigo, "func abrirVentana(")
	if inicio < 0 {
		t.Fatal("no se encontró abrirVentana en ventana.go")
	}
	fin := strings.Index(codigo[inicio:], "\n}\n")
	if fin < 0 {
		t.Fatal("no se pudo delimitar el cuerpo de abrirVentana")
	}
	cuerpo := codigo[inicio : inicio+fin]

	guarda := strings.Index(cuerpo, "vista.Init(GuardaJS(")
	if guarda < 0 {
		t.Fatal("abrirVentana debería instalar GuardaJS y no lo hace")
	}
	marcador := strings.Index(cuerpo, "vista.Init(MarcadorJS())")
	if marcador < 0 {
		t.Fatal("abrirVentana debería instalar MarcadorJS y no lo hace")
	}
	if guarda > marcador {
		t.Error("GuardaJS debería instalarse antes de MarcadorJS")
	}
	for _, enganche := range []string{
		"v.engancharAtajos(cfg.URL)",
		"v.engancharNavegador(cfg.URL)",
		"v.engancharSiempreEncima(cfg.URL)",
		"v.engancharChincheta(cfg.URL)",
		"v.engancharBandeja(cfg.URL)",
		"v.engancharAtajo(cfg.URL)",
		"v.engancharArranque(cfg.URL)",
	} {
		pos := strings.Index(cuerpo, enganche)
		if pos < 0 {
			t.Errorf("abrirVentana debería llamar a %s: sus Bind van antes que la guarda", enganche)
			continue
		}
		if pos > guarda {
			t.Errorf("%s debería ejecutarse antes de instalar GuardaJS", enganche)
		}
	}
}
