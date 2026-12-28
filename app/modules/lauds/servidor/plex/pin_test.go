package plex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/version"
)

// TestCrearPINPeticion comprueba método, ruta, query, cabeceras y el PIN leído.
func TestCrearPINPeticion(t *testing.T) {
	type peticion struct {
		metodo    string
		ruta      string
		query     string
		accept    string
		idCliente string
	}
	recibidas := make(chan peticion, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recibidas <- peticion{
			metodo:    r.Method,
			ruta:      r.URL.Path,
			query:     r.URL.RawQuery,
			accept:    r.Header.Get("Accept"),
			idCliente: r.Header.Get("X-Plex-Client-Identifier"),
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id":42,"code":"ABCD"}`)
	}))
	defer srv.Close()

	c := Nuevo("id-cliente")
	c.PlexTV = srv.URL
	pin, err := c.CrearPIN(context.Background())
	if err != nil {
		t.Fatalf("CrearPIN devolvió error: %v", err)
	}
	if pin != (PIN{ID: 42, Code: "ABCD"}) {
		t.Errorf("pin = %#v, se esperaba id 42 y código ABCD", pin)
	}

	p := <-recibidas
	if p.metodo != http.MethodPost {
		t.Errorf("método = %q, se esperaba POST", p.metodo)
	}
	if p.ruta != "/api/v2/pins" {
		t.Errorf("ruta = %q", p.ruta)
	}
	if p.query != "strong=true" {
		t.Errorf("query = %q, se esperaba strong=true", p.query)
	}
	if p.accept != "application/json" {
		t.Errorf("Accept = %q", p.accept)
	}
	if p.idCliente != "id-cliente" {
		t.Errorf("X-Plex-Client-Identifier = %q", p.idCliente)
	}
}

// TestCrearPINSinPIN comprueba el 502 cuando la respuesta no trae id y código.
func TestCrearPINSinPIN(t *testing.T) {
	for _, cuerpo := range []string{`{}`, `{"id":1}`, `{"code":"x"}`, `null`, `{mal`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, cuerpo)
		}))
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL
		_, err := c.CrearPIN(context.Background())
		srv.Close()

		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "plex.tv no devolvió un PIN" {
			t.Errorf("cuerpo %q: err = %v, se esperaba 502 «plex.tv no devolvió un PIN»", cuerpo, err)
		}
	}
}

// TestConsultarPIN recorre los desenlaces del sondeo.
func TestConsultarPIN(t *testing.T) {
	t.Run("sin reclamar con null", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"id":42,"code":"ABCD","authToken":null}`)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		token, err := c.ConsultarPIN(context.Background(), PIN{ID: 42, Code: "ABCD"})
		if err != nil {
			t.Fatalf("ConsultarPIN devolvió error: %v", err)
		}
		if token != "" {
			t.Errorf("token = %q, se esperaba vacío", token)
		}
	})

	t.Run("sin reclamar sin campo", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"id":42,"code":"ABCD"}`)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		token, err := c.ConsultarPIN(context.Background(), PIN{ID: 42, Code: "ABCD"})
		if err != nil {
			t.Fatalf("ConsultarPIN devolvió error: %v", err)
		}
		if token != "" {
			t.Errorf("token = %q, se esperaba vacío", token)
		}
	})

	t.Run("reclamado", func(t *testing.T) {
		type peticion struct {
			ruta  string
			query string
		}
		recibidas := make(chan peticion, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recibidas <- peticion{ruta: r.URL.Path, query: r.URL.RawQuery}
			io.WriteString(w, `{"id":42,"code":"ABCD","authToken":"TOKEN-RECLAMADO"}`)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		token, err := c.ConsultarPIN(context.Background(), PIN{ID: 42, Code: "ABCD"})
		if err != nil {
			t.Fatalf("ConsultarPIN devolvió error: %v", err)
		}
		if token != "TOKEN-RECLAMADO" {
			t.Errorf("token = %q", token)
		}
		p := <-recibidas
		if p.ruta != "/api/v2/pins/42" {
			t.Errorf("ruta = %q", p.ruta)
		}
		if p.query != "code=ABCD" {
			t.Errorf("query = %q", p.query)
		}
	})

	t.Run("caducado", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		_, err := c.ConsultarPIN(context.Background(), PIN{ID: 42, Code: "ABCD"})
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 410 || f.Mensaje != "El PIN caducó: vuelve a pulsar «Entrar con Plex»" {
			t.Fatalf("err = %v, se esperaba 410 con su texto", err)
		}
	})
}

// TestUsuarioDeToken comprueba la cabecera, la cuenta y los fallos.
func TestUsuarioDeToken(t *testing.T) {
	const token = "TOKEN-CENTINELA"

	t.Run("200 con uuid", func(t *testing.T) {
		type peticion struct {
			ruta  string
			token string
		}
		recibidas := make(chan peticion, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recibidas <- peticion{ruta: r.URL.Path, token: r.Header.Get("X-Plex-Token")}
			io.WriteString(w, `{"uuid":"cuenta-1","username":"n","email":"e","authToken":"otro"}`)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		usuario, err := c.UsuarioDeToken(context.Background(), token)
		if err != nil {
			t.Fatalf("UsuarioDeToken devolvió error: %v", err)
		}
		if usuario.UUID != "cuenta-1" || usuario.Username != "n" || usuario.Email != "e" {
			t.Errorf("usuario = %#v", usuario)
		}
		if usuario.AuthToken != token {
			t.Errorf("AuthToken = %q, se esperaba el token recibido", usuario.AuthToken)
		}
		p := <-recibidas
		if p.ruta != "/api/v2/user" {
			t.Errorf("ruta = %q", p.ruta)
		}
		if p.token != token {
			t.Errorf("X-Plex-Token = %q", p.token)
		}
	})

	t.Run("200 sin uuid", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"username":"n"}`)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		_, err := c.UsuarioDeToken(context.Background(), token)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "plex.tv no dio un identificador para tu cuenta" {
			t.Fatalf("err = %v, se esperaba 502 sin identificador", err)
		}
	})

	t.Run("401", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		_, err := c.UsuarioDeToken(context.Background(), token)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 401 || f.Mensaje != "plex.tv no acepta esa sesión: vuelve a entrar" {
			t.Fatalf("err = %v, se esperaba 401 de sesión no aceptada", err)
		}
	})

	t.Run("500", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()
		c := Nuevo("id-cliente")
		c.PlexTV = srv.URL

		_, err := c.UsuarioDeToken(context.Background(), token)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "plex.tv no devolvió tu cuenta" {
			t.Fatalf("err = %v, se esperaba 502 «plex.tv no devolvió tu cuenta»", err)
		}
		if f.Mensaje == "plex.tv no acepta esa sesión: vuelve a entrar" {
			t.Errorf("un 500 no significa token inválido: %v", err)
		}
	})
}

// TestErroresUpstream502 comprueba que un estado no 2xx de plex.tv no se
// reenvía: responde 502 con el texto fijo de cada función.
func TestErroresUpstream502(t *testing.T) {
	casos := []struct {
		nombre  string
		estado  int
		llamar  func(*Cliente) error
		mensaje string
	}{
		{
			nombre: "crear pin con 401",
			estado: http.StatusUnauthorized,
			llamar: func(c *Cliente) error {
				_, err := c.CrearPIN(context.Background())
				return err
			},
			mensaje: "plex.tv no devolvió un PIN",
		},
		{
			nombre: "consultar pin con 500",
			estado: http.StatusInternalServerError,
			llamar: func(c *Cliente) error {
				_, err := c.ConsultarPIN(context.Background(), PIN{ID: 1, Code: "x"})
				return err
			},
			mensaje: "plex.tv no devolvió el PIN",
		},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(caso.estado)
			}))
			defer srv.Close()
			c := Nuevo("id-cliente")
			c.PlexTV = srv.URL

			err := caso.llamar(c)
			var f *fallo.Error
			if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != caso.mensaje {
				t.Fatalf("err = %v, se esperaba 502 %q", err, caso.mensaje)
			}
		})
	}
}

// TestURLAccesoPIN comprueba la base, el escapado y el producto de la URL.
func TestURLAccesoPIN(t *testing.T) {
	c := Nuevo("id raro&x")
	u := c.URLAccesoPIN(PIN{ID: 7, Code: "a b&c/d"})
	if !strings.HasPrefix(u, "https://app.plex.tv/auth#?") {
		t.Fatalf("URL = %q, se esperaba el prefijo de autorización", u)
	}
	for _, trozo := range []string{
		"clientID=id+raro%26x",
		"code=a+b%26c%2Fd",
		"context%5Bdevice%5D%5Bproduct%5D=" + version.Nombre,
	} {
		if !strings.Contains(u, trozo) {
			t.Errorf("URL = %q, le falta %q", u, trozo)
		}
	}
}

// TestPINsSinTokenEnLosErrores comprueba que el token no sale en errores ni en
// el registro.
func TestPINsSinTokenEnLosErrores(t *testing.T) {
	const token = "TOKEN-CENTINELA"

	casos := []struct {
		nombre string
		estado int
		cuerpo string
		llamar func(*Cliente) error
	}{
		{
			nombre: "usuario 401",
			estado: http.StatusUnauthorized,
			llamar: func(c *Cliente) error {
				_, err := c.UsuarioDeToken(context.Background(), token)
				return err
			},
		},
		{
			nombre: "usuario 500",
			estado: http.StatusInternalServerError,
			llamar: func(c *Cliente) error {
				_, err := c.UsuarioDeToken(context.Background(), token)
				return err
			},
		},
		{
			nombre: "usuario sin uuid",
			estado: http.StatusOK,
			cuerpo: `{"username":"n"}`,
			llamar: func(c *Cliente) error {
				_, err := c.UsuarioDeToken(context.Background(), token)
				return err
			},
		},
		{
			nombre: "pin caducado",
			estado: http.StatusNotFound,
			llamar: func(c *Cliente) error {
				_, err := c.ConsultarPIN(context.Background(), PIN{ID: 1, Code: "x"})
				return err
			},
		},
		{
			nombre: "crear pin con error",
			estado: http.StatusInternalServerError,
			llamar: func(c *Cliente) error {
				_, err := c.CrearPIN(context.Background())
				return err
			},
		},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(caso.estado)
				io.WriteString(w, caso.cuerpo)
			}))
			defer srv.Close()

			registro := capturarRegistro(t)
			c := Nuevo("id-cliente")
			c.PlexTV = srv.URL
			err := caso.llamar(c)
			if err == nil {
				t.Fatal("se esperaba un error")
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("el error lleva el token: %v", err)
			}
			if strings.Contains(registro.String(), token) {
				t.Errorf("el registro lleva el token: %q", registro.String())
			}
		})
	}

	t.Run("red", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()

		registro := capturarRegistro(t)
		c := Nuevo("id-cliente")
		c.PlexTV = base
		_, err := c.UsuarioDeToken(context.Background(), token)
		if err == nil {
			t.Fatal("se esperaba un error de conexión")
		}
		if strings.Contains(err.Error(), token) || strings.Contains(registro.String(), token) {
			t.Errorf("error o registro con el token: %v / %q", err, registro.String())
		}
	})
}

// TestDispositivoPlex comprueba que X-Plex-Device depende del sistema, sin NAS.
func TestDispositivoPlex(t *testing.T) {
	esperado := "Linux"
	if runtime.GOOS == "windows" {
		esperado = "Windows"
	}
	if obtenido := dispositivoPlex(); obtenido != esperado {
		t.Errorf("dispositivoPlex() = %q, se esperaba %q", obtenido, esperado)
	}
}
