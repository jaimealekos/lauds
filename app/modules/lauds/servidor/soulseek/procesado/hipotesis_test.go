package procesado

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/musicbrainz"
)

func TestHipotesisDeRuta(t *testing.T) {
	casos := []struct {
		nombre string
		ruta   string
		quiero []Hipotesis
	}{
		{
			"artista y disco en niveles distintos",
			`@@user\Music\Artista\2001 - Disco\CD1`,
			[]Hipotesis{{"", "Disco"}, {"Artista", "Disco"}},
		},
		{
			"artista, año y disco en la misma carpeta",
			`@@user\Artista - 2001 - Disco`,
			[]Hipotesis{{"Artista", "Disco"}},
		},
		{
			"disco con el año entre paréntesis",
			`@@user\Music\Artista\Disco (2001)`,
			[]Hipotesis{{"", "Disco"}, {"Artista", "Disco"}},
		},
		{
			"género entre la raíz y el artista",
			`@@user\Music\Género\Artista\Disco`,
			[]Hipotesis{{"", "Disco"}, {"Artista", "Disco"}, {"Género", "Disco"}},
		},
		{
			"la carpeta de arriba repite el artista",
			`@@user\Pixies\Pixies - Doolittle`,
			[]Hipotesis{{"Pixies", "Doolittle"}},
		},
		{
			"subcarpeta de formato tras varios niveles",
			`@@user\Music\Various Artists\Kompakt - Total 7\CD2`,
			[]Hipotesis{{"Kompakt", "Total 7"}, {"Various Artists", "Total 7"}},
		},
		{
			"subcarpeta de escaneos",
			`@@user\Artista\2001 - Disco\Scans`,
			[]Hipotesis{{"", "Disco"}, {"Artista", "Disco"}},
		},
		{
			"solo una subcarpeta técnica",
			`@@user\CD1`,
			nil,
		},
	}
	for _, c := range casos {
		if got := HipotesisDeRuta(c.ruta); !reflect.DeepEqual(got, c.quiero) {
			t.Errorf("%s: HipotesisDeRuta(%q) = %+v, quiero %+v", c.nombre, c.ruta, got, c.quiero)
		}
	}
}

func TestAlbumDeRuta(t *testing.T) {
	casos := []struct{ ruta, quiero string }{
		{`@@user\Music\Artista\2001 - Disco\CD1`, "Disco"},
		{`@@user\Music\Artista\Disco (2001)`, "Disco"},
		{`@@user\Music\Artista\Doolittle [FLAC]`, "Doolittle"},
		{`@@user\CD1`, ""},
	}
	for _, c := range casos {
		if got := AlbumDeRuta(c.ruta); got != c.quiero {
			t.Errorf("AlbumDeRuta(%q) = %q, quiero %q", c.ruta, got, c.quiero)
		}
	}
}

func TestPortadaDeRutaCasaLaPrimeraHipotesis(t *testing.T) {
	c := &catalogoFalso{ediciones: []musicbrainz.EdicionMB{
		{MBID: "e1", RGMBID: "r1", Artista: "Artista", Titulo: "Disco"},
	}}
	o := Opciones{Catalogo: c}
	rgmbid, ok := PortadaDeRuta(context.Background(), o, `@@user\Music\Artista\2001 - Disco\CD1`, 0)
	if !ok || rgmbid != "r1" {
		t.Fatalf("PortadaDeRuta = %q, %v", rgmbid, ok)
	}
	if c.busquedas != 1 {
		t.Errorf("consultas = %d, se esperaba una sola", c.busquedas)
	}
}

func TestPortadaDeRutaLimitaLasConsultas(t *testing.T) {
	c := &catalogoFalso{}
	o := Opciones{Catalogo: c}
	if _, ok := PortadaDeRuta(context.Background(), o, `@@u\a\b\c\d\e\f\Disco`, 0); ok {
		t.Fatal("sin ediciones no puede casar")
	}
	if c.busquedas != MaxConsultaPortada {
		t.Errorf("consultas = %d, se esperaban %d", c.busquedas, MaxConsultaPortada)
	}
}

// catalogoPorArtista solo casa con el artista que tiene en acepta, y apunta
// cada consulta.
type catalogoPorArtista struct {
	mu       sync.Mutex
	acepta   map[string]string // artista en minúsculas → rgmbid
	llamadas []string
}

func (c *catalogoPorArtista) BuscarEdiciones(_ context.Context, artista, titulo string) ([]musicbrainz.EdicionMB, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.llamadas = append(c.llamadas, artista+"|"+titulo)
	rgmbid := c.acepta[strings.ToLower(artista)]
	if rgmbid == "" {
		return nil, nil
	}
	return []musicbrainz.EdicionMB{{MBID: "e1", RGMBID: rgmbid, Artista: artista, Titulo: titulo}}, nil
}

func (c *catalogoPorArtista) Edicion(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}

func (c *catalogoPorArtista) Disco(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}

func TestPortadaDeRutaElUsuarioEsElUltimoRecurso(t *testing.T) {
	c := &catalogoPorArtista{acepta: map[string]string{"ana": "r-ana"}}
	o := Opciones{Catalogo: c}
	rgmbid, ok := PortadaDeRuta(context.Background(), o, `@@ana\Music\Artista\CarpetaRara`, 0,
		Hipotesis{Artista: "ana", Disco: AlbumDeRuta(`@@ana\Music\Artista\CarpetaRara`)})
	if !ok || rgmbid != "r-ana" {
		t.Fatalf("PortadaDeRuta = %q, %v", rgmbid, ok)
	}
	if len(c.llamadas) < 2 {
		t.Fatalf("no se probaron las hipótesis de la ruta antes del usuario: %v", c.llamadas)
	}
	if c.llamadas[0] == "ana|CarpetaRara" {
		t.Errorf("el usuario no puede ser la primera hipótesis: %v", c.llamadas)
	}
	if ultima := c.llamadas[len(c.llamadas)-1]; ultima != "ana|CarpetaRara" {
		t.Errorf("el usuario debe ser la última hipótesis: %v", c.llamadas)
	}
}

func TestFirmaCarpetaCambiaConLosFicheros(t *testing.T) {
	dir := carpetaCon(t, "01.flac", "cover.jpg")
	primera, err := FirmaCarpeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if otra, _ := FirmaCarpeta(dir); otra != primera {
		t.Fatal("la firma de una carpeta sin tocar debe ser estable")
	}
	if err := os.WriteFile(filepath.Join(dir, "02.flac"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	conFichero, _ := FirmaCarpeta(dir)
	if conFichero == primera {
		t.Error("un fichero nuevo debe cambiar la firma")
	}
	if err := os.WriteFile(filepath.Join(dir, "01.flac"), []byte("audio más largo"), 0o644); err != nil {
		t.Fatal(err)
	}
	conTamano, _ := FirmaCarpeta(dir)
	if conTamano == conFichero {
		t.Error("el tamaño debe cambiar la firma")
	}
	fecha := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "cover.jpg"), fecha, fecha); err != nil {
		t.Fatal(err)
	}
	if conFecha, _ := FirmaCarpeta(dir); conFecha == conTamano {
		t.Error("la fecha de modificación debe cambiar la firma")
	}
	if _, err := FirmaCarpeta(filepath.Join(t.TempDir(), "nada")); err == nil {
		t.Error("una carpeta que no existe debe dar error")
	}
}
