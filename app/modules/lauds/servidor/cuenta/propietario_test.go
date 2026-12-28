package cuenta

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

// comprobarFallo exige un *fallo.Error con el estado y el mensaje indicados.
func comprobarFallo(t *testing.T, err error, estado int, mensaje string) {
	t.Helper()
	var propio *fallo.Error
	if !errors.As(err, &propio) {
		t.Fatalf("err = %v, se esperaba *fallo.Error", err)
	}
	if propio.Estado != estado || propio.Mensaje != mensaje {
		t.Errorf("fallo = {%d, %q}, se esperaba {%d, %q}", propio.Estado, propio.Mensaje, estado, mensaje)
	}
}

// TestCargarPropietarioAusente cubre el criterio 10 por el lado que no falla:
// un fichero que no existe es una instalación todavía sin dueño.
func TestCargarPropietarioAusente(t *testing.T) {
	p, err := CargarPropietario(filepath.Join(t.TempDir(), FicheroPropietario))
	if err != nil {
		t.Fatalf("CargarPropietario: %v", err)
	}
	if p.EsDueno("") || p.EsDueno("uuid-1") {
		t.Error("sin fichero, alguien es dueño")
	}
}

// TestCargarPropietarioRoto cubre el criterio 10: JSON roto es error y el
// fichero se queda como estaba.
func TestCargarPropietarioRoto(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), FicheroPropietario)
	const roto = `{"uuid":"uuid-1"`
	if err := os.WriteFile(ruta, []byte(roto), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}

	_, err := CargarPropietario(ruta)
	if err == nil {
		t.Fatal("CargarPropietario con JSON roto no falló")
	}
	esperado := "no se pudo leer " + ruta
	if len(err.Error()) < len(esperado) || err.Error()[:len(esperado)] != esperado {
		t.Errorf("mensaje = %q, se esperaba que empezara por %q", err.Error(), esperado)
	}

	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo releer el fichero: %v", err)
	}
	if string(datos) != roto {
		t.Errorf("el fichero cambió: %q", datos)
	}
}

// TestCargarPropietarioSinUUID comprueba que un fichero existente sin uuid
// (null, objeto vacío o uuid vacío) es un error de arranque y no se toca.
func TestCargarPropietarioSinUUID(t *testing.T) {
	for _, contenido := range []string{"null", "{}", `{"uuid":""}`} {
		t.Run(contenido, func(t *testing.T) {
			ruta := filepath.Join(t.TempDir(), FicheroPropietario)
			if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
				t.Fatalf("no se pudo preparar el fichero: %v", err)
			}

			_, err := CargarPropietario(ruta)
			if err == nil {
				t.Fatal("CargarPropietario sin uuid no falló")
			}
			esperado := "no se pudo leer " + ruta
			if len(err.Error()) < len(esperado) || err.Error()[:len(esperado)] != esperado {
				t.Errorf("mensaje = %q, se esperaba que empezara por %q", err.Error(), esperado)
			}

			datos, err := os.ReadFile(ruta)
			if err != nil {
				t.Fatalf("no se pudo releer el fichero: %v", err)
			}
			if string(datos) != contenido {
				t.Errorf("el fichero cambió: %q", datos)
			}
		})
	}
}

// TestAdmitir cubre los criterios 1 y 3: la primera cuenta fija el dueño, la
// misma vuelve a pasar y otra recibe el 403 literal.
func TestAdmitir(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), FicheroPropietario)
	p, err := CargarPropietario(ruta)
	if err != nil {
		t.Fatalf("CargarPropietario: %v", err)
	}

	if err := p.Admitir("uuid-1", "ana"); err != nil {
		t.Fatalf("Admitir la primera cuenta: %v", err)
	}
	if !p.EsDueno("uuid-1") {
		t.Error("la primera cuenta no quedó como dueña")
	}
	var guardado struct {
		UUID     string `json:"uuid"`
		Nombre   string `json:"nombre"`
		FijadoEn int64  `json:"fijadoEn"`
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se creó propietario.json: %v", err)
	}
	if err := json.Unmarshal(datos, &guardado); err != nil {
		t.Fatalf("propietario.json no es JSON: %v", err)
	}
	if guardado.UUID != "uuid-1" || guardado.Nombre != "ana" || guardado.FijadoEn == 0 {
		t.Errorf("propietario.json = %+v", guardado)
	}

	if err := p.Admitir("uuid-1", "otro nombre"); err != nil {
		t.Errorf("la misma cuenta no volvió a pasar: %v", err)
	}
	comprobarFallo(t, p.Admitir("uuid-2", "bea"), 403, mensajeOtraCuenta)
	comprobarFallo(t, p.Admitir("", "sin uuid"), 502, "plex.tv no dio un identificador para tu cuenta")

	datos2, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo releer propietario.json: %v", err)
	}
	if string(datos2) != string(datos) {
		t.Errorf("un intento rechazado cambió el fichero: %q", datos2)
	}
}

// TestAdmitirEscribeTarde cubre el fallo de escritura: 500 con el texto del
// contrato.
func TestAdmitirEscribeTarde(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "no-existe", FicheroPropietario)
	p, err := CargarPropietario(ruta)
	if err != nil {
		t.Fatalf("CargarPropietario: %v", err)
	}
	err = p.Admitir("uuid-1", "ana")
	var propio *fallo.Error
	if !errors.As(err, &propio) {
		t.Fatalf("err = %v, se esperaba *fallo.Error", err)
	}
	if propio.Estado != 500 {
		t.Errorf("estado = %d, se esperaba 500", propio.Estado)
	}
	if len(propio.Mensaje) < len("no se pudo guardar la cuenta propietaria: ") ||
		propio.Mensaje[:len("no se pudo guardar la cuenta propietaria: ")] != "no se pudo guardar la cuenta propietaria: " {
		t.Errorf("mensaje = %q", propio.Mensaje)
	}
	if p.EsDueno("uuid-1") {
		t.Error("una escritura fallida dejó al dueño en memoria")
	}
}

// TestAdmitirConcurrente cubre el criterio 11: dos entradas a la vez con uuid
// distinto dan un dueño y un 403, no dos dueños.
func TestAdmitirConcurrente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), FicheroPropietario)
	p, err := CargarPropietario(ruta)
	if err != nil {
		t.Fatalf("CargarPropietario: %v", err)
	}

	var salida sync.WaitGroup
	salida.Add(2)
	errores := make([]error, 2)
	listos := make(chan struct{})
	for i, uuid := range []string{"uuid-1", "uuid-2"} {
		go func(i int, uuid string) {
			defer salida.Done()
			<-listos
			errores[i] = p.Admitir(uuid, "cuenta")
		}(i, uuid)
	}
	close(listos)
	salida.Wait()

	var ganador string
	var perdidos int
	for i, err := range errores {
		if err == nil {
			if ganador != "" {
				t.Fatalf("dos Admitir dijeron nil: %v", errores)
			}
			ganador = []string{"uuid-1", "uuid-2"}[i]
			continue
		}
		comprobarFallo(t, err, 403, mensajeOtraCuenta)
		perdidos++
	}
	if ganador == "" || perdidos != 1 {
		t.Fatalf("resultados = %v", errores)
	}
	if !p.EsDueno(ganador) {
		t.Errorf("el ganador %q no es dueño", ganador)
	}
	otro := "uuid-1"
	if ganador == otro {
		otro = "uuid-2"
	}
	if p.EsDueno(otro) {
		t.Errorf("el perdedor %q también es dueño", otro)
	}

	var guardado struct {
		UUID string `json:"uuid"`
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se creó propietario.json: %v", err)
	}
	if err := json.Unmarshal(datos, &guardado); err != nil {
		t.Fatalf("propietario.json no es JSON: %v", err)
	}
	if guardado.UUID != ganador {
		t.Errorf("propietario.json = %q, ganó %q", guardado.UUID, ganador)
	}
}
