// Pruebas de estado.go. Cada caso es independiente y no toca la red: el estado
// solo se analiza a partir de texto o de ficheros locales, y EstadoUsable es una
// función pura sobre dos rectángulos.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compararEstado comprueba los seis campos de golpe y, cuando falla, dice cuál
// y qué se esperaba.
func compararEstado(t *testing.T, obtenido, esperado EstadoVentana) {
	t.Helper()
	if obtenido.Ancho != esperado.Ancho {
		t.Errorf("Ancho: se esperaba %d y llegó %d", esperado.Ancho, obtenido.Ancho)
	}
	if obtenido.Alto != esperado.Alto {
		t.Errorf("Alto: se esperaba %d y llegó %d", esperado.Alto, obtenido.Alto)
	}
	if obtenido.X != esperado.X {
		t.Errorf("X: se esperaba %d y llegó %d", esperado.X, obtenido.X)
	}
	if obtenido.Y != esperado.Y {
		t.Errorf("Y: se esperaba %d y llegó %d", esperado.Y, obtenido.Y)
	}
	if obtenido.Maximizada != esperado.Maximizada {
		t.Errorf("Maximizada: se esperaba %v y llegó %v", esperado.Maximizada, obtenido.Maximizada)
	}
	if obtenido.Chincheta != esperado.Chincheta {
		t.Errorf("Chincheta: se esperaba %v y llegó %v", esperado.Chincheta, obtenido.Chincheta)
	}
}

// Un ini completo con las seis claves: todas llegan al estado.
func TestAnalizarEstadoCompleto(t *testing.T) {
	texto := "# estado de prueba\nancho = 1280\nalto = 860\nx = 120\ny = 40\nmaximizada = si\nchincheta = si\n"
	estado, err := AnalizarEstado(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararEstado(t, estado, EstadoVentana{Ancho: 1280, Alto: 860, X: 120, Y: 40, Maximizada: true, Chincheta: true})
}

// Un fichero viejo sin la clave de la chincheta da false, sin error: la ausencia
// se interpreta como «chincheta quitada».
func TestAnalizarEstadoSinChinchetaDaFalse(t *testing.T) {
	texto := "ancho = 1280\nalto = 860\nx = 120\ny = 40\nmaximizada = si\n"
	estado, err := AnalizarEstado(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if estado.Chincheta {
		t.Error("sin la clave «chincheta» el estado debería quedar en false")
	}
}

// Un valor que no es «si» ni «no» en la chincheta: el error nombra la clave y su
// línea.
func TestAnalizarEstadoChinchetaInvalida(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\nchincheta = quizá\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Errorf("el error debería mencionar «línea 2», y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "chincheta") {
		t.Errorf("el error debería nombrar «chincheta», y fue: %v", err)
	}
}

// El BOM que deja el Bloc de notas no debe convertir la primera clave en
// desconocida.
func TestAnalizarEstadoRecortaBom(t *testing.T) {
	estado, err := AnalizarEstado("\uFEFFancho = 1000\n")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if estado.Ancho != 1000 {
		t.Errorf("Ancho: se esperaba 1000 y llegó %d", estado.Ancho)
	}
}

// Blancos, comentarios, espacios de sobra, mayúsculas y coordenadas negativas.
func TestAnalizarEstadoIgnoraBlancosYAceptaNegativos(t *testing.T) {
	texto := "\n   # comentario\nX = -1920\nY = -200\n\n"
	estado, err := AnalizarEstado(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if estado.X != -1920 || estado.Y != -200 {
		t.Errorf("se esperaban X=-1920 e Y=-200 y llegaron X=%d e Y=%d", estado.X, estado.Y)
	}
}

// Una línea sin «=»: el error lleva su número de línea.
func TestAnalizarEstadoLineaSinIgual(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\nalto\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Errorf("el error debería mencionar «línea 2», y fue: %v", err)
	}
}

// Una clave que no es ninguna de las seis: el error la nombra y lleva su línea.
func TestAnalizarEstadoClaveDesconocida(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\ncolor = rojo\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Errorf("el error debería mencionar «línea 2», y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "color") {
		t.Errorf("el error debería nombrar «color», y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "chincheta") {
		t.Errorf("el mensaje de clave desconocida debería listar «chincheta» entre las válidas, y fue: %v", err)
	}
}

// Un valor que no es número: el error lleva la clave y el número de línea.
func TestAnalizarEstadoValorNoNumerico(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\nalto = mucho\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Errorf("el error debería mencionar «línea 2», y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "alto") {
		t.Errorf("el error debería nombrar «alto», y fue: %v", err)
	}
}

// Un fichero que no existe no es error: no hay estado que aplicar.
func TestLeerEstadoFicheroInexistente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "no-existe.ini")
	estado, hay, err := LeerEstado(ruta)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if hay {
		t.Error("sin fichero no debería haber estado guardado")
	}
	compararEstado(t, estado, EstadoVentana{})
}

// Ruta válida pero no legible (un directorio): error real, no estado vacío.
func TestLeerEstadoRutaNoLegible(t *testing.T) {
	_, _, err := LeerEstado(t.TempDir())
	if err == nil {
		t.Fatal("se esperaba error al leer un directorio y no hubo ninguno")
	}
}

// Ida y vuelta: lo que EscribirEstado deja en disco, LeerEstado lo devuelve,
// con la chincheta incluida.
func TestEscribirYLeerEstado(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-estado.ini")
	original := EstadoVentana{Ancho: 1024, Alto: 768, X: -300, Y: 150, Maximizada: true, Chincheta: true}
	if err := EscribirEstado(ruta, original); err != nil {
		t.Fatalf("EscribirEstado no debería fallar y falló: %v", err)
	}
	leido, hay, err := LeerEstado(ruta)
	if err != nil {
		t.Fatalf("LeerEstado no debería fallar y falló: %v", err)
	}
	if !hay {
		t.Error("con el fichero escrito debería haber estado guardado")
	}
	compararEstado(t, leido, original)
}

// El estado es un ini de Windows que puede abrir el Bloc de notas: se escribe
// con saltos \r\n y con la cabecera que avisa de que se puede borrar.
func TestEscribirEstadoUsaCrLfYCabecera(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-estado.ini")
	if err := EscribirEstado(ruta, EstadoVentana{Ancho: 800, Alto: 600}); err != nil {
		t.Fatalf("EscribirEstado no debería fallar y falló: %v", err)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el estado recién escrito: %v", err)
	}
	texto := string(datos)
	if !strings.Contains(texto, "\r\n") {
		t.Errorf("el estado debería usar saltos \\r\\n y fue: %q", texto)
	}
	if restante := strings.ReplaceAll(texto, "\r\n", ""); strings.Contains(restante, "\n") {
		t.Errorf("no debería haber saltos \\n sueltos y fue: %q", texto)
	}
	if !strings.Contains(texto, "lauds") || !strings.Contains(texto, "lauds.ini") {
		t.Errorf("la cabecera debería decir que lo escribe lauds y que borrarlo devuelve el tamaño de lauds.ini, y fue: %q", texto)
	}
	if !strings.Contains(texto, "chincheta = ") {
		t.Errorf("el estado debería escribir la clave «chincheta», y fue: %q", texto)
	}
}

// Estado bueno: la ventana cae entera dentro del escritorio virtual.
func TestEstadoUsableDentroDelEscritorio(t *testing.T) {
	estado := EstadoVentana{Ancho: 1200, Alto: 800, X: 100, Y: 100}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if !EstadoUsable(estado, virtual) {
		t.Error("una ventana entera dentro del escritorio debería ser usable")
	}
}

// Por debajo del mínimo de ventana: no se aplica aunque quepa.
func TestEstadoUsableDemasiadoPequena(t *testing.T) {
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(EstadoVentana{Ancho: 100, Alto: 800, X: 100, Y: 100}, virtual) {
		t.Error("un ancho por debajo del mínimo no debería ser usable")
	}
	if EstadoUsable(EstadoVentana{Ancho: 1200, Alto: 100, X: 100, Y: 100}, virtual) {
		t.Error("un alto por debajo del mínimo no debería ser usable")
	}
}

// Ventana entera fuera del escritorio virtual: no se recupera.
func TestEstadoUsableFueraDelEscritorio(t *testing.T) {
	estado := EstadoVentana{Ancho: 800, Alto: 600, X: 3000, Y: 2000}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(estado, virtual) {
		t.Error("una ventana fuera del escritorio no debería ser usable")
	}
}

// Coordenadas negativas dentro de un escritorio virtual que empieza en
// negativo: sí es usable, aunque el escritorio no toque el origen.
func TestEstadoUsableNegativaDentroDeVirtualNegativo(t *testing.T) {
	estado := EstadoVentana{Ancho: 800, Alto: 600, X: -1200, Y: -400}
	virtual := rectangulo{Izquierda: -1920, Arriba: -1080, Derecha: 0, Abajo: 0}
	if !EstadoUsable(estado, virtual) {
		t.Error("una ventana con coordenadas negativas dentro del virtual negativo debería ser usable")
	}
}

// Solape de pocos píxeles: la ventana asoma pero no de verdad.
func TestEstadoUsableSolapeMinimo(t *testing.T) {
	estado := EstadoVentana{Ancho: 800, Alto: 600, X: 1900, Y: 100}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(estado, virtual) {
		t.Error("un solape de 20 píxeles de ancho no debería ser usable")
	}
}

// Solape vertical de pocos píxeles: de ancho entra de sobra, pero por abajo solo
// asoma un poco y no debe valer. Sin este caso, romper «solapeAlto >=
// ventanaMinima» no pondría la suite roja.
func TestEstadoUsableSolapeVerticalMinimo(t *testing.T) {
	estado := EstadoVentana{Ancho: 800, Alto: 600, X: 100, Y: 1050}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(estado, virtual) {
		t.Error("un solape de 30 píxeles de alto no debería ser usable")
	}
}

// Justo en el mínimo: 200×200 dentro del escritorio sí es usable. Caza un «<=»
// mal puesto en la comparación.
func TestEstadoUsableEnElMinimo(t *testing.T) {
	estado := EstadoVentana{Ancho: ventanaMinima, Alto: ventanaMinima, X: 100, Y: 100}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if !EstadoUsable(estado, virtual) {
		t.Error("una ventana de exactamente el mínimo dentro del escritorio debería ser usable")
	}
}

// Tras escribir, en la carpeta solo queda el ini: ni un .tmp olvidado.
func TestEscribirEstadoNoDejaTemporales(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "lauds-estado.ini")
	if err := EscribirEstado(ruta, EstadoVentana{Ancho: 800, Alto: 600}); err != nil {
		t.Fatalf("EscribirEstado no debería fallar y falló: %v", err)
	}
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta de prueba: %v", err)
	}
	if len(entradas) != 1 || entradas[0].Name() != "lauds-estado.ini" {
		nombres := make([]string, 0, len(entradas))
		for _, entrada := range entradas {
			nombres = append(nombres, entrada.Name())
		}
		t.Errorf("tras escribir solo debería quedar lauds-estado.ini y quedó: %v", nombres)
	}
}

// Una carpeta sin escritura se simula con una carpeta que no existe: el temporal
// no se puede crear igual que en una carpeta protegida.
func rutasEstadoSinEscritura(t *testing.T) (principal, alternativa string) {
	t.Helper()
	carpeta := t.TempDir()
	return filepath.Join(carpeta, "no-existe", "lauds-estado.ini"),
		filepath.Join(carpeta, "alternativa", "lauds", "lauds-estado.ini")
}

// Sin escritura junto al exe el estado va a la alternativa, y de ahí se lee.
func TestGuardarEstadoSinEscrituraUsaLaAlternativa(t *testing.T) {
	principal, alternativa := rutasEstadoSinEscritura(t)
	esperado := EstadoVentana{Ancho: 900, Alto: 700, X: 10, Y: 20}
	if err := GuardarEstado(principal, alternativa, esperado); err != nil {
		t.Fatalf("debería guardarse en la alternativa y llegó: %v", err)
	}
	if ruta := elegirRutaEstado(principal, alternativa); ruta != alternativa {
		t.Fatalf("debería leerse de la alternativa y se elige %q", ruta)
	}
	leido, hay, err := LeerEstado(alternativa)
	if err != nil || !hay {
		t.Fatalf("no se pudo leer la alternativa: hay=%v, err=%v", hay, err)
	}
	if leido != esperado {
		t.Errorf("se esperaba %+v y se leyó %+v", esperado, leido)
	}
}

// Con escritura se usa la ruta principal y se borra la alternativa vieja, que
// si no taparía lo recién guardado en el siguiente arranque.
func TestGuardarEstadoConEscrituraBorraLaAlternativaVieja(t *testing.T) {
	carpeta := t.TempDir()
	principal := filepath.Join(carpeta, "lauds-estado.ini")
	alternativa := filepath.Join(carpeta, "alternativa.ini")
	if err := EscribirEstado(alternativa, EstadoVentana{Ancho: 300, Alto: 300}); err != nil {
		t.Fatalf("no se pudo preparar la alternativa: %v", err)
	}
	if err := GuardarEstado(principal, alternativa, EstadoVentana{Ancho: 900, Alto: 700}); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if ruta := elegirRutaEstado(principal, alternativa); ruta != principal {
		t.Errorf("debería leerse de la principal y se elige %q", ruta)
	}
	leido, _, err := LeerEstado(principal)
	if err != nil {
		t.Fatalf("no se pudo leer la principal: %v", err)
	}
	if leido.Ancho != 900 {
		t.Errorf("la principal debería tener el estado nuevo y tiene %+v", leido)
	}
}

// Sin alternativa posible, el error de la principal llega a quien llama.
func TestGuardarEstadoSinAlternativaDevuelveElError(t *testing.T) {
	principal, _ := rutasEstadoSinEscritura(t)
	if err := GuardarEstado(principal, "", EstadoVentana{Ancho: 900, Alto: 700}); err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
}

// Si tampoco se puede en la alternativa, el error lo cuenta.
func TestGuardarEstadoSinNingunaEscrituraDevuelveError(t *testing.T) {
	carpeta := t.TempDir()
	fichero := filepath.Join(carpeta, "soy-un-fichero")
	if err := os.WriteFile(fichero, nil, 0o600); err != nil {
		t.Fatalf("no se pudo preparar la prueba: %v", err)
	}
	principal := filepath.Join(carpeta, "no-existe", "lauds-estado.ini")
	alternativa := filepath.Join(fichero, "lauds-estado.ini")
	if err := GuardarEstado(principal, alternativa, EstadoVentana{Ancho: 900, Alto: 700}); err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
}

// La alternativa cae en %AppData%\lauds, con el mismo nombre de fichero.
func TestRutaEstadoAlternativaEnAppData(t *testing.T) {
	t.Setenv("AppData", `C:\AppDataDePrueba`)
	if ruta := rutaEstadoAlternativa(); ruta != `C:\AppDataDePrueba\lauds\lauds-estado.ini` {
		t.Errorf("ruta inesperada: %q", ruta)
	}
	t.Setenv("AppData", "")
	if ruta := rutaEstadoAlternativa(); ruta != "" {
		t.Errorf("sin %%AppData%% no debería haber alternativa y llegó %q", ruta)
	}
}
