package edicion

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
)

// TestDeshacerRestauraValoresRepetidos: la inversa guarda las crudas y el
// deshacer devuelve los dos ARTIST, no solo el primero interpretado.
func TestDeshacerRestauraValoresRepetidos(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	fichero := filepath.Join(carpeta, "CD1", "01.flac")

	fe, err := flac.Leer(fichero)
	if err != nil {
		t.Fatalf("flac.Leer: %v", err)
	}
	fe.Comentarios.Campos = append(fe.Comentarios.Campos, flac.Campo{Clave: "ARTIST", Valor: "Segundo"})
	if err := flac.Escribir(fichero, fe); err != nil {
		t.Fatalf("flac.Escribir: %v", err)
	}

	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"pistas": []any{map[string]any{"clave": clavePista1, "artista": "Nuevo"}},
	})
	ent.terminada(res, http.StatusAccepted)

	asiento := ent.ultimoAsiento()
	if len(asiento.Inversa) != 1 {
		t.Fatalf("inversa %+v", asiento.Inversa)
	}
	var cuerpo cuerpoEditar
	if err := json.Unmarshal(asiento.Inversa[0].Cuerpo, &cuerpo); err != nil {
		t.Fatalf("cuerpo de la inversa: %v", err)
	}
	crudas, ok := cuerpo.Crudas[clavePista1]
	if !ok {
		t.Fatalf("la inversa no trae crudas: %s", asiento.Inversa[0].Cuerpo)
	}
	if got := crudas.Valores["ARTIST"]; !reflect.DeepEqual(got, []string{"Artista", "Segundo"}) {
		t.Errorf("ARTIST en la inversa = %v", got)
	}

	res = ent.pedir(peticion{metodo: "POST", ruta: "/api/edicion/operaciones/" + asiento.ID + "/deshacer"})
	ent.terminada(res, http.StatusAccepted)

	fe, err = flac.Leer(fichero)
	if err != nil {
		t.Fatalf("flac.Leer final: %v", err)
	}
	if got := fe.Comentarios.Valores("ARTIST"); !reflect.DeepEqual(got, []string{"Artista", "Segundo"}) {
		t.Errorf("ARTIST tras deshacer = %v", got)
	}
}

// Criterio 8: un paso viejo del registro, sin crudas, deshace por Escribir y
// deja el valor interpretado (uno solo).
func TestDeshacerPasoViejoSinCrudasUsaEscribir(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	fichero := filepath.Join(carpeta, "CD1", "01.flac")

	fe, err := flac.Leer(fichero)
	if err != nil {
		t.Fatalf("flac.Leer: %v", err)
	}
	fe.Comentarios.Campos = append(fe.Comentarios.Campos, flac.Campo{Clave: "ARTIST", Valor: "Segundo"})
	if err := flac.Escribir(fichero, fe); err != nil {
		t.Fatalf("flac.Escribir: %v", err)
	}

	viejo := "Artista"
	cuerpo := cuerpoEditar{Pistas: []cambioPista{{Clave: clavePista1, Artista: &viejo}}}
	asiento := Asiento{
		ID: "aaaaaaaaaaaa", H: time.Now().Unix(), Tipo: tipoEditar, Usuario: "ana",
		Inversa: []Paso{{Tipo: pasoEditar, Clave: claveDisco, Cuerpo: aCrudo(cuerpo)}},
		Estado:  estadoListo,
	}
	linea, err := json.Marshal(asiento)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	registro := filepath.Join(ent.datos, carpetaEdicion, ficheroRegistro)
	if err := os.WriteFile(registro, append(linea, '\n'), 0o644); err != nil {
		t.Fatalf("no se pudo escribir el registro: %v", err)
	}
	ent.montar()

	res := ent.pedir(peticion{metodo: "POST", ruta: "/api/edicion/operaciones/aaaaaaaaaaaa/deshacer"})
	ent.terminada(res, http.StatusAccepted)

	fe, err = flac.Leer(fichero)
	if err != nil {
		t.Fatalf("flac.Leer final: %v", err)
	}
	if got := fe.Comentarios.Valores("ARTIST"); !reflect.DeepEqual(got, []string{"Artista"}) {
		t.Errorf("ARTIST tras el paso viejo = %v, se esperaba un único valor interpretado", got)
	}
}

// Criterio 9: si LeerCrudas falla, la edición devuelve el error literal y no
// ha tocado ningún fichero.
func TestLeerCrudasQueFallaNoTocaElFichero(t *testing.T) {
	silenciarRegistro(t)
	dir := t.TempDir()
	bueno := filepath.Join(dir, "01.flac")
	if err := os.WriteFile(bueno, flacMinimo(), 0o644); err != nil {
		t.Fatalf("no se pudo crear %s: %v", bueno, err)
	}
	antes, err := os.ReadFile(bueno)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", bueno, err)
	}
	malo := filepath.Join(dir, "02.flac")
	titulo := "Nuevo"
	err = escribirEtiquetas([]escritura{
		{pista: pistaLeida{Pista: plexed.Pista{Fichero: bueno}}, cambios: cambioPista{Titulo: &titulo}},
		{pista: pistaLeida{Pista: plexed.Pista{Fichero: malo}}, cambios: cambioPista{Titulo: &titulo}},
	})

	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("error %v, se esperaba un fallo", err)
	}
	quiere := "No se pudo leer «02.flac» antes de editarla: "
	if !strings.HasPrefix(f.Mensaje, quiere) || !strings.HasSuffix(f.Mensaje, ". No se ha cambiado nada") {
		t.Errorf("mensaje %q", f.Mensaje)
	}
	despues, err := os.ReadFile(bueno)
	if err != nil {
		t.Fatalf("no se pudo releer %s: %v", bueno, err)
	}
	if !bytes.Equal(antes, despues) {
		t.Error("el fichero bueno cambió aunque la edición falló")
	}
}

// Si deshacer falla a medias, el fichero ya devuelto vuelve al estado que tenía
// antes de deshacer, no al destino de las crudas.
func TestDeshacerQueFallaADesmediasDevuelveElEstadoPrevio(t *testing.T) {
	silenciarRegistro(t)
	dir := t.TempDir()
	flacRuta := filepath.Join(dir, "01.flac")
	if err := os.WriteFile(flacRuta, flacMinimo(), 0o644); err != nil {
		t.Fatalf("no se pudo crear %s: %v", flacRuta, err)
	}
	actual := "Actual"
	if err := etiquetas.Escribir(flacRuta, etiquetas.Cambios{Artista: &actual}); err != nil {
		t.Fatalf("no se pudieron escribir las etiquetas: %v", err)
	}
	mp3Ruta := filepath.Join(dir, "02.mp3")
	if err := os.WriteFile(mp3Ruta, mp3Minimo(), 0o644); err != nil {
		t.Fatalf("no se pudo crear %s: %v", mp3Ruta, err)
	}

	destino := etiquetas.Crudas{Formato: "flac", Valores: map[string][]string{"ARTIST": {"Viejo"}}}
	// Un id de marco de tres letras hace fallar la segunda escritura.
	rotas := etiquetas.Crudas{Formato: "id3", Valores: map[string][]string{"MAL": {"x"}}}
	nuevo := "Nuevo"
	err := escribirEtiquetas([]escritura{
		{pista: pistaLeida{Pista: plexed.Pista{Fichero: flacRuta}}, cambios: cambioPista{Artista: &nuevo}, crudas: &destino, restaurar: true},
		{pista: pistaLeida{Pista: plexed.Pista{Fichero: mp3Ruta}}, cambios: cambioPista{Artista: &nuevo}, crudas: &rotas, restaurar: true},
	})
	if err == nil {
		t.Fatal("escribirEtiquetas debía fallar en la segunda escritura")
	}
	et, err := etiquetas.Leer(flacRuta)
	if err != nil {
		t.Fatalf("no se pudieron leer las etiquetas: %v", err)
	}
	if et.Artista != actual {
		t.Errorf("ARTIST = %q, se esperaba el estado previo %q", et.Artista, actual)
	}
}

// Si falla el renombrado después de restaurar, el fichero vuelve al estado que
// tenía antes de deshacer.
func TestDevolverEtiquetasTrasFalloDeRenombradoUsaElEstadoPrevio(t *testing.T) {
	silenciarRegistro(t)
	ruta := filepath.Join(t.TempDir(), "01.flac")
	if err := os.WriteFile(ruta, flacMinimo(), 0o644); err != nil {
		t.Fatalf("no se pudo crear %s: %v", ruta, err)
	}
	actual := "Actual"
	if err := etiquetas.Escribir(ruta, etiquetas.Cambios{Artista: &actual}); err != nil {
		t.Fatalf("no se pudieron escribir las etiquetas: %v", err)
	}

	destino := etiquetas.Crudas{Formato: "flac", Valores: map[string][]string{"ARTIST": {"Viejo"}}}
	nuevo := "Nuevo"
	escrituras := []escritura{{
		pista: pistaLeida{Pista: plexed.Pista{Fichero: ruta}}, cambios: cambioPista{Artista: &nuevo},
		crudas: &destino, restaurar: true,
	}}
	if err := escribirEtiquetas(escrituras); err != nil {
		t.Fatalf("escribirEtiquetas: %v", err)
	}
	if sinDevolver := devolverEtiquetas(escrituras); len(sinDevolver) != 0 {
		t.Fatalf("no se pudieron devolver: %v", sinDevolver)
	}
	et, err := etiquetas.Leer(ruta)
	if err != nil {
		t.Fatalf("no se pudieron leer las etiquetas: %v", err)
	}
	if et.Artista != actual {
		t.Errorf("ARTIST = %q, se esperaba el estado previo %q", et.Artista, actual)
	}
}

// La inversa de una edición normal lleva las crudas de cada pista escrita.
func TestInversaEditarLlevaLasCrudas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	res := ent.json("PUT", "/api/edicion/disco/100", map[string]any{
		"pistas": []any{map[string]any{"clave": clavePista2, "titulo": "Segunda"}},
	})
	ent.terminada(res, http.StatusAccepted)
	asiento := ent.ultimoAsiento()
	var cuerpo cuerpoEditar
	if err := json.Unmarshal(asiento.Inversa[0].Cuerpo, &cuerpo); err != nil {
		t.Fatalf("cuerpo de la inversa: %v", err)
	}
	crudas, ok := cuerpo.Crudas[clavePista2]
	if !ok {
		t.Fatalf("no hay crudas para la pista %d: %s", clavePista2, asiento.Inversa[0].Cuerpo)
	}
	if crudas.Formato != "flac" || crudas.Valores["TITLE"] == nil || crudas.Valores["TITLE"][0] != "Dos" {
		t.Errorf("crudas de la pista = %+v", crudas)
	}
	if _, ok := cuerpo.Crudas[clavePista1]; ok {
		t.Errorf("no se editó la pista %d y no debía llevar crudas", clavePista1)
	}
}
