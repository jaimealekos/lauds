package modelo

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRespuestaToleraFormas(t *testing.T) {
	entradas := []string{
		`[]`,
		`"x"`,
		`5`,
		`null`,
		`true`,
		`{"MediaContainer":[]}`,
		`{"MediaContainer":{"Metadata":{}}}`,
	}
	for _, entrada := range entradas {
		var r Respuesta
		if err := json.Unmarshal([]byte(entrada), &r); err != nil {
			t.Errorf("json.Unmarshal(%s) devolvió error: %v", entrada, err)
			continue
		}
		if r.MediaContainer.Metadata != nil {
			t.Errorf("%s: Metadata = %v, se esperaba nil", entrada, r.MediaContainer.Metadata)
		}
	}
}

func TestRespuestaAnidada(t *testing.T) {
	entrada := `{"MediaContainer":{"totalSize":"36000","Metadata":[null,5,{"ratingKey":"7","Media":[null,{"Part":["x",{"file":5,"size":"10"}]}],"Genre":[null,{"tag":null},{"tag":"Pop"}],"UltraBlurColors":[1]}]}}`
	var r Respuesta
	if err := json.Unmarshal([]byte(entrada), &r); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if obtenido := r.MediaContainer.TotalSize.Entero(); obtenido != 36000 {
		t.Errorf("TotalSize.Entero() = %d, se esperaba 36000", obtenido)
	}
	if len(r.MediaContainer.Metadata) != 3 {
		t.Fatalf("hay %d elementos de Metadata, se esperaban 3", len(r.MediaContainer.Metadata))
	}
	if !reflect.DeepEqual(r.MediaContainer.Metadata[0], Metadatos{}) {
		t.Errorf("Metadata[0] = %+v, se esperaba Metadatos{}", r.MediaContainer.Metadata[0])
	}
	if !reflect.DeepEqual(r.MediaContainer.Metadata[1], Metadatos{}) {
		t.Errorf("Metadata[1] = %+v, se esperaba Metadatos{}", r.MediaContainer.Metadata[1])
	}
	tercero := r.MediaContainer.Metadata[2]
	if obtenido := tercero.RatingKey.Entero(); obtenido != 7 {
		t.Errorf("RatingKey.Entero() = %d, se esperaba 7", obtenido)
	}
	if len(tercero.Media) != 2 || len(tercero.Media[1].Part) != 2 {
		t.Fatalf("Media/Part con longitudes inesperadas: %+v", tercero.Media)
	}
	if obtenido := tercero.Media[1].Part[1].File; obtenido != "" {
		t.Errorf("Part[1].File = %q, se esperaba \"\"", obtenido)
	}
	if obtenido := tercero.Media[1].Part[1].Size.Entero(); obtenido != 10 {
		t.Errorf("Part[1].Size.Entero() = %d, se esperaba 10", obtenido)
	}
	if obtenido := GenerosDe(tercero); !reflect.DeepEqual(obtenido, []string{"", "", "Pop"}) {
		t.Errorf("GenerosDe = %q, se esperaba [\"\" \"\" \"Pop\"]", obtenido)
	}
	if obtenido := ColoresDe(tercero); obtenido != "" {
		t.Errorf("ColoresDe = %q, se esperaba \"\"", obtenido)
	}
	for i := range r.MediaContainer.Metadata {
		md := r.MediaContainer.Metadata[i]
		_ = PistaDe(md, 2026)
		_ = AlbumDe(md)
		_ = PlaylistDe(md)
		_ = ColeccionDe(md)
	}
}

func TestRespuestaFormasEnMetadata(t *testing.T) {
	entrada := `{"MediaContainer":{"Metadata":[{"ratingKey":8,"Media":"y","Genre":{}}]}}`
	var r Respuesta
	if err := json.Unmarshal([]byte(entrada), &r); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if len(r.MediaContainer.Metadata) != 1 {
		t.Fatalf("hay %d elementos de Metadata, se esperaba 1", len(r.MediaContainer.Metadata))
	}
	md := r.MediaContainer.Metadata[0]
	if obtenido := md.RatingKey.Entero(); obtenido != 8 {
		t.Errorf("RatingKey.Entero() = %d, se esperaba 8", obtenido)
	}
	if md.Media != nil || md.Genre != nil {
		t.Errorf("Media = %v, Genre = %v; se esperaban nil", md.Media, md.Genre)
	}
	if generos := GenerosDe(md); generos == nil || len(generos) != 0 {
		t.Errorf("GenerosDe = %v, se esperaba vacía pero no nil", generos)
	}
}

// TestRespuestaType: el campo type del elemento de Plex se lee tal cual, junto
// al summary.
func TestRespuestaType(t *testing.T) {
	var r Respuesta
	entrada := `{"MediaContainer":{"Metadata":[{"type":"track","summary":"x"}]}}`
	if err := json.Unmarshal([]byte(entrada), &r); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if len(r.MediaContainer.Metadata) != 1 {
		t.Fatalf("hay %d elementos de Metadata, se esperaba 1", len(r.MediaContainer.Metadata))
	}
	md := r.MediaContainer.Metadata[0]
	if string(md.Type) != "track" {
		t.Errorf("Type = %q, se esperaba %q", md.Type, "track")
	}
	if string(md.Summary) != "x" {
		t.Errorf("Summary = %q, se esperaba %q", md.Summary, "x")
	}
}

func TestRespuestaMalFormada(t *testing.T) {
	var r Respuesta
	if err := r.UnmarshalJSON([]byte(`{mal`)); err == nil {
		t.Error("UnmarshalJSON({mal) = nil, se esperaba error")
	}
}

func TestRespuestaDirectorio(t *testing.T) {
	var r Respuesta
	entrada := `{"MediaContainer":{"Directory":[{"key":"3","title":"Música","Location":[{"path":"/m"},null]}]}}`
	if err := json.Unmarshal([]byte(entrada), &r); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if len(r.MediaContainer.Directory) != 1 {
		t.Fatalf("hay %d directorios, se esperaba 1", len(r.MediaContainer.Directory))
	}
	d := r.MediaContainer.Directory[0]
	if obtenido := d.Key.Entero(); obtenido != 3 {
		t.Errorf("Key.Entero() = %d, se esperaba 3", obtenido)
	}
	if string(d.Title) != "Música" {
		t.Errorf("Title = %q, se esperaba %q", d.Title, "Música")
	}
	if len(d.Location) != 2 {
		t.Fatalf("hay %d ubicaciones, se esperaban 2", len(d.Location))
	}
	if string(d.Location[0].Path) != "/m" || string(d.Location[1].Path) != "" {
		t.Errorf("Paths = %q y %q, se esperaban \"/m\" y \"\"", d.Location[0].Path, d.Location[1].Path)
	}
}

func TestRespuestaReutilizada(t *testing.T) {
	var r Respuesta
	primera := `{"MediaContainer":{"Directory":[{"key":"3","title":"Música","Location":[{"path":"/m"}]}]}}`
	if err := json.Unmarshal([]byte(primera), &r); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	segunda := `{"MediaContainer":{"size":5}}`
	if err := json.Unmarshal([]byte(segunda), &r); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if r.MediaContainer.Directory != nil {
		t.Errorf("Directory = %v, se esperaba nil", r.MediaContainer.Directory)
	}
	if obtenido := r.MediaContainer.Size.Entero(); obtenido != 5 {
		t.Errorf("Size.Entero() = %d, se esperaba 5", obtenido)
	}

	var dos Respuesta
	conDos := `{"MediaContainer":{"Metadata":[{"ratingKey":"1","Genre":[{"tag":"a"}]},{"ratingKey":"2"}]}}`
	if err := json.Unmarshal([]byte(conDos), &dos); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	sinUno := `{"MediaContainer":{"Metadata":[5,{"ratingKey":"3"}]}}`
	if err := json.Unmarshal([]byte(sinUno), &dos); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if len(dos.MediaContainer.Metadata) != 2 {
		t.Fatalf("hay %d elementos de Metadata, se esperaban 2", len(dos.MediaContainer.Metadata))
	}
	if dos.MediaContainer.Metadata[0].RatingKey.Presente() {
		t.Error("Metadata[0].RatingKey.Presente() = true, se esperaba false")
	}
	if dos.MediaContainer.Metadata[0].Genre != nil {
		t.Errorf("Metadata[0].Genre = %v, se esperaba nil", dos.MediaContainer.Metadata[0].Genre)
	}
	if obtenido := dos.MediaContainer.Metadata[1].RatingKey.Entero(); obtenido != 3 {
		t.Errorf("Metadata[1].RatingKey.Entero() = %d, se esperaba 3", obtenido)
	}

	var repetido Respuesta
	entrada := `{"MediaContainer":{"Metadata":[{"ratingKey":"1"}],"Metadata":null}}`
	if err := json.Unmarshal([]byte(entrada), &repetido); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if repetido.MediaContainer.Metadata != nil {
		t.Errorf("Metadata = %v, se esperaba nil", repetido.MediaContainer.Metadata)
	}
}
