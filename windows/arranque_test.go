// Pruebas de arranque.go. Todas trabajan sobre una clave de usar y tirar,
// Software\lauds\pruebas-arranque, que crean y borran en cada caso; nunca tocan
// la clave Run real de la máquina.
package main

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Clave desechable con la que se ensaya el arranque, y su padre, que solo se
// retira en la limpieza si lo creó la propia prueba.
const (
	clavePruebas      = `Software\lauds\pruebas-arranque`
	padreClavePruebas = `Software\lauds`
)

// rutaExePrueba lleva espacios a propósito, como la ruta real de instalación,
// para comprobar que se guarda entre comillas dobles.
const rutaExePrueba = `C:\Program Files\lauds\lauds.exe`

// crearClavePruebas crea la clave desechable y devuelve la función que la
// borra. Cada prueba la aplaza nada más crearla, para que la limpieza ocurra
// pase lo que pase.
func crearClavePruebas(t *testing.T) func() {
	t.Helper()

	// Se anota si el padre ya existía: si lo creamos nosotros, la limpieza se
	// lo lleva también para no dejar rastro.
	padre, err := registry.OpenKey(registry.CURRENT_USER, padreClavePruebas, registry.QUERY_VALUE)
	padreExistia := err == nil
	if padreExistia {
		padre.Close()
	} else if !errors.Is(err, registry.ErrNotExist) {
		t.Fatalf("no se pudo consultar la clave padre «%s»: %v", padreClavePruebas, err)
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, clavePruebas, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("no se pudo crear la clave de pruebas «%s»: %v", clavePruebas, err)
	}
	k.Close()

	return func() {
		if err := registry.DeleteKey(registry.CURRENT_USER, clavePruebas); err != nil {
			t.Errorf("no se pudo borrar la clave de pruebas «%s»: %v", clavePruebas, err)
		}
		if padreExistia {
			return
		}
		if err := registry.DeleteKey(registry.CURRENT_USER, padreClavePruebas); err != nil {
			t.Errorf("no se pudo borrar la clave padre «%s»: %v", padreClavePruebas, err)
		}
	}
}

// 1. Poner el arranque y comprobar que Activo lo ve.
func TestAplicarPoneYActivoLoVe(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	if err := Aplicar(clavePruebas, true, rutaExePrueba); err != nil {
		t.Fatalf("Aplicar(true) devolvió error: %v", err)
	}

	// Se lee el valor crudo para exigir que se guarde entre comillas dobles:
	// si se quitan, la ruta con espacios dejaría de valer.
	k, err := registry.OpenKey(registry.CURRENT_USER, clavePruebas, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("no se pudo abrir la clave de pruebas para leer el valor crudo: %v", err)
	}
	defer k.Close()
	crudo, _, err := k.GetStringValue(nombreValorArranque)
	if err != nil {
		t.Fatalf("no se pudo leer el valor crudo «%s»: %v", nombreValorArranque, err)
	}
	esperado := `"` + rutaExePrueba + `" --minimizado`
	if crudo != esperado {
		t.Errorf("el valor guardado debería ser %q y llegó %q", esperado, crudo)
	}

	activo, err := Activo(clavePruebas, rutaExePrueba)
	if err != nil {
		t.Fatalf("Activo devolvió error: %v", err)
	}
	if !activo {
		t.Error("Activo debería ser true después de Aplicar(true)")
	}
}

// 2. Quitar el arranque y comprobar que Activo ya no lo ve.
func TestAplicarQuitaYActivoNoLoVe(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	if err := Aplicar(clavePruebas, true, rutaExePrueba); err != nil {
		t.Fatalf("Aplicar(true) devolvió error: %v", err)
	}
	if err := Aplicar(clavePruebas, false, rutaExePrueba); err != nil {
		t.Fatalf("Aplicar(false) devolvió error: %v", err)
	}
	activo, err := Activo(clavePruebas, rutaExePrueba)
	if err != nil {
		t.Fatalf("Activo devolvió error: %v", err)
	}
	if activo {
		t.Error("Activo debería ser false después de Aplicar(false)")
	}
}

// 3. Quitar un valor que no existe no es un fallo.
func TestAplicarQuitarSinValorNoFalla(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	if err := Aplicar(clavePruebas, false, rutaExePrueba); err != nil {
		t.Errorf("quitar un valor que no está debería devolver nil y llegó: %v", err)
	}
}

// 3b. Un fallo de borrado distinto de «no existe» sí se devuelve, para que no
// se confunda con el caso de arriba.
func TestAplicarQuitarConFalloDeBorradoDevuelveError(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	original := borrarValor
	borrarValor = func(registry.Key, string) error {
		return syscall.ERROR_ACCESS_DENIED
	}
	defer func() { borrarValor = original }()

	err := Aplicar(clavePruebas, false, rutaExePrueba)
	if err == nil {
		t.Fatal("se esperaba error al fallar el borrado y no hubo ninguno")
	}
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Errorf("el error debería envolver el fallo de borrado, y fue: %v", err)
	}
	if !strings.Contains(err.Error(), clavePruebas) {
		t.Errorf("el error debería nombrar la clave «%s» y fue: %v", clavePruebas, err)
	}
	if !strings.Contains(err.Error(), "borrar") {
		t.Errorf("el error debería indicar la operación de borrado y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "HKEY_CURRENT_USER") {
		t.Errorf("el error debería mencionar HKEY_CURRENT_USER y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "permisos") || !strings.Contains(err.Error(), "administrador") {
		t.Errorf("el error debería decir que no hacen falta permisos de administrador y fue: %v", err)
	}
}

// 4. El valor puesto apuntando a otra ruta no cuenta como activo.
func TestActivoConOtraRutaEsFalso(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	if err := Aplicar(clavePruebas, true, `C:\Otra\lauds.exe`); err != nil {
		t.Fatalf("Aplicar(true) devolvió error: %v", err)
	}
	activo, err := Activo(clavePruebas, rutaExePrueba)
	if err != nil {
		t.Fatalf("Activo devolvió error: %v", err)
	}
	if activo {
		t.Error("Activo debería ser false cuando el valor apunta a otra ruta")
	}
}

// 5. Una clave imposible de abrir devuelve un error que nombra la clave.
func TestAplicarClaveImposibleNombraLaClave(t *testing.T) {
	const claveInexistente = `Software\lauds\pruebas-arranque-inexistente`

	err := Aplicar(claveInexistente, true, rutaExePrueba)
	if err == nil {
		t.Fatal("se esperaba error al abrir una clave inexistente y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), claveInexistente) {
		t.Errorf("el error debería nombrar la clave «%s» y fue: %v", claveInexistente, err)
	}
	if !strings.Contains(err.Error(), "HKEY_CURRENT_USER") {
		t.Errorf("el error debería mencionar HKEY_CURRENT_USER y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "permisos") || !strings.Contains(err.Error(), "administrador") {
		t.Errorf("el error debería decir que no hacen falta permisos de administrador y fue: %v", err)
	}
}

// 6. Con el valor viejo «Lauds» ya escrito, Aplicar deja una sola entrada y
// Activo la ve; al desactivar, el borrado en minúsculas se lleva por delante el
// que se escribió con mayúscula. El registro no distingue mayúsculas en el
// nombre del valor.
func TestAplicarSobreValorViejoDejaUnoSolo(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	escribirValor(t, clavePruebas, "Lauds", `"C:\viejo\Lauds.exe"`)

	if err := Aplicar(clavePruebas, true, rutaExePrueba); err != nil {
		t.Fatalf("Aplicar(true) devolvió error: %v", err)
	}
	nombres, err := nombresDeValores(clavePruebas)
	if err != nil {
		t.Fatalf("no se pudieron leer los nombres de valor: %v", err)
	}
	if len(nombres) != 1 {
		t.Errorf("tras Aplicar(true) debería quedar un solo valor y quedaron %v", nombres)
	}
	activo, err := Activo(clavePruebas, rutaExePrueba)
	if err != nil {
		t.Fatalf("Activo devolvió error: %v", err)
	}
	if !activo {
		t.Error("Activo debería ser true tras Aplicar(true)")
	}

	if err := Aplicar(clavePruebas, false, rutaExePrueba); err != nil {
		t.Fatalf("Aplicar(false) devolvió error: %v", err)
	}
	nombres, err = nombresDeValores(clavePruebas)
	if err != nil {
		t.Fatalf("no se pudieron leer los nombres de valor: %v", err)
	}
	if len(nombres) != 0 {
		t.Errorf("tras Aplicar(false) no debería quedar ningún valor y quedaron %v", nombres)
	}
}

// 7. Una entrada vieja, sin el argumento, ya no cuenta como activa: hay que
// reescribirla para que el arranque sea minimizado.
func TestActivoConEntradaSinArgumentoEsFalso(t *testing.T) {
	borrar := crearClavePruebas(t)
	defer borrar()

	escribirValor(t, clavePruebas, nombreValorArranque, `"`+rutaExePrueba+`"`)
	activo, err := Activo(clavePruebas, rutaExePrueba)
	if err != nil {
		t.Fatalf("Activo devolvió error: %v", err)
	}
	if activo {
		t.Error("Activo debería ser false cuando el valor no lleva --minimizado")
	}
}

// 8. El puente aplica la opción con la clave Run y la ruta del .exe en marcha.
func TestArranqueWindowsAplicaLaOpcion(t *testing.T) {
	original := aplicarArranque
	defer func() { aplicarArranque = original }()
	var llamadas []bool
	var clave, ruta string
	aplicarArranque = func(c string, activo bool, r string) error {
		clave, ruta = c, r
		llamadas = append(llamadas, activo)
		return nil
	}

	if err := ArranqueWindows(true); err != nil {
		t.Fatalf("ArranqueWindows(true) devolvió error: %v", err)
	}
	if err := ArranqueWindows(false); err != nil {
		t.Fatalf("ArranqueWindows(false) devolvió error: %v", err)
	}
	if len(llamadas) != 2 || !llamadas[0] || llamadas[1] {
		t.Errorf("se esperaban las llamadas [true false] y hubo %v", llamadas)
	}
	if clave != ClaveArranque {
		t.Errorf("la clave debería ser %q y fue %q", ClaveArranque, clave)
	}
	if !strings.HasSuffix(strings.ToLower(ruta), ".exe") {
		t.Errorf("la ruta debería ser la del ejecutable en marcha y fue %q", ruta)
	}
}

// 9. Si la entrada ya es la pedida, activar no reescribe el registro; si no
// lo es, sí.
func TestArranqueWindowsNoReescribeLaEntradaIgual(t *testing.T) {
	originalAplicar, originalActivo := aplicarArranque, activoArranque
	defer func() { aplicarArranque, activoArranque = originalAplicar, originalActivo }()
	escrituras := 0
	aplicarArranque = func(string, bool, string) error { escrituras++; return nil }

	activoArranque = func(string, string) (bool, error) { return true, nil }
	if err := ArranqueWindows(true); err != nil {
		t.Fatalf("ArranqueWindows(true) devolvió error: %v", err)
	}
	if escrituras != 0 {
		t.Errorf("con la entrada ya puesta no debería escribir y escribió %d veces", escrituras)
	}

	activoArranque = func(string, string) (bool, error) { return false, nil }
	if err := ArranqueWindows(true); err != nil {
		t.Fatalf("ArranqueWindows(true) devolvió error: %v", err)
	}
	if escrituras != 1 {
		t.Errorf("con la entrada distinta debería escribir una vez y escribió %d", escrituras)
	}
}

// 10. El puente de estado lee la clave Run con la ruta del .exe en marcha.
func TestEstadoArranqueWindowsLeeLaClaveRunYLaRutaDelExe(t *testing.T) {
	original := activoArranque
	defer func() { activoArranque = original }()

	var clave, ruta string
	activoArranque = func(c, r string) (bool, error) {
		clave, ruta = c, r
		return true, nil
	}

	activo, err := EstadoArranqueWindows()
	if err != nil {
		t.Fatalf("EstadoArranqueWindows devolvió error: %v", err)
	}
	if !activo {
		t.Error("EstadoArranqueWindows debería devolver el true de Activo")
	}
	if clave != ClaveArranque {
		t.Errorf("la clave debería ser %q y fue %q", ClaveArranque, clave)
	}
	if !strings.HasSuffix(strings.ToLower(ruta), ".exe") {
		t.Errorf("la ruta debería ser la del ejecutable en marcha y fue %q", ruta)
	}
}

// 11. Un fallo al leer la entrada se devuelve tal cual, envuelto.
func TestEstadoArranqueWindowsPropagaElError(t *testing.T) {
	original := activoArranque
	defer func() { activoArranque = original }()
	activoArranque = func(string, string) (bool, error) {
		return false, syscall.ERROR_ACCESS_DENIED
	}

	activo, err := EstadoArranqueWindows()
	if err == nil {
		t.Fatal("se esperaba error al leer la entrada y no hubo ninguno")
	}
	if activo {
		t.Error("con error no debería devolverse activo=true")
	}
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Errorf("el error debería envolver el fallo de lectura y fue: %v", err)
	}
}

// nombresDeValores devuelve los nombres de valor de la clave indicada.
func nombresDeValores(clave string) ([]string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, clave, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	return k.ReadValueNames(0)
}

// escribirValor deja un valor de texto en la clave indicada.
func escribirValor(t *testing.T, clave, nombre, valor string) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, clave, registry.SET_VALUE)
	if err != nil {
		t.Fatalf("no se pudo abrir la clave «%s» para escribir «%s»: %v", clave, nombre, err)
	}
	defer k.Close()
	if err := k.SetStringValue(nombre, valor); err != nil {
		t.Fatalf("no se pudo escribir «%s» en «%s»: %v", nombre, clave, err)
	}
}
