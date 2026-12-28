// Migración de la base histórica de starsmusic al almacén de laudstats.
//
// La aplicación Python dejó en DATA_DIR/starsmusic.db las escuchas y el
// catálogo. Este paquete la lee una sola vez con `sqlite3` en modo lectura,
// comprueba tabla a tabla que lo convertido cuadra con el origen y, solo
// entonces, publica el almacén nuevo. Si algo no cuadra no se publica nada: es
// preferible repetir la migración entera a quedarse con la mitad.
//
// El fichero de origen nunca se toca ni se borra: solo se lee.
package migracion

import (
	"context"
	"fmt"
	"os"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// Consultador es lo que hace falta de sqlite.Ejecutor; las pruebas lo
// sustituyen.
type Consultador interface {
	Filas(ctx context.Context, base, sql string) ([]sqlite.Fila, error)
}

// Marcador es la clave de meta que deja la migración hecha.
const Marcador = "migrado_de"

// Tablas son las que se vuelcan, en el orden en que se leen y se cuentan. Es
// una función, no una variable global exportada (convención 14).
func Tablas() []string {
	return []string{
		"meta", "cuentas", "dispositivos", "secciones", "escuchas",
		"stats_plex", "artistas", "albumes", "pistas", "etiquetas",
		"similares", "ajustes",
	}
}

// Migrador vuelca una base de starsmusic en un almacén. Se construye con Nuevo.
type Migrador struct {
	consultador Consultador
	ruta        string // DATA_DIR/starsmusic.db
}

// Nuevo crea un Migrador sobre el origen y el consultador dados.
func Nuevo(c Consultador, ruta string) *Migrador {
	return &Migrador{consultador: c, ruta: ruta}
}

// Necesita es true solo si el fichero existe, el almacén está vacío y no lleva
// el marcador. No consulta nada.
func (m *Migrador) Necesita(d *almacen.Datos) bool {
	if _, err := os.Stat(m.ruta); err != nil {
		return false
	}
	if d == nil || d.Meta[Marcador] != "" || !d.Vacio() {
		return false
	}
	return true
}

// Resumen cuenta lo que se ha volcado, por tabla.
type Resumen struct {
	Ejecutada bool
	Filas     map[string]int
}

// Ejecutar lee el origen, comprueba los conteos y, solo si todo cuadra,
// construye los datos y los publica. Idempotente por Necesita.
func (m *Migrador) Ejecutar(ctx context.Context, a *almacen.Almacen) (Resumen, error) {
	if !m.Necesita(a.Datos()) {
		return Resumen{Ejecutada: false}, nil
	}

	d := almacen.DatosVacios()
	conteos := make(map[string]int, len(Tablas()))

	pasos := []func(context.Context) error{
		func(ctx context.Context) error { return m.volcarMeta(ctx, d, conteos) },
		pasoDe(m, "cuentas", convertirCuentas, &d.Cuentas, conteos),
		pasoDe(m, "dispositivos", convertirDispositivos, &d.Dispositivos, conteos),
		pasoDe(m, "secciones", convertirSecciones, &d.Secciones, conteos),
		pasoDe(m, "escuchas", convertirEscuchas, &d.Escuchas, conteos),
		pasoDe(m, "stats_plex", convertirStats, &d.Stats, conteos),
		pasoDe(m, "artistas", convertirArtistas, &d.Artistas, conteos),
		pasoDe(m, "albumes", convertirAlbumes, &d.Albumes, conteos),
		pasoDe(m, "pistas", convertirPistas, &d.Pistas, conteos),
		pasoDe(m, "etiquetas", convertirEtiquetas, &d.Etiquetas, conteos),
		pasoDe(m, "similares", convertirSimilares, &d.Similares, conteos),
		pasoDe(m, "ajustes", convertirAjustes, &d.Ajustes, conteos),
	}
	for _, paso := range pasos {
		if err := paso(ctx); err != nil {
			return Resumen{}, err
		}
	}

	d.Meta[Marcador] = m.ruta

	if err := a.Publicar(d); err != nil {
		return Resumen{}, err
	}
	return Resumen{Ejecutada: true, Filas: conteos}, nil
}

// leerFilas lee la tabla entera en orden de rowid. Cualquier error de lectura
// se envuelve con el nombre de la tabla y no publica nada (lo decide Ejecutar).
func (m *Migrador) leerFilas(ctx context.Context, tabla string) ([]sqlite.Fila, error) {
	filas, err := m.consultador.Filas(ctx, m.ruta, "SELECT * FROM "+tabla+" ORDER BY rowid")
	if err != nil {
		return nil, fmt.Errorf("migración abortada: %s: %w", tabla, err)
	}
	return filas, nil
}

// cuadra comprueba que el conteo del origen coincide con lo convertido. Se
// comparan cifras entre sí: ninguna va escrita en el código.
func (m *Migrador) cuadra(ctx context.Context, tabla string, convertidas int) error {
	filas, err := m.consultador.Filas(ctx, m.ruta, "SELECT COUNT(*) AS n FROM "+tabla)
	if err != nil {
		return fmt.Errorf("migración abortada: %s: %w", tabla, err)
	}
	if len(filas) == 0 {
		return fmt.Errorf("migración abortada: %s: sin conteo", tabla)
	}
	origen, ok := sqlite.Entero(filas[0], "n")
	if !ok {
		return fmt.Errorf("migración abortada: %s: sin conteo", tabla)
	}
	if origen != int64(convertidas) {
		return fmt.Errorf("migración abortada: %s: origen %d, convertidas %d", tabla, origen, convertidas)
	}
	return nil
}

// volcar lee una tabla, la convierte y comprueba el conteo. Devuelve las filas
// convertidas y cuántas son.
func volcar[T any](ctx context.Context, m *Migrador, tabla string, convertir func([]sqlite.Fila) []T) ([]T, int, error) {
	filas, err := m.leerFilas(ctx, tabla)
	if err != nil {
		return nil, 0, err
	}
	convertidas := convertir(filas)
	if err := m.cuadra(ctx, tabla, len(convertidas)); err != nil {
		return nil, 0, err
	}
	return convertidas, len(convertidas), nil
}

// pasoDe arma un paso de Ejecutar: vuelca la tabla y deja el resultado en
// destino y su conteo en conteos. El nombre de la tabla se escribe una sola vez.
func pasoDe[T any](m *Migrador, tabla string, convertir func([]sqlite.Fila) []T, destino *[]T, conteos map[string]int) func(context.Context) error {
	return func(ctx context.Context) error {
		convertidas, n, err := volcar(ctx, m, tabla, convertir)
		if err != nil {
			return err
		}
		*destino = convertidas
		conteos[tabla] = n
		return nil
	}
}

// volcarMeta es el paso de meta, que no es una lista. Cuenta las filas con
// clave presente: sin clave no hay entrada que guardar.
func (m *Migrador) volcarMeta(ctx context.Context, d *almacen.Datos, conteos map[string]int) error {
	const tabla = "meta"
	filas, err := m.leerFilas(ctx, tabla)
	if err != nil {
		return err
	}
	meta, n := convertirMeta(filas)
	if err := m.cuadra(ctx, tabla, n); err != nil {
		return err
	}
	d.Meta = meta
	conteos[tabla] = n
	return nil
}

// textoDe devuelve el texto de una columna, o "" si falta o no es texto.
func textoDe(f sqlite.Fila, clave string) string {
	v, _ := sqlite.Texto(f, clave)
	return v
}

// enteroDe devuelve el entero de una columna, o 0 si falta o no es entero.
func enteroDe(f sqlite.Fila, clave string) int64 {
	v, _ := sqlite.Entero(f, clave)
	return v
}

// enteroOpcional devuelve un puntero al entero, o nil si falta o es nulo.
func enteroOpcional(f sqlite.Fila, clave string) *int64 {
	if v, ok := sqlite.Entero(f, clave); ok {
		return &v
	}
	return nil
}

// realOpcional devuelve un puntero al decimal, o nil si falta o es nulo.
func realOpcional(f sqlite.Fila, clave string) *float64 {
	if v, ok := sqlite.Real(f, clave); ok {
		return &v
	}
	return nil
}

// textoOpcional devuelve un puntero al texto, o nil si falta o es nulo.
func textoOpcional(f sqlite.Fila, clave string) *string {
	if v, ok := sqlite.Texto(f, clave); ok {
		return &v
	}
	return nil
}

// convertirMeta arma el mapa de meta con las claves que traigan clave. Una fila
// sin clave no se puede guardar y se salta (el conteo la detecta).
func convertirMeta(filas []sqlite.Fila) (map[string]string, int) {
	meta := make(map[string]string, len(filas))
	n := 0
	for _, f := range filas {
		clave, ok := sqlite.Texto(f, "clave")
		if !ok {
			continue
		}
		meta[clave] = textoDe(f, "valor")
		n++
	}
	return meta, n
}

// convertirCuentas convierte la tabla cuentas: id obligatorio; nombre nil → "".
func convertirCuentas(filas []sqlite.Fila) []almacen.Cuenta {
	convertidas := make([]almacen.Cuenta, 0, len(filas))
	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Cuenta{ID: id, Nombre: textoDe(f, "nombre")})
	}
	return convertidas
}

// convertirDispositivos convierte dispositivos: id obligatorio; los tres textos
// nil → "".
func convertirDispositivos(filas []sqlite.Fila) []almacen.Dispositivo {
	convertidas := make([]almacen.Dispositivo, 0, len(filas))
	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Dispositivo{
			ID:            id,
			Identificador: textoDe(f, "identificador"),
			Nombre:        textoDe(f, "nombre"),
			Plataforma:    textoDe(f, "plataforma"),
		})
	}
	return convertidas
}

// convertirSecciones convierte secciones: id obligatorio; nombre nil → "".
func convertirSecciones(filas []sqlite.Fila) []almacen.Seccion {
	convertidas := make([]almacen.Seccion, 0, len(filas))
	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Seccion{ID: id, Nombre: textoDe(f, "nombre")})
	}
	return convertidas
}

// convertirEscuchas convierte escuchas: cuenta, guid y escuchado_en son
// obligatorios; indice, disco, dispositivo, duracion_ms e item_id son nulos
// posibles. ArtistaID no existe en el origen y queda nil.
func convertirEscuchas(filas []sqlite.Fila) []almacen.Escucha {
	convertidas := make([]almacen.Escucha, 0, len(filas))
	for _, f := range filas {
		cuenta, ok := sqlite.Entero(f, "cuenta")
		if !ok {
			continue
		}
		guid, ok := sqlite.Texto(f, "guid")
		if !ok {
			continue
		}
		escuchado, ok := sqlite.Entero(f, "escuchado_en")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Escucha{
			Cuenta:      cuenta,
			Seccion:     enteroDe(f, "seccion"),
			GUID:        guid,
			Titulo:      textoDe(f, "titulo"),
			Album:       textoDe(f, "album"),
			Artista:     textoDe(f, "artista"),
			Indice:      enteroOpcional(f, "indice"),
			Disco:       enteroOpcional(f, "disco"),
			EscuchadoEn: escuchado,
			Dispositivo: enteroOpcional(f, "dispositivo"),
			DuracionMS:  enteroOpcional(f, "duracion_ms"),
			ItemID:      enteroOpcional(f, "item_id"),
		})
	}
	return convertidas
}

// convertirStats convierte stats_plex: cuenta, dispositivo, lapso, en y tipo
// son obligatorios; conteo y duracion_s son nulos posibles.
func convertirStats(filas []sqlite.Fila) []almacen.Stat {
	convertidas := make([]almacen.Stat, 0, len(filas))
	for _, f := range filas {
		cuenta, ok := sqlite.Entero(f, "cuenta")
		if !ok {
			continue
		}
		dispositivo, ok := sqlite.Entero(f, "dispositivo")
		if !ok {
			continue
		}
		lapso, ok := sqlite.Entero(f, "lapso")
		if !ok {
			continue
		}
		en, ok := sqlite.Entero(f, "en")
		if !ok {
			continue
		}
		tipo, ok := sqlite.Entero(f, "tipo")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Stat{
			Cuenta:      cuenta,
			Dispositivo: dispositivo,
			Lapso:       lapso,
			En:          en,
			Tipo:        tipo,
			Conteo:      enteroOpcional(f, "conteo"),
			DuracionS:   enteroOpcional(f, "duracion_s"),
		})
	}
	return convertidas
}

// convertirArtistas convierte artistas: item_id obligatorio; guid, seccion y
// nombre se quedan en su valor por defecto si faltan.
func convertirArtistas(filas []sqlite.Fila) []almacen.Artista {
	convertidas := make([]almacen.Artista, 0, len(filas))
	for _, f := range filas {
		itemID, ok := sqlite.Entero(f, "item_id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Artista{
			ItemID:  itemID,
			GUID:    textoDe(f, "guid"),
			Seccion: enteroDe(f, "seccion"),
			Nombre:  textoDe(f, "nombre"),
		})
	}
	return convertidas
}

// convertirAlbumes convierte albumes: item_id obligatorio; artista_id, anyo y
// artista_nombre son nulos posibles.
func convertirAlbumes(filas []sqlite.Fila) []almacen.Album {
	convertidas := make([]almacen.Album, 0, len(filas))
	for _, f := range filas {
		itemID, ok := sqlite.Entero(f, "item_id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Album{
			ItemID:        itemID,
			GUID:          textoDe(f, "guid"),
			Seccion:       enteroDe(f, "seccion"),
			Titulo:        textoDe(f, "titulo"),
			ArtistaID:     enteroOpcional(f, "artista_id"),
			Anyo:          enteroOpcional(f, "anyo"),
			ArtistaNombre: textoOpcional(f, "artista_nombre"),
		})
	}
	return convertidas
}

// convertirPistas convierte pistas: item_id obligatorio; album_id, indice y
// duracion_ms son nulos posibles.
func convertirPistas(filas []sqlite.Fila) []almacen.Pista {
	convertidas := make([]almacen.Pista, 0, len(filas))
	for _, f := range filas {
		itemID, ok := sqlite.Entero(f, "item_id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Pista{
			ItemID:     itemID,
			GUID:       textoDe(f, "guid"),
			Seccion:    enteroDe(f, "seccion"),
			Titulo:     textoDe(f, "titulo"),
			AlbumID:    enteroOpcional(f, "album_id"),
			Indice:     enteroOpcional(f, "indice"),
			DuracionMS: enteroOpcional(f, "duracion_ms"),
		})
	}
	return convertidas
}

// convertirEtiquetas convierte etiquetas: tipo_item e item_id obligatorios;
// clase y valor nil → "".
func convertirEtiquetas(filas []sqlite.Fila) []almacen.Etiqueta {
	convertidas := make([]almacen.Etiqueta, 0, len(filas))
	for _, f := range filas {
		tipoItem, ok := sqlite.Entero(f, "tipo_item")
		if !ok {
			continue
		}
		itemID, ok := sqlite.Entero(f, "item_id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Etiqueta{
			TipoItem: tipoItem,
			ItemID:   itemID,
			Clase:    textoDe(f, "clase"),
			Valor:    textoDe(f, "valor"),
		})
	}
	return convertidas
}

// convertirSimilares convierte similares: artista_id obligatorio; similar
// nil → "".
func convertirSimilares(filas []sqlite.Fila) []almacen.Similar {
	convertidas := make([]almacen.Similar, 0, len(filas))
	for _, f := range filas {
		artistaID, ok := sqlite.Entero(f, "artista_id")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Similar{ArtistaID: artistaID, Similar: textoDe(f, "similar")})
	}
	return convertidas
}

// convertirAjustes convierte ajustes: cuenta y guid obligatorios; rating,
// visto_n, saltos, ultimo_visto y ultimo_salto son nulos posibles.
func convertirAjustes(filas []sqlite.Fila) []almacen.Ajuste {
	convertidas := make([]almacen.Ajuste, 0, len(filas))
	for _, f := range filas {
		cuenta, ok := sqlite.Entero(f, "cuenta")
		if !ok {
			continue
		}
		guid, ok := sqlite.Texto(f, "guid")
		if !ok {
			continue
		}
		convertidas = append(convertidas, almacen.Ajuste{
			Cuenta:      cuenta,
			GUID:        guid,
			Tipo:        enteroDe(f, "tipo"),
			Rating:      realOpcional(f, "rating"),
			VistoN:      enteroOpcional(f, "visto_n"),
			Saltos:      enteroOpcional(f, "saltos"),
			UltimoVisto: enteroOpcional(f, "ultimo_visto"),
			UltimoSalto: enteroOpcional(f, "ultimo_salto"),
		})
	}
	return convertidas
}
