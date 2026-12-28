package soulseek

import (
	"bytes"
	"context"
	"image"
	pngpkg "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
)

// bajadorCaratula es el Bajar de carátulas falso de estas pruebas: apunta la
// elección y devuelve la imagen que se le haya puesto.
type bajadorCaratula struct {
	datos    []byte
	tipo     string
	eleccion caratulas.Eleccion
}

func (b *bajadorCaratula) Bajar(_ context.Context, e caratulas.Eleccion) ([]byte, string, error) {
	b.eleccion = e
	return b.datos, b.tipo, nil
}

func imagenCuadrada(t *testing.T, lado int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := pngpkg.Encode(&b, image.NewRGBA(image.Rect(0, 0, lado, lado))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestResolverCaratulaForzada(t *testing.T) {
	e := nuevoEntorno(t, true)
	png := imagenCuadrada(t, 32)
	bajador := &bajadorCaratula{datos: png, tipo: "image/png"}
	e.rutas.bajarCaratula = bajador.Bajar

	elegida, err := e.rutas.ResolverCaratula(context.Background(), trabajosCaratulaForzada("musicbrainz", "11111111-1111-1111-1111-111111111111", ""))
	if err != nil || !bytes.Equal(elegida.Datos, png) || elegida.Ext != "png" {
		t.Fatalf("musicbrainz: %v, %d bytes", err, len(elegida.Datos))
	}
	if bajador.eleccion != (caratulas.Eleccion{Origen: "musicbrainz", RGMBID: "11111111-1111-1111-1111-111111111111"}) {
		t.Errorf("se pidió %+v", bajador.eleccion)
	}
	if elegida.Caratula.Origen != "musicbrainz" || elegida.Caratula.Ancho != 32 || elegida.Caratula.Alto != 32 {
		t.Errorf("carátula = %+v", elegida.Caratula)
	}

	elegida, err = e.rutas.ResolverCaratula(context.Background(), trabajosCaratulaForzada("itunes", "", "https://is1-ssl.mzstatic.com/imagen"))
	if err != nil || len(elegida.Datos) != len(png) || elegida.Ext != "png" {
		t.Fatalf("itunes: %v, %d bytes", err, len(elegida.Datos))
	}
	if bajador.eleccion.Origen != "itunes" || bajador.eleccion.URL != "https://is1-ssl.mzstatic.com/imagen" {
		t.Errorf("se pidió %+v", bajador.eleccion)
	}

	if _, err := e.rutas.ResolverCaratula(context.Background(), trabajosCaratulaForzada("deezer", "", "https://cdns-images.dzcdn.net/imagen")); err != nil {
		t.Fatalf("deezer: %v", err)
	}
	if bajador.eleccion.Origen != "deezer" || bajador.eleccion.URL != "https://cdns-images.dzcdn.net/imagen" {
		t.Errorf("se pidió %+v", bajador.eleccion)
	}
}

func trabajosCaratulaForzada(origen, rgmbid, url string) trabajos.CaratulaForzada {
	return trabajos.CaratulaForzada{Origen: origen, RGMBID: rgmbid, URL: url}
}

func TestProcesarValidaLaCaratulaElegida(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.rutas.bajarCaratula = (&bajadorCaratula{datos: imagenCuadrada(t, 32), tipo: "image/png"}).Bajar
	const id = "0123456789ab"
	montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x")})
	destino := filepath.Join(e.musica, "Rock")
	mkdirTodo(t, destino)
	cuerpo := map[string]any{
		"artista": "Pixies", "disco": "Doolittle", "anio": "", "destino": destino, "nombreCarpeta": "D",
		"pistas": []any{map[string]any{"ruta": "01.flac", "disco": 1, "numero": 1, "titulo": "x", "artista": "Pixies"}},
	}
	mk := func(c any) map[string]any {
		copia := map[string]any{}
		for k, v := range cuerpo {
			copia[k] = v
		}
		if c != nil {
			copia["caratula"] = c
		}
		return copia
	}
	procesar := func(c any) respuesta {
		return e.json(http.MethodPost, "/api/soulseek/trabajos/"+id+"/procesar", mk(c))
	}
	procesar(map[string]any{"origen": "nope"}).esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
	procesar(map[string]any{"origen": "musicbrainz", "rgmbid": "xx"}).esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
	procesar(map[string]any{"origen": "itunes", "url": "https://evil.com/x.jpg"}).esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
	procesar(map[string]any{"origen": "itunes", "url": "http://is1-ssl.mzstatic.com/x.jpg"}).esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
	procesar(map[string]any{"origen": "deezer", "url": "https://evil.com/x.jpg"}).esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
	procesar(map[string]any{"origen": "deezer", "url": "http://cdns-images.dzcdn.net/x.jpg"}).esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)

	imagen := "https://is1-ssl.mzstatic.com/imagen/1400x1400bb.jpg"
	if r := procesar(map[string]any{"origen": "itunes", "url": imagen}); r.estado != http.StatusOK {
		t.Fatalf("procesar con carátula = %d %s", r.estado, r.cuerpo)
	}
	datos, err := os.ReadFile(filepath.Join(e.dir, "datos", "soulseek", "trabajos.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(datos), `"origen":"itunes"`) || !strings.Contains(string(datos), imagen) {
		t.Errorf("la carátula elegida no quedó guardada: %s", datos)
	}

	// La carátula de Deezer se guarda igual. Es otro trabajo: el primero ya no
	// espera en «Procesar».
	const id2 = "abcdefabcdef"
	montarPorProcesar(t, e, id2, map[string][]byte{"01.flac": []byte("x")})
	imagenDeezer := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	if r := e.json(http.MethodPost, "/api/soulseek/trabajos/"+id2+"/procesar", mk(map[string]any{"origen": "deezer", "url": imagenDeezer})); r.estado != http.StatusOK {
		t.Fatalf("procesar con carátula de Deezer = %d %s", r.estado, r.cuerpo)
	}
	datos, err = os.ReadFile(filepath.Join(e.dir, "datos", "soulseek", "trabajos.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(datos), `"origen":"deezer"`) || !strings.Contains(string(datos), imagenDeezer) {
		t.Errorf("la carátula de Deezer no quedó guardada: %s", datos)
	}
}
