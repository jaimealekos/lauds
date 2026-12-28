package edicion

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/fallo"
)

// pngDePrueba y jpegDePrueba son imágenes falsas con la firma de su formato.
func pngDePrueba() []byte {
	return append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{1}, 64)...)
}

func jpegDePrueba() []byte {
	return append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{2}, 64)...)
}

func TestCaratulaPNG(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	if err := os.WriteFile(filepath.Join(carpeta, "cover.jpg"), jpegDePrueba(), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ent.pedir(peticion{metodo: "PUT", ruta: "/api/edicion/disco/100/caratula", cuerpo: pngDePrueba(), tipo: "image/png"})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoListo || op.Deshacible || op.Tipo != tipoCaratula {
		t.Errorf("operación %+v", op)
	}
	escrita, err := os.ReadFile(filepath.Join(carpeta, "cover.png"))
	if err != nil || !bytes.Equal(escrita, pngDePrueba()) {
		t.Errorf("cover.png no escrito: %v", err)
	}
	if existe(filepath.Join(carpeta, "cover.jpg")) {
		t.Error("el cover.jpg previo tenía que borrarse")
	}
	for _, f := range []string{"CD1/01.flac", "CD1/02.flac", "CD2/01.mp3"} {
		if !ent.etiquetasDe(filepath.Join(carpeta, filepath.FromSlash(f))).Caratula {
			t.Errorf("%s sin imagen incrustada", f)
		}
	}
	if len(ent.plex.refrescos) != 1 || len(ent.plex.escaneos) != 1 || len(ent.reindexadas) != 1 {
		t.Errorf("asentar: refrescos %v escaneos %v reindexadas %v", ent.plex.refrescos, ent.plex.escaneos, ent.reindexadas)
	}
	if asiento := ent.ultimoAsiento(); asiento.Tipo != tipoCaratula || asiento.Inversa != nil {
		t.Errorf("asiento %+v", asiento)
	}
}

func TestCaratulaRechazaLoQueNoEsJPEGoPNG(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ruta := "/api/edicion/disco/100/caratula"

	ent.pedir(peticion{metodo: "PUT", ruta: ruta, cuerpo: []byte("GIF89a"), tipo: "image/gif"}).
		esperarError(t, http.StatusUnsupportedMediaType, "La carátula tiene que ser JPEG o PNG")
	ent.pedir(peticion{metodo: "PUT", ruta: ruta, cuerpo: pngDePrueba(), tipo: "image/jpeg"}).
		esperarError(t, http.StatusUnsupportedMediaType, "La carátula tiene que ser JPEG o PNG")
	ent.pedir(peticion{metodo: "PUT", ruta: ruta, cuerpo: []byte{}, tipo: "image/png"}).
		esperarError(t, http.StatusBadRequest, "Falta la imagen")
	ent.pedir(peticion{metodo: "PUT", ruta: ruta, cuerpo: bytes.Repeat([]byte{0xFF}, topeImagen+1), tipo: "image/jpeg"}).
		esperarError(t, http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande")
	if len(ent.asientosOVacio()) != 0 {
		t.Error("una imagen rechazada no deja operación")
	}
}

func TestCaratulaDeMusicBrainz(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	var pedido caratulas.Eleccion
	ent.rutas.bajarCaratula = func(_ context.Context, e caratulas.Eleccion) ([]byte, string, error) {
		pedido = e
		return jpegDePrueba(), "image/jpeg", nil
	}

	res := ent.json("PUT", "/api/edicion/disco/100/caratula", map[string]any{"rgmbid": "5b11f4ce-a62d-471e-81fc-a69a8278c7da"})
	ent.terminada(res, http.StatusAccepted)
	if pedido.Origen != "musicbrainz" || pedido.RGMBID != "5b11f4ce-a62d-471e-81fc-a69a8278c7da" {
		t.Errorf("se pidió %+v", pedido)
	}
	escrita, err := os.ReadFile(filepath.Join(carpeta, "cover.jpg"))
	if err != nil || !bytes.Equal(escrita, jpegDePrueba()) {
		t.Errorf("cover.jpg no escrito: %v", err)
	}
	if !ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Caratula {
		t.Error("imagen sin incrustar")
	}
}

func TestCaratulaDeMusicBrainzSinPortada(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.rutas.bajarCaratula = func(context.Context, caratulas.Eleccion) ([]byte, string, error) {
		return nil, "", fallo.Nuevo(http.StatusBadGateway, "Cover Art Archive respondió 503")
	}
	ent.json("PUT", "/api/edicion/disco/100/caratula", map[string]any{"rgmbid": "5b11f4ce-a62d-471e-81fc-a69a8278c7da"}).
		esperarError(t, http.StatusBadGateway, "Cover Art Archive respondió 503")
}

func TestCaratulaDeInternet(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	var pedido caratulas.Eleccion
	ent.rutas.bajarCaratula = func(_ context.Context, e caratulas.Eleccion) ([]byte, string, error) {
		pedido = e
		return jpegDePrueba(), "image/jpeg", nil
	}

	imagen := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	res := ent.json("PUT", "/api/edicion/disco/100/caratula", map[string]any{"origen": "deezer", "url": imagen})
	ent.terminada(res, http.StatusAccepted)
	if pedido.Origen != "deezer" || pedido.URL != imagen {
		t.Errorf("se pidió %+v", pedido)
	}
	if _, err := os.ReadFile(filepath.Join(carpeta, "cover.jpg")); err != nil {
		t.Errorf("cover.jpg no escrito: %v", err)
	}
}

func TestCaratulaDeInternetValidaOrigenYUrl(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.rutas.bajarCaratula = caratulas.Nuevo(caratulas.Dependencias{CarpetaDatos: ent.datos}).Bajar
	ruta := "/api/edicion/disco/100/caratula"

	ent.json("PUT", ruta, map[string]any{"origen": "itunes", "url": "https://evil.com/x.jpg"}).
		esperarError(t, http.StatusBadRequest, "Carátula no válida")
	ent.json("PUT", ruta, map[string]any{"origen": "deezer", "url": "http://cdns-images.dzcdn.net/x.jpg"}).
		esperarError(t, http.StatusBadRequest, "Carátula no válida")
	ent.json("PUT", ruta, map[string]any{"origen": "nope", "url": "https://is1-ssl.mzstatic.com/x.jpg"}).
		esperarError(t, http.StatusBadRequest, "Carátula no válida")
	ent.pedir(peticion{metodo: "PUT", ruta: ruta, cuerpo: []byte("{"), tipo: "application/json"}).
		esperarError(t, http.StatusBadRequest, "JSON inválido")
}
