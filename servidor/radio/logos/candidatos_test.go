package logos

import (
	"reflect"
	"testing"
)

func TestCandidatosOrdenYAbsolutas(t *testing.T) {
	html := []byte(`<html><head>
<link rel="apple-touch-icon" href="/logos/apple.png">
<link rel="icon" sizes="32x32" href="/favicon32.png">
<link rel="icon" sizes="192x192" href="/favicon192.png">
<meta property="og:image" content="/og.png">
</head></html>`)
	got := Candidatos("http://cat.example/f.ico", "https://emisora.example/radio", html)
	quiero := []string{
		"http://cat.example/f.ico",
		"https://emisora.example/logos/apple.png",
		"https://emisora.example/favicon192.png",
		"https://emisora.example/favicon32.png",
		"https://emisora.example/apple-touch-icon.png",
		"https://emisora.example/favicon.ico",
		"https://emisora.example/og.png",
	}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("Candidatos =\n%v\nquiero\n%v", got, quiero)
	}
}

func TestCandidatosBaseHref(t *testing.T) {
	html := []byte(`<base href="https://cdn.example/x/"><link rel="icon" href="fav.png">`)
	got := Candidatos("", "https://emisora.example/radio", html)
	if len(got) == 0 || got[0] != "https://cdn.example/x/fav.png" {
		t.Fatalf("primer candidato = %v, quiero la resolución contra <base>", got)
	}
	if got[len(got)-2] != "https://emisora.example/apple-touch-icon.png" || got[len(got)-1] != "https://emisora.example/favicon.ico" {
		t.Fatalf("los ficheros por defecto no cuelgan del origen de web: %v", got)
	}
}

func TestCandidatosTwitterYRepetidos(t *testing.T) {
	html := []byte(`<meta name="twitter:image" content="https://x.example/t.png">
<link rel="apple-touch-icon" href="https://x.example/t.png">
<link rel="shortcut icon" href="/fav.ico">`)
	got := Candidatos("https://x.example/t.png", "https://e.example/", html)
	quiero := []string{
		"https://x.example/t.png",
		"https://e.example/fav.ico",
		"https://e.example/apple-touch-icon.png",
		"https://e.example/favicon.ico",
	}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("Candidatos =\n%v\nquiero\n%v", got, quiero)
	}
}

func TestCandidatosSoloHTTP(t *testing.T) {
	html := []byte(`<link rel="icon" href="data:image/png;base64,AAAA">
<link rel="icon" href="ftp://x.example/y.png">`)
	got := Candidatos("", "https://e.example/", html)
	quiero := []string{"https://e.example/apple-touch-icon.png", "https://e.example/favicon.ico"}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("Candidatos = %v, quiero %v", got, quiero)
	}
}

func TestCandidatosManifest(t *testing.T) {
	html := []byte(`<link rel="manifest" href="/app/manifest.json"><link rel="apple-touch-icon" href="/a.png">`)
	p := analizarHTML("https://e.example/", html)
	if p.manifiesto != "https://e.example/app/manifest.json" {
		t.Fatalf("manifest = %q", p.manifiesto)
	}
}

func TestIconosManifestOrden(t *testing.T) {
	manifest := []byte(`{"icons":[
		{"src":"i48.png","sizes":"48x48"},
		{"src":"i512.png","sizes":"512x512"},
		{"src":"i192.png","sizes":"192x192 256x256"}]}`)
	got := IconosManifest(manifest, "https://e.example/app/")
	quiero := []string{
		"https://e.example/app/i512.png",
		"https://e.example/app/i192.png",
		"https://e.example/app/i48.png",
	}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("IconosManifest = %v, quiero %v", got, quiero)
	}
	if got := IconosManifest([]byte("no es json"), "https://e.example/"); got != nil {
		t.Fatalf("IconosManifest(json roto) = %v, quiero nil", got)
	}
}
