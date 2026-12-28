package servidor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/cuenta"
	"lauds/modules/lauds/servidor/guardia"
)

// puertoLibre busca un puerto libre y lo deja libre para que ArrancarLocal lo
// use. Nunca 32500, que puede ser el del servidor de verdad.
func puertoLibre(t *testing.T) int {
	t.Helper()
	oyente, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("buscando un puerto libre: %v", err)
	}
	defer oyente.Close()
	return oyente.Addr().(*net.TCPAddr).Port
}

// opcionesDePrueba arma las opciones de un arranque local con carpetas
// temporales y sin base de Plex.
func opcionesDePrueba(t *testing.T, puerto int) OpcionesLocal {
	t.Helper()
	return OpcionesLocal{
		Puerto:         puerto,
		CarpetaDatos:   t.TempDir(),
		CarpetaPublica: t.TempDir(),
	}
}

// clienteSinSeguir no sigue el 303 de la primera navegación para poder verlo.
func clienteSinSeguir() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

// TestArrancarLocalResponde comprueba el criterio 1: el secreto deja cookie y
// con ella /api/meta dice que es una instalación local y sin contraseña.
func TestArrancarLocalResponde(t *testing.T) {
	puerto := puertoLibre(t)
	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puerto))
	if err != nil {
		t.Fatalf("ArrancarLocal: %v", err)
	}
	t.Cleanup(func() { l.Parar() })

	cliente := clienteSinSeguir()
	resp, err := cliente.Get(l.URL)
	if err != nil {
		t.Fatalf("GET con secreto: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		cuerpo, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET con secreto: %d %q, quería 303", resp.StatusCode, cuerpo)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == guardia.NombreCookie {
			cookie = c
		}
	}
	if cookie == nil || cookie.Value == "" {
		t.Fatalf("el 303 no dejó la cookie %q: %v", guardia.NombreCookie, resp.Cookies())
	}

	peticion, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/meta", puerto), nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	peticion.AddCookie(cookie)
	meta, err := cliente.Do(peticion)
	if err != nil {
		t.Fatalf("GET /api/meta: %v", err)
	}
	defer meta.Body.Close()
	cuerpo, err := io.ReadAll(meta.Body)
	if err != nil {
		t.Fatalf("leyendo /api/meta: %v", err)
	}
	if meta.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/meta: %d %q, quería 200", meta.StatusCode, cuerpo)
	}
	var respuesta struct {
		Capacidades cuenta.Capacidades `json:"capacidades"`
	}
	if err := json.Unmarshal(cuerpo, &respuesta); err != nil {
		t.Fatalf("/api/meta no trae JSON: %v (%q)", err, cuerpo)
	}
	if !respuesta.Capacidades.Local {
		t.Errorf("capacidades.local = false, quería true: %q", cuerpo)
	}
	if respuesta.Capacidades.Contrasena {
		t.Errorf("capacidades.contrasena = true, quería false: %q", cuerpo)
	}
}

// TestArrancarLocalGuardia comprueba el criterio 2: sin cookie o con un Host
// ajeno la guardia responde 403.
func TestArrancarLocalGuardia(t *testing.T) {
	puerto := puertoLibre(t)
	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puerto))
	if err != nil {
		t.Fatalf("ArrancarLocal: %v", err)
	}
	t.Cleanup(func() { l.Parar() })

	cliente := clienteSinSeguir()
	resp, err := cliente.Get(fmt.Sprintf("http://127.0.0.1:%d/api/meta", puerto))
	if err != nil {
		t.Fatalf("GET sin cookie: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("GET sin cookie: %d, quería 403", resp.StatusCode)
	}

	peticion, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/meta", puerto), nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	peticion.Host = "ejemplo.com"
	peticion.AddCookie(&http.Cookie{Name: guardia.NombreCookie, Value: secretoDe(t, l.URL)})
	resp, err = cliente.Do(peticion)
	if err != nil {
		t.Fatalf("GET con Host ajeno: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("GET con Host ajeno: %d, quería 403", resp.StatusCode)
	}
}

// TestArrancarLocalPuertoOcupado comprueba el criterio 3: el error dice el
// puerto y el proceso sigue vivo.
func TestArrancarLocalPuertoOcupado(t *testing.T) {
	ocupado, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ocupando un puerto: %v", err)
	}
	defer ocupado.Close()
	puerto := ocupado.Addr().(*net.TCPAddr).Port

	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puerto))
	if err == nil {
		l.Parar()
		t.Fatal("ArrancarLocal con el puerto ocupado no falló")
	}
	esperado := fmt.Sprintf("No se pudo abrir el puerto %d de esta máquina (", puerto)
	if !strings.HasPrefix(err.Error(), esperado) {
		t.Fatalf("mensaje inesperado: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "cambia «puerto» en lauds.ini") {
		t.Errorf("el mensaje no dice cómo corregirlo: %q", err.Error())
	}
}

// TestArrancarLocalEscuchaEnLoopback comprueba que el servidor local se ata
// solo a 127.0.0.1, la dirección que exige la guardia.
func TestArrancarLocalEscuchaEnLoopback(t *testing.T) {
	original := escuchar
	hosts := make(chan string, 1)
	escuchar = func(host string, puerto int) (net.Listener, error) {
		hosts <- host
		return original(host, puerto)
	}
	t.Cleanup(func() { escuchar = original })

	puerto := puertoLibre(t)
	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puerto))
	if err != nil {
		t.Fatalf("ArrancarLocal: %v", err)
	}
	t.Cleanup(func() { l.Parar() })

	select {
	case host := <-hosts:
		if host != "127.0.0.1" {
			t.Fatalf("escucha en %q, quería 127.0.0.1", host)
		}
	default:
		t.Fatal("ArrancarLocal no llamó a escuchar")
	}
	if !strings.HasPrefix(l.URL, "http://127.0.0.1:") {
		t.Errorf("URL local %q no apunta a 127.0.0.1", l.URL)
	}
}

// TestPararLocalLiberaElPuerto comprueba el criterio 4: tras Parar se puede
// volver a escuchar en el mismo puerto.
func TestPararLocalLiberaElPuerto(t *testing.T) {
	puerto := puertoLibre(t)
	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puerto))
	if err != nil {
		t.Fatalf("ArrancarLocal: %v", err)
	}
	if err := l.Parar(); err != nil {
		t.Fatalf("Parar: %v", err)
	}
	oyente, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", puerto))
	if err != nil {
		t.Fatalf("el puerto sigue ocupado tras Parar: %v", err)
	}
	oyente.Close()
}

// TestArrancarLocalNoRegistraElSecreto comprueba el criterio 6.
func TestArrancarLocalNoRegistraElSecreto(t *testing.T) {
	desvio := &bytes.Buffer{}
	log.SetOutput(desvio)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	puerto := puertoLibre(t)
	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puerto))
	if err != nil {
		t.Fatalf("ArrancarLocal: %v", err)
	}
	secreto := secretoDe(t, l.URL)
	if secreto == "" {
		t.Fatal("la URL no lleva el secreto")
	}
	if err := l.Parar(); err != nil {
		t.Fatalf("Parar: %v", err)
	}
	if strings.Contains(desvio.String(), secreto) {
		t.Fatalf("el registro contiene el secreto: %q", desvio.String())
	}
}

// TestPararLocalDevuelveElErrorDelServidor comprueba que un fallo al servir no
// se pierde: queda en el registro y Parar lo devuelve.
func TestPararLocalDevuelveElErrorDelServidor(t *testing.T) {
	desvio := &bytes.Buffer{}
	log.SetOutput(desvio)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	original := escuchar
	oyente, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("preparando el oyente: %v", err)
	}
	escuchar = func(string, int) (net.Listener, error) { return oyente, nil }
	t.Cleanup(func() { escuchar = original })

	l, err := ArrancarLocal(context.Background(), opcionesDePrueba(t, puertoLibre(t)))
	if err != nil {
		t.Fatalf("ArrancarLocal: %v", err)
	}
	oyente.Close()
	select {
	case <-l.hecho:
	case <-time.After(5 * time.Second):
		t.Fatal("el servidor no terminó tras cerrar el oyente")
	}

	err = l.Parar()
	if err == nil {
		t.Fatal("Parar debería devolver el error con el que dejó de servir el servidor")
	}
	if !strings.Contains(desvio.String(), err.Error()) {
		t.Errorf("el error %q debería quedar en el registro y el registro dice %q", err, desvio.String())
	}
}

// secretoDe saca el secreto de la URL local.
func secretoDe(t *testing.T, direccion string) string {
	t.Helper()
	u, err := url.Parse(direccion)
	if err != nil {
		t.Fatalf("URL local inválida %q: %v", direccion, err)
	}
	return u.Query().Get(guardia.ParametroSecreto)
}
