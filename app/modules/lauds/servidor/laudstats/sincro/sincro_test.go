package sincro

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/plexsql"
	"lauds/modules/lauds/servidor/plexdb"
)

// Los datos de prueba son los de la base sintética de
// tests/test_starsmusic.py:34-125: guids duplicados, duración que solo está en
// las pistas y una vista huérfana (guid sin item).
const (
	instanteBase = int64(1700000000)
	dia          = int64(86400)
)

func pInt(v int64) *int64       { return &v }
func pFloat(v float64) *float64 { return &v }

// bdFalsa implementa FuenteBD con datos construidos a mano.
type bdFalsa struct {
	secciones    []almacen.Seccion
	cuentas      []almacen.Cuenta
	dispositivos []almacen.Dispositivo
	catalogo     plexsql.Catalogo
	vistas       []almacen.Escucha
	stats        []almacen.Stat
	etiquetas    []almacen.Etiqueta
	similares    []almacen.Similar
	ajustes      []almacen.Ajuste

	errSecciones error
	errCatalogo  error
	vistasFuera  bool
	statsFuera   bool

	// pasadas avisa de cada llamada a Secciones, para que las pruebas de Bucle
	// cuenten vueltas sin depender del reloj de la máquina.
	pasadas chan struct{}

	// Cuentas de llamadas, para las pruebas de Bucle: las lee la prueba
	// mientras el bucle corre en otra gorrutina.
	mu         sync.Mutex
	nSecciones int
	nCatalogo  int
	nVistas    int
}

// llamadas devuelve las veces que se han pedido secciones, catálogo y vistas.
func (b *bdFalsa) llamadas() (int, int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.nSecciones, b.nCatalogo, b.nVistas
}

func (b *bdFalsa) Secciones(context.Context) ([]almacen.Seccion, error) {
	b.mu.Lock()
	b.nSecciones++
	b.mu.Unlock()
	// Sin bloquear: si nadie recoge el aviso, el bucle sigue su marcha.
	if b.pasadas != nil {
		select {
		case b.pasadas <- struct{}{}:
		default:
		}
	}
	if b.errSecciones != nil {
		return nil, b.errSecciones
	}
	return b.secciones, nil
}

func (b *bdFalsa) Cuentas(context.Context) ([]almacen.Cuenta, error) {
	return b.cuentas, nil
}

func (b *bdFalsa) Dispositivos(context.Context) ([]almacen.Dispositivo, error) {
	return b.dispositivos, nil
}

func (b *bdFalsa) Catalogo(context.Context, []int64) (plexsql.Catalogo, error) {
	b.mu.Lock()
	b.nCatalogo++
	b.mu.Unlock()
	if b.errCatalogo != nil {
		return plexsql.Catalogo{}, b.errCatalogo
	}
	return b.catalogo, nil
}

func (b *bdFalsa) Vistas(_ context.Context, ids []int64, desde int64) ([]almacen.Escucha, error) {
	b.mu.Lock()
	b.nVistas++
	b.mu.Unlock()
	if b.vistasFuera {
		return make([]almacen.Escucha, 0), nil
	}
	salida := make([]almacen.Escucha, 0, len(b.vistas))
	for _, v := range b.vistas {
		if len(ids) > 0 && !slices.Contains(ids, v.Seccion) {
			continue
		}
		if v.EscuchadoEn < desde {
			continue
		}
		salida = append(salida, v)
	}
	return salida, nil
}

func (b *bdFalsa) Estadisticas(context.Context) ([]almacen.Stat, error) {
	if !b.statsFuera {
		return b.stats, nil
	}
	salida := make([]almacen.Stat, 0, len(b.stats))
	for _, st := range b.stats {
		if st.Lapso != 4 {
			salida = append(salida, st)
		}
	}
	return salida, nil
}

func (b *bdFalsa) Etiquetas(context.Context, []int64) ([]almacen.Etiqueta, error) {
	return b.etiquetas, nil
}

func (b *bdFalsa) Similares(context.Context, []int64) ([]almacen.Similar, error) {
	return b.similares, nil
}

func (b *bdFalsa) Ajustes(context.Context, []int64) ([]almacen.Ajuste, error) {
	return b.ajustes, nil
}

// apiFalsa implementa FuenteAPI. Sus vistas llevan ItemID (el ratingKey de
// Plex) y no llevan guid ni duración.
type apiFalsa struct {
	cuentas      []almacen.Cuenta
	dispositivos []almacen.Dispositivo
	vistas       []almacen.Escucha
}

func (a *apiFalsa) Vistas(_ context.Context, ids []int64, desde int64) ([]almacen.Escucha, error) {
	salida := make([]almacen.Escucha, 0, len(a.vistas))
	for _, v := range a.vistas {
		if len(ids) > 0 && !slices.Contains(ids, v.Seccion) {
			continue
		}
		if v.EscuchadoEn < desde {
			continue
		}
		salida = append(salida, v)
	}
	return salida, nil
}

func (a *apiFalsa) Cuentas(context.Context) ([]almacen.Cuenta, error) {
	return a.cuentas, nil
}

func (a *apiFalsa) Dispositivos(context.Context) ([]almacen.Dispositivo, error) {
	return a.dispositivos, nil
}

func catalogoSintetico() plexsql.Catalogo {
	return plexsql.Catalogo{
		Artistas: []almacen.Artista{
			{ItemID: 100, GUID: "ga", Seccion: 18, Nombre: "Astro"},
			{ItemID: 500, GUID: "gfan", Seccion: 18, Nombre: "Fantasma"},
			{ItemID: 600, GUID: "gva", Seccion: 18, Nombre: "Various Artists"},
			// El cajón de sastre de la biblioteca real: sin nombre, y del que
			// cuelgan álbumes de artistas que no tienen nada que ver.
			{ItemID: 96751, GUID: "local://cajon", Seccion: 18, Nombre: ""},
		},
		Albumes: []almacen.Album{
			{ItemID: 200, GUID: "gal", Seccion: 18, Titulo: "Nebulosa", ArtistaID: pInt(100), Anyo: pInt(1998)},
			{ItemID: 510, GUID: "gfanal", Seccion: 18, Titulo: "Disco fantasma", ArtistaID: pInt(500), Anyo: pInt(2001)},
			{ItemID: 610, GUID: "gvaal", Seccion: 18, Titulo: "Recopilatorio", ArtistaID: pInt(600), Anyo: pInt(2005)},
		},
		// plexsql ya entrega las pistas deduplicadas por guid (catalogo.go:16 y
		// 182-203): del g1 duplicado (items 300 y 350) llega solo el 300, con
		// los 180000 ms del item de menor id, no los 999999 del otro.
		Pistas: []almacen.Pista{
			{ItemID: 300, GUID: "g1", Seccion: 18, Titulo: "Cometa", AlbumID: pInt(200), Indice: pInt(1), DuracionMS: pInt(180000)},
			{ItemID: 301, GUID: "g2", Seccion: 18, Titulo: "Meteoro", AlbumID: pInt(200), Indice: pInt(2), DuracionMS: pInt(240000)},
			{ItemID: 302, GUID: "g3", Seccion: 18, Titulo: "Eclipse", AlbumID: pInt(200), Indice: pInt(3), DuracionMS: pInt(200000)},
			{ItemID: 511, GUID: "gf1", Seccion: 18, Titulo: "Tema fantasma", AlbumID: pInt(510), Indice: pInt(1), DuracionMS: pInt(150000)},
			{ItemID: 611, GUID: "gv1", Seccion: 18, Titulo: "Tema de recopilatorio", AlbumID: pInt(610), Indice: pInt(1), DuracionMS: pInt(160000)},
		},
	}
}

func vistasSinteticas() []almacen.Escucha {
	return []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "g1", Titulo: "Cometa", Album: "Nebulosa", Artista: "Astro", Indice: pInt(1), EscuchadoEn: instanteBase, Dispositivo: pInt(5)},
		{Cuenta: 1, Seccion: 18, GUID: "g2", Titulo: "Meteoro", Album: "Nebulosa", Artista: "Astro", Indice: pInt(2), EscuchadoEn: instanteBase + 300, Dispositivo: pInt(5)},
		{Cuenta: 1, Seccion: 18, GUID: "g3", Titulo: "Eclipse", Album: "Nebulosa", Artista: "Astro", Indice: pInt(3), EscuchadoEn: instanteBase + 600, Dispositivo: pInt(6)},
		{Cuenta: 1, Seccion: 18, GUID: "g1", Titulo: "Cometa", Album: "Nebulosa", Artista: "Astro", Indice: pInt(1), EscuchadoEn: instanteBase + dia, Dispositivo: pInt(5)},
		{Cuenta: 1, Seccion: 18, GUID: "g2", Titulo: "Meteoro", Album: "Nebulosa", Artista: "Astro", Indice: pInt(2), EscuchadoEn: instanteBase + 2*dia, Dispositivo: pInt(5)},
		// Huérfana: su guid no está en el catálogo y no debe perderse.
		{Cuenta: 1, Seccion: 18, GUID: "g_borrado", Titulo: "Sin item", Album: "Perdido", Artista: "Fantasma", Indice: pInt(1), EscuchadoEn: instanteBase + 2*dia + 100, Dispositivo: pInt(5)},
		// Vista de una peli: su sección no es musical, así que solo queda fuera
		// si se piden las vistas con los identificadores de las secciones.
		{Cuenta: 1, Seccion: 19, GUID: "gpeli", Titulo: "Peli", EscuchadoEn: instanteBase + 3*dia, Dispositivo: pInt(5)},
	}
}

func statsSinteticas() []almacen.Stat {
	return []almacen.Stat{
		{Cuenta: 1, Dispositivo: 5, Lapso: 3, En: instanteBase - instanteBase%dia, Tipo: 10, Conteo: pInt(3), DuracionS: pInt(700)},
		{Cuenta: 1, Dispositivo: 5, Lapso: 4, En: instanteBase - instanteBase%3600, Tipo: 10, Conteo: pInt(3), DuracionS: pInt(700)},
	}
}

func bdNueva() *bdFalsa {
	return &bdFalsa{
		secciones:    []almacen.Seccion{{ID: 18, Nombre: "MUSICA"}},
		cuentas:      []almacen.Cuenta{{ID: 1, Nombre: "duenyo"}, {ID: 7, Nombre: "invitado"}},
		dispositivos: []almacen.Dispositivo{{ID: 5, Identificador: "aa", Nombre: "PORTATIL", Plataforma: "Windows"}, {ID: 6, Identificador: "bb", Nombre: "PORTATIL", Plataforma: "windows"}},
		catalogo:     catalogoSintetico(),
		vistas:       vistasSinteticas(),
		stats:        statsSinteticas(),
		etiquetas:    []almacen.Etiqueta{{TipoItem: 8, ItemID: 100, Clase: "genero", Valor: "Jazz"}, {TipoItem: 10, ItemID: 300, Clase: "mood", Valor: "Hypnotic"}},
		similares:    []almacen.Similar{{ArtistaID: 100, Similar: "Otro Astro"}},
		ajustes:      []almacen.Ajuste{{Cuenta: 1, GUID: "g1", Tipo: 10, Rating: pFloat(10), VistoN: pInt(4), UltimoVisto: pInt(instanteBase + dia)}},
	}
}

func nuevoAlmacen(t *testing.T) *almacen.Almacen {
	t.Helper()
	a, err := almacen.Cargar(t.TempDir() + "/laudstats.json.gz")
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	return a
}

func nuevoSincro(a *almacen.Almacen, base FuenteBD) *Sincronizador {
	s := Nuevo(a, base)
	s.ahora = func() int64 { return instanteBase }
	return s
}

func buscarEscucha(d *almacen.Datos, guid string, escuchado int64) *almacen.Escucha {
	for i := range d.Escuchas {
		if d.Escuchas[i].GUID == guid && d.Escuchas[i].EscuchadoEn == escuchado {
			return &d.Escuchas[i]
		}
	}
	return nil
}

// TestNuevoValoresPorDefecto comprueba los valores inyectables del constructor.
func TestNuevoValoresPorDefecto(t *testing.T) {
	s := Nuevo(nuevoAlmacen(t), nil)
	if s.ahora == nil {
		t.Error("ahora quedó nil")
	}
	if s.cadaEscuchas != CadaEscuchas || s.cadaCatalogo != CadaCatalogo {
		t.Errorf("cadencias = (%v, %v), se esperaban (%v, %v)",
			s.cadaEscuchas, s.cadaCatalogo, CadaEscuchas, CadaCatalogo)
	}
	if s.almacen == nil {
		t.Error("almacen quedó nil")
	}
}

// Criterio 1: una pasada completa con la base trae las seis escuchas de música
// (la vista de peli queda fuera), cinco pistas, dos estadísticas y fuente base.
func TestSincronizarCompletoConBase(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())

	r, err := s.Sincronizar(context.Background(), true)
	if err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}
	if r.EscuchasNuevas != 6 || r.EscuchasTotal != 6 {
		t.Errorf("escuchas = (%d, %d), se esperaban (6, 6)", r.EscuchasNuevas, r.EscuchasTotal)
	}
	if r.PistasCatalogo != 5 {
		t.Errorf("PistasCatalogo = %d, se esperaban 5", r.PistasCatalogo)
	}
	if r.StatsFilas != 2 {
		t.Errorf("StatsFilas = %d, se esperaban 2", r.StatsFilas)
	}
	if !r.Catalogo {
		t.Error("Catalogo = false, se esperaba true")
	}
	if r.Fuente != "base" {
		t.Errorf("Fuente = %q, se esperaba \"base\"", r.Fuente)
	}

	d := a.Datos()
	if len(d.Escuchas) != 6 || len(d.Pistas) != 5 || len(d.Stats) != 2 {
		t.Errorf("almacén = %d escuchas, %d pistas, %d stats; se esperaban 6, 5, 2",
			len(d.Escuchas), len(d.Pistas), len(d.Stats))
	}
	if d.Meta["ultimo_sync"] != "1700000000" || d.Meta["ultimo_catalogo"] != "1700000000" {
		t.Errorf("meta = %v, se esperaba ultimo_sync y ultimo_catalogo 1700000000", d.Meta)
	}
}

// Criterio 2: la segunda pasada incremental no añade nada y, como nada cambió,
// no se publica (Datos() sigue siendo el mismo puntero). La tercera, completa,
// tampoco.
func TestIdempotencia(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())
	ctx := context.Background()

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}
	publicado := a.Datos()

	r2, err := s.Sincronizar(ctx, false)
	if err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}
	if r2.EscuchasNuevas != 0 {
		t.Errorf("segunda pasada: EscuchasNuevas = %d, se esperaban 0", r2.EscuchasNuevas)
	}
	if a.Datos() != publicado {
		t.Error("una pasada sin cambios publicó otro puntero")
	}

	r3, err := s.Sincronizar(ctx, true)
	if err != nil {
		t.Fatalf("tercera pasada: %v", err)
	}
	if r3.EscuchasNuevas != 0 {
		t.Errorf("tercera pasada: EscuchasNuevas = %d, se esperaban 0", r3.EscuchasNuevas)
	}
}

// Criterio 3: g1 se guardó con la duración del item de menor id (180000), no la
// del duplicado 350 (999999).
func TestDuplicadoGUID(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())
	if _, err := s.Sincronizar(context.Background(), true); err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}

	d := a.Datos()
	g1 := buscarEscucha(d, "g1", instanteBase)
	if g1 == nil {
		t.Fatal("no se guardó la escucha g1")
	}
	if g1.DuracionMS == nil || *g1.DuracionMS != 180000 {
		t.Errorf("g1.DuracionMS = %v, se esperaba 180000", g1.DuracionMS)
	}
	for _, p := range d.Pistas {
		if p.GUID == "g1" && (p.DuracionMS == nil || *p.DuracionMS != 180000) {
			t.Errorf("pista g1.DuracionMS = %v, se esperaba 180000", p.DuracionMS)
		}
	}
}

// Criterio 4: la huérfana g_borrado se conserva con su título y sin duración.
func TestHuerfanaSeConserva(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())
	if _, err := s.Sincronizar(context.Background(), true); err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}

	e := buscarEscucha(a.Datos(), "g_borrado", instanteBase+2*dia+100)
	if e == nil {
		t.Fatal("no se guardó la escucha huérfana")
	}
	if e.Titulo != "Sin item" {
		t.Errorf("Titulo = %q, se esperaba \"Sin item\"", e.Titulo)
	}
	if e.DuracionMS != nil {
		t.Errorf("DuracionMS = %v, se esperaba nil", e.DuracionMS)
	}
}

// Criterio 5: aunque Plex deje de devolver las vistas y la estadística horaria,
// una pasada completa no borra nada: el espejo es acumulativo.
func TestPurgaNoBorra(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	s := nuevoSincro(a, bd)
	ctx := context.Background()

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}
	bd.vistasFuera = true
	bd.statsFuera = true

	r, err := s.Sincronizar(ctx, true)
	if err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}
	if r.EscuchasNuevas != 0 {
		t.Errorf("EscuchasNuevas = %d, se esperaban 0", r.EscuchasNuevas)
	}

	d := a.Datos()
	if len(d.Escuchas) != 6 {
		t.Errorf("escuchas = %d, se esperaban 6", len(d.Escuchas))
	}
	horaria := false
	for _, st := range d.Stats {
		if st.Lapso == 4 {
			horaria = true
		}
	}
	if !horaria {
		t.Error("la fila horaria de stats se perdió")
	}
}

// Criterio 6: el sync completo devuelve los campos desnormalizados a los de
// Plex y no borra una escucha que Plex ya no manda.
func TestCompletoReparaYNoBorra(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())
	ctx := context.Background()

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}

	modificado := copiarDatos(a.Datos())
	for i := range modificado.Escuchas {
		if modificado.Escuchas[i].GUID == "g1" && modificado.Escuchas[i].EscuchadoEn == instanteBase {
			modificado.Escuchas[i].Artista = "INVENTADO"
			modificado.Escuchas[i].ArtistaID = nil
		}
	}
	// Esta Plex ya no la manda y lleva un artista mal enlazado: la pasada
	// completa tiene que volver a resolverlo por nombre.
	modificado.Escuchas = append(modificado.Escuchas, almacen.Escucha{
		Cuenta: 1, Seccion: 18, GUID: "g_fuera", Titulo: "Fuera", Artista: "Astro",
		EscuchadoEn: instanteBase - 999, ArtistaID: pInt(999),
	})
	if err := a.Publicar(modificado); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}

	d := a.Datos()
	g1 := buscarEscucha(d, "g1", instanteBase)
	if g1 == nil {
		t.Fatal("se perdió g1")
	}
	if g1.Artista != "Astro" {
		t.Errorf("g1.Artista = %q, se esperaba \"Astro\"", g1.Artista)
	}
	fuera := buscarEscucha(d, "g_fuera", instanteBase-999)
	if fuera == nil {
		t.Fatal("la escucha que Plex ya no manda se borró")
	}
	if fuera.ArtistaID == nil || *fuera.ArtistaID != 100 {
		t.Errorf("g_fuera.ArtistaID = %v, se esperaba 100 (la pasada completa rehace el enlace)", fuera.ArtistaID)
	}
}

// Criterio 7: las cinco escuchas de «Astro» se enlazan al artista 100 por
// nombre.
func TestEnlaceArtistaPorNombre(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())
	if _, err := s.Sincronizar(context.Background(), true); err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}

	n := 0
	for _, e := range a.Datos().Escuchas {
		if e.Artista != "Astro" {
			continue
		}
		n++
		if e.ArtistaID == nil || *e.ArtistaID != 100 {
			t.Errorf("escucha %s/%d: ArtistaID = %v, se esperaba 100", e.GUID, e.EscuchadoEn, e.ArtistaID)
		}
	}
	if n != 5 {
		t.Errorf("escuchas de Astro = %d, se esperaban 5", n)
	}
}

// Criterio 7: un artista vacío no se enlaza con el de la jerarquía.
func TestArtistaVacioNoSeInventa(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.vistas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "gv", Titulo: "Con artista", Artista: "Astro", EscuchadoEn: instanteBase},
		{Cuenta: 1, Seccion: 18, GUID: "gsa", Titulo: "Sin artista", Artista: "", EscuchadoEn: instanteBase + 1},
	}
	s := nuevoSincro(a, bd)
	if _, err := s.Sincronizar(context.Background(), true); err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}

	if e := buscarEscucha(a.Datos(), "gv", instanteBase); e == nil || e.ArtistaID == nil || *e.ArtistaID != 100 {
		t.Errorf("gv.ArtistaID = %v, se esperaba 100", e.ArtistaID)
	}
	if e := buscarEscucha(a.Datos(), "gsa", instanteBase+1); e == nil || e.ArtistaID != nil {
		t.Errorf("gsa.ArtistaID = %v, se esperaba nil", e.ArtistaID)
	}
}

// Criterio 8: si la base falla en Secciones, se tira del historial HTTP: entran
// sus vistas (sin duración) y el catálogo que ya hubiera no se toca.
func TestHistorialCuandoBaseFalla(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	s0 := nuevoSincro(a, bd)
	if _, err := s0.Sincronizar(context.Background(), true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}
	pistasAntes := len(a.Datos().Pistas)

	bd.errSecciones = errors.New("base rota")
	itemID := int64(400)
	api := &apiFalsa{
		cuentas:      []almacen.Cuenta{{ID: 1, Nombre: "duenyo"}},
		dispositivos: []almacen.Dispositivo{{ID: 5, Identificador: "aa", Nombre: "PORTATIL", Plataforma: "Windows"}},
		vistas: []almacen.Escucha{
			{Cuenta: 1, Seccion: 18, Titulo: "Cometa", Artista: "Astro", EscuchadoEn: instanteBase + 3*dia, ItemID: &itemID},
		},
	}
	s := nuevoSincro(a, bd)
	s.FijarFuenteAPI(api)

	r, err := s.Sincronizar(context.Background(), true)
	if err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}
	if r.Fuente != "historial" {
		t.Errorf("Fuente = %q, se esperaba \"historial\"", r.Fuente)
	}
	if r.Catalogo {
		t.Error("Catalogo = true con el historial, donde el catálogo no se rehace")
	}
	if len(a.Datos().Pistas) != pistasAntes {
		t.Errorf("el catálogo cambió: %d pistas, se esperaban %d", len(a.Datos().Pistas), pistasAntes)
	}

	var apiEscucha *almacen.Escucha
	for i := range a.Datos().Escuchas {
		if a.Datos().Escuchas[i].ItemID != nil && *a.Datos().Escuchas[i].ItemID == 400 {
			apiEscucha = &a.Datos().Escuchas[i]
		}
	}
	if apiEscucha == nil {
		t.Fatal("no entró la vista del historial")
	}
	if apiEscucha.DuracionMS != nil {
		t.Errorf("DuracionMS = %v, se esperaba nil", apiEscucha.DuracionMS)
	}
}

// ErrSinLectura no se registra como «base de Plex no legible»: plexdb ya avisó
// y la sincronización sigue por el historial si lo hay.
func TestEleccionFuenteNoRegistraErrSinLectura(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.errSecciones = plexdb.ErrSinLectura
	s := nuevoSincro(a, bd)
	s.FijarFuenteAPI(&apiFalsa{})

	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(anterior)

	r, err := s.Sincronizar(context.Background(), false)
	if err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}
	if r.Fuente != "historial" {
		t.Errorf("Fuente = %q, se esperaba \"historial\"", r.Fuente)
	}
	if strings.Contains(buf.String(), "base de Plex no legible") {
		t.Errorf("se registró el aviso de plexdb otra vez: %s", buf.String())
	}
}

// Bucle tampoco registra «no se pudo sincronizar» cuando el error es
// ErrSinLectura.
func TestBucleNoRegistraErrSinLectura(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.errCatalogo = plexdb.ErrSinLectura
	bd.pasadas = make(chan struct{}, 8)
	s := nuevoSincro(a, bd)
	s.cadaEscuchas = time.Millisecond
	s.cadaCatalogo = time.Hour

	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(anterior)

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	hecho := lanzarBucle(s, ctx)
	esperarPasadas(t, bd.pasadas, 1)
	cancelar()
	esperarFin(t, hecho)

	if strings.Contains(buf.String(), "no se pudo sincronizar") {
		t.Errorf("se registró el fallo de lectura de plexdb: %s", buf.String())
	}
}

// Criterio 9: sin base ni API no se toca el almacén.
func TestSinFuente(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, nil)
	antes := a.Datos()

	_, err := s.Sincronizar(context.Background(), true)
	if err == nil || err.Error() != "Plex no responde: ni base ni historial" {
		t.Fatalf("error = %v, se esperaba «Plex no responde: ni base ni historial»", err)
	}
	if a.Datos() != antes {
		t.Error("el almacén cambió sin fuente")
	}
}

// Criterio 10: una base sin secciones musicales da ErrSinSecciones.
func TestSinSecciones(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.secciones = nil
	s := nuevoSincro(a, bd)
	antes := a.Datos()

	_, err := s.Sincronizar(context.Background(), true)
	if !errors.Is(err, ErrSinSecciones) {
		t.Fatalf("error = %v, se esperaba ErrSinSecciones", err)
	}
	if a.Datos() != antes {
		t.Error("el almacén cambió sin secciones")
	}
}

// Criterio 12: el registro de un fallo no lleva el token, solo la causa.
func TestLogSinToken(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	const token = "TOKEN-SECRETO"
	bd.errSecciones = &url.Error{
		Op:  "Get",
		URL: "https://plex:32400/library/sections?X-Plex-Token=" + token,
		Err: errors.New("dial tcp: timeout"),
	}
	s := nuevoSincro(a, bd)

	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(anterior)

	_, err := s.Sincronizar(context.Background(), true)
	if err != nil && strings.Contains(err.Error(), token) {
		t.Errorf("el error devuelto lleva el token: %v", err)
	}
	registro := buf.String()
	if strings.Contains(registro, token) {
		t.Errorf("el registro lleva el token: %s", registro)
	}
	if !strings.Contains(registro, "dial tcp: timeout") {
		t.Errorf("el registro no conserva la causa: %s", registro)
	}
}

// Criterio 11: FijarFuenteAPI cambia la fuente con la que se sincroniza, y sin
// base las secciones salen de las propias escuchas.
func TestFijarFuenteAPICambiaLaFuente(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, nil)
	ctx := context.Background()

	primero, segundo := int64(401), int64(402)
	s.FijarFuenteAPI(&apiFalsa{
		cuentas: []almacen.Cuenta{{ID: 1, Nombre: "duenyo"}},
		vistas: []almacen.Escucha{
			{Cuenta: 1, Seccion: 18, Titulo: "Primera", EscuchadoEn: instanteBase, ItemID: &primero},
		},
	})
	r, err := s.Sincronizar(ctx, true)
	if err != nil {
		t.Fatalf("primera pasada: %v", err)
	}
	if r.Fuente != "historial" {
		t.Errorf("Fuente = %q, se esperaba \"historial\"", r.Fuente)
	}
	s.FijarFuenteAPI(&apiFalsa{
		cuentas: []almacen.Cuenta{{ID: 1, Nombre: "duenyo"}},
		vistas: []almacen.Escucha{
			{Cuenta: 1, Seccion: 18, Titulo: "Segunda", EscuchadoEn: instanteBase + 60, ItemID: &segundo},
		},
	})
	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}

	// Las secciones del historial salen de las escuchas que ya hay guardadas
	// (paso 4), así que aparecen a partir de la segunda pasada.
	secciones := a.Datos().Secciones
	if len(secciones) != 1 || secciones[0].ID != 18 || secciones[0].Nombre != "" {
		t.Errorf("secciones = %v, se esperaba solo la 18 sin nombre", secciones)
	}

	titulos := map[string]bool{}
	for _, e := range a.Datos().Escuchas {
		titulos[e.Titulo] = true
	}
	if !titulos["Primera"] || !titulos["Segunda"] {
		t.Errorf("escuchas = %v, se esperaban las de las dos fuentes API", titulos)
	}
}

// Criterio 11: el bucle hace la primera pasada completa, sigue con pasadas
// incrementales y vuelve en cuanto el contexto termina.
func TestBuclePrimeraPasadaCompletaYVuelve(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.pasadas = make(chan struct{}, 8)
	s := nuevoSincro(a, bd)
	s.cadaEscuchas = time.Millisecond
	s.cadaCatalogo = 10 * time.Millisecond

	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(anterior)

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	hecho := lanzarBucle(s, ctx)
	esperarPasadas(t, bd.pasadas, 3)
	cancelar()
	esperarFin(t, hecho)

	_, nCatalogo, nVistas := bd.llamadas()
	if nVistas < 3 {
		t.Errorf("Vistas pedido %d veces, se esperaban al menos 3", nVistas)
	}
	// El reloj de la prueba está parado: tras la primera pasada ya no vuelve a
	// tocar el catálogo.
	if nCatalogo != 1 {
		t.Errorf("Catalogo pedido %d veces, se esperaba 1 (solo la primera pasada)", nCatalogo)
	}
	if len(a.Datos().Escuchas) != 6 {
		t.Errorf("escuchas = %d, se esperaban 6", len(a.Datos().Escuchas))
	}
	registro := buf.String()
	if !strings.Contains(registro, "[laudstats] sync completo: ") {
		t.Errorf("registro sin la línea del sync completo: %s", registro)
	}
	if !strings.Contains(registro, "EscuchasNuevas:6") {
		t.Errorf("el registro no lleva el resumen: %s", registro)
	}
}

// Criterio 11: un fallo se registra y no corta el bucle, que lo reintenta.
func TestBucleReintentaTrasUnFallo(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.errSecciones = errors.New("base rota")
	bd.pasadas = make(chan struct{}, 8)
	s := nuevoSincro(a, bd)
	s.cadaEscuchas = time.Millisecond
	s.cadaCatalogo = 10 * time.Millisecond
	antes := a.Datos()

	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(anterior)

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	hecho := lanzarBucle(s, ctx)
	// Dos pasadas: la segunda demuestra que el fallo de la primera no corta el
	// bucle.
	esperarPasadas(t, bd.pasadas, 2)
	cancelar()
	esperarFin(t, hecho)

	if !strings.Contains(buf.String(), "[laudstats] no se pudo sincronizar: Plex no responde: ni base ni historial") {
		t.Errorf("registro sin la línea del fallo: %s", buf.String())
	}
	if a.Datos() != antes {
		t.Error("el almacén cambió con Plex caído")
	}
}

// lanzarBucle arranca Bucle en otra gorrutina y devuelve el canal que se cierra
// cuando vuelve.
func lanzarBucle(s *Sincronizador, ctx context.Context) <-chan struct{} {
	hecho := make(chan struct{})
	go func() {
		defer close(hecho)
		s.Bucle(ctx)
	}()
	return hecho
}

// esperarPasadas espera n avisos del doble; así las pruebas cuentan pasadas sin
// depender de la velocidad de la máquina.
func esperarPasadas(t *testing.T, pasadas <-chan struct{}, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-pasadas:
		case <-time.After(5 * time.Second):
			t.Fatalf("el bucle dio %d pasadas de las %d esperadas", i, n)
		}
	}
}

// esperarFin falla si Bucle no vuelve al terminar el contexto.
func esperarFin(t *testing.T, hecho <-chan struct{}) {
	t.Helper()
	select {
	case <-hecho:
	case <-time.After(5 * time.Second):
		t.Fatal("Bucle no volvió al terminar el contexto")
	}
}

// Paso 8: en la pasada incremental se pide desde el máximo menos el margen, así
// que una escucha atrasada que Plex no había dado todavía entra igual.
func TestMargenRecuperaEscuchaAtrasada(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	s := nuevoSincro(a, bd)
	ctx := context.Background()

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}

	// Dentro del margen (7 días) pero anterior a la escucha más nueva.
	bd.vistas = append(bd.vistas, almacen.Escucha{
		Cuenta: 1, Seccion: 18, GUID: "g3", Titulo: "Eclipse", Album: "Nebulosa",
		Artista: "Astro", EscuchadoEn: instanteBase + dia + 7, Dispositivo: pInt(5),
	})

	r, err := s.Sincronizar(ctx, false)
	if err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}
	if r.EscuchasNuevas != 1 {
		t.Errorf("EscuchasNuevas = %d, se esperaba 1 (la atrasada, dentro del margen)", r.EscuchasNuevas)
	}
}

// Paso 10: la pasada incremental solo añade; no reescribe lo que ya estaba.
func TestIncrementalNoReemplaza(t *testing.T) {
	a := nuevoAlmacen(t)
	s := nuevoSincro(a, bdNueva())
	ctx := context.Background()

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}

	modificado := copiarDatos(a.Datos())
	for i := range modificado.Escuchas {
		if modificado.Escuchas[i].GUID == "g1" && modificado.Escuchas[i].EscuchadoEn == instanteBase {
			modificado.Escuchas[i].Titulo = "A MANO"
		}
	}
	if err := a.Publicar(modificado); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	if _, err := s.Sincronizar(ctx, false); err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}
	if e := buscarEscucha(a.Datos(), "g1", instanteBase); e == nil || e.Titulo != "A MANO" {
		t.Errorf("la pasada incremental reescribió la escucha: %v", e)
	}
}

// Paso 10: con el historial, una pasada completa no reemplaza la fila que
// escribió la base. Sus vistas no traen guid, álbum ni duración, y la pisarían
// con huecos que ya no se recuperan.
func TestHistorialCompletoNoPisaLaFilaDeLaBase(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	item := int64(300)
	bd.vistas = []almacen.Escucha{{
		Cuenta: 1, Seccion: 18, GUID: "g1", Titulo: "Cometa", Album: "Nebulosa",
		Artista: "Astro", EscuchadoEn: instanteBase, Dispositivo: pInt(5), ItemID: &item,
	}}
	s := nuevoSincro(a, bd)
	ctx := context.Background()
	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("pasada con la base: %v", err)
	}

	// Una escucha vieja con un artista que no está en el catálogo: si el
	// historial borrase los enlaces, se quedaría sin ninguno.
	modificado := copiarDatos(a.Datos())
	modificado.Escuchas = append(modificado.Escuchas, almacen.Escucha{
		Cuenta: 1, Seccion: 18, GUID: "g_viejo", Titulo: "Viejo", Artista: "Desconocido",
		EscuchadoEn: instanteBase - 500, ArtistaID: pInt(777),
	})
	if err := a.Publicar(modificado); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	bd.errSecciones = errors.New("base rota")
	s.FijarFuenteAPI(&apiFalsa{
		cuentas: []almacen.Cuenta{{ID: 1, Nombre: "duenyo"}},
		// La misma escucha vista por la API: misma clave y campos a medias.
		vistas: []almacen.Escucha{{
			Cuenta: 1, Seccion: 18, Titulo: "Cometa", Artista: "Astro",
			EscuchadoEn: instanteBase, ItemID: &item,
		}},
	})

	r, err := s.Sincronizar(ctx, true)
	if err != nil {
		t.Fatalf("pasada por historial: %v", err)
	}
	if r.EscuchasNuevas != 0 {
		t.Errorf("EscuchasNuevas = %d, se esperaban 0 (es la misma escucha)", r.EscuchasNuevas)
	}

	e := buscarEscucha(a.Datos(), "g1", instanteBase)
	if e == nil {
		t.Fatal("el historial pisó la escucha de la base y le borró el guid")
	}
	if e.Album != "Nebulosa" {
		t.Errorf("Album = %q, se esperaba \"Nebulosa\"", e.Album)
	}
	if e.DuracionMS == nil || *e.DuracionMS != 180000 {
		t.Errorf("DuracionMS = %v, se esperaba 180000", e.DuracionMS)
	}
	viejo := buscarEscucha(a.Datos(), "g_viejo", instanteBase-500)
	if viejo == nil || viejo.ArtistaID == nil || *viejo.ArtistaID != 777 {
		t.Errorf("g_viejo.ArtistaID = %v, se esperaba 777 (el historial no rehace los enlaces)", viejo)
	}
}

// Paso 16: ultimo_sync cambia en cada pasada y no cuenta como cambio; si
// contara, se reescribiría el fichero entero cada cuarto de hora.
func TestSinNovedadesNoSePublicaAunqueAvanceElReloj(t *testing.T) {
	a := nuevoAlmacen(t)
	reloj := instanteBase
	s := nuevoSincro(a, bdNueva())
	s.ahora = func() int64 { return reloj }
	ctx := context.Background()

	if _, err := s.Sincronizar(ctx, true); err != nil {
		t.Fatalf("primera pasada: %v", err)
	}
	publicado := a.Datos()

	reloj = instanteBase + 900
	if _, err := s.Sincronizar(ctx, false); err != nil {
		t.Fatalf("segunda pasada: %v", err)
	}
	if a.Datos() != publicado {
		t.Error("una pasada sin novedades publicó otro puntero por culpa de ultimo_sync")
	}
	if a.Datos().Meta["ultimo_sync"] != "1700000000" {
		t.Errorf("ultimo_sync = %q, se esperaba el de la pasada publicada", a.Datos().Meta["ultimo_sync"])
	}
}

// Con la base en pausa y sin historial, el error envuelve ErrSinLectura para
// que el Bucle no lo registre en cada ciclo (plexdb ya lo dijo una vez).
func TestSinFuenteConBaseEnPausaEnvuelveErrSinLectura(t *testing.T) {
	a := nuevoAlmacen(t)
	bd := bdNueva()
	bd.errSecciones = plexdb.ErrSinLectura
	s := nuevoSincro(a, bd)

	_, err := s.Sincronizar(context.Background(), true)
	if !errors.Is(err, plexdb.ErrSinLectura) {
		t.Fatalf("error = %v; se esperaba que envolviera ErrSinLectura", err)
	}
}
