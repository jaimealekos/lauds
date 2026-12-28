// Pruebas de Fotografiar y Reasignar con el Plex falso en memoria.
package identidad

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/apuntes"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// indiceFalso implementa Indice con pistas preparadas.
type indiceFalso struct {
	pistas []modelo.Pista
	err    error
}

func (f *indiceFalso) PistasDe(context.Context, plex.Servidor, indice.Seccion) ([]modelo.Pista, error) {
	return f.pistas, f.err
}

// escuchasFalsas implementa Escuchas y apunta la llamada.
type escuchasFalsas struct {
	llamadas int
	rs       []almacen.Reasignacion
	err      error
}

func (e *escuchasFalsas) Reasignar(rs []almacen.Reasignacion) (int, error) {
	e.llamadas++
	e.rs = append([]almacen.Reasignacion(nil), rs...)
	return len(rs), e.err
}

// nuevaIdentidad arma la Identidad con un reloj fijo.
func nuevaIdentidad(p *plexFalso, ind Indice, esc Escuchas) *Identidad {
	return &Identidad{
		Plex:     p.nuevo(),
		Indice:   ind,
		Escuchas: esc,
		ahora:    func() time.Time { return time.Unix(1000, 0) },
	}
}

// seccionDePrueba es la sección de las pruebas.
func seccionDePrueba() indice.Seccion {
	return indice.Seccion{ID: 1, Titulo: "Música", Ubicaciones: []string{"/m"}}
}

// pistasDeIndice arma las pistas del índice para un disco.
func pistaDeIndice(clave, disco int64, fichero string) modelo.Pista {
	return modelo.Pista{Clave: clave, ClaveAlbum: disco, Fichero: fichero}
}

// TestFotografiar cubre el criterio 2.
func TestFotografiar(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponColeccion(coleccionFalsa{clave: 500, titulo: "Rock"})
	p.ponDisco(discoFalso{clave: 10, titulo: "Álbum", estrellas: 6,
		resumen:     "mío\n\n--- lauds ---\n\nTexto Plex",
		colecciones: map[int64]bool{500: true}})
	p.ponPista(pistaFalsa{clave: 101, disco: 10, fichero: "/m/R/A/01.flac", estrellas: 8, resumen: "apunte pista", guid: "g101"})
	p.ponPista(pistaFalsa{clave: 102, disco: 10, fichero: "/m/R/A/02.flac", guid: "g102"})
	p.ponPista(pistaFalsa{clave: 103, disco: 10, fichero: "/m/R/A/03.flac", guid: "g103"})
	p.ponLista(listaFalsa{clave: 700, items: []elemLista{
		{1, 999}, {2, 101}, {3, 998}, {4, 102}, {5, 103},
	}})
	p.ponLista(listaFalsa{clave: 701, smart: true, items: []elemLista{{1, 101}}})

	ind := &indiceFalso{pistas: []modelo.Pista{
		pistaDeIndice(101, 10, "/m/R/A/01.flac"),
		pistaDeIndice(102, 10, "/m/R/A/02.flac"),
		pistaDeIndice(103, 10, "/m/R/A/03.flac"),
	}}
	i := nuevaIdentidad(p, ind, nil)

	foto, err := i.Fotografiar(context.Background(), p.servidor, seccionDePrueba(), []string{"/m/R/A"})
	if err != nil {
		t.Fatalf("Fotografiar devolvió error: %v", err)
	}
	if foto.Seccion != 1 || len(foto.Carpetas) != 1 {
		t.Errorf("cabecera inesperada: %+v", foto)
	}
	if len(foto.Pistas) != 3 {
		t.Fatalf("pistas = %d, se esperaban 3", len(foto.Pistas))
	}
	porClave := map[int64]FotoPista{}
	for _, fp := range foto.Pistas {
		porClave[fp.Clave] = fp
	}
	if fp := porClave[101]; fp.Estrellas != 8 || fp.Resumen != "apunte pista" || fp.Guid != "g101" || fp.ClaveDisco != 10 {
		t.Errorf("pista 101 inesperada: %+v", fp)
	}
	if len(foto.Discos) != 1 {
		t.Fatalf("discos = %d, se esperaba 1", len(foto.Discos))
	}
	d := foto.Discos[0]
	if d.Clave != 10 || d.Titulo != "Álbum" || d.Estrellas != 6 || d.Apunte != "mío" {
		t.Errorf("disco inesperado: %+v", d)
	}
	if len(d.Colecciones) != 1 || d.Colecciones[0] != 500 {
		t.Errorf("colecciones = %v, se esperaba [500]", d.Colecciones)
	}
	if len(foto.Listas) != 1 {
		t.Fatalf("listas = %d, se esperaba 1 (la inteligente se ignora)", len(foto.Listas))
	}
	if foto.Listas[0].Clave != 700 || len(foto.Listas[0].Elementos) != 5 {
		t.Errorf("playlist inesperada: %+v", foto.Listas[0])
	}
}

// TestFotografiarSinPistas cubre las carpetas sin música: foto vacía sin error.
func TestFotografiarSinPistas(t *testing.T) {
	p := nuevoPlexFalso(t)
	ind := &indiceFalso{pistas: []modelo.Pista{pistaDeIndice(101, 10, "/otra/01.flac")}}
	i := nuevaIdentidad(p, ind, nil)

	foto, err := i.Fotografiar(context.Background(), p.servidor, seccionDePrueba(), []string{"/m/R/A"})
	if err != nil {
		t.Fatalf("Fotografiar devolvió error: %v", err)
	}
	if len(foto.Pistas) != 0 || len(foto.Discos) != 0 || len(foto.Listas) != 0 {
		t.Errorf("se esperaba foto vacía: %+v", foto)
	}
}

// TestReasignarSinCambios cubre el criterio 3: Plex conservó las claves.
func TestReasignarSinCambios(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 10, titulo: "A", estrellas: 6})
	p.ponPista(pistaFalsa{clave: 101, disco: 10, fichero: "/m/R/B/01.flac", estrellas: 8, resumen: "x", guid: "g1"})
	esc := &escuchasFalsas{}
	i := nuevaIdentidad(p, nil, esc)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Estrellas: 8, Resumen: "x", Guid: "g1"}},
		Discos: []FotoDisco{{Clave: 10, Estrellas: 6, Apunte: "mío", Colecciones: []int64{500}}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if informe.Reasignadas != 0 {
		t.Errorf("Reasignadas = %d, se esperaba 0", informe.Reasignadas)
	}
	if len(p.listaDeEscrituras()) != 0 {
		t.Errorf("hubo escrituras en Plex: %v", p.listaDeEscrituras())
	}
	if esc.llamadas != 0 {
		t.Errorf("se llamó a Escuchas %d veces, se esperaba 0", esc.llamadas)
	}
}

// TestReasignarClavesNuevas cubre los criterios 4, 5 y 8.
func TestReasignarClavesNuevas(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponColeccion(coleccionFalsa{clave: 500, titulo: "Rock"})
	p.ponDisco(discoFalso{clave: 20, titulo: "A", resumen: "Texto Plex nuevo", addedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac", guid: "g201"})
	p.ponPista(pistaFalsa{clave: 202, disco: 20, fichero: "/m/R/B/02.flac", estrellas: 4, guid: "g202"})
	p.ponLista(listaFalsa{clave: 700, items: []elemLista{
		{1, 999}, {2, 101}, {3, 998}, {4, 102}, {5, 997},
	}})
	esc := &escuchasFalsas{}
	i := nuevaIdentidad(p, nil, esc)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{
			{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Estrellas: 8, Resumen: "r101", Guid: "g101"},
			{Clave: 102, ClaveDisco: 10, Fichero: "/m/R/A/02.flac", Estrellas: 8, Guid: "g102"},
		},
		Discos: []FotoDisco{{Clave: 10, Titulo: "A", Estrellas: 6, Apunte: "mío", Colecciones: []int64{500}}},
		Listas: []FotoLista{{Clave: 700, Elementos: []ElementoLista{
			{ClavePista: 999, IDElemento: 1},
			{ClavePista: 101, IDElemento: 2},
			{ClavePista: 998, IDElemento: 3},
			{ClavePista: 102, IDElemento: 4},
			{ClavePista: 997, IDElemento: 5},
		}}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if informe.Reasignadas != 2 {
		t.Errorf("Reasignadas = %d, se esperaban 2", informe.Reasignadas)
	}

	// Criterio 4: estrellas y summary de pista.
	if pi, _ := p.estadoPista(201); pi.estrellas != 8 || pi.resumen != "r101" {
		t.Errorf("pista 201 inesperada: %+v", pi)
	}
	// Criterio 5: la pista nueva ya tenía 4 estrellas.
	if pi, _ := p.estadoPista(202); pi.estrellas != 4 {
		t.Errorf("pista 202: estrellas = %v, se esperaban 4 sin tocar", pi.estrellas)
	}
	// Disco nuevo: estrellas y apunte juntado con el texto nuevo.
	d, _ := p.estadoDisco(20)
	if d.estrellas != 6 {
		t.Errorf("disco 20: estrellas = %v, se esperaban 6", d.estrellas)
	}
	apunte, texto := apuntes.Separar(d.resumen)
	if apunte != "mío" || texto != "Texto Plex nuevo" {
		t.Errorf("summary del disco 20 = %q", d.resumen)
	}
	// Criterio 4: disco nuevo en la colección.
	if !d.colecciones[500] {
		t.Errorf("el disco 20 no quedó en la colección 500: %+v", d.colecciones)
	}
	// Criterio 4: la playlist queda igual, con las claves nuevas.
	items := p.itemsDeLista(700)
	esperados := []elemLista{{1, 999}, {1001, 201}, {3, 998}, {1002, 202}, {5, 997}}
	if len(items) != len(esperados) {
		t.Fatalf("playlist = %+v, se esperaba %+v", items, esperados)
	}
	for idx := range esperados {
		if items[idx].id != esperados[idx].id || items[idx].pista != esperados[idx].pista {
			t.Fatalf("playlist = %+v, se esperaba %+v", items, esperados)
		}
	}

	// Criterio 8: Escuchas recibió una reasignación por pista cambiada.
	if esc.llamadas != 1 || len(esc.rs) != 2 {
		t.Fatalf("Escuchas: llamadas=%d rs=%+v", esc.llamadas, esc.rs)
	}
	porViejo := map[int64]almacen.Reasignacion{}
	for _, r := range esc.rs {
		porViejo[r.ItemViejo] = r
	}
	if r := porViejo[101]; r.ItemNuevo != 201 || r.GUIDViejo != "g101" || r.GUIDNuevo != "g201" {
		t.Errorf("reasignación de 101 inesperada: %+v", r)
	}
	if r := porViejo[102]; r.ItemNuevo != 202 {
		t.Errorf("reasignación de 102 inesperada: %+v", r)
	}
	// ClavesNuevas: pistas y disco.
	if informe.ClavesNuevas[101] != 201 || informe.ClavesNuevas[102] != 202 || informe.ClavesNuevas[10] != 20 {
		t.Errorf("ClavesNuevas inesperadas: %+v", informe.ClavesNuevas)
	}
}

// TestReasignarSinCasar cubre el criterio 6.
func TestReasignarSinCasar(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 20, titulo: "A", addedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac"})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{
			{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Estrellas: 8, Guid: "g101"},
			{Clave: 102, ClaveDisco: 10, Fichero: "/m/R/A/02.flac", Guid: "g102"},
		},
		Discos: []FotoDisco{{Clave: 10}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if len(informe.SinCasar) != 1 || informe.SinCasar[0] != "/m/R/B/02.flac" {
		t.Errorf("SinCasar = %v, se esperaba [/m/R/B/02.flac]", informe.SinCasar)
	}
	if informe.Reasignadas != 1 {
		t.Errorf("Reasignadas = %d, se esperaba 1", informe.Reasignadas)
	}
}

// TestReasignarCasaPorUpdatedAt: Plex recrea el disco conservando el addedAt
// original (viejo) y con un updatedAt nuevo; el casado tiene que encontrarlo
// igual (tarea 48, causa 1).
func TestReasignarCasaPorUpdatedAt(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 20, titulo: "A", addedAt: 10, updatedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac", guid: "g201"})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Guid: "g101"}},
		Discos: []FotoDisco{{Clave: 10}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if informe.Reasignadas != 1 {
		t.Fatalf("Reasignadas = %d, se esperaba 1", informe.Reasignadas)
	}
	if informe.ClavesNuevas[101] != 201 || informe.ClavesNuevas[10] != 20 {
		t.Errorf("ClavesNuevas inesperadas: %+v", informe.ClavesNuevas)
	}
}

// TestReasignarCasaPorCarpeta: ni addedAt ni updatedAt recientes; el disco se
// encuentra por la carpeta nueva que dice el mapa (último recurso, tarea 48).
func TestReasignarCasaPorCarpeta(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 20, titulo: "Oceánica EP", addedAt: 10, updatedAt: 10})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/Oceánica EP/01.flac"})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/Vieja/01.flac"}},
		Discos: []FotoDisco{{Clave: 10}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto,
		map[string]string{"/m/R/Vieja": "/m/R/Oceánica EP"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if informe.Reasignadas != 1 || informe.ClavesNuevas[101] != 201 || informe.ClavesNuevas[10] != 20 {
		t.Errorf("casado por carpeta inesperado: %+v (sin casar %v)", informe.ClavesNuevas, informe.SinCasar)
	}
}

// TestReasignarFalloAlMover cubre el criterio 7: un 500 al mover no corta el
// resto.
func TestReasignarFalloAlMover(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.falloMove = 500
	p.ponColeccion(coleccionFalsa{clave: 500, titulo: "Rock"})
	p.ponDisco(discoFalso{clave: 20, titulo: "A", addedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac"})
	p.ponLista(listaFalsa{clave: 700, items: []elemLista{{1, 101}}})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Estrellas: 8, Guid: "g101"}},
		Discos: []FotoDisco{{Clave: 10, Estrellas: 6, Apunte: "mío", Colecciones: []int64{500}}},
		Listas: []FotoLista{{Clave: 700, Elementos: []ElementoLista{{ClavePista: 101, IDElemento: 1}}}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if len(informe.Avisos) == 0 {
		t.Error("se esperaba algún aviso por el 500 al mover")
	}
	if pi, _ := p.estadoPista(201); pi.estrellas != 8 {
		t.Errorf("pista 201: estrellas = %v, se esperaban 8", pi.estrellas)
	}
	d, _ := p.estadoDisco(20)
	if !d.colecciones[500] {
		t.Errorf("el disco 20 no quedó en la colección pese al fallo de la playlist: %+v", d.colecciones)
	}
}

// TestReasignarEscuchasNil cubre el criterio 8 con Escuchas nil.
func TestReasignarEscuchasNil(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 20, titulo: "A", addedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac"})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Guid: "g101"}},
		Discos: []FotoDisco{{Clave: 10}},
	}
	if _, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"}); err != nil {
		t.Fatalf("con Escuchas nil, Reasignar devolvió error: %v", err)
	}
}

// TestFotografiarFalloPlaylists cubre el criterio 9.
func TestFotografiarFalloPlaylists(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.falloPlaylists = 500
	p.ponDisco(discoFalso{clave: 10, titulo: "A"})
	p.ponPista(pistaFalsa{clave: 101, disco: 10, fichero: "/m/R/A/01.flac"})
	ind := &indiceFalso{pistas: []modelo.Pista{pistaDeIndice(101, 10, "/m/R/A/01.flac")}}
	i := nuevaIdentidad(p, ind, nil)

	_, err := i.Fotografiar(context.Background(), p.servidor, seccionDePrueba(), []string{"/m/R/A"})
	if err == nil {
		t.Fatal("se esperaba error de Fotografiar")
	}
	mensaje := "No se pudo guardar la identidad de las pistas antes de mover: Plex 500 en /playlists"
	if err.Error() != mensaje {
		t.Errorf("error = %q, se esperaba %q", err.Error(), mensaje)
	}
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 500 {
		t.Errorf("el error debía llevar el estado 500 de Plex: %v", err)
	}
}

// TestReasignarNoPisaEstrellasDelDisco: el disco nuevo ya tenía estrellas y se
// respetan; el apunte sí se restituye.
func TestReasignarNoPisaEstrellasDelDisco(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 20, titulo: "A", estrellas: 3, addedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac"})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Guid: "g101"}},
		Discos: []FotoDisco{{Clave: 10, Estrellas: 6, Apunte: "mío"}},
	}
	if _, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"}); err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	d, _ := p.estadoDisco(20)
	if d.estrellas != 3 {
		t.Errorf("disco 20: estrellas = %v, se esperaban 3 sin tocar", d.estrellas)
	}
	if apunte, _ := apuntes.Separar(d.resumen); apunte != "mío" {
		t.Errorf("summary del disco 20 = %q, se esperaba el apunte", d.resumen)
	}
}

// TestReasignarElementoViejoYaBorrado: si Plex ya quitó el elemento viejo de la
// playlist, el 404 al borrarlo no es un aviso.
func TestReasignarElementoViejoYaBorrado(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.ponDisco(discoFalso{clave: 20, titulo: "A", addedAt: 995})
	p.ponPista(pistaFalsa{clave: 201, disco: 20, fichero: "/m/R/B/01.flac"})
	p.ponLista(listaFalsa{clave: 700, items: []elemLista{{1, 999}}})
	i := nuevaIdentidad(p, nil, nil)

	foto := Foto{
		Seccion: 1, Hora: 1000,
		Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/R/A/01.flac", Guid: "g101"}},
		Discos: []FotoDisco{{Clave: 10}},
		Listas: []FotoLista{{Clave: 700, Elementos: []ElementoLista{{ClavePista: 101, IDElemento: 2}}}},
	}
	informe, err := i.Reasignar(context.Background(), p.servidor, foto, map[string]string{"/m/R/A": "/m/R/B"})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if len(informe.Avisos) != 0 {
		t.Errorf("no se esperaban avisos: %v", informe.Avisos)
	}
	if items := p.itemsDeLista(700); len(items) != 2 || items[0].pista != 201 {
		t.Errorf("playlist = %+v, se esperaba la pista 201 primera", items)
	}
}

// TestReasignarSenalaFallo: todo paso que no se hizo se señala, y quien reintenta
// distingue Plex caído de un rechazo. Nunca hay error: las ediciones siguen con su
// aviso.
func TestReasignarSenalaFallo(t *testing.T) {
	casos := []struct {
		nombre                             string
		estadoRate, estadoSec, estadoHijos int
		caido                              bool
	}{
		{"valorar 503", 503, 200, 200, true},
		{"valorar 403", 403, 200, 200, false},
		{"valorar 401", 401, 200, 200, false},
		{"sin poder casar", 200, 503, 200, true},
		{"casar 403", 200, 403, 200, false},
		{"sin poder leer un disco", 200, 200, 503, true},
		{"leer un disco 401", 200, 200, 401, false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				switch {
				case q.URL.Path == "/:/rate":
					w.WriteHeader(caso.estadoRate)
				case strings.HasPrefix(q.URL.Path, "/library/sections/"):
					if caso.estadoSec != 200 {
						w.WriteHeader(caso.estadoSec)
						return
					}
					// La búsqueda por título (último recurso de casar) no encuentra nada.
					if q.URL.Query().Has("title") {
						fmt.Fprint(w, `{"MediaContainer":{"Metadata":[]}}`)
						return
					}
					fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"900"}]}}`)
				case q.URL.Path == "/library/metadata/900/children":
					if caso.estadoHijos != 200 {
						w.WriteHeader(caso.estadoHijos)
						return
					}
					fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"901","Media":[{"Part":[{"file":"/m/B/01.flac"}]}]}]}}`)
				default:
					w.WriteHeader(404)
				}
			}))
			defer s.Close()
			i := &Identidad{Plex: plexed.Nuevo(plex.Nuevo("prueba"))}
			foto := Foto{Seccion: 1, Hora: 1000, Pistas: []FotoPista{{Clave: 101, ClaveDisco: 10, Fichero: "/m/A/01.flac", Estrellas: 8}}}
			informe, err := i.Reasignar(context.Background(), plex.Servidor{BaseURI: s.URL, Token: "T"}, foto, map[string]string{"/m/A": "/m/B"})
			if err != nil {
				t.Fatalf("Reasignar solo corta con el contexto: %v", err)
			}
			if informe.Fallo == nil || plexNoResponde(informe.Fallo) != caso.caido || len(informe.Avisos) == 0 {
				t.Fatalf("Fallo=%v, se esperaba caído=%v; avisos=%v", informe.Fallo, caso.caido, informe.Avisos)
			}
		})
	}
}
