package soulseek

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/soulseek/sesion"
	"lauds/modules/lauds/servidor/web"
)

// maxUsuario es el largo máximo de un usuario de Soulseek, en caracteres.
const maxUsuario = 30

const (
	mensajeFaltaUsuario  = "Falta el usuario de Soulseek"
	mensajeUsuarioLargo  = "El usuario de Soulseek no puede pasar de 30 caracteres"
	mensajeClaveVacia    = "La contraseña de Soulseek no puede estar vacía"
	mensajeFaltaCuenta   = "Falta la cuenta de Soulseek: escribe usuario y contraseña"
	mensajeUsuarioCambia = "Has cambiado de usuario: escribe también su contraseña."
	mensajeGuardarCuenta = "No se pudo guardar la cuenta de Soulseek en %s: %v"
)

// cuentaSoulseek es el contenido de cuenta.json. La contraseña solo vive ahí y
// en memoria: ninguna respuesta ni registro la lleva.
type cuentaSoulseek struct {
	Usuario    string `json:"usuario"`
	Contrasena string `json:"contrasena"`
}

// completa dice si hay usuario y contraseña.
func (c cuentaSoulseek) completa() bool {
	return c.Usuario != "" && c.Contrasena != ""
}

// cuentaPublica es lo que sale por la API.
type cuentaPublica struct {
	Usuario       string `json:"usuario"`
	HayContrasena bool   `json:"hayContrasena"`
}

func (c cuentaSoulseek) publica() cuentaPublica {
	return cuentaPublica{Usuario: c.Usuario, HayContrasena: c.Contrasena != ""}
}

// cuentaActual copia la cuenta en memoria.
func (r *Rutas) cuentaActual() cuentaSoulseek {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cuenta
}

// leerCuentaRuta atiende GET /api/soulseek/cuenta.
func (r *Rutas) leerCuentaRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, r.cuentaActual().publica(), nil)
	return nil
}

// guardarCuentaRuta atiende PUT /api/soulseek/cuenta.
func (r *Rutas) guardarCuentaRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	var cuerpo struct {
		Usuario    string  `json:"usuario"`
		Contrasena *string `json:"contrasena"`
	}
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	usuario := strings.TrimSpace(cuerpo.Usuario)
	if usuario == "" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeFaltaUsuario)
	}
	if utf8.RuneCountInString(usuario) > maxUsuario {
		return fallo.Nuevo(http.StatusBadRequest, mensajeUsuarioLargo)
	}
	if cuerpo.Contrasena != nil && *cuerpo.Contrasena == "" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeClaveVacia)
	}
	// Guardar y aplicar van juntos bajo aplicarMu: un montaje en marcha no
	// puede dejar la sesión con la cuenta vieja.
	r.aplicarMu.Lock()
	defer r.aplicarMu.Unlock()
	// Sin contraseña en el cuerpo: si cambia el usuario guardado (y había uno)
	// hay que escribir la nueva; si no había contraseña guardada, se pide.
	if cuerpo.Contrasena == nil {
		guardada := r.cuentaActual()
		switch {
		case guardada.Usuario != "" && usuario != guardada.Usuario:
			return fallo.Nuevo(http.StatusBadRequest, mensajeUsuarioCambia)
		case guardada.Contrasena == "":
			return fallo.Nuevo(http.StatusBadRequest, mensajeClaveVacia)
		}
	}
	nueva, err := r.guardarCuenta(usuario, cuerpo.Contrasena)
	if err != nil {
		return err
	}
	r.aplicarConCerrojo()
	web.EnviarJSON(w, http.StatusOK, nueva.publica(), nil)
	return nil
}

// guardarCuenta escribe cuenta.json y, si salió bien, la deja en memoria.
// Sin contrasena conserva la guardada. Con aplicarMu tomado: la escritura va
// fuera de mu para no frenar al resto de rutas.
func (r *Rutas) guardarCuenta(usuario string, contrasena *string) (cuentaSoulseek, error) {
	nueva := r.cuentaActual()
	nueva.Usuario = usuario
	if contrasena != nil {
		nueva.Contrasena = *contrasena
	}
	ruta := filepath.Join(r.carpeta, ficheroCuenta)
	if err := disco.GuardarJSON(ruta, nueva); err != nil {
		return cuentaSoulseek{}, fmt.Errorf(mensajeGuardarCuenta, ruta, err)
	}
	r.mu.Lock()
	r.cuenta = nueva
	r.mu.Unlock()
	return nueva, nil
}

// resultadoProbar es la respuesta de POST /api/soulseek/probar.
type resultadoProbar struct {
	Ok    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// probarLogin prueba la cuenta con la sesión del motor, si lo hay. Sin motor
// toma aplicarMu mientras dura el login, para que no se monte uno a la vez y
// el servidor vea dos sesiones de la misma cuenta.
func (r *Rutas) probarLogin(ctx context.Context, c cuentaSoulseek) error {
	r.aplicarMu.Lock()
	m := r.motorActual()
	if m != nil {
		r.aplicarMu.Unlock()
		return m.sesion.Probar(ctx, c.Usuario, c.Contrasena)
	}
	defer r.aplicarMu.Unlock()
	return sesion.ProbarLogin(ctx, r.direccion, r.marcar, c.Usuario, c.Contrasena)
}

// probarRuta atiende POST /api/soulseek/probar: un login de prueba con la
// cuenta del cuerpo o, en lo que falte, con la guardada. Siempre 200.
func (r *Rutas) probarRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	var cuerpo struct {
		Usuario    *string `json:"usuario"`
		Contrasena *string `json:"contrasena"`
	}
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	cuenta := r.cuentaActual()
	if cuerpo.Usuario != nil {
		cuenta.Usuario = strings.TrimSpace(*cuerpo.Usuario)
	}
	if cuerpo.Contrasena != nil {
		cuenta.Contrasena = *cuerpo.Contrasena
	}
	if !cuenta.completa() {
		return fallo.Nuevo(http.StatusBadRequest, mensajeFaltaCuenta)
	}
	ctx, cancelar := context.WithTimeout(req.Context(), PlazoProbar)
	defer cancelar()
	if err := r.probarLogin(ctx, cuenta); err != nil {
		web.EnviarJSON(w, http.StatusOK, resultadoProbar{Ok: false, Error: err.Error()}, nil)
		return nil
	}
	web.EnviarJSON(w, http.StatusOK, resultadoProbar{Ok: true}, nil)
	return nil
}
