package main

import (
	"fmt"
	"os"
	"testing"
)

// Crea un mutex real dos veces: la primera vez no existía y la segunda sí.
// Con windows.CreateMutex de x/sys la segunda llamada también decía «no
// existía», y el .exe abría dos copias.
func TestCrearMutexDetectaElQueYaExiste(t *testing.T) {
	nombre := fmt.Sprintf(`Local\lauds-prueba-%d`, os.Getpid())
	yaExistia, err := crearMutex(nombre)
	if err != nil {
		t.Fatalf("primera llamada: %v", err)
	}
	if yaExistia {
		t.Fatalf("primera llamada: el mutex %q no debía existir", nombre)
	}
	yaExistia, err = crearMutex(nombre)
	if err != nil {
		t.Fatalf("segunda llamada: %v", err)
	}
	if !yaExistia {
		t.Errorf("segunda llamada: el mutex %q ya existía y crearMutex dijo que no", nombre)
	}
	liberarInstancia()
}

// pararYLiberar suelta la instancia antes de llamar a parar: mientras Parar
// espera, una copia nueva debe poder crear el mutex y abrir su ventana.
func TestPararYLiberarSueltaLaInstanciaAntesDeParar(t *testing.T) {
	nombre := fmt.Sprintf(`Local\lauds-prueba-parar-%d`, os.Getpid())
	if _, err := crearMutex(nombre); err != nil {
		t.Fatalf("preparando el mutex: %v", err)
	}
	t.Cleanup(liberarInstancia)

	seguia := true
	pararYLiberar(func() {
		var err error
		seguia, err = crearMutex(nombre)
		if err != nil {
			t.Fatalf("creando el mutex al parar: %v", err)
		}
	})
	if seguia {
		t.Error("al parar el mutex seguía existiendo: la copia nueva saldría sin ventana")
	}
}
