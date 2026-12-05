package cuenta

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// servidoresCriterioPIN es la lista de servidores que devuelve el plex.tv falso
// cuando el PIN se reclama.
const servidoresCriterioPIN = `{"name":"NAS","clientIdentifier":"maquina-1","owned":true,` +
	`"product":"Plex Media Server","platform":"Linux","publicAddress":"1.2.3.4",` +
	`"connections":[{"uri":"http://192.168.1.10:32400","local":true,"relay":false,` +
	`"address":"192.168.1.10","port":32400}]},` +
	`{"name":"Amigo","clientIdentifier":"amigo-1","owned":false,"product":"Plex Media Server",` +
	`"platform":"Windows","publicAddress":"5.6.7.8","connections":[]}`

// TestPINCompleto cubre los criterios 6 y 8: POST, sondeo pendiente y sondeo
// con token, sin que el token salga en ninguna respuesta.
func TestPINCompleto(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plexTV.configurarRecursos(http.StatusOK, recursosCriterio2)
	id := ent.nuevaSesion(nil)

	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/pin", cookie: id})
	if r.estado != http.StatusOK {
		t.Fatalf("POST /api/auth/pin: estado %d (cuerpo %s)", r.estado, r.cuerpo)
	}
	var creado estructuraPIN
	if err := json.Unmarshal(r.cuerpo, &creado); err != nil {
		t.Fatalf("la respuesta no es JSON: %q", r.cuerpo)
	}
	if creado.IntervaloMs != 1000 {
		t.Errorf("intervaloMs = %d, se esperaba 1000", creado.IntervaloMs)
	}
	if !strings.Contains(creado.URL, "code=CODIGO-PIN") || !strings.Contains(creado.URL, "clientID=id-prueba") {
		t.Errorf("URL del PIN = %q", creado.URL)
	}
	s, _ := ent.guardada(id)
	if s.PendingPIN == nil || s.PendingPIN.ID != 7 || s.PendingPIN.Code != "CODIGO-PIN" {
		t.Fatalf("PendingPIN = %+v", s.PendingPIN)
	}

	ent.plexTV.configurarConsultaPIN(http.StatusOK, `{"authToken":null}`)
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin", cookie: id})
	comprobarJSON(t, r, `{"listo":false}`)
	s, _ = ent.guardada(id)
	if s.PendingPIN == nil {
		t.Error("un sondeo pendiente quitó el PendingPIN")
	}

	ent.plexTV.configurarConsultaPIN(http.StatusOK, `{"authToken":"TOKEN-PIN"}`)
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin", cookie: id})
	comprobarJSON(t, r, `{"ok":true,`+
		`"user":{"username":"ana","email":"j@e.es","thumb":"t","uuid":"uuid-ana"},`+
		`"servers":[`+servidoresCriterioPIN+`],"listo":true}`)
	if strings.Contains(string(r.cuerpo), "TOKEN-PIN") {
		t.Errorf("la respuesta lleva el token: %s", r.cuerpo)
	}

	s, _ = ent.guardada(id)
	if s.PendingPIN != nil {
		t.Errorf("PendingPIN = %+v, se esperaba nil", s.PendingPIN)
	}
	if s.PendingToken != "TOKEN-PIN" {
		t.Errorf("PendingToken = %q, se esperaba TOKEN-PIN", s.PendingToken)
	}
	if s.User == nil || s.User.UUID != uuidDePrueba {
		t.Errorf("User = %+v", s.User)
	}
	if ent.plexTV.tokenDeUsuario() != "TOKEN-PIN" {
		t.Errorf("X-Plex-Token de /api/v2/user = %q", ent.plexTV.tokenDeUsuario())
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin", cookie: id})
	comprobarError(t, r, http.StatusBadRequest, "Primero pulsa «Entrar con Plex»")
}

// estructuraPIN es la respuesta de POST /api/auth/pin.
type estructuraPIN struct {
	URL         string `json:"url"`
	IntervaloMs int    `json:"intervaloMs"`
}

// TestPINErrores cubre el criterio 7.
func TestPINErrores(t *testing.T) {
	t.Run("sin POST", func(t *testing.T) {
		ent := nuevoEntorno(t)
		r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin"})
		comprobarError(t, r, http.StatusBadRequest, "Primero pulsa «Entrar con Plex»")
		if r.cookie != "" {
			t.Errorf("Set-Cookie = %q, no debería crear sesión", r.cookie)
		}
		id := ent.nuevaSesion(nil)
		r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin", cookie: id})
		comprobarError(t, r, http.StatusBadRequest, "Primero pulsa «Entrar con Plex»")
		if crear, consultar, _ := ent.plexTV.llamadasPIN(); crear != 0 || consultar != 0 {
			t.Errorf("plex.tv recibió crear=%d consultar=%d, se esperaba ninguno", crear, consultar)
		}
	})

	t.Run("caducado", func(t *testing.T) {
		ent := nuevoEntorno(t)
		id := ent.nuevaSesion(nil)
		ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/pin", cookie: id})
		ent.plexTV.configurarConsultaPIN(http.StatusNotFound, ``)

		r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin", cookie: id})
		comprobarError(t, r, http.StatusGone, "El PIN caducó: vuelve a pulsar «Entrar con Plex»")
		s, _ := ent.guardada(id)
		if s.PendingPIN != nil {
			t.Errorf("PendingPIN = %+v, se esperaba nil", s.PendingPIN)
		}
	})

	t.Run("plex.tv no da PIN", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plexTV.configurarPIN(http.StatusInternalServerError, ``)
		id := ent.nuevaSesion(nil)

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/pin", cookie: id})
		comprobarError(t, r, http.StatusBadGateway, "plex.tv no devolvió un PIN")
		s, _ := ent.guardada(id)
		if s.PendingPIN != nil {
			t.Errorf("PendingPIN = %+v, se esperaba nil", s.PendingPIN)
		}
	})
}

// TestSoloPIN cubre el criterio 9.
func TestSoloPIN(t *testing.T) {
	t.Run("con SoloPIN", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.rutas.SoloPIN = true

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cuerpo: `{"login":"ana","password":"clave"}`})
		comprobarError(t, r, http.StatusNotFound, "Esta versión de lauds entra con el botón «Entrar con Plex»")
		if signin, _ := ent.plexTV.llamadas(); signin != 0 {
			t.Errorf("plex.tv recibió %d signins, se esperaba ninguno", signin)
		}

		r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/pin"})
		if r.estado != http.StatusOK {
			t.Errorf("POST /api/auth/pin con SoloPIN: estado %d (cuerpo %s)", r.estado, r.cuerpo)
		}
	})

	t.Run("sin SoloPIN", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
		ent.plexTV.configurarRecursos(http.StatusOK, `[]`)

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cuerpo: `{"login":"ana","password":"clave"}`})
		if r.estado != http.StatusOK {
			t.Errorf("signin sin SoloPIN: estado %d (cuerpo %s)", r.estado, r.cuerpo)
		}
	})
}
