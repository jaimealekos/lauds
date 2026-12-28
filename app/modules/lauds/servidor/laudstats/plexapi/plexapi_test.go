package plexapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/plex"
)

// tokenPrueba es el token del servidor falso: las pruebas comprueban que nunca
// se cuela en un error.
const tokenPrueba = "token-secreto"

// lectorDePrueba levanta un Plex falso en 127.0.0.1 y devuelve un Lector con un
// plex.Cliente real apuntando a él.
func lectorDePrueba(t *testing.T, atender http.HandlerFunc) *Lector {
	t.Helper()
	servidor := httptest.NewServer(atender)
	t.Cleanup(servidor.Close)
	cliente := plex.Nuevo("prueba")
	return Nuevo(cliente, plex.Servidor{BaseURI: servidor.URL, Token: tokenPrueba})
}

func TestVistasSinFiltroDeSeccion(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":2,"Metadata":[` +
		`{"ratingKey":"1","librarySectionID":3,"type":"track","viewedAt":200,"title":"B"},` +
		`{"ratingKey":"2","librarySectionID":9,"type":"track","viewedAt":100,"title":"A"}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 2 {
		t.Fatalf("esperaba 2 escuchas, hay %d", len(vistas))
	}
	if vistas[0].EscuchadoEn != 100 || vistas[1].EscuchadoEn != 200 {
		t.Fatalf("orden incorrecto: %d, %d", vistas[0].EscuchadoEn, vistas[1].EscuchadoEn)
	}
}

func TestVistasSinRespuestaDevuelveListaVacia(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"MediaContainer":{"totalSize":0}}`)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if vistas == nil {
		t.Error("la lista vacía no debe ser nil")
	}
	if len(vistas) != 0 {
		t.Fatalf("esperaba lista vacía, hay %d escuchas", len(vistas))
	}
}

func TestVistasSaltaClipYOrdena(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":3,"Metadata":[` +
		`{"ratingKey":"10","librarySectionID":18,"type":"track","viewedAt":300,"title":"Nueva"},` +
		`{"ratingKey":"11","librarySectionID":18,"type":"track","viewedAt":200,"title":"Media"},` +
		`{"ratingKey":"12","librarySectionID":2,"type":"clip","viewedAt":100,"title":"Clip"}]}}`
	var mu sync.Mutex
	var consulta url.Values
	var inicio, tamano string
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		consulta = r.URL.Query()
		inicio = r.Header.Get("X-Plex-Container-Start")
		tamano = r.Header.Get("X-Plex-Container-Size")
		mu.Unlock()
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if consulta.Get("sort") != "viewedAt:desc" {
		t.Errorf("sort = %q, esperaba viewedAt:desc", consulta.Get("sort"))
	}
	if inicio != "0" || tamano != "200" {
		t.Errorf("paginación = %s/%s, esperaba 0/200", inicio, tamano)
	}
	if len(vistas) != 2 {
		t.Fatalf("esperaba 2 escuchas, hay %d", len(vistas))
	}
	if vistas[0].EscuchadoEn != 200 || vistas[1].EscuchadoEn != 300 {
		t.Fatalf("orden incorrecto: %d, %d", vistas[0].EscuchadoEn, vistas[1].EscuchadoEn)
	}
	for _, v := range vistas {
		if v.Titulo == "Clip" {
			t.Error("el clip no debería aparecer")
		}
	}
}

func TestVistasPagina(t *testing.T) {
	var mu sync.Mutex
	inicios := make([]string, 0, 2)
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		inicio := r.Header.Get("X-Plex-Container-Start")
		mu.Lock()
		inicios = append(inicios, inicio)
		mu.Unlock()
		switch inicio {
		case "0":
			fmt.Fprint(w, `{"MediaContainer":{"totalSize":3,"Metadata":[`+
				`{"ratingKey":"30","librarySectionID":18,"type":"track","viewedAt":300,"title":"C"},`+
				`{"ratingKey":"20","librarySectionID":18,"type":"track","viewedAt":200,"title":"B"}]}}`)
		case "2":
			fmt.Fprint(w, `{"MediaContainer":{"totalSize":3,"Metadata":[`+
				`{"ratingKey":"10","librarySectionID":18,"type":"track","viewedAt":100,"title":"A"}]}}`)
		default:
			t.Errorf("start inesperado: %q", inicio)
		}
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(inicios) != 2 || inicios[0] != "0" || inicios[1] != "2" {
		t.Fatalf("inicios = %v, esperaba [0 2]", inicios)
	}
	if len(vistas) != 3 {
		t.Fatalf("esperaba 3 escuchas, hay %d", len(vistas))
	}
	if vistas[0].EscuchadoEn != 100 || vistas[1].EscuchadoEn != 200 || vistas[2].EscuchadoEn != 300 {
		t.Fatalf("orden incorrecto: %d, %d, %d",
			vistas[0].EscuchadoEn, vistas[1].EscuchadoEn, vistas[2].EscuchadoEn)
	}
}

func TestVistasCortaPorDesde(t *testing.T) {
	var mu sync.Mutex
	llamadas := 0
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		llamadas++
		mu.Unlock()
		// totalSize 6 con una sola página: sin el corte pediría la página 1.
		fmt.Fprint(w, `{"MediaContainer":{"totalSize":6,"Metadata":[`+
			`{"ratingKey":"30","librarySectionID":18,"type":"track","viewedAt":300,"title":"C"},`+
			`{"ratingKey":"20","librarySectionID":18,"type":"track","viewedAt":200,"title":"B"},`+
			`{"ratingKey":"10","librarySectionID":18,"type":"track","viewedAt":100,"title":"A"}]}}`)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 150)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	mu.Lock()
	n := llamadas
	mu.Unlock()
	if n != 1 {
		t.Fatalf("peticiones = %d, esperaba 1 (no debe pedir la página 1)", n)
	}
	if len(vistas) != 2 {
		t.Fatalf("esperaba 2 escuchas, hay %d", len(vistas))
	}
	if vistas[0].EscuchadoEn != 200 || vistas[1].EscuchadoEn != 300 {
		t.Fatalf("orden incorrecto: %d, %d", vistas[0].EscuchadoEn, vistas[1].EscuchadoEn)
	}
}

func TestVistasMapeaCampos(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":1,"Metadata":[` +
		`{"ratingKey":"300","librarySectionID":18,"type":"track","title":"Cancion",` +
		`"parentTitle":"Album","grandparentTitle":"Artista","index":4,"parentIndex":1,` +
		`"viewedAt":1000,"accountID":2,"deviceID":7}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 {
		t.Fatalf("esperaba 1 escucha, hay %d", len(vistas))
	}
	v := vistas[0]
	if v.ItemID == nil || *v.ItemID != 300 {
		t.Errorf("ItemID = %v, esperaba 300", v.ItemID)
	}
	if v.GUID != "" {
		t.Errorf("GUID = %q, esperaba vacío", v.GUID)
	}
	if v.Indice == nil || *v.Indice != 4 {
		t.Errorf("Indice = %v, esperaba 4", v.Indice)
	}
	if v.Disco == nil || *v.Disco != 1 {
		t.Errorf("Disco = %v, esperaba 1", v.Disco)
	}
	if v.DuracionMS != nil || v.ArtistaID != nil {
		t.Error("DuracionMS y ArtistaID deben ser nil")
	}
	if v.Titulo != "Cancion" || v.Album != "Album" || v.Artista != "Artista" {
		t.Errorf("textos = %q/%q/%q", v.Titulo, v.Album, v.Artista)
	}
	if v.Seccion != 18 || v.Cuenta != 2 || v.EscuchadoEn != 1000 {
		t.Errorf("números = %d/%d/%d", v.Seccion, v.Cuenta, v.EscuchadoEn)
	}
	if v.Dispositivo == nil || *v.Dispositivo != 7 {
		t.Errorf("Dispositivo = %v, esperaba 7", v.Dispositivo)
	}
}

func TestVistasRatingKeyNumerico(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":1,"Metadata":[` +
		`{"ratingKey":300,"librarySectionID":18,"type":"track","viewedAt":100}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 || vistas[0].ItemID == nil || *vistas[0].ItemID != 300 {
		t.Fatalf("ItemID = %v, esperaba 300", vistas[0].ItemID)
	}
}

func TestVistasSaltaEntradasIncompletas(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":3,"Metadata":[` +
		`{"ratingKey":"6","librarySectionID":18,"type":"track","viewedAt":600,"title":"Buena"},` +
		`{"librarySectionID":18,"type":"track","viewedAt":500,"title":"Sin clave"},` +
		`{"ratingKey":"5","librarySectionID":18,"type":"track","title":"Sin visto"}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 {
		t.Fatalf("esperaba 1 escucha, hay %d", len(vistas))
	}
	if vistas[0].ItemID == nil || *vistas[0].ItemID != 6 {
		t.Fatalf("ItemID = %v, esperaba 6", vistas[0].ItemID)
	}
}

func TestVistasDispositivoCeroEsNil(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":1,"Metadata":[` +
		`{"ratingKey":"7","librarySectionID":18,"type":"track","viewedAt":100,"deviceID":0}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 {
		t.Fatalf("esperaba 1 escucha, hay %d", len(vistas))
	}
	if vistas[0].Dispositivo != nil {
		t.Fatalf("Dispositivo = %v, esperaba nil", vistas[0].Dispositivo)
	}
}

func TestVistasFiltraPorSeccion(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":2,"Metadata":[` +
		`{"ratingKey":"1","librarySectionID":3,"type":"track","viewedAt":200,"title":"Fuera"},` +
		`{"ratingKey":"2","librarySectionID":9,"type":"track","viewedAt":100,"title":"Dentro"}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), []int64{9}, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 || vistas[0].ItemID == nil || *vistas[0].ItemID != 2 {
		t.Fatalf("esperaba solo la escucha de la sección 9, hay %d", len(vistas))
	}
}

func TestVistasErrorSinToken(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	_, err := lector.Vistas(context.Background(), nil, 0)
	if err == nil {
		t.Fatal("esperaba error con un 500")
	}
	if strings.Contains(err.Error(), tokenPrueba) {
		t.Errorf("el error lleva el token: %v", err)
	}
	if strings.Contains(err.Error(), "X-Plex-Token") || strings.Contains(err.Error(), "?sort") {
		t.Errorf("el error lleva la URL con query: %v", err)
	}
}

func TestCuentas(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/accounts" {
			t.Errorf("ruta = %q, esperaba /accounts", r.URL.Path)
		}
		fmt.Fprint(w, `{"MediaContainer":{"Account":[`+
			`{"id":1,"name":"duenyo"},{"name":"sin id"}]}}`)
	})
	cuentas, err := lector.Cuentas(context.Background())
	if err != nil {
		t.Fatalf("Cuentas devolvió error: %v", err)
	}
	if len(cuentas) != 1 {
		t.Fatalf("esperaba 1 cuenta, hay %d", len(cuentas))
	}
	if cuentas[0] != (almacen.Cuenta{ID: 1, Nombre: "duenyo"}) {
		t.Fatalf("cuenta = %+v", cuentas[0])
	}
}

func TestCuentasAceptaDirectory(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"id":2,"name":"otro"}]}}`)
	})
	cuentas, err := lector.Cuentas(context.Background())
	if err != nil {
		t.Fatalf("Cuentas devolvió error: %v", err)
	}
	if len(cuentas) != 1 || cuentas[0] != (almacen.Cuenta{ID: 2, Nombre: "otro"}) {
		t.Fatalf("cuentas = %+v", cuentas)
	}
}

func TestVistasPaginaConTamanoCorto(t *testing.T) {
	var mu sync.Mutex
	inicios := make([]string, 0, 3)
	var tamano string
	respuestas := map[string]string{
		"0": `{"MediaContainer":{"totalSize":5,"Metadata":[` +
			`{"ratingKey":"5","librarySectionID":18,"type":"track","viewedAt":500,"title":"E"},` +
			`{"ratingKey":"4","librarySectionID":18,"type":"track","viewedAt":400,"title":"D"}]}}`,
		"2": `{"MediaContainer":{"totalSize":5,"Metadata":[` +
			`{"ratingKey":"3","librarySectionID":18,"type":"track","viewedAt":300,"title":"C"},` +
			`{"ratingKey":"2","librarySectionID":18,"type":"track","viewedAt":200,"title":"B"}]}}`,
		"4": `{"MediaContainer":{"totalSize":5,"Metadata":[` +
			`{"ratingKey":"1","librarySectionID":18,"type":"track","viewedAt":100,"title":"A"}]}}`,
	}
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		inicio := r.Header.Get("X-Plex-Container-Start")
		mu.Lock()
		inicios = append(inicios, inicio)
		tamano = r.Header.Get("X-Plex-Container-Size")
		mu.Unlock()
		cuerpo, ok := respuestas[inicio]
		if !ok {
			t.Errorf("start inesperado: %q", inicio)
			return
		}
		fmt.Fprint(w, cuerpo)
	})
	lector.tamano = 2
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(inicios) != 3 || inicios[0] != "0" || inicios[1] != "2" || inicios[2] != "4" {
		t.Fatalf("inicios = %v, esperaba [0 2 4]", inicios)
	}
	if tamano != "2" {
		t.Fatalf("X-Plex-Container-Size = %q, esperaba 2", tamano)
	}
	if len(vistas) != 5 {
		t.Fatalf("esperaba 5 escuchas, hay %d", len(vistas))
	}
	for i := 1; i < len(vistas); i++ {
		if vistas[i-1].EscuchadoEn >= vistas[i].EscuchadoEn {
			t.Fatalf("orden no creciente en %d: %d,%d", i, vistas[i-1].EscuchadoEn, vistas[i].EscuchadoEn)
		}
	}
}

func TestVistasSaltaRatingKeyCero(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":2,"Metadata":[` +
		`{"ratingKey":"9","librarySectionID":18,"type":"track","viewedAt":900,"title":"Buena"},` +
		`{"ratingKey":0,"librarySectionID":18,"type":"track","viewedAt":800,"title":"Cero"}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 || vistas[0].ItemID == nil || *vistas[0].ItemID != 9 {
		t.Fatalf("esperaba solo la escucha 9, hay %d", len(vistas))
	}
}

func TestVistasSaltaRatingKeyNoNumerico(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":2,"Metadata":[` +
		`{"ratingKey":"9","librarySectionID":18,"type":"track","viewedAt":900,"title":"Buena"},` +
		`{"ratingKey":"basura","librarySectionID":18,"type":"track","viewedAt":800,"title":"Rara"}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 || vistas[0].ItemID == nil || *vistas[0].ItemID != 9 {
		t.Fatalf("esperaba solo la escucha 9, hay %d", len(vistas))
	}
}

func TestVistasSaltaEntradaIlegible(t *testing.T) {
	cuerpo := `{"MediaContainer":{"totalSize":2,"Metadata":[` +
		`{"ratingKey":"9","librarySectionID":18,"type":"track","viewedAt":900,"title":"Buena"},` +
		`{"ratingKey":"8","librarySectionID":18,"type":5,"viewedAt":800,"title":"Rota"}]}}`
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, cuerpo)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	if len(vistas) != 1 || vistas[0].ItemID == nil || *vistas[0].ItemID != 9 {
		t.Fatalf("esperaba solo la escucha 9, hay %d", len(vistas))
	}
}

func TestVistasTopeMaxPaginas(t *testing.T) {
	var mu sync.Mutex
	peticiones := 0
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		inicio, _ := strconv.Atoi(r.Header.Get("X-Plex-Container-Start"))
		mu.Lock()
		peticiones++
		mu.Unlock()
		// totalSize enorme y una entrada por página: sin tope no pararía.
		fmt.Fprintf(w, `{"MediaContainer":{"totalSize":1000000,"Metadata":[`+
			`{"ratingKey":"%d","librarySectionID":18,"type":"track","viewedAt":1000,"title":"P"}]}}`, inicio+1)
	})
	vistas, err := lector.Vistas(context.Background(), nil, 0)
	if err != nil {
		t.Fatalf("Vistas devolvió error: %v", err)
	}
	mu.Lock()
	n := peticiones
	mu.Unlock()
	if n != MaxPaginas {
		t.Fatalf("peticiones = %d, esperaba %d", n, MaxPaginas)
	}
	if len(vistas) != MaxPaginas {
		t.Fatalf("esperaba %d escuchas, hay %d", MaxPaginas, len(vistas))
	}
}

func TestCuentasErrorSinToken(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	_, err := lector.Cuentas(context.Background())
	if err == nil {
		t.Fatal("esperaba error con un 500")
	}
	if strings.Contains(err.Error(), tokenPrueba) {
		t.Errorf("el error lleva el token: %v", err)
	}
}

func TestDispositivosErrorSinToken(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	_, err := lector.Dispositivos(context.Background())
	if err == nil {
		t.Fatal("esperaba error con un 500")
	}
	if strings.Contains(err.Error(), tokenPrueba) {
		t.Errorf("el error lleva el token: %v", err)
	}
}

func TestDispositivosAceptaDirectory(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"MediaContainer":{"Directory":[`+
			`{"id":7,"name":"TV","platform":"Linux","clientIdentifier":"cc"}]}}`)
	})
	dispositivos, err := lector.Dispositivos(context.Background())
	if err != nil {
		t.Fatalf("Dispositivos devolvió error: %v", err)
	}
	esperado := almacen.Dispositivo{ID: 7, Identificador: "cc", Nombre: "TV", Plataforma: "Linux"}
	if len(dispositivos) != 1 || dispositivos[0] != esperado {
		t.Fatalf("dispositivos = %+v, esperaba %+v", dispositivos, esperado)
	}
}

func TestDispositivos(t *testing.T) {
	lector := lectorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devices" {
			t.Errorf("ruta = %q, esperaba /devices", r.URL.Path)
		}
		fmt.Fprint(w, `{"MediaContainer":{"Device":[`+
			`{"id":5,"name":"PORTATIL","platform":"Windows","clientIdentifier":"aa"},`+
			`{"id":6,"platform":"Android","clientIdentifier":"bb"}]}}`)
	})
	dispositivos, err := lector.Dispositivos(context.Background())
	if err != nil {
		t.Fatalf("Dispositivos devolvió error: %v", err)
	}
	if len(dispositivos) != 2 {
		t.Fatalf("esperaba 2 dispositivos, hay %d", len(dispositivos))
	}
	esperado := almacen.Dispositivo{ID: 5, Identificador: "aa", Nombre: "PORTATIL", Plataforma: "Windows"}
	if dispositivos[0] != esperado {
		t.Fatalf("dispositivo = %+v, esperaba %+v", dispositivos[0], esperado)
	}
	if dispositivos[1].Nombre != "" {
		t.Errorf("un dispositivo sin nombre debe quedar en %q", "")
	}
}
