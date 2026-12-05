package inspiracion

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/servidor/laudstats/almacen"
	"lauds/servidor/laudstats/metricas"
)

// --- ayudantes de los casos sintéticos ---

// esc arma una escucha mínima: cuenta 1 y sección 18, como el fixture.
func esc(guid, titulo, artista string, en int64) almacen.Escucha {
	return almacen.Escucha{
		Cuenta: 1, Seccion: 18, GUID: guid,
		Titulo: titulo, Artista: artista, EscuchadoEn: en,
	}
}

// conArtistaID devuelve la escucha colgada de una ficha de artista.
func conArtistaID(e almacen.Escucha, id int64) almacen.Escucha {
	e.ArtistaID = p(id)
	return e
}

// repetir devuelve n copias exactas de una escucha.
func repetir(e almacen.Escucha, n int) []almacen.Escucha {
	filas := make([]almacen.Escucha, n)
	for i := range filas {
		filas[i] = e
	}
	return filas
}

// filtroAmplio deja pasar cualquier escucha de los casos sintéticos.
func filtroAmplio() metricas.Filtro {
	return metricas.Filtro{Desde: 0, Hasta: 4102444800} // 2100-01-01
}

// enMadrid devuelve el instante de una hora local concreta.
func enMadrid(t *testing.T, anyo int, mes time.Month, dia, hora int) int64 {
	t.Helper()
	return time.Date(anyo, mes, dia, hora, 30, 0, 0, madrid(t)).Unix()
}

// artistas de una fila con clave «artista», en orden.
func artistas(t *testing.T, tarjeta *Tarjeta) []string {
	t.Helper()
	nombres := make([]string, 0, len(tarjeta.Datos))
	for i := range tarjeta.Datos {
		nombre, _ := fila(t, *tarjeta, i)["artista"].(string)
		nombres = append(nombres, nombre)
	}
	return nombres
}

// --- redescubre ---

func TestRedescubreUmbralesYOrden(t *testing.T) {
	viejo := int64(HASTA - SEISMeses - 1000)
	masViejo := int64(HASTA - SEISMeses - 100000)
	d := &almacen.Datos{}
	d.Escuchas = append(d.Escuchas, repetir(esc("g1", "T", "Olvidado", viejo), 20)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("g2", "T", "MasOlvidado", masViejo), 20)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("g3", "T", "Justo", HASTA-SEISMeses), 20)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("g4", "T", "Poco", viejo), 19)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("g5", "T", "Reciente", HASTA-1000), 40)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("g6", "T", "Various Artists", viejo), 30)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("g7", "T", "   ", viejo), 30)...)

	tarjeta := calculadora(t).Redescubre(d, filtro())
	if tarjeta == nil {
		t.Fatal("Redescubre devolvió nil")
	}
	if tarjeta.Tipo != "redescubre" || tarjeta.Titulo != "Redescubre" {
		t.Errorf("tipo/título = %q/%q", tarjeta.Tipo, tarjeta.Titulo)
	}
	// Orden por plays * (hasta - ultima) descendente.
	if got := artistas(t, tarjeta); !reflect.DeepEqual(got, []string{"MasOlvidado", "Olvidado"}) {
		t.Errorf("artistas = %v, se esperaban [MasOlvidado Olvidado]", got)
	}
	primera := fila(t, *tarjeta, 0)
	if primera["plays"] != 20.0 {
		t.Errorf("plays = %v, se esperaban 20", primera["plays"])
	}
	meses := int((HASTA - masViejo) / (30 * 86400))
	if primera["meses_sin"] != float64(meses) {
		t.Errorf("meses_sin = %v, se esperaban %d", primera["meses_sin"], meses)
	}
	esperado := fmt.Sprintf("Artistas que fueron parte de tu vida y llevan meses "+
		"en silencio. El que más: MasOlvidado, 20 escuchas y %d meses sin sonar.", meses)
	if tarjeta.Texto != esperado {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

func TestRedescubreSinNadieAbandonadoDevuelveNil(t *testing.T) {
	d := &almacen.Datos{}
	d.Escuchas = repetir(esc("g1", "T", "Reciente", HASTA-1000), 40)
	if tarjeta := calculadora(t).Redescubre(d, filtro()); tarjeta != nil {
		t.Errorf("Redescubre = %+v, se esperaba nil", tarjeta)
	}
}

// --- profundiza ---

func TestProfundizaDevuelveElArtistaNoElFantasma(t *testing.T) {
	// Porta test_starsmusic.py:811-831.
	d := cargarDatos(t)
	tarjeta := calculadora(t).Profundiza(d, filtro())
	if tarjeta == nil {
		t.Fatal("Profundiza devolvió nil")
	}
	nombres := artistas(t, tarjeta)
	if nombres[0] != "Keith Jarrett" {
		t.Errorf("el primer artista es %q, se esperaba Keith Jarrett", nombres[0])
	}
	for _, malo := range []string{"Fantasma Sort", "Various Artists", ""} {
		for _, nombre := range nombres {
			if nombre == malo {
				t.Errorf("Profundiza trae %q", malo)
			}
		}
	}

	kj := fila(t, *tarjeta, 0)
	if kj["sin_oir"] != 2.0 {
		t.Errorf("sin_oir = %v, se esperaban 2", kj["sin_oir"])
	}
	if kj["plays"] != 20.0 || kj["albumes"] != 3.0 || kj["corroborado"] != 1.0 {
		t.Errorf("plays/albumes/corroborado = %v/%v/%v",
			kj["plays"], kj["albumes"], kj["corroborado"])
	}
	ejemplos := make([]string, 0, 3)
	for _, v := range kj["ejemplos"].([]any) {
		ejemplos = append(ejemplos, v.(string))
	}
	esperados := map[string]bool{"Standards, Vol.2": true, "The Köln Concert": true}
	if len(ejemplos) != 2 || !esperados[ejemplos[0]] || !esperados[ejemplos[1]] {
		t.Errorf("ejemplos = %v, se esperaban los dos discos vírgenes", ejemplos)
	}
	if tarjeta.Texto != "Te encantan y aún así tienen discos que jamás has "+
		"abierto. Keith Jarrett tiene 2 álbumes sin estrenar en tu propia biblioteca." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

func TestProfundizaExigeCorroboracionYMinimoDePlays(t *testing.T) {
	// Un artista con dos discos vírgenes pero sin ningún disco corroborado.
	d := &almacen.Datos{
		Artistas: []almacen.Artista{{ItemID: 1, Nombre: "Solitario"}},
		Albumes: []almacen.Album{
			{ItemID: 10, Titulo: "Uno", ArtistaID: p(1), Anyo: p(1990)},
			{ItemID: 11, Titulo: "Dos", ArtistaID: p(1), Anyo: p(1991)},
		},
		Escuchas: repetir(esc("g1", "T", "Solitario", BASE), MinPlaysProfundiza),
	}
	if tarjeta := calculadora(t).Profundiza(d, filtro()); tarjeta != nil {
		t.Errorf("sin corroboración no hay tarjeta; salió %+v", tarjeta)
	}

	// Con un disco que sí ha sonado a su nombre, la tarjeta sale.
	d.Pistas = []almacen.Pista{{ItemID: 100, GUID: "g1", Titulo: "T", AlbumID: p(12)}}
	d.Albumes = append(d.Albumes, almacen.Album{
		ItemID: 12, Titulo: "Tres", ArtistaID: p(1), Anyo: p(1992)})
	if tarjeta := calculadora(t).Profundiza(d, filtro()); tarjeta == nil {
		t.Error("con corroboración debería haber tarjeta")
	}

	// Una escucha menos y el artista ya no llega al mínimo.
	d.Escuchas = d.Escuchas[:MinPlaysProfundiza-1]
	if tarjeta := calculadora(t).Profundiza(d, filtro()); tarjeta != nil {
		t.Errorf("con %d plays no hay tarjeta; salió %+v", MinPlaysProfundiza-1, tarjeta)
	}
}

func TestProfundizaExigeDosDiscosVirgenesYSoloDaTresEjemplos(t *testing.T) {
	d := &almacen.Datos{
		Artistas: []almacen.Artista{{ItemID: 1, Nombre: "Prolifico"}},
		Albumes: []almacen.Album{
			{ItemID: 10, Titulo: "Sonado", ArtistaID: p(1), Anyo: p(1990)},
			{ItemID: 11, Titulo: "Virgen A", ArtistaID: p(1), Anyo: p(1991)},
		},
		Pistas:   []almacen.Pista{{ItemID: 100, GUID: "g1", Titulo: "T", AlbumID: p(10)}},
		Escuchas: repetir(esc("g1", "T", "Prolifico", BASE), MinPlaysProfundiza),
	}
	if tarjeta := calculadora(t).Profundiza(d, filtro()); tarjeta != nil {
		t.Errorf("con un solo disco sin estrenar no hay tarjeta; salió %+v", tarjeta)
	}

	for i, titulo := range []string{"Virgen B", "Virgen C", "Virgen D"} {
		d.Albumes = append(d.Albumes, almacen.Album{
			ItemID: int64(12 + i), Titulo: titulo,
			ArtistaID: p(1), Anyo: p(int64(1992 + i))})
	}
	tarjeta := calculadora(t).Profundiza(d, filtro())
	if tarjeta == nil {
		t.Fatal("con cuatro discos vírgenes debería haber tarjeta")
	}
	primera := fila(t, *tarjeta, 0)
	if primera["sin_oir"] != 4.0 || primera["albumes"] != 5.0 {
		t.Errorf("sin_oir/albumes = %v/%v", primera["sin_oir"], primera["albumes"])
	}
	// Los tres primeros por año, y solo tres.
	ejemplos := make([]string, 0, 3)
	for _, v := range primera["ejemplos"].([]any) {
		ejemplos = append(ejemplos, v.(string))
	}
	if !reflect.DeepEqual(ejemplos, []string{"Virgen A", "Virgen B", "Virgen C"}) {
		t.Errorf("ejemplos = %v, se esperaban los tres primeros por año", ejemplos)
	}
}

// --- puentes ---

func datosPuentes() *almacen.Datos {
	d := &almacen.Datos{
		Artistas: []almacen.Artista{
			{ItemID: 1, Nombre: "Favorito"}, {ItemID: 2, Nombre: "Segundo"},
			{ItemID: 3, Nombre: "Raro"}, {ItemID: 4, Nombre: "Tocado"},
			{ItemID: 5, Nombre: "Various Artists"}, {ItemID: 6, Nombre: "Otro"},
			{ItemID: 7, Nombre: "Cuatro"},
		},
		Similares: []almacen.Similar{
			{ArtistaID: 1, Similar: "Raro"}, {ArtistaID: 2, Similar: "Raro"},
			{ArtistaID: 1, Similar: "Tocado"}, {ArtistaID: 1, Similar: "Various Artists"},
			{ArtistaID: 1, Similar: "Inexistente"}, {ArtistaID: 2, Similar: "Otro"},
			{ArtistaID: 1, Similar: "Cuatro"},
		},
	}
	d.Escuchas = append(d.Escuchas, repetir(conArtistaID(esc("g1", "T", "Favorito", BASE), 1), 10)...)
	d.Escuchas = append(d.Escuchas, repetir(conArtistaID(esc("g2", "T", "Segundo", BASE), 2), 6)...)
	d.Escuchas = append(d.Escuchas, repetir(conArtistaID(esc("g4", "T", "Tocado", BASE), 4), 5)...)
	d.Escuchas = append(d.Escuchas, repetir(conArtistaID(esc("g7", "T", "Cuatro", BASE), 7), 4)...)
	return d
}

func TestPuentesCuentaFavoritosYExcluyeLoYaTocado(t *testing.T) {
	tarjeta := calculadora(t).Puentes(datosPuentes(), filtro())
	if tarjeta == nil {
		t.Fatal("Puentes devolvió nil")
	}
	// Raro (2 puentes) primero; entre los de 1 puente, menos plays antes.
	// Tocado queda fuera: cinco escuchas ya no es «casi no lo has tocado».
	if got := artistas(t, tarjeta); !reflect.DeepEqual(got, []string{"Raro", "Otro", "Cuatro"}) {
		t.Errorf("artistas = %v, se esperaban [Raro Otro Cuatro]", got)
	}
	primera := fila(t, *tarjeta, 0)
	if primera["puentes"] != 2.0 || primera["plays"] != 0.0 {
		t.Errorf("puentes/plays = %v/%v", primera["puentes"], primera["plays"])
	}
	desde := primera["desde"].([]any)
	if len(desde) != 2 || desde[0] != "Favorito" || desde[1] != "Segundo" {
		t.Errorf("desde = %v", desde)
	}
	if tarjeta.Texto != "Artistas de tu biblioteca que casi no has tocado, pero "+
		"que Plex emparenta con tus favoritos. Raro conecta con 2 de tus más "+
		"escuchados y solo lo has puesto 0 veces." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

func TestPuentesSinEscuchasDeArtistaConFichaDevuelveNil(t *testing.T) {
	d := datosPuentes()
	d.Escuchas = nil
	if tarjeta := calculadora(t).Puentes(d, filtro()); tarjeta != nil {
		t.Errorf("sin top de artistas no hay tarjeta; salió %+v", tarjeta)
	}
}

func TestPuentesSoloGuardaCuatroNombresDeOrigen(t *testing.T) {
	d := &almacen.Datos{Artistas: []almacen.Artista{{ItemID: 9, Nombre: "Raro"}}}
	for i := int64(1); i <= 5; i++ {
		d.Artistas = append(d.Artistas, almacen.Artista{
			ItemID: i, Nombre: fmt.Sprintf("Fan %d", i)})
		d.Similares = append(d.Similares, almacen.Similar{ArtistaID: i, Similar: "Raro"})
		d.Escuchas = append(d.Escuchas,
			conArtistaID(esc("g", "T", fmt.Sprintf("Fan %d", i), BASE), i))
	}
	tarjeta := calculadora(t).Puentes(d, filtro())
	if tarjeta == nil {
		t.Fatal("Puentes devolvió nil")
	}
	primera := fila(t, *tarjeta, 0)
	if primera["puentes"] != 5.0 {
		t.Errorf("puentes = %v, se esperaban 5", primera["puentes"])
	}
	if desde := primera["desde"].([]any); len(desde) != 4 {
		t.Errorf("desde trae %d nombres, se esperaban 4", len(desde))
	}
}

func TestPuentesCuentaFichasPeroNombraUnaVezALosHomonimos(t *testing.T) {
	// Plex duplica fichas: dos «Fan» distintos apuntan al mismo raro. El
	// COUNT(DISTINCT item_id) los cuenta dos veces y el GROUP_CONCAT(DISTINCT
	// nombre) los nombra una.
	d := &almacen.Datos{Artistas: []almacen.Artista{
		{ItemID: 1, Nombre: "Fan"}, {ItemID: 2, Nombre: "Fan"},
		{ItemID: 3, Nombre: "Otro Fan"}, {ItemID: 9, Nombre: "Raro"},
	}}
	for _, id := range []int64{1, 2, 3} {
		d.Similares = append(d.Similares, almacen.Similar{ArtistaID: id, Similar: "Raro"})
		d.Escuchas = append(d.Escuchas, conArtistaID(esc("g", "T", "Fan", BASE), id))
	}
	tarjeta := calculadora(t).Puentes(d, filtro())
	if tarjeta == nil {
		t.Fatal("Puentes devolvió nil")
	}
	primera := fila(t, *tarjeta, 0)
	if primera["puentes"] != 3.0 {
		t.Errorf("puentes = %v, se esperaban 3 (una por ficha)", primera["puentes"])
	}
	desde := primera["desde"].([]any)
	if !reflect.DeepEqual(desde, []any{"Fan", "Otro Fan"}) {
		t.Errorf("desde = %v, se esperaban [Fan Otro Fan]", desde)
	}
}

// --- loved olvidados ---

func TestLovedOlvidadosUmbralesYOrden(t *testing.T) {
	viejo := int64(HASTA - SEISMeses - 10)
	masViejo := int64(HASTA - SEISMeses - 5000)
	d := &almacen.Datos{
		Pistas: []almacen.Pista{
			{ItemID: 1, GUID: "t0", Titulo: "Cero", AlbumID: p(50)},
			{ItemID: 2, GUID: "t1", Titulo: "Uno", AlbumID: p(50)},
			{ItemID: 3, GUID: "t2", Titulo: "Dos"},
			{ItemID: 4, GUID: "t3", Titulo: "Tres"},
			{ItemID: 5, GUID: "t4", Titulo: "Cuatro"},
			{ItemID: 6, GUID: "t5", Titulo: "Cinco"},
		},
		Albumes:  []almacen.Album{{ItemID: 50, Titulo: "Disco", ArtistaID: p(60)}},
		Artistas: []almacen.Artista{{ItemID: 60, Nombre: "Autor"}},
		Ajustes: []almacen.Ajuste{
			{Cuenta: 1, GUID: "t0", Tipo: 10, Rating: r(9)},
			{Cuenta: 1, GUID: "t1", Tipo: 10, Rating: r(10)},
			{Cuenta: 1, GUID: "t2", Tipo: 10, Rating: r(8)},  // nota corta
			{Cuenta: 1, GUID: "t3", Tipo: 10, Rating: r(10)}, // sonó justo en el límite
			{Cuenta: 1, GUID: "t4", Tipo: 1, Rating: r(10)},  // no es un ajuste de pista
			{Cuenta: 1, GUID: "t5", Tipo: 10, Rating: r(10)}, // nunca ha sonado
		},
		Escuchas: []almacen.Escucha{
			esc("t0", "Cero", "Autor", masViejo),
			esc("t1", "Uno", "Autor", viejo),
			esc("t2", "Dos", "Autor", viejo),
			esc("t3", "Tres", "Autor", HASTA-SEISMeses),
			esc("t4", "Cuatro", "Autor", viejo),
		},
	}

	tarjeta := calculadora(t).LovedOlvidados(d, filtro())
	if tarjeta == nil {
		t.Fatal("LovedOlvidados devolvió nil")
	}
	titulos := make([]string, 0, len(tarjeta.Datos))
	for i := range tarjeta.Datos {
		titulos = append(titulos, fila(t, *tarjeta, i)["titulo"].(string))
	}
	// El más abandonado primero.
	if !reflect.DeepEqual(titulos, []string{"Cero", "Uno"}) {
		t.Errorf("títulos = %v, se esperaban [Cero Uno]", titulos)
	}
	primera := fila(t, *tarjeta, 0)
	if primera["artista"] != "Autor" || primera["rating"] != 9.0 {
		t.Errorf("artista/rating = %v/%v", primera["artista"], primera["rating"])
	}
	if primera["ultima"] != float64(masViejo) {
		t.Errorf("ultima = %v, se esperaba %d", primera["ultima"], masViejo)
	}
	if tarjeta.Texto != "Temas a los que les pusiste nota máxima y llevan más de "+
		"seis meses mudos. Empezando por el más abandonado." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

// --- candidatos loved ---

func TestCandidatosLovedExigeDiezEscuchasYNingunaNota(t *testing.T) {
	d := &almacen.Datos{
		Pistas: []almacen.Pista{
			{ItemID: 1, GUID: "a", Titulo: "Diez"},
			{ItemID: 2, GUID: "b", Titulo: "Nueve"},
			{ItemID: 3, GUID: "c", Titulo: "Con nota"},
		},
		Ajustes: []almacen.Ajuste{{Cuenta: 1, GUID: "c", Tipo: 10, Rating: r(6)}},
	}
	d.Escuchas = append(d.Escuchas, repetir(esc("a", "Diez", "Uno", BASE), 10)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("b", "Nueve", "Dos", BASE), 9)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("c", "Con nota", "Tres", BASE), 30)...)
	d.Escuchas = append(d.Escuchas, repetir(esc("sin_pista", "Fuera", "Cuatro", BASE), 30)...)

	tarjeta := calculadora(t).CandidatosLoved(d, filtro())
	if tarjeta == nil {
		t.Fatal("CandidatosLoved devolvió nil")
	}
	if len(tarjeta.Datos) != 1 {
		t.Fatalf("filas = %d, se esperaba 1", len(tarjeta.Datos))
	}
	primera := fila(t, *tarjeta, 0)
	if primera["titulo"] != "Diez" || primera["plays"] != 10.0 {
		t.Errorf("titulo/plays = %v/%v", primera["titulo"], primera["plays"])
	}
	if tarjeta.Texto != "Los pones una y otra vez pero nunca les diste nota. "+
		"Uno — Diez lleva 10 escuchas sin su estrella." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

// --- quizá sobran ---

func TestQuizaSobranUmbralesYOrden(t *testing.T) {
	d := &almacen.Datos{
		Pistas: []almacen.Pista{
			{ItemID: 1, GUID: "a", Titulo: "Saltada", AlbumID: p(50)},
			{ItemID: 2, GUID: "b", Titulo: "Empate", AlbumID: p(50)},
			{ItemID: 3, GUID: "c", Titulo: "Pocos saltos", AlbumID: p(50)},
			{ItemID: 4, GUID: "d", Titulo: "Otro tipo", AlbumID: p(50)},
			{ItemID: 5, GUID: "e", Titulo: "Justa", AlbumID: p(50)},
		},
		Albumes:  []almacen.Album{{ItemID: 50, Titulo: "Disco", ArtistaID: p(60)}},
		Artistas: []almacen.Artista{{ItemID: 60, Nombre: "Autor"}},
		Ajustes: []almacen.Ajuste{
			{Cuenta: 1, GUID: "a", Tipo: 10, Saltos: p(9), VistoN: p(1)},
			{Cuenta: 1, GUID: "b", Tipo: 10, Saltos: p(3), VistoN: p(3)},
			{Cuenta: 1, GUID: "c", Tipo: 10, Saltos: p(2)},
			{Cuenta: 1, GUID: "d", Tipo: 1, Saltos: p(9)},
			{Cuenta: 1, GUID: "e", Tipo: 10, Saltos: p(3), VistoN: p(2)},
		},
	}

	tarjeta := calculadora(t).QuizaSobran(d, filtro())
	if tarjeta == nil {
		t.Fatal("QuizaSobran devolvió nil")
	}
	titulos := make([]string, 0, len(tarjeta.Datos))
	for i := range tarjeta.Datos {
		titulos = append(titulos, fila(t, *tarjeta, i)["titulo"].(string))
	}
	if !reflect.DeepEqual(titulos, []string{"Saltada", "Justa"}) {
		t.Errorf("títulos = %v, se esperaban [Saltada Justa]", titulos)
	}
	primera := fila(t, *tarjeta, 0)
	if primera["saltos"] != 9.0 || primera["plays"] != 1.0 || primera["artista"] != "Autor" {
		t.Errorf("saltos/plays/artista = %v/%v/%v",
			primera["saltos"], primera["plays"], primera["artista"])
	}
	if tarjeta.Texto != "Temas con más saltos que escuchas completas. Tu dedo ya "+
		"ha votado: quizá sobran de las listas." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

// --- franjas ---

func TestFranjasSacaLasCuatroYLaFuerteDesempataPorElOrdenDelDia(t *testing.T) {
	d := &almacen.Datos{
		Etiquetas: []almacen.Etiqueta{
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Jazz"},
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Aire"},
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Zen"},
			{TipoItem: 8, ItemID: 2, Clase: "estilo", Valor: "Bop"},
			{TipoItem: 8, ItemID: 2, Clase: "estilo", Valor: "Jazz"},
			{TipoItem: 8, ItemID: 1, Clase: "genero", Valor: "Fuera"},
		},
		Escuchas: []almacen.Escucha{
			conArtistaID(esc("a", "T", "Uno", enMadrid(t, 2023, time.June, 1, 2)), 1),
			conArtistaID(esc("b", "T", "Dos", enMadrid(t, 2023, time.June, 1, 5)), 2),
			esc("c", "T", "Tres", enMadrid(t, 2023, time.June, 1, 6)),
			esc("d", "T", "Cuatro", enMadrid(t, 2023, time.June, 1, 11)),
			esc("e", "T", "Cinco", enMadrid(t, 2023, time.June, 1, 19)),
		},
	}

	tarjeta := calculadora(t).Franjas(d, filtroAmplio())
	if tarjeta == nil {
		t.Fatal("Franjas devolvió nil")
	}
	if len(tarjeta.Datos) != 4 {
		t.Fatalf("filas = %d, se esperaban las cuatro franjas", len(tarjeta.Datos))
	}
	nombres := make([]string, 0, 4)
	plays := make([]float64, 0, 4)
	for i := range tarjeta.Datos {
		f := fila(t, *tarjeta, i)
		nombres = append(nombres, f["franja"].(string))
		plays = append(plays, f["plays"].(float64))
	}
	if !reflect.DeepEqual(nombres, []string{"madrugada", "mañana", "tarde", "noche"}) {
		t.Errorf("franjas = %v", nombres)
	}
	if !reflect.DeepEqual(plays, []float64{2, 2, 0, 1}) {
		t.Errorf("plays = %v, se esperaban [2 2 0 1]", plays)
	}
	// Empate entre madrugada y mañana: manda la primera del día.
	if !strings.HasPrefix(tarjeta.Texto, "Tu franja fuerte es la madrugada (2 escuchas), y allí manda el Jazz.") {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
	// Jazz suena en las dos escuchas de madrugada; los otros cuatro, en una.
	// De los cinco estilos de la franja solo se guardan los tres primeros.
	estilos := fila(t, *tarjeta, 0)["estilos"].([]any)
	generos := make([]string, 0, 3)
	for _, v := range estilos {
		generos = append(generos, v.(map[string]any)["genero"].(string))
	}
	if !reflect.DeepEqual(generos, []string{"Jazz", "Aire", "Bop"}) {
		t.Errorf("estilos de la madrugada = %v, se esperaban [Jazz Aire Bop]", generos)
	}
	if estilos[0].(map[string]any)["n"] != 2.0 {
		t.Errorf("n del primer estilo = %v", estilos[0])
	}
}

func TestFranjasSinEstilosDiceInterrogante(t *testing.T) {
	d := &almacen.Datos{Escuchas: []almacen.Escucha{
		esc("a", "T", "Uno", enMadrid(t, 2023, time.June, 1, 13)),
	}}
	tarjeta := calculadora(t).Franjas(d, filtroAmplio())
	if tarjeta == nil {
		t.Fatal("Franjas devolvió nil")
	}
	if tarjeta.Texto != "Tu franja fuerte es la tarde (1 escuchas), y allí manda el ?." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

// --- estacional ---

func TestEstacionalMiraHaceUnAnyoYLasDosEstaciones(t *testing.T) {
	centro := int64(HASTA - UnAnyo)
	borde := int64(HASTA - UnAnyo - 15*86400)
	bordeAlto := int64(HASTA - UnAnyo + 15*86400)
	d := &almacen.Datos{
		Etiquetas: []almacen.Etiqueta{
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Surf"},
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Sol"},
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Playa"},
			{TipoItem: 8, ItemID: 1, Clase: "estilo", Valor: "Arena"},
			{TipoItem: 8, ItemID: 2, Clase: "estilo", Valor: "Nieve"},
			{TipoItem: 8, ItemID: 3, Clase: "estilo", Valor: "Otoño"},
		},
		Escuchas: []almacen.Escucha{
			esc("a", "T", "Antiguo", centro),
			esc("a", "T", "Antiguo", centro),
			esc("a", "T", "Antiguo", centro),
			esc("b", "T", "Borde", borde),
			esc("b", "T", "Borde", borde),
			esc("h", "T", "BordeAlto", bordeAlto),
			esc("h", "T", "BordeAlto", bordeAlto),
			esc("c", "T", "Fuera", borde-1),
			esc("i", "T", "FueraAlto", bordeAlto+1),
			esc("d", "T", "Various Artists", centro),
			conArtistaID(esc("e", "T", "Playero", enMadrid(t, 2023, time.July, 5, 12)), 1),
			conArtistaID(esc("e", "T", "Playero", enMadrid(t, 2023, time.August, 5, 12)), 1),
			conArtistaID(esc("g", "T", "Otoñal", enMadrid(t, 2023, time.September, 5, 12)), 3),
			conArtistaID(esc("f", "T", "Nevado", enMadrid(t, 2023, time.January, 5, 12)), 2),
		},
	}

	for i := 1; i <= 4; i++ {
		d.Escuchas = append(d.Escuchas,
			esc("r", "T", fmt.Sprintf("Relleno %d", i), centro))
	}

	tarjeta := calculadora(t).Estacional(d, filtro())
	if tarjeta == nil {
		t.Fatal("Estacional devolvió nil")
	}
	if len(tarjeta.Datos) != 1 {
		t.Fatalf("Estacional trae %d filas, se esperaba 1", len(tarjeta.Datos))
	}
	unica := fila(t, *tarjeta, 0)
	hace1 := unica["hace_un_anyo"].([]any)
	nombres := make([]string, 0, len(hace1))
	for _, v := range hace1 {
		nombres = append(nombres, v.(map[string]any)["artista"].(string))
	}
	// Los dos bordes de la ventana entran; lo de un segundo más allá, no. De
	// los siete artistas de la ventana solo salen los cinco más oídos.
	esperados := []string{"Antiguo", "Borde", "BordeAlto", "Relleno 1", "Relleno 2"}
	if !reflect.DeepEqual(nombres, esperados) {
		t.Errorf("hace_un_anyo = %v, se esperaban %v", nombres, esperados)
	}
	if tarjeta.Texto != "Hace un año por estas fechas sonaba Antiguo." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}

	estaciones := unica["estaciones"].([]any)
	if len(estaciones) != 2 {
		t.Fatalf("estaciones = %v", estaciones)
	}
	verano := estaciones[0].(map[string]any)
	invierno := estaciones[1].(map[string]any)
	if verano["estacion"] != "verano" || invierno["estacion"] != "invierno" {
		t.Errorf("orden de las estaciones = %v, %v", verano["estacion"], invierno["estacion"])
	}
	// Julio y agosto cuentan; septiembre no. Y solo salen tres estilos.
	estilos := make([]string, 0, 3)
	for _, v := range verano["estilos"].([]any) {
		e := v.(map[string]any)
		if e["n"] != 2.0 {
			t.Errorf("el estilo %v trae n = %v, se esperaban 2", e["estilo"], e["n"])
		}
		estilos = append(estilos, e["estilo"].(string))
	}
	if !reflect.DeepEqual(estilos, []string{"Arena", "Playa", "Sol"}) {
		t.Errorf("estilos del verano = %v", estilos)
	}
	if len(invierno["estilos"].([]any)) != 1 {
		t.Errorf("estilos del invierno = %v", invierno["estilos"])
	}
}

func TestEstacionalSinNadaEnLosDosLadosDevuelveNil(t *testing.T) {
	d := &almacen.Datos{Escuchas: []almacen.Escucha{esc("a", "T", "Hoy", HASTA-10)}}
	if tarjeta := calculadora(t).Estacional(d, filtro()); tarjeta != nil {
		t.Errorf("Estacional = %+v, se esperaba nil", tarjeta)
	}
}

// --- apertura ---

// datosApertura arma cuatro meses buenos y uno flojo.
func datosApertura(t *testing.T) *almacen.Datos {
	t.Helper()
	d := &almacen.Datos{}
	mete := func(mes time.Month, artista string, n int) {
		d.Escuchas = append(d.Escuchas,
			repetir(esc("g", "T", artista, enMadrid(t, 2024, mes, 10, 12)), n)...)
	}
	mete(time.January, "Uno", 9) // mes flojo: no llega a diez escuchas
	mete(time.February, "Uno", 10)
	mete(time.March, "Uno", 10)
	mete(time.April, "Uno", 5)
	mete(time.April, "Dos", 5)
	for _, artista := range []string{"Uno", "Dos", "Tres", "Cuatro"} {
		mete(time.May, artista, 3)
	}
	// Junio reparte 5/4/3: la entropía ya no es redonda.
	mete(time.June, "Uno", 5)
	mete(time.June, "Dos", 4)
	mete(time.June, "Tres", 3)
	return d
}

func TestAperturaEntropiaSerieYRumbo(t *testing.T) {
	tarjeta := calculadora(t).Apertura(datosApertura(t), filtroAmplio())
	if tarjeta == nil {
		t.Fatal("Apertura devolvió nil")
	}
	meses := make([]string, 0, len(tarjeta.Datos))
	bits := make([]float64, 0, len(tarjeta.Datos))
	for i := range tarjeta.Datos {
		f := fila(t, *tarjeta, i)
		meses = append(meses, f["mes"].(string))
		bits = append(bits, f["bits"].(float64))
	}
	if !reflect.DeepEqual(meses, []string{"2024-02", "2024-03", "2024-04", "2024-05", "2024-06"}) {
		t.Errorf("meses = %v (el flojo no debería salir)", meses)
	}
	if !reflect.DeepEqual(bits, []float64{0, 0, 1, 2, 1.55}) {
		t.Errorf("bits = %v, se esperaban [0 0 1 2 1.55]", bits)
	}
	ultima := fila(t, *tarjeta, 3)
	if ultima["artistas"] != 4.0 || ultima["plays"] != 12.0 {
		t.Errorf("artistas/plays del último mes = %v/%v", ultima["artistas"], ultima["plays"])
	}
	if tarjeta.Texto != "Tu variedad se abre: 1.5 bits de entropía ahora frente "+
		"a 0.3 al principio. Más bits, más mundos." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

func TestRedondear2EsElRoundDePython(t *testing.T) {
	// Los empates aparentes: multiplicar por 100 los convierte en un medio
	// exacto y los tira al par, pero en el doble original no lo son y Python
	// los sube. Valores comprobados con el intérprete.
	casos := []struct{ x, esperado float64 }{
		{0.005, 0.01}, {0.015, 0.01}, {0.025, 0.03}, {0.065, 0.07},
		{0.075, 0.07}, {0.085, 0.09}, {2.675, 2.67}, {-0.005, -0.01},
	}
	for _, caso := range casos {
		if got := redondear2(caso.x); got != caso.esperado {
			t.Errorf("redondear2(%v) = %v, Python da %v", caso.x, got, caso.esperado)
		}
	}
	// Y los casos corrientes, que ningún arreglo puede estropear.
	for _, caso := range []struct{ x, esperado float64 }{
		{0, 0}, {1, 1}, {0.125, 0.12}, {1.5545849650706547, 1.55},
		{1.5849625007211563, 1.58},
	} {
		if got := redondear2(caso.x); got != caso.esperado {
			t.Errorf("redondear2(%v) = %v, se esperaba %v", caso.x, got, caso.esperado)
		}
	}
}

func TestAperturaConMenosDeTresMesesDevuelveNil(t *testing.T) {
	d := datosApertura(t)
	d.Escuchas = d.Escuchas[:9+10+10] // enero flojo, febrero y marzo
	if tarjeta := calculadora(t).Apertura(d, filtroAmplio()); tarjeta != nil {
		t.Errorf("Apertura con dos meses = %+v, se esperaba nil", tarjeta)
	}
}

// --- one hit ---

// datosOneHit da a un artista n temas distintos, el primero con maximo plays.
func datosOneHit(artista string, temas, maximo int) []almacen.Escucha {
	filas := repetir(esc("g", artista+" 1", artista, BASE), maximo)
	for i := 2; i <= temas; i++ {
		filas = append(filas, esc("g", fmt.Sprintf("%s %d", artista, i), artista, BASE))
	}
	return filas
}

func TestOneHitExigeDoceTemasYSetentaPorCiento(t *testing.T) {
	d := &almacen.Datos{}
	d.Escuchas = append(d.Escuchas, datosOneHit("Grande", 14, 10)...) // 1000 >= 980
	d.Escuchas = append(d.Escuchas, datosOneHit("Acapara", 12, 9)...) // 900 >= 840
	d.Escuchas = append(d.Escuchas, datosOneHit("Justito", 13, 9)...) // 900 < 910 (69,2 %)
	d.Escuchas = append(d.Escuchas, datosOneHit("Reparte", 12, 8)...) // 800 < 840
	d.Escuchas = append(d.Escuchas, datosOneHit("Corto", 11, 11)...)  // menos de 12 temas
	d.Escuchas = append(d.Escuchas, datosOneHit("Various Artists", 20, 20)...)

	tarjeta := calculadora(t).OneHit(d, filtro())
	if tarjeta == nil {
		t.Fatal("OneHit devolvió nil")
	}
	// Orden por total descendente.
	if got := artistas(t, tarjeta); !reflect.DeepEqual(got, []string{"Grande", "Acapara"}) {
		t.Errorf("artistas = %v, se esperaban [Grande Acapara]", got)
	}
	primera := fila(t, *tarjeta, 1)
	if primera["total"] != 12.0 || primera["maximo"] != 9.0 || primera["titulo"] != "Acapara 1" {
		t.Errorf("total/maximo/titulo = %v/%v/%v",
			primera["total"], primera["maximo"], primera["titulo"])
	}
	if tarjeta.Texto != "Para ti, Grande ES 'Grande 1': un solo tema acapara "+
		"casi todas sus escuchas. Quizá el resto de su obra esconda otro igual." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

// --- fidelidad álbum ---

// datosFidelidad da a un álbum n temas distintos, cada uno con dos escuchas.
func datosFidelidad(artista, album string, temas int) []almacen.Escucha {
	filas := make([]almacen.Escucha, 0, temas*2)
	for i := 1; i <= temas; i++ {
		e := esc(fmt.Sprintf("%s-%d", album, i), fmt.Sprintf("Tema %d", i), artista, BASE)
		e.Album = album
		filas = append(filas, e, e)
	}
	return filas
}

func TestFidelidadAlbumExigeSeisTemasDistintos(t *testing.T) {
	d := &almacen.Datos{}
	d.Escuchas = append(d.Escuchas, datosFidelidad("Fiel", "Entero", 7)...)
	d.Escuchas = append(d.Escuchas, datosFidelidad("Medio", "A medias", 6)...)
	d.Escuchas = append(d.Escuchas, datosFidelidad("Poco", "Suelto", 5)...)
	d.Escuchas = append(d.Escuchas, datosFidelidad("Various Artists", "Recopilatorio", 9)...)
	d.Escuchas = append(d.Escuchas, datosFidelidad("Sin disco", "", 9)...)

	tarjeta := calculadora(t).FidelidadAlbum(d, filtro())
	if tarjeta == nil {
		t.Fatal("FidelidadAlbum devolvió nil")
	}
	if got := artistas(t, tarjeta); !reflect.DeepEqual(got, []string{"Fiel", "Medio"}) {
		t.Errorf("artistas = %v, se esperaban [Fiel Medio]", got)
	}
	primera := fila(t, *tarjeta, 0)
	if primera["plays"] != 14.0 || primera["temas_distintos"] != 7.0 {
		t.Errorf("plays/temas_distintos = %v/%v", primera["plays"], primera["temas_distintos"])
	}
	if tarjeta.Texto != "Los álbumes que escuchas como se escuchaba antes: "+
		"enteros y muchas veces. Fiel — Entero encabeza la lista." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

// --- sello / país ---

func datosRaices() *almacen.Datos {
	d := &almacen.Datos{
		Pistas: []almacen.Pista{{ItemID: 1, GUID: "g1", Titulo: "T", AlbumID: p(50)}},
		Etiquetas: []almacen.Etiqueta{
			{TipoItem: 8, ItemID: 60, Clase: "genero", Valor: "Fuera"},
		},
	}
	for _, sello := range []string{"ECM", "Fonal", "Gong", "Harmonia", "Impulse", "Jazzland"} {
		d.Etiquetas = append(d.Etiquetas,
			almacen.Etiqueta{TipoItem: 9, ItemID: 50, Clase: "sello", Valor: sello})
	}
	for _, pais := range []string{"Noruega", "Oman", "Peru", "Qatar", "Rusia", "Suecia"} {
		d.Etiquetas = append(d.Etiquetas,
			almacen.Etiqueta{TipoItem: 8, ItemID: 60, Clase: "pais", Valor: pais})
	}
	d.Escuchas = repetir(conArtistaID(esc("g1", "T", "Autor", BASE), 60), 3)
	return d
}

func TestSelloPaisDecadaSacaLasDosClasesEnOrden(t *testing.T) {
	tarjeta := calculadora(t).SelloPaisDecada(datosRaices(), filtroAmplio())
	if tarjeta == nil {
		t.Fatal("SelloPaisDecada devolvió nil")
	}
	clases := make([]string, 0, len(tarjeta.Datos))
	for i := range tarjeta.Datos {
		clases = append(clases, fila(t, *tarjeta, i)["clase"].(string))
	}
	if !reflect.DeepEqual(clases, []string{"sello", "pais"}) {
		t.Errorf("clases = %v, se esperaban [sello pais]", clases)
	}
	// De los seis sellos del álbum solo se guardan los cinco primeros.
	top := fila(t, *tarjeta, 0)["top"].([]any)
	if len(top) != 5 || top[0].(map[string]any)["clave"] != "ECM" ||
		top[0].(map[string]any)["n"] != 3.0 {
		t.Errorf("top del sello = %v", top)
	}
	if tarjeta.Texto != "De dónde viene lo que suena: ECM (sello) y Noruega (pais)." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

func TestSelloPaisDecadaSinSelloSoloSacaElPais(t *testing.T) {
	d := datosRaices()
	d.Pistas = nil
	tarjeta := calculadora(t).SelloPaisDecada(d, filtroAmplio())
	if tarjeta == nil {
		t.Fatal("SelloPaisDecada devolvió nil")
	}
	if len(tarjeta.Datos) != 1 || fila(t, *tarjeta, 0)["clase"] != "pais" {
		t.Errorf("datos = %v, se esperaba solo el país", tarjeta.Datos)
	}
	if tarjeta.Texto != "De dónde viene lo que suena: Noruega (pais)." {
		t.Errorf("texto = %q", tarjeta.Texto)
	}
}

func TestTopeDeFilasPorTarjeta(t *testing.T) {
	// Más de Limite artistas abandonados: la tarjeta corta en 120.
	d := &almacen.Datos{}
	for i := 0; i < Limite+5; i++ {
		d.Escuchas = append(d.Escuchas, repetir(
			esc("g", "T", fmt.Sprintf("Artista %03d", i), HASTA-SEISMeses-int64(i)-1), 20)...)
	}
	tarjeta := calculadora(t).Redescubre(d, filtro())
	if tarjeta == nil {
		t.Fatal("Redescubre devolvió nil")
	}
	if len(tarjeta.Datos) != Limite {
		t.Errorf("filas = %d, se esperaban %d", len(tarjeta.Datos), Limite)
	}
}
