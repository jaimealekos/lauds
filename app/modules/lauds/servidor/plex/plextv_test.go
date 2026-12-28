package plex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// TestEntrarPeticion comprueba el método, la ruta, el formulario y que el
// código de verificación solo va cuando se indica.
func TestEntrarPeticion(t *testing.T) {
	type peticion struct {
		metodo string
		ruta   string
		ct     string
		form   url.Values
		token  string
	}
	recibidas := make(chan peticion, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		recibidas <- peticion{
			metodo: r.Method,
			ruta:   r.URL.Path,
			ct:     r.Header.Get("Content-Type"),
			form:   r.PostForm,
			token:  r.Header.Get("X-Plex-Token"),
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	c.PlexTV = srv.URL

	if _, err := c.Entrar(context.Background(), "u", "p", ""); err != nil {
		t.Fatalf("Entrar devolvió error: %v", err)
	}
	primera := <-recibidas
	if primera.metodo != http.MethodPost {
		t.Errorf("método = %q, se esperaba POST", primera.metodo)
	}
	if primera.ruta != "/api/v2/users/signin" {
		t.Errorf("ruta = %q", primera.ruta)
	}
	if primera.ct != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q", primera.ct)
	}
	if primera.form.Get("login") != "u" || primera.form.Get("password") != "p" || primera.form.Get("rememberMe") != "true" {
		t.Errorf("formulario = %v", primera.form)
	}
	if _, hay := primera.form["verificationCode"]; hay {
		t.Errorf("sin código, verificationCode = %q", primera.form.Get("verificationCode"))
	}
	if primera.token != "" {
		t.Errorf("X-Plex-Token = %q, no debería ir", primera.token)
	}

	if _, err := c.Entrar(context.Background(), "u", "p", "123456"); err != nil {
		t.Fatalf("Entrar con código devolvió error: %v", err)
	}
	segunda := <-recibidas
	if segunda.form.Get("verificationCode") != "123456" {
		t.Errorf("verificationCode = %q, se esperaba 123456", segunda.form.Get("verificationCode"))
	}
}

// TestEntrarRespuestas comprueba el 201 con datos y el 200 con un cuerpo que no
// es el usuario esperado.
func TestEntrarRespuestas(t *testing.T) {
	t.Run("201 con usuario", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"authToken":"a","username":"n","email":"e","thumb":"t"}`)
		}))
		defer srv.Close()

		c := Nuevo("id-prueba")
		c.PlexTV = srv.URL
		usuario, err := c.Entrar(context.Background(), "u", "p", "")
		if err != nil {
			t.Fatalf("Entrar devolvió error: %v", err)
		}
		esperado := Usuario{AuthToken: "a", Username: "n", Email: "e", Thumb: "t"}
		if usuario != esperado {
			t.Errorf("usuario = %#v, se esperaba %#v", usuario, esperado)
		}
	})

	t.Run("200 con texto", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `hola`)
		}))
		defer srv.Close()

		c := Nuevo("id-prueba")
		c.PlexTV = srv.URL
		usuario, err := c.Entrar(context.Background(), "u", "p", "")
		if err != nil {
			t.Fatalf("Entrar devolvió error: %v", err)
		}
		if usuario != (Usuario{}) {
			t.Errorf("usuario = %#v, se esperaba vacío", usuario)
		}
	})
}

// TestEntrarErrores recorre los estados de error y el 2FA.
func TestEntrarErrores(t *testing.T) {
	casos := []struct {
		nombre      string
		estado      int
		cuerpo      string
		mensaje     string
		necesita2FA bool
	}{
		{"401 pide código", 401, `{"errors":[{"code":1029,"message":"Please enter the verification code"}]}`, "Please enter the verification code", true},
		{"401 credenciales", 401, `{"errors":[{"message":"Invalid email, username, or password."}]}`, "Invalid email, username, or password.", false},
		{"422 con dos", 422, `{"errors":[{"message":"a"},{"message":"b"}]}`, "a · b", false},
		{"500 sin cuerpo", 500, ``, "Error 500", false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(caso.estado)
				io.WriteString(w, caso.cuerpo)
			}))
			defer srv.Close()

			c := Nuevo("id-prueba")
			c.PlexTV = srv.URL
			usuario, err := c.Entrar(context.Background(), "u", "p", "")
			if usuario != (Usuario{}) {
				t.Errorf("usuario = %#v, se esperaba vacío", usuario)
			}
			var f *fallo.Error
			if !errors.As(err, &f) || f.Estado != caso.estado || f.Mensaje != caso.mensaje || f.Necesita2FA != caso.necesita2FA {
				t.Fatalf("err = %#v, se esperaba estado %d, mensaje %q, 2FA %v", err, caso.estado, caso.mensaje, caso.necesita2FA)
			}
		})
	}

	t.Run("puerto cerrado", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()

		c := Nuevo("id-prueba")
		c.PlexTV = base
		_, err := c.Entrar(context.Background(), "u", "p", "")
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "No se pudo conectar con plex.tv" {
			t.Fatalf("err = %v, se esperaba fallo 502 de plex.tv", err)
		}
	})
}

// TestRecursosPeticion comprueba la ruta con su query y el token.
func TestRecursosPeticion(t *testing.T) {
	type peticion struct {
		ruta  string
		query string
		token string
	}
	recibidas := make(chan peticion, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recibidas <- peticion{ruta: r.URL.Path, query: r.URL.RawQuery, token: r.Header.Get("X-Plex-Token")}
		io.WriteString(w, `[]`)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	c.PlexTV = srv.URL
	if _, err := c.Recursos(context.Background(), "TOKEN-SECRETO"); err != nil {
		t.Fatalf("Recursos devolvió error: %v", err)
	}
	p := <-recibidas
	if p.ruta != "/api/v2/resources" {
		t.Errorf("ruta = %q", p.ruta)
	}
	if p.query != "includeHttps=1&includeRelay=1&includeIPv6=1" {
		t.Errorf("query = %q", p.query)
	}
	if p.token != "TOKEN-SECRETO" {
		t.Errorf("X-Plex-Token = %q", p.token)
	}
}

// TestRecursosLista comprueba que un servidor con dos conexiones se
// descodifica entero.
func TestRecursosLista(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"name":"nas","clientIdentifier":"cid","provides":"server","owned":true,`+
			`"product":"Plex Media Server","platform":"Linux","publicAddress":"1.2.3.4","accessToken":"tok",`+
			`"connections":[{"uri":"http://a:1","local":true,"relay":false,"protocol":"http","address":"a","port":1},`+
			`{"uri":"https://b:2","local":false,"relay":true,"protocol":"https","address":"b","port":2}]}]`)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	c.PlexTV = srv.URL
	recursos, err := c.Recursos(context.Background(), "TOKEN-SECRETO")
	if err != nil {
		t.Fatalf("Recursos devolvió error: %v", err)
	}
	if len(recursos) != 1 {
		t.Fatalf("len = %d, se esperaba 1", len(recursos))
	}
	r := recursos[0]
	if r.Name != "nas" || r.ClientIdentifier != "cid" || r.Provides != "server" || !r.Owned ||
		r.Product != "Plex Media Server" || r.Platform != "Linux" || r.PublicAddress != "1.2.3.4" || r.AccessToken != "tok" {
		t.Errorf("recurso = %#v", r)
	}
	if len(r.Connections) != 2 {
		t.Fatalf("conexiones = %d, se esperaban 2", len(r.Connections))
	}
	if r.Connections[0].URI != "http://a:1" || !r.Connections[0].Local || r.Connections[0].Relay {
		t.Errorf("conexión 0 = %#v", r.Connections[0])
	}
	if r.Connections[1].URI != "https://b:2" || r.Connections[1].Local || !r.Connections[1].Relay {
		t.Errorf("conexión 1 = %#v", r.Connections[1])
	}
}

// TestRecursosVacia comprueba que una lista vacía no es nil.
func TestRecursosVacia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[]`)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	c.PlexTV = srv.URL
	recursos, err := c.Recursos(context.Background(), "TOKEN-SECRETO")
	if err != nil {
		t.Fatalf("Recursos devolvió error: %v", err)
	}
	if recursos == nil {
		t.Fatal("recursos = nil, se esperaba una lista vacía no nil")
	}
	if len(recursos) != 0 {
		t.Errorf("len = %d, se esperaba 0", len(recursos))
	}
}

// TestRecursosErrores comprueba el estado fuera de 2xx y un cuerpo que no es
// JSON.
func TestRecursosErrores(t *testing.T) {
	t.Run("401", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"no"}`)
		}))
		defer srv.Close()

		c := Nuevo("id-prueba")
		c.PlexTV = srv.URL
		_, err := c.Recursos(context.Background(), "TOKEN-SECRETO")
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 401 || f.Mensaje != "No se pudo obtener la lista de servidores" {
			t.Fatalf("err = %v, se esperaba fallo 401", err)
		}
	})

	t.Run("no es JSON", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{mal`)
		}))
		defer srv.Close()

		c := Nuevo("id-prueba")
		c.PlexTV = srv.URL
		_, err := c.Recursos(context.Background(), "TOKEN-SECRETO")
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "Respuesta de plex.tv no es JSON" {
			t.Fatalf("err = %v, se esperaba fallo 502", err)
		}
	})

	t.Run("null no es lista", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `null`)
		}))
		defer srv.Close()

		c := Nuevo("id-prueba")
		c.PlexTV = srv.URL
		_, err := c.Recursos(context.Background(), "TOKEN-SECRETO")
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "Respuesta de plex.tv no es JSON" {
			t.Fatalf("err = %v, se esperaba fallo 502", err)
		}
	})

	t.Run("cuerpo incompleto", func(t *testing.T) {
		srv := servidorCuerpoIncompleto(t)
		c := Nuevo("id-prueba")
		c.PlexTV = srv.URL
		_, err := c.Recursos(context.Background(), "TOKEN-SECRETO")
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "No se pudo conectar con plex.tv" {
			t.Fatalf("err = %v, se esperaba fallo 502 de plex.tv", err)
		}
	})
}

// TestPlexTVPlazo comprueba el 504 propio de plex.tv cuando no responde dentro
// del plazo.
func TestPlexTVPlazo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	c.PlexTV = srv.URL
	_, err := c.pedir(context.Background(), c.PlexTV, "/x", Opciones{Plazo: 50 * time.Millisecond}, "plex.tv")
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 504 || f.Mensaje != "plex.tv no respondió a tiempo" {
		t.Fatalf("err = %v, se esperaba fallo 504 de plex.tv", err)
	}
}

// TestEntrarCuerpoIncompleto comprueba que un cuerpo prometido y no entregado
// da el 502 de conexión de plex.tv.
func TestEntrarCuerpoIncompleto(t *testing.T) {
	srv := servidorCuerpoIncompleto(t)

	c := Nuevo("id-prueba")
	c.PlexTV = srv.URL
	_, err := c.Entrar(context.Background(), "u", "p", "")
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "No se pudo conectar con plex.tv" {
		t.Fatalf("err = %v, se esperaba fallo 502 de plex.tv", err)
	}
}
