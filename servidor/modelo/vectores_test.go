package modelo

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// casoMetadatos es un caso de slimTrack/slimAlbum/slimPlaylist/slimCollection:
// la entrada de Plex y la salida reducida que dio Node.
type casoMetadatos struct {
	Md     json.RawMessage `json:"md"`
	Salida json.RawMessage `json:"salida"`
}

// leerVectores lee un fichero de ../testdata y lo descodifica en destino.
func leerVectores(t *testing.T, nombre string, destino any) {
	t.Helper()
	datos, err := os.ReadFile("../testdata/" + nombre)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", nombre, err)
	}
	if err := json.Unmarshal(datos, destino); err != nil {
		t.Fatalf("no se pudo descodificar %s: %v", nombre, err)
	}
}

// mismoJSON compara dos JSON ya analizados, no sus bytes: el orden de las claves
// es un desvío admitido.
func mismoJSON(t *testing.T, obtenido any, esperado json.RawMessage) {
	t.Helper()
	bytesObtenidos, err := json.Marshal(obtenido)
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	var a, b any
	if err := json.Unmarshal(bytesObtenidos, &a); err != nil {
		t.Fatalf("el JSON obtenido no se pudo analizar: %v", err)
	}
	if err := json.Unmarshal(esperado, &b); err != nil {
		t.Fatalf("el JSON esperado no se pudo analizar: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("JSON distinto:\n obtenido: %s\n esperado: %s", bytesObtenidos, esperado)
	}
}

// notasDePares convierte la lista de pares [clave, {r, at}] de los vectores en
// el mapa de notas que usa el paquete.
func notasDePares(t *testing.T, pares []json.RawMessage) map[int64]NotaReciente {
	t.Helper()
	notas := make(map[int64]NotaReciente, len(pares))
	for _, par := range pares {
		var partes []json.RawMessage
		if err := json.Unmarshal(par, &partes); err != nil || len(partes) != 2 {
			t.Fatalf("par de notas %s no es una lista de dos elementos", par)
		}
		var clave int64
		if err := json.Unmarshal(partes[0], &clave); err != nil {
			t.Fatalf("clave de nota %s no es un entero: %v", partes[0], err)
		}
		var nota NotaReciente
		if err := json.Unmarshal(partes[1], &nota); err != nil {
			t.Fatalf("valor de nota %s no es válido: %v", partes[1], err)
		}
		notas[clave] = nota
	}
	return notas
}

func TestVectoresModelo(t *testing.T) {
	var v struct {
		AnioActual     int             `json:"anioActual"`
		SlimTrack      []casoMetadatos `json:"slimTrack"`
		SlimAlbum      []casoMetadatos `json:"slimAlbum"`
		SlimPlaylist   []casoMetadatos `json:"slimPlaylist"`
		SlimCollection []casoMetadatos `json:"slimCollection"`
		BlurColors     []struct {
			Md     json.RawMessage `json:"md"`
			Salida string          `json:"salida"`
		} `json:"blurColors"`
	}
	leerVectores(t, "modelo.json", &v)
	if v.AnioActual == 0 {
		t.Fatal("modelo.json: anioActual = 0")
	}
	if len(v.SlimTrack) == 0 || len(v.SlimAlbum) == 0 || len(v.SlimPlaylist) == 0 ||
		len(v.SlimCollection) == 0 || len(v.BlurColors) == 0 {
		t.Fatal("modelo.json: alguna de las cinco listas está vacía")
	}

	for _, caso := range v.SlimTrack {
		var md Metadatos
		if err := json.Unmarshal(caso.Md, &md); err != nil {
			t.Errorf("slimTrack: md no se descodifica: %v", err)
			continue
		}
		mismoJSON(t, PistaDe(md, v.AnioActual), caso.Salida)
	}
	for _, caso := range v.SlimAlbum {
		var md Metadatos
		if err := json.Unmarshal(caso.Md, &md); err != nil {
			t.Errorf("slimAlbum: md no se descodifica: %v", err)
			continue
		}
		mismoJSON(t, AlbumDe(md), sinCaratulaDelArtista(t, caso.Salida))
	}
	for _, caso := range v.SlimPlaylist {
		var md Metadatos
		if err := json.Unmarshal(caso.Md, &md); err != nil {
			t.Errorf("slimPlaylist: md no se descodifica: %v", err)
			continue
		}
		mismoJSON(t, PlaylistDe(md), caso.Salida)
	}
	for _, caso := range v.SlimCollection {
		var md Metadatos
		if err := json.Unmarshal(caso.Md, &md); err != nil {
			t.Errorf("slimCollection: md no se descodifica: %v", err)
			continue
		}
		mismoJSON(t, ColeccionDe(md), caso.Salida)
	}
	for _, caso := range v.BlurColors {
		var md Metadatos
		if err := json.Unmarshal(caso.Md, &md); err != nil {
			t.Errorf("blurColors: md no se descodifica: %v", err)
			continue
		}
		if obtenido := ColoresDe(md); obtenido != caso.Salida {
			t.Errorf("ColoresDe = %q, se esperaba %q", obtenido, caso.Salida)
		}
	}
}

func TestVectoresAnio(t *testing.T) {
	var v struct {
		AnioActual int `json:"anioActual"`
		Casos      []struct {
			Ruta string `json:"ruta"`
			Anio int    `json:"anio"`
		} `json:"casos"`
	}
	leerVectores(t, "anio.json", &v)
	if v.AnioActual == 0 {
		t.Fatal("anio.json: anioActual = 0")
	}
	if len(v.Casos) == 0 {
		t.Fatal("anio.json: casos está vacía")
	}
	for _, caso := range v.Casos {
		if obtenido := AnioDeRuta(caso.Ruta, v.AnioActual); obtenido != caso.Anio {
			t.Errorf("AnioDeRuta(%q, %d) = %d, se esperaba %d",
				caso.Ruta, v.AnioActual, obtenido, caso.Anio)
		}
	}
}

func TestVectoresNotas(t *testing.T) {
	var v struct {
		AplicarNotas []struct {
			Pistas []Pista           `json:"pistas"`
			Notas  []json.RawMessage `json:"notas"`
			Desde  int64             `json:"desde"`
			Salida struct {
				Pistas    []Pista `json:"pistas"`
				Cambiadas int     `json:"cambiadas"`
			} `json:"salida"`
		} `json:"aplicarNotas"`
		PodarNotas []struct {
			Notas   []json.RawMessage `json:"notas"`
			AntesDe int64             `json:"antesDe"`
			Salida  struct {
				Notas    []json.RawMessage `json:"notas"`
				Borradas int               `json:"borradas"`
			} `json:"salida"`
		} `json:"podarNotas"`
	}
	leerVectores(t, "notas.json", &v)
	if len(v.AplicarNotas) == 0 || len(v.PodarNotas) == 0 {
		t.Fatal("notas.json: alguna de las dos listas está vacía")
	}

	for i, caso := range v.AplicarNotas {
		notas := notasDePares(t, caso.Notas)
		if cambiadas := AplicarNotas(caso.Pistas, notas, caso.Desde); cambiadas != caso.Salida.Cambiadas {
			t.Errorf("aplicarNotas[%d]: cambiadas = %d, se esperaban %d",
				i, cambiadas, caso.Salida.Cambiadas)
		}
		if !reflect.DeepEqual(caso.Pistas, caso.Salida.Pistas) {
			t.Errorf("aplicarNotas[%d]: pistas = %+v, se esperaban %+v",
				i, caso.Pistas, caso.Salida.Pistas)
		}
	}
	for i, caso := range v.PodarNotas {
		notas := notasDePares(t, caso.Notas)
		if borradas := PodarNotas(notas, caso.AntesDe); borradas != caso.Salida.Borradas {
			t.Errorf("podarNotas[%d]: borradas = %d, se esperaban %d",
				i, borradas, caso.Salida.Borradas)
		}
		esperadas := notasDePares(t, caso.Salida.Notas)
		if !reflect.DeepEqual(notas, esperadas) {
			t.Errorf("podarNotas[%d]: notas = %+v, se esperaban %+v", i, notas, esperadas)
		}
	}
}

// sinCaratulaDelArtista adapta la salida de slimAlbum al único cambio buscado
// respecto al Node: la imagen del artista ya no pasa por carátula del disco
// (CaratulaPropia, 23-10).
func sinCaratulaDelArtista(t *testing.T, salida json.RawMessage) json.RawMessage {
	t.Helper()
	var album map[string]any
	if err := json.Unmarshal(salida, &album); err != nil {
		t.Fatalf("slimAlbum: la salida no se descodifica: %v", err)
	}
	thumb, _ := album["th"].(string)
	clave, _ := album["ak"].(float64)
	album["th"] = CaratulaPropia(thumb, int64(clave))
	datos, err := json.Marshal(album)
	if err != nil {
		t.Fatalf("slimAlbum: no se pudo recodificar la salida: %v", err)
	}
	return datos
}
