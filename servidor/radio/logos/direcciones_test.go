package logos

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// TestDireccionesDeOrdenYMetasAlFinal comprueba que DireccionesDe reúne el
// favicon, los iconos del HTML, los del manifest, los ficheros por defecto y,
// al final, los metas; sin repetir.
func TestDireccionesDeOrdenYMetasAlFinal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<html><head>
<link rel="apple-touch-icon" href="/apple.png">
<link rel="icon" sizes="32x32" href="/fav32.png">
<link rel="icon" sizes="192x192" href="/fav192.png">
<link rel="manifest" href="/manifest.json">
<meta property="og:image" content="/og.png">
<meta name="twitter:image" content="/twitter.png">
</head></html>`)
		case "/manifest.json":
			io.WriteString(w, `{"icons":[
				{"src":"i48.png","sizes":"48x48"},
				{"src":"i512.png","sizes":"512x512"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	b := &Buscador{HTTP: srv.Client()}
	got := b.DireccionesDe(context.Background(), srv.URL+"/apple.png", srv.URL+"/")
	quiero := []string{
		srv.URL + "/apple.png",
		srv.URL + "/i512.png",
		srv.URL + "/i48.png",
		srv.URL + "/fav192.png",
		srv.URL + "/fav32.png",
		srv.URL + "/apple-touch-icon.png",
		srv.URL + "/favicon.ico",
		srv.URL + "/og.png",
		srv.URL + "/twitter.png",
	}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("DireccionesDe =\n%v\nquiero\n%v", got, quiero)
	}
}
