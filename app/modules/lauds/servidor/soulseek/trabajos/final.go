package trabajos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// Constantes del paso final.
const (
	bytesCabecera      = 12   // lo que se lee de cada fichero para comprobar su formato
	maxCopias          = 99   // «Nombre (99)» es la última carpeta que se prueba
	pistaSinNumero     = 9999 // orden de una pista sin número reconocible
	permisosCarpeta    = 0o755
	sufijoTemporal     = ".lauds-tmp" // carpeta hermana donde se copia entre volúmenes
	nombrePortada      = "cover"
	mimeJPEG           = "image/jpeg"
	mimePNG            = "image/png"
	mascaraSincroniaMP = 0xE0
)

// verificar comprueba tamaño y cabecera de cada fichero (paso 6).
func (g *Gestor) verificar(ctx context.Context, r *registro) error {
	if !g.estadoDePaso(ctx, r, Verificando) {
		return ctx.Err()
	}
	v := g.ver(r)
	for _, f := range v.Ficheros {
		if motivo := comprobarFichero(f); motivo != "" {
			return &abandono{motivo}
		}
	}
	g.mu.Lock()
	g.apuntarOk(r.Fuente.Usuario)
	g.mu.Unlock()
	return nil
}

// comprobarFichero devuelve el motivo del rechazo, o "" si el fichero está bien.
func comprobarFichero(f ficheroLista) string {
	nombre := filepath.Base(f.RutaLocal)
	info, err := os.Stat(f.RutaLocal)
	if err != nil {
		return fmt.Sprintf("%s no se descargó (%v)", nombre, err)
	}
	if f.Tamano >= 0 && info.Size() != f.Tamano {
		return fmt.Sprintf("%s mide %d bytes y se anunciaron %d", nombre, info.Size(), f.Tamano)
	}
	ext := puntuacion.Extension(nombre)
	if !tieneCabecera(ext) {
		return ""
	}
	cab, err := leerCabecera(f.RutaLocal)
	if err != nil {
		return fmt.Sprintf("%s no se pudo leer (%v)", nombre, err)
	}
	if !cabeceraValida(ext, cab) {
		return fmt.Sprintf("%s no es un %s válido", nombre, strings.ToUpper(ext))
	}
	return ""
}

func tieneCabecera(ext string) bool {
	switch ext {
	case "flac", "mp3", "ogg", "oga", "opus", "wav", "m4a", "aac", "alac", "mp4":
		return true
	}
	return false
}

func leerCabecera(ruta string) ([]byte, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cab := make([]byte, bytesCabecera)
	n, err := io.ReadFull(f, cab)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return cab[:n], nil
}

// cabeceraValida aplica la tabla de cabeceras del contrato.
func cabeceraValida(ext string, cab []byte) bool {
	switch ext {
	case "flac":
		return bytes.HasPrefix(cab, []byte("fLaC")) || bytes.HasPrefix(cab, []byte("ID3"))
	case "mp3":
		return bytes.HasPrefix(cab, []byte("ID3")) ||
			(len(cab) >= 2 && cab[0] == 0xFF && cab[1]&mascaraSincroniaMP == mascaraSincroniaMP)
	case "ogg", "oga", "opus":
		return bytes.HasPrefix(cab, []byte("OggS"))
	case "wav":
		return bytes.HasPrefix(cab, []byte("RIFF"))
	case "m4a", "aac", "alac", "mp4":
		return len(cab) >= 8 && string(cab[4:8]) == "ftyp"
	}
	return true
}

// mover lleva la carpeta del trabajo a Destino/NombreCarpeta (paso 7). El
// nombre final se fija y se guarda en RutaFinal antes de mover, y todo el paso
// va bajo muMover para que dos trabajos no elijan el mismo nombre. Nunca se
// borra ni se sobrescribe nada que ya esté en la biblioteca.
func (g *Gestor) mover(ctx context.Context, r *registro) error {
	if !g.estadoDePaso(ctx, r, Moviendo) {
		return ctx.Err()
	}
	g.muMover.Lock()
	defer g.muMover.Unlock()
	v := g.ver(r)
	origen := carpetaTrabajo(&v)
	final := v.Trabajo.RutaFinal
	if final != "" {
		// Reanudación: el movimiento pudo quedar hecho, a medias o sin empezar.
		borrarTemporal(final + sufijoTemporal)
		if !existe(origen) && existe(final) {
			return nil
		}
		if existe(final) {
			return fmt.Errorf("No se pudo mover el disco a %s: esa carpeta ya existe y el origen %s sigue ahí; revísalas y reintenta", final, origen)
		}
	} else {
		var err error
		if final, err = g.elegirFinal(v); err != nil {
			return err
		}
		if !g.cambiar(ctx, r, func(r *registro) { r.Trabajo.RutaFinal = final }) {
			return ctx.Err()
		}
	}
	creado, err := g.llevar(ctx, origen, final)
	if err == nil {
		return nil
	}
	if !creado {
		g.registrar(r, func(r *registro) { r.Trabajo.RutaFinal = "" })
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("No se pudo mover el disco a %s: %w", final, err)
}

// elegirFinal comprueba el destino y da la carpeta final libre. El destino se
// revalida con las carpetas de música del momento, no solo con lo que se
// comprobó al crear el trabajo.
func (g *Gestor) elegirFinal(v registro) (string, error) {
	if err := g.comprobarDestino(v.Trabajo.Destino); err != nil {
		return "", fmt.Errorf("La carpeta de destino %s ya no está en tus carpetas de música: %w", v.Trabajo.Destino, err)
	}
	if info, err := os.Stat(v.Trabajo.Destino); err != nil || !info.IsDir() {
		return "", fmt.Errorf("La carpeta de destino ya no existe: %s", v.Trabajo.Destino)
	}
	return nombreLibre(v.Trabajo.Destino, v.Trabajo.NombreCarpeta)
}

// llevar mueve origen a final: rename y, solo si cruza de volumen, copia. Dice
// si final existe por obra suya, para que el llamante sepa si puede descartarlo.
func (g *Gestor) llevar(ctx context.Context, origen, final string) (creado bool, err error) {
	if existe(final) {
		return false, errors.New("la carpeta ya existe")
	}
	err = g.renombrar(origen, final)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, errCruce) {
		return false, err
	}
	return copiarYBorrar(ctx, origen, final)
}

// nombreLibre devuelve destino/nombre, o destino/nombre (2), (3)… la primera que no existe.
func nombreLibre(destino, nombre string) (string, error) {
	candidata := filepath.Join(destino, nombre)
	if !existe(candidata) {
		return candidata, nil
	}
	for n := 2; n <= maxCopias; n++ {
		candidata = filepath.Join(destino, fmt.Sprintf("%s (%d)", nombre, n))
		if !existe(candidata) {
			return candidata, nil
		}
	}
	return "", fmt.Errorf("Hay demasiadas carpetas llamadas %s en el destino", nombre)
}

func existe(ruta string) bool {
	_, err := os.Lstat(ruta)
	return err == nil
}

// borrarTemporal borra una carpeta temporal de copia (nunca la final). Un
// fallo va al log.
func borrarTemporal(ruta string) {
	if err := os.RemoveAll(ruta); err != nil {
		log.Printf("soulseek: no se pudo borrar el temporal %s: %v", ruta, err)
	}
}

// copiarYBorrar copia el árbol a final+sufijoTemporal, lo renombra a final y
// solo entonces borra el origen. Si algo falla borra solo el temporal. final no
// se toca nunca si ya existe.
func copiarYBorrar(ctx context.Context, origen, final string) (creado bool, err error) {
	if existe(final) {
		return false, errors.New("la carpeta ya existe y no se toca")
	}
	temporal := final + sufijoTemporal
	borrarTemporal(temporal)
	if err := copiarArbol(ctx, origen, temporal); err != nil {
		borrarTemporal(temporal)
		return false, err
	}
	if existe(final) {
		borrarTemporal(temporal)
		return false, errors.New("la carpeta apareció mientras se copiaba")
	}
	if err := os.Rename(temporal, final); err != nil {
		borrarTemporal(temporal)
		return false, err
	}
	if err := os.RemoveAll(origen); err != nil {
		log.Printf("soulseek: se copió a %s pero no se pudo borrar el origen %s: %v", final, origen, err)
	}
	return true, nil
}

// copiarArbol copia origen en destino, que no debe existir. Se detiene entre
// ficheros si ctx se cancela.
func copiarArbol(ctx context.Context, origen, destino string) error {
	if err := os.Mkdir(destino, permisosCarpeta); err != nil {
		return err
	}
	return filepath.WalkDir(origen, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(origen, ruta)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		objetivo := filepath.Join(destino, rel)
		if d.IsDir() {
			return os.MkdirAll(objetivo, permisosCarpeta)
		}
		return copiarFichero(ruta, objetivo)
	})
}

func copiarFichero(origen, destino string) error {
	info, err := os.Stat(origen)
	if err != nil {
		return err
	}
	entrada, err := os.Open(origen)
	if err != nil {
		return err
	}
	defer entrada.Close()
	salida, err := os.OpenFile(destino, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	n, err := io.Copy(salida, entrada)
	// Tras la copia se borra el origen: los datos deben estar ya en el disco.
	if err == nil {
		err = salida.Sync()
	}
	if cerr := salida.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != info.Size() {
		return fmt.Errorf("%s: se copiaron %d bytes de %d", filepath.Base(origen), n, info.Size())
	}
	return nil
}

// ficheroDeDisco es un fichero de la carpeta final, con su orden de etiquetado.
type ficheroDeDisco struct {
	ruta    string
	carpeta string // relativa a la carpeta final
	nombre  string
	numero  int
}

// etiquetar escribe las etiquetas de MusicBrainz y pone la carátula (paso 8).
func (g *Gestor) etiquetar(ctx context.Context, r *registro) error {
	if !g.estadoDePaso(ctx, r, Etiquetando) {
		return ctx.Err()
	}
	v := g.ver(r)
	if v.Trabajo.RGMBID == "" {
		return nil
	}
	if g.ajustes().SoulseekEtiquetar && g.o.MusicBrainz != nil {
		if err := g.escribirEtiquetas(ctx, v); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	g.ponerCaratula(ctx, v)
	return nil
}

// escribirEtiquetas pone las etiquetas si las pistas casan en número.
func (g *Gestor) escribirEtiquetas(ctx context.Context, v registro) error {
	d, err := g.o.MusicBrainz.Disco(ctx, v.Trabajo.RGMBID)
	if err != nil {
		log.Printf("soulseek: no se etiqueta %s: MusicBrainz no dio el disco: %v", v.Trabajo.RGMBID, err)
		return nil
	}
	audio, err := g.audioDe(v.Trabajo.RutaFinal)
	if err != nil {
		return err
	}
	if len(audio) != len(d.Pistas) {
		log.Printf("soulseek: no se etiqueta %s: hay %d ficheros de audio y MusicBrainz tiene %d pistas",
			v.Trabajo.RutaFinal, len(audio), len(d.Pistas))
		return nil
	}
	for i, f := range audio {
		if !etiquetas.Editable(f.ruta) {
			log.Printf("soulseek: %s no admite etiquetas y se deja como está", f.nombre)
			continue
		}
		if err := g.o.Etiquetas.Escribir(f.ruta, cambiosDe(v, d, d.Pistas[i])); err != nil {
			return fmt.Errorf("No se pudo etiquetar %s: %w", f.nombre, err)
		}
	}
	return nil
}

// artistaDeRecopilatorio da el artista del álbum y la marca de recopilatorio:
// si el disco es de varios, «Various Artists» y la marca puesta; si no, el
// artista tal cual y la marca quitada. La comparten el etiquetado de un trabajo
// procesado y el de MusicBrainz.
func artistaDeRecopilatorio(artista string, varios bool) (string, bool) {
	if varios {
		return procesado.ArtistaVarios, true
	}
	return artista, false
}

// cambiosDe arma los cambios de etiquetas de una pista a partir del disco y la
// pista de MusicBrainz. Un disco de varios artistas lleva «Various Artists»
// como artista del álbum y la marca de recopilatorio; uno normal la quita.
func cambiosDe(v registro, d musicbrainz.DiscoMB, p musicbrainz.PistaMB) etiquetas.Cambios {
	artistaDisco, compilacion := artistaDeRecopilatorio(d.Artista, esRecopilatorioMB(d))
	c := etiquetas.Cambios{
		NumeroDisco: &p.Disco, NumeroPista: &p.Numero, Titulo: &p.Titulo, Artista: &p.Artista,
		Disco: &d.Titulo, ArtistaDisco: &artistaDisco,
		MBIDGrupo: &v.Trabajo.RGMBID, MBIDEdicion: &d.MBIDEdicion,
		MBIDGrabacion: &p.MBIDGrabacion, MBIDPista: &p.MBIDPista, MBIDArtistaDisco: &d.MBIDArtistaDisco,
		Compilacion: &compilacion,
	}
	if d.Anio > 0 {
		c.Anio = &d.Anio
	}
	return c
}

// esRecopilatorioMB dice si la edición de MusicBrainz es de varios artistas: el
// artista del álbum es un alias de varios o lleva el MBID de «Various Artists».
func esRecopilatorioMB(d musicbrainz.DiscoMB) bool {
	return procesado.EsVariosArtistas(d.Artista) || d.MBIDArtistaDisco == etiquetas.MBIDVariosArtistas
}

// audioDe lista los ficheros de audio de la carpeta, en el orden de etiquetado:
// carpeta relativa, número de pista y nombre.
func (g *Gestor) audioDe(raiz string) ([]ficheroDeDisco, error) {
	var audio []ficheroDeDisco
	err := filepath.WalkDir(raiz, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !puntuacion.EsAudio(puntuacion.Extension(d.Name())) {
			return nil
		}
		rel, _ := filepath.Rel(raiz, filepath.Dir(ruta))
		audio = append(audio, ficheroDeDisco{ruta: ruta, carpeta: rel, nombre: d.Name(), numero: g.numeroDe(ruta, d.Name())})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("No se pudo recorrer %s: %w", raiz, err)
	}
	sort.SliceStable(audio, func(i, j int) bool {
		a, b := audio[i], audio[j]
		if a.carpeta != b.carpeta {
			return a.carpeta < b.carpeta
		}
		if a.numero != b.numero {
			return a.numero < b.numero
		}
		return a.nombre < b.nombre
	})
	return audio, nil
}

// numeroDe es el número de pista de la etiqueta, o el del nombre, o pistaSinNumero.
func (g *Gestor) numeroDe(ruta, nombre string) int {
	if e, err := g.o.Etiquetas.Leer(ruta); err == nil && e.NumeroPista > 0 {
		return e.NumeroPista
	}
	if n := puntuacion.NumeroDePista(nombre); n > 0 {
		return n
	}
	return pistaSinNumero
}

// ponerCaratula descarga cover.jpg si el disco no tiene ninguna imagen. Un
// error va al log y no falla el trabajo.
func (g *Gestor) ponerCaratula(ctx context.Context, v registro) {
	if g.o.MusicBrainz == nil || g.hayImagen(v.Trabajo.RutaFinal) {
		return
	}
	datos, mime, err := g.o.MusicBrainz.Portada(ctx, v.Trabajo.RGMBID, TamanoPortada)
	if err != nil {
		log.Printf("soulseek: sin carátula para %s: %v", v.Trabajo.RGMBID, err)
		return
	}
	nombre := nombrePortada + ".jpg"
	if mime == mimePNG {
		nombre = nombrePortada + ".png"
	}
	if err := disco.EscribirAtomicoLegible(filepath.Join(v.Trabajo.RutaFinal, nombre), datos); err != nil {
		log.Printf("soulseek: no se pudo guardar %s en %s: %v", nombre, v.Trabajo.RutaFinal, err)
	}
}

// hayImagen dice si la carpeta tiene un fichero de imagen o un audio con carátula incrustada.
func (g *Gestor) hayImagen(raiz string) bool {
	hay := false
	filepath.WalkDir(raiz, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil || hay || d.IsDir() {
			return nil
		}
		ext := puntuacion.Extension(d.Name())
		switch {
		case puntuacion.EsImagen(ext):
			hay = true
		case puntuacion.EsAudio(ext) && etiquetas.Editable(ruta):
			if e, err := g.o.Etiquetas.Leer(ruta); err == nil && e.Caratula {
				hay = true
			}
		}
		return nil
	})
	return hay
}

// escanear pide el escaneo parcial a Plex y espera a que el índice vea el disco (paso 9).
func (g *Gestor) escanear(ctx context.Context, r *registro) error {
	if !g.estadoDePaso(ctx, r, Escaneando) {
		return ctx.Err()
	}
	v := g.ver(r)
	secciones, err := g.o.Plex.Secciones(ctx, v.Servidor)
	if err != nil {
		return err
	}
	sec, ok := plexed.SeccionDeRuta(secciones, v.Trabajo.RutaFinal)
	if !ok {
		return fmt.Errorf("%s no está en ninguna sección de música de Plex", v.Trabajo.RutaFinal)
	}
	if _, err := g.o.Plex.EscanearCarpeta(ctx, v.Servidor, sec.ID, v.Trabajo.Destino); err != nil {
		return err
	}
	seccion := indice.Seccion{ID: sec.ID, Titulo: sec.Titulo, Ubicaciones: sec.Ubicaciones}
	clave, err := g.esperarIndice(ctx, v, seccion)
	if err != nil {
		return err
	}
	if clave != 0 {
		g.cambiar(ctx, r, func(r *registro) { r.Trabajo.ClaveDisco = clave })
	}
	g.programarRefrescoCaratula(v.Servidor, seccion)
	return nil
}

// claveRefresco identifica un refresco de carátula aplazado: uno por servidor y
// sección, como el reindexado que aplaza biblioteca tras una edición.
type claveRefresco struct {
	maquina string
	seccion int64
}

// programarRefrescoCaratula aplaza la reconstrucción del índice de esa sección
// para volver a pedir la portada del disco un rato después del escaneo (tarea
// 53): Plex puede pegar el cover.jpg más tarde y el índice se quedaría con el
// thumb de antes. Reemplaza el refresco pendiente de la misma sección; el
// temporizador se para en Detener.
func (g *Gestor) programarRefrescoCaratula(servidor plex.Servidor, sec indice.Seccion) {
	k := claveRefresco{maquina: servidor.MachineID, seccion: sec.ID}
	g.mu.Lock()
	if previo := g.refrescos[k]; previo != nil {
		previo.Stop()
	}
	g.refrescos[k] = time.AfterFunc(g.o.RefrescoCaratula, func() {
		g.mu.Lock()
		delete(g.refrescos, k)
		g.mu.Unlock()
		if err := g.o.Indice.Reconstruir(context.Background(), servidor, sec); err != nil {
			log.Printf("soulseek: no se pudo refrescar la carátula de %s: %v", sec.Titulo, err)
		}
	})
	g.mu.Unlock()
}

// esperarIndice reconstruye el índice hasta que aparece una pista de RutaFinal.
// Agotado TopeIndice devuelve 0 sin error.
func (g *Gestor) esperarIndice(ctx context.Context, v registro, sec indice.Seccion) (int64, error) {
	inicio := g.ahora()
	prefijo := filepath.ToSlash(v.Trabajo.RutaFinal) + "/"
	for {
		if err := g.o.Indice.Reconstruir(ctx, v.Servidor, sec); err != nil {
			return 0, err
		}
		pistas, err := g.o.Indice.PistasDe(ctx, v.Servidor, sec)
		if err != nil {
			return 0, err
		}
		for _, p := range pistas {
			if strings.HasPrefix(filepath.ToSlash(p.Fichero), prefijo) {
				return p.ClaveAlbum, nil
			}
		}
		if g.ahora().Sub(inicio) >= g.o.TopeIndice {
			log.Printf("soulseek: el índice no vio %s en %s: el trabajo queda listo sin clave de disco",
				v.Trabajo.RutaFinal, g.o.TopeIndice)
			return 0, nil
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(g.o.EsperaIndice):
		}
	}
}
