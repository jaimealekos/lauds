package musicbrainz

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// entornoRutas reúne las rutas, el enrutador y una sesión con servidor Plex,
// todo sobre una carpeta temporal.
type entornoRutas struct {
	t      *testing.T
	rutas  *Rutas
	router *web.Enrutador
	id     string
}

// montarRutas prepara MusicBrainz con los módulos y los servidores falsos que se
// le digan.
func montarRutas(t *testing.T, edicion, soulseek bool, srvMB, srvPortadas, srvPlex *httptest.Server) *entornoRutas {
	t.Helper()
	dir := t.TempDir()
	almacenSesiones := sesiones.Cargar(filepath.Join(dir, "sessions.json"))

	a := ajustes.PorDefecto()
	a.EdicionActivo = edicion
	a.SoulseekActivo = soulseek
	almacenAjustes := ajustes.NuevoAlmacen(filepath.Join(dir, "ajustes.json"), a)

	cliente, err := Nuevo(dir)
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	cliente.espera = 0
	if srvMB != nil {
		cliente.Base = srvMB.URL
		cliente.HTTP = srvMB.Client()
	}
	if srvPortadas != nil {
		cliente.BasePortadas = srvPortadas.URL
	}
	if srvPlex == nil {
		srvPlex = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(srvPlex.Close)
	}

	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{BaseURI: srvPlex.URL, Token: "TOKEN"}
	})

	rutas := NuevasRutas(cliente, almacenSesiones, plex.Nuevo("pruebas"), almacenAjustes.Leer)
	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	return &entornoRutas{t: t, rutas: rutas, router: router, id: s.ID}
}

// respuestaRutas es lo que se lee de una respuesta atendida.
type respuestaRutas struct {
	estado    int
	cuerpo    []byte
	cabeceras http.Header
}

// pedir atiende una petición con el enrutador y devuelve su respuesta.
func (e *entornoRutas) pedir(metodo, ruta, cookie string) respuestaRutas {
	e.t.Helper()
	req := httptest.NewRequest(metodo, ruta, nil)
	if cookie != "" {
		req.Header.Set("Cookie", "gbsid="+cookie)
	}
	rr := httptest.NewRecorder()
	if !e.router.Atender(rr, req) {
		e.t.Fatalf("%s %s no fue atendida", metodo, ruta)
	}
	res := rr.Result()
	datos, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}
	return respuestaRutas{estado: res.StatusCode, cuerpo: datos, cabeceras: res.Header}
}

// comprobarErrorRutas exige estado y cuerpo {"error":"mensaje"}.
func comprobarErrorRutas(t *testing.T, r respuestaRutas, estado int, mensaje string) {
	t.Helper()
	if r.estado != estado {
		t.Fatalf("estado = %d, se esperaba %d (cuerpo %s)", r.estado, estado, r.cuerpo)
	}
	var cuerpo struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(r.cuerpo, &cuerpo); err != nil {
		t.Fatalf("cuerpo no es JSON: %s", r.cuerpo)
	}
	if cuerpo.Error != mensaje {
		t.Errorf("error = %q, se esperaba %q", cuerpo.Error, mensaje)
	}
}

// servidorMBVacio es un MusicBrainz falso que no encuentra artistas.
func servidorMBVacio(t *testing.T) *httptest.Server {
	t.Helper()
	srv, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{"artists":[]}`))
	})
	return srv
}

// Criterio 12: sesión obligatoria, 409 con los dos módulos apagados, 200 con
// solo Soulseek y la carátula con sus cabeceras de caché.
func TestRutasSesionYModulos(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"

	t.Run("sin sesión", func(t *testing.T) {
		e := montarRutas(t, true, true, servidorMBVacio(t), nil, nil)
		r := e.pedir(http.MethodGet, "/api/musicbrainz/artistas?q=x", "")
		if r.estado != http.StatusUnauthorized {
			t.Errorf("estado = %d, se esperaba 401", r.estado)
		}
	})

	t.Run("módulos apagados", func(t *testing.T) {
		e := montarRutas(t, false, false, servidorMBVacio(t), nil, nil)
		r := e.pedir(http.MethodGet, "/api/musicbrainz/artistas?q=x", e.id)
		comprobarErrorRutas(t, r, http.StatusConflict, mensajeApagado)
	})

	t.Run("solo soulseek", func(t *testing.T) {
		e := montarRutas(t, false, true, servidorMBVacio(t), nil, nil)
		r := e.pedir(http.MethodGet, "/api/musicbrainz/artistas?q=x", e.id)
		if r.estado != http.StatusOK {
			t.Fatalf("estado = %d, se esperaba 200 (cuerpo %s)", r.estado, r.cuerpo)
		}
	})

	t.Run("caratula sin t", func(t *testing.T) {
		srvPortadas, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("IMAGEN"))
		})
		e := montarRutas(t, false, true, servidorMBVacio(t), srvPortadas, nil)
		r := e.pedir(http.MethodGet, "/api/musicbrainz/caratula/"+mbid, e.id)
		if r.estado != http.StatusOK {
			t.Fatalf("estado = %d, se esperaba 200 (cuerpo %s)", r.estado, r.cuerpo)
		}
		if tipo := r.cabeceras.Get("Content-Type"); tipo != "image/jpeg" {
			t.Errorf("Content-Type = %q", tipo)
		}
		if cache := r.cabeceras.Get("Cache-Control"); cache != "private, max-age=31536000, immutable" {
			t.Errorf("Cache-Control = %q", cache)
		}
		if camino := captura.ultimoCamino(); camino != "/release-group/"+mbid+"/front-500" {
			t.Errorf("camino pedido = %q, se esperaba front-500", camino)
		}
	})
}

// Criterio 11: el MBID de un artista de Plex se saca del Guid o de la búsqueda.
func TestArtistaDePlex(t *testing.T) {
	mbid := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"

	// servidorPlex devuelve el JSON de un artista de Plex.
	servidorPlex := func(t *testing.T, cuerpo string) *httptest.Server {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, []byte(cuerpo))
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	t.Run("guid mbid sin consultar MB", func(t *testing.T) {
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"Portishead","type":"artist","Guid":[{"id":"mbid://`+mbid+`"}]}]}}`)
		srvMB, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("no debía consultar MusicBrainz")
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		res, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "7")
		if err != nil {
			t.Fatalf("ArtistaDePlex: %v", err)
		}
		if res.MBID != mbid {
			t.Errorf("MBID = %q, se esperaba %q", res.MBID, mbid)
		}
		if res.Candidatos == nil {
			t.Errorf("Candidatos nil, se esperaba lista vacía")
		}
		if captura.total() != 0 {
			t.Errorf("peticiones a MB = %d, se esperaban 0", captura.total())
		}
	})

	t.Run("guid de Plex y Guid mbid juntos", func(t *testing.T) {
		// Plex manda `guid` (texto plex://…) además de `Guid` (lista): sin un
		// campo exacto para `guid`, encoding/json falla al decodificar.
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"Portishead","type":"artist","guid":"plex://artist/5d07","Guid":[{"id":"mbid://`+mbid+`"}]}]}}`)
		srvMB, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("no debía consultar MusicBrainz")
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		res, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "13")
		if err != nil {
			t.Fatalf("ArtistaDePlex: %v", err)
		}
		if res.MBID != mbid {
			t.Errorf("MBID = %q, se esperaba %q", res.MBID, mbid)
		}
		if captura.total() != 0 {
			t.Errorf("peticiones a MB = %d, se esperaban 0", captura.total())
		}
	})

	t.Run("guid mbid inválido busca por nombre", func(t *testing.T) {
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"Björk","type":"artist","Guid":[{"id":"mbid://no-valido"}]}]}}`)
		srvMB, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, []byte(`{"artists":[{"id":"mb2","name":"Björk","score":100}]}`))
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		res, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "12")
		if err != nil {
			t.Fatalf("ArtistaDePlex: %v", err)
		}
		if res.MBID != "mb2" {
			t.Errorf("MBID = %q, se esperaba mb2 de la búsqueda", res.MBID)
		}
		if captura.total() != 1 {
			t.Errorf("peticiones a MB = %d, se esperaba 1", captura.total())
		}
	})

	t.Run("un candidato fuerte", func(t *testing.T) {
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"björk","type":"artist"}]}}`)
		srvMB, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, []byte(`{"artists":[{"id":"mb2","name":"Björk","score":100}]}`))
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		res, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "8")
		if err != nil {
			t.Fatalf("ArtistaDePlex: %v", err)
		}
		if res.MBID != "mb2" {
			t.Errorf("MBID = %q, se esperaba mb2", res.MBID)
		}
	})

	t.Run("dos candidatos fuertes", func(t *testing.T) {
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"Björk","type":"artist"}]}}`)
		srvMB, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, []byte(`{"artists":[{"id":"mb1","name":"Björk","score":100},{"id":"mb2","name":"BJORK","score":100}]}`))
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		res, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "9")
		if err != nil {
			t.Fatalf("ArtistaDePlex: %v", err)
		}
		if res.MBID != "" {
			t.Errorf("MBID = %q, se esperaba vacío", res.MBID)
		}
		if len(res.Candidatos) != 2 {
			t.Errorf("candidatos = %d, se esperaban 2", len(res.Candidatos))
		}
	})

	t.Run("ninguno fuerte da los cinco primeros", func(t *testing.T) {
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"Desconocido","type":"artist"}]}}`)
		candidatos := `{"artists":[`
		for i := 0; i < 6; i++ {
			if i > 0 {
				candidatos += ","
			}
			candidatos += `{"id":"x` + string(rune('0'+i)) + `","name":"Otro` + string(rune('0'+i)) + `","score":50}`
		}
		candidatos += `]}`
		srvMB, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, []byte(candidatos))
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		res, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "10")
		if err != nil {
			t.Fatalf("ArtistaDePlex: %v", err)
		}
		if len(res.Candidatos) != 5 {
			t.Errorf("candidatos = %d, se esperaban 5", len(res.Candidatos))
		}
	})

	t.Run("clave no numérica", func(t *testing.T) {
		e := montarRutas(t, true, false, servidorMBVacio(t), nil, nil)
		_, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: "http://plex.local", Token: "T"}, "abc")
		comprobarFallo(t, err, http.StatusBadRequest, "")
	})

	t.Run("no es un artista", func(t *testing.T) {
		srvPlex := servidorPlex(t, `{"MediaContainer":{"Metadata":[{"title":"Un disco","type":"album"}]}}`)
		srvMB, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("no debía consultar MusicBrainz")
		})
		e := montarRutas(t, true, false, srvMB, nil, srvPlex)

		_, err := e.rutas.ArtistaDePlex(context.Background(), plex.Servidor{BaseURI: srvPlex.URL, Token: "T"}, "11")
		comprobarFallo(t, err, http.StatusBadRequest, "Eso no es un artista de Plex")
		if captura.total() != 0 {
			t.Errorf("peticiones a MB = %d, se esperaban 0", captura.total())
		}
	})
}
