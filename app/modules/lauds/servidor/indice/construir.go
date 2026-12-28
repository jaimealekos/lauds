// La construcción del índice: paginar a Plex, reducirlo y publicarlo.
//
// Todo lo caro (red, compresión, SHA-1) se hace antes de coger el cerrojo de
// la caché; publicar es un cambio de punteros y una escritura atómica en disco.
// Una construcción no depende de quien la pidió: corre con contexto propio.
package indice

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/apuntes"
	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// carga es el JSON del índice.
type carga struct {
	Servidor     servidorCarga          `json:"server"`
	Seccion      Seccion                `json:"section"`
	ConstruidoEn int64                  `json:"builtAt"`
	Total        int64                  `json:"totalSize"`
	Pistas       []modelo.Pista         `json:"tracks"`  // nunca nil
	Albumes      map[int64]albumCarga   `json:"albums"`  // nunca nil
	Artistas     map[int64]artistaCarga `json:"artists"` // nunca nil
}

type servidorCarga struct {
	Nombre    string `json:"name"`
	MachineID string `json:"machineId"`
}

// albumCarga es un valor de "albums": solo lo que no está vacío.
type albumCarga struct {
	Generos  []string `json:"g,omitempty"`
	Anio     int64    `json:"y,omitempty"`
	Caratula string   `json:"th,omitempty"`
	Colores  string   `json:"bl,omitempty"`
	Estudio  string   `json:"st,omitempty"`
	Ap       string   `json:"ap,omitempty"`
}

// artistaCarga es un valor de "artists": el título siempre; lo demás, si no
// está vacío.
type artistaCarga struct {
	Titulo   string   `json:"t"`
	Generos  []string `json:"g,omitempty"`
	Caratula string   `json:"th,omitempty"`
	Fondo    string   `json:"ar,omitempty"`
	Colores  string   `json:"bl,omitempty"`
	Ap       string   `json:"ap,omitempty"`
}

// paginar es fetchAllPaged: pide a Plex todas las páginas de un tipo y llama a
// alVer con cada elemento, sin acumular nada. Devuelve el total de la última
// página leída.
func (a *Almacen) paginar(ctx context.Context, servidor plex.Servidor, seccionID int64, tipo int, alVer func(modelo.Metadatos)) (int64, error) {
	inicio := int64(0)
	total := int64(math.MaxInt64) // el Infinity de Node
	for inicio < total {
		ruta := "/library/sections/" + strconv.FormatInt(seccionID, 10) +
			"/all?type=" + strconv.Itoa(tipo) +
			"&X-Plex-Container-Start=" + strconv.FormatInt(inicio, 10) +
			"&X-Plex-Container-Size=" + strconv.Itoa(TamanoPagina)
		var respuesta modelo.Respuesta
		if err := a.cliente.JSON(ctx, servidor.BaseURI, ruta,
			plex.Opciones{Token: servidor.Token, Plazo: PlazoPagina}, &respuesta); err != nil {
			return 0, err
		}
		mc := respuesta.MediaContainer
		if mc.TotalSize.Presente() {
			total = mc.TotalSize.Entero()
		} else {
			total = mc.Size.Entero()
		}
		for i := range mc.Metadata {
			alVer(mc.Metadata[i])
		}
		if len(mc.Metadata) == 0 {
			break
		}
		inicio += int64(len(mc.Metadata))

		a.mu.Lock()
		if e := a.entradas[clave{maquina: servidor.MachineID, seccion: seccionID, huella: a.huella()}]; e != nil {
			fase := "albums"
			if tipo == 10 {
				fase = "tracks"
			}
			hechas := inicio
			if total < hechas {
				hechas = total
			}
			e.progreso = &Progreso{Hechas: hechas, Total: total, Fase: fase}
		}
		a.mu.Unlock()
	}
	return total, nil
}

// construir es la parte asíncrona de buildIndex, en su gorrutina.
func (a *Almacen) construir(servidor plex.Servidor, seccion Seccion, e *entrada, c *construccion) {
	defer a.fondo.Done()
	t0 := a.ahora()
	// La construcción no depende de quien la pidió.
	ctx := context.Background()
	anio := time.UnixMilli(t0).Year()
	traductor := a.Traductor.Actual()

	pistas := make([]modelo.Pista, 0)
	total, err := a.paginar(ctx, servidor, seccion.ID, 10, func(md modelo.Metadatos) {
		pista := modelo.PistaDe(md, anio)
		pista.Fichero = traductor.LocalOIgual(pista.Fichero)
		pista.Ap = apuntes.DePista(string(md.Summary))
		pistas = append(pistas, pista)
	})
	if err != nil {
		a.fallar(servidor, seccion, e, c, err)
		return
	}

	albumes := map[int64]albumCarga{}
	if _, err := a.paginar(ctx, servidor, seccion.ID, 9, func(md modelo.Metadatos) {
		al := albumCarga{
			Generos:  modelo.GenerosDe(md),
			Anio:     md.Year.Entero(),
			Caratula: modelo.CaratulaPropia(string(md.Thumb), md.ParentRatingKey.Entero()),
			Colores:  modelo.ColoresDe(md),
			Estudio:  string(md.Studio),
			Ap:       apuntes.DeFicha(string(md.Summary)),
		}
		if len(al.Generos) > 0 || al.Anio != 0 || al.Caratula != "" || al.Colores != "" || al.Estudio != "" || al.Ap != "" {
			albumes[md.RatingKey.Entero()] = al
		}
	}); err != nil {
		a.fallar(servidor, seccion, e, c, err)
		return
	}

	artistas := map[int64]artistaCarga{}
	if _, err := a.paginar(ctx, servidor, seccion.ID, 8, func(md modelo.Metadatos) {
		// Solo el título de verdad, nunca titleSort (comentario de server.js).
		artistas[md.RatingKey.Entero()] = artistaCarga{
			Titulo:   js.Recortar(string(md.Title)),
			Generos:  modelo.GenerosDe(md),
			Caratula: string(md.Thumb),
			Fondo:    string(md.Art),
			Colores:  modelo.ColoresDe(md),
			Ap:       apuntes.DeFicha(string(md.Summary)),
		}
	}); err != nil {
		a.fallar(servidor, seccion, e, c, err)
		return
	}

	// Algunas pistas llegan sin grandparentTitle: rellenar del mapa de artistas.
	for i := range pistas {
		p := &pistas[i]
		if p.Artista != "" {
			continue
		}
		if artista, ok := artistas[p.ClaveArtista]; ok {
			p.Artista = artista.Titulo
		}
	}

	a.mu.Lock()
	modelo.AplicarNotas(pistas, a.notasDe(servidor.MachineID), t0)
	modelo.AplicarEscuchas(pistas, a.escuchasDe(servidor.MachineID), t0)
	a.mu.Unlock()

	construidoEn := a.ahora()
	ubicaciones := make([]string, 0, len(seccion.Ubicaciones))
	for _, u := range seccion.Ubicaciones {
		ubicaciones = append(ubicaciones, traductor.LocalOIgual(u))
	}

	// La base es lo que dio Plex más los confirmados posteriores al arranque
	// de esta construcción. Se recalculan hasta que publicarConstruccion los
	// vea estables: una confirmación puede llegar mientras se comprime.
	kr := claveRutas{maquina: servidor.MachineID, seccion: seccion.ID}
	var base []byte
	for {
		confirmados := a.cambiosConfirmadosPara(kr, c.inicio)
		pistasBase := make([]modelo.Pista, len(pistas))
		copy(pistasBase, pistas)
		aplicarCapa(pistasBase, confirmados, a.windows)
		base, err = comprimir(carga{
			Servidor:     servidorCarga{Nombre: servidor.Nombre, MachineID: servidor.MachineID},
			Seccion:      Seccion{ID: seccion.ID, Titulo: seccion.Titulo, Ubicaciones: ubicaciones},
			ConstruidoEn: construidoEn,
			Total:        total,
			Pistas:       pistasBase,
			Albumes:      albumes,
			Artistas:     artistas,
		})
		if err != nil {
			a.fallar(servidor, seccion, e, c, err)
			return
		}
		a.enCostura(costuraConstruccion)
		publicada, err := a.publicarConstruccion(servidor, seccion, e, base, construidoEn, total, t0, confirmados, c.inicio)
		if err != nil {
			a.fallar(servidor, seccion, e, c, err)
			return
		}
		if publicada {
			break
		}
	}
	a.lanzarParche(servidor)
	log.Printf("[index] %s: %d pistas en %d ms, %d bytes gz",
		seccion.Titulo, len(pistas), a.ahora()-t0, len(base))
	close(c.hecha)
}

// fallar cierra la construcción con error: la entrada conserva el gz y las
// fechas que tuviera, y se lanza el parche porque las notas siguen apuntadas.
func (a *Almacen) fallar(servidor plex.Servidor, seccion Seccion, e *entrada, c *construccion, err error) {
	log.Printf("[index] fallo construyendo índice: %v", err)
	a.mu.Lock()
	e.construccion = nil
	e.progreso = nil
	a.arrancarPendiente(servidor, seccion, e)
	a.podarConfirmadasLocked()
	a.mu.Unlock()
	a.lanzarParche(servidor)
	c.err = err
	close(c.hecha)
}

// publicarConstruccion calcula el publicado aplicando la capa vigente y deja de
// una vez la base, el publicado y las fechas. Si el cálculo falla devuelve el
// error y la entrada conserva lo que tuviera. Devuelve false, sin error, si una
// confirmación llegó mientras se construía: hay que rehacer la base. El disco
// recibe solo la base. a.escritura mantiene en orden la publicación y la
// escritura; el trabajo pesado se hace fuera de a.mu.
func (a *Almacen) publicarConstruccion(servidor plex.Servidor, seccion Seccion, e *entrada, base []byte, construidoEn, total, t0 int64, confirmados []cambioRuta, inicio int64) (bool, error) {
	a.escritura.Lock()
	defer a.escritura.Unlock()

	kr := claveRutas{maquina: servidor.MachineID, seccion: seccion.ID}
	a.mu.Lock()
	vigentes := mismosCambios(confirmados, a.cambiosConfirmadosParaLocked(kr, inicio))
	a.mu.Unlock()
	if !vigentes {
		return false, nil
	}

	k := clave{maquina: servidor.MachineID, seccion: seccion.ID, huella: e.huella}
	for {
		a.mu.Lock()
		capa := append([]cambioRuta(nil), a.rutas[kr]...)
		generacion := e.generacion
		a.mu.Unlock()
		a.enCostura(costuraPublicacion)

		gz, err := a.publicar(base, capa, construidoEn, a.windows)
		if err != nil {
			return false, fmt.Errorf("no se pudo aplicar la capa de rutas al índice construido: %w", err)
		}
		etag := etagDe(gz)

		a.mu.Lock()
		if e.generacion != generacion {
			// La capa cambió mientras se calculaba.
			a.mu.Unlock()
			continue
		}
		e.base = base
		e.gz = gz
		e.etag = etag
		e.construidoReal = construidoEn
		e.construidoEn = construidoEn
		e.totalSize = total
		e.seccion = seccion
		e.partes = nil
		e.generacion++
		e.revisadoEn = construidoEn // recién construido es recién revisado
		// Las anteriores al arranque ya venían en lo que mandó Plex.
		modelo.PodarNotas(a.notasDe(servidor.MachineID), t0)
		modelo.PodarEscuchas(a.escuchasDe(servidor.MachineID), t0)
		e.construccion = nil
		e.progreso = nil
		if a.entradas[k] == e {
			a.arrancarPendiente(servidor, seccion, e)
		}
		a.podarConfirmadasLocked()
		a.mu.Unlock()
		break
	}

	if err := disco.EscribirAtomico(a.rutaFichero(servidor, seccion.ID, e.huella), base); err != nil {
		log.Printf("[index] no se pudo guardar en disco el índice: %v", err)
	}
	return true, nil
}

// comprimir codifica v como JSON.stringify (sin escapar HTML y sin el salto de
// línea final) y lo comprime con gzip al nivel del contrato.
func comprimir(v any) ([]byte, error) {
	var texto bytes.Buffer
	codificador := json.NewEncoder(&texto)
	codificador.SetEscapeHTML(false)
	if err := codificador.Encode(v); err != nil {
		return nil, err
	}
	datos := bytes.TrimSuffix(texto.Bytes(), []byte("\n"))

	var comprimido bytes.Buffer
	escritor, err := gzip.NewWriterLevel(&comprimido, NivelGzip)
	if err != nil {
		return nil, err
	}
	if _, err := escritor.Write(datos); err != nil {
		return nil, err
	}
	if err := escritor.Close(); err != nil {
		return nil, err
	}
	return comprimido.Bytes(), nil
}

// etagDe es el ETag del índice: el SHA-1 de sus bytes en base64url sin
// relleno, entre comillas.
func etagDe(gz []byte) string {
	suma := sha1.Sum(gz)
	return `"` + base64.RawURLEncoding.EncodeToString(suma[:]) + `"`
}
