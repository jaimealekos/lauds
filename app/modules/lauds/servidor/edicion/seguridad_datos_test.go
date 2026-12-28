package edicion

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/edicion/plexed"
)

// escribirExtra crea un fichero de contenido cualquiera, con sus carpetas.
func (e *entorno) escribirExtra(ruta string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(ruta, []byte("extra"), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// Sin todo casado, la papelera (que es de toda la sección) no se toca.
func TestPapeleraSoloSeVaciaConTodoCasado(t *testing.T) {
	pruebas := []struct {
		nombre   string
		preparar func(*entorno)
		estado   string
		vacia    bool
		aviso    string
	}{
		{"todo bien", func(*entorno) {}, estadoListo, true, ""},
		{"el escaneo no acabó", func(e *entorno) { e.plex.escaneoSinAcabar = true }, estadoListo, false, "no acabó a tiempo"},
		{"el escaneo falló", func(e *entorno) { e.plex.errEscaneos = map[int]error{1: errors.New("Plex no contesta")} }, estadoFallo, false, ""},
		{"casar falló", func(e *entorno) { e.ident.avisos = []string{"casar: Plex no contesta"} }, estadoListo, false, "casar: Plex no contesta"},
		{"ficheros sin casar", func(e *entorno) { e.ident.sinCasar = []string{"/m/uno.flac"} }, estadoListo, false, "uno.flac"},
	}
	for _, p := range pruebas {
		t.Run(p.nombre, func(t *testing.T) {
			ent := nuevoEntorno(t, true)
			a, _, _ := ent.carpetasDePrueba()
			p.preparar(ent)

			op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}), http.StatusAccepted)
			if op.Estado != p.estado {
				t.Errorf("operación %+v, quería estado %s", op, p.estado)
			}
			if vaciada := len(ent.plex.vaciadas) > 0; vaciada != p.vacia {
				t.Errorf("vaciadas %v, quería vaciar: %v", ent.plex.vaciadas, p.vacia)
			}
			if !p.vacia && !slices.Contains(op.Avisos, mensajeSinVaciar) {
				t.Errorf("no avisa de la papelera: %v", op.Avisos)
			}
			if p.aviso != "" && !strings.Contains(strings.Join(op.Avisos, "|"), p.aviso) {
				t.Errorf("avisos %v, quería %q", op.Avisos, p.aviso)
			}
			if p.vacia && len(op.Avisos) != 0 {
				t.Errorf("sin problemas no hay avisos: %v", op.Avisos)
			}
		})
	}
}

// Borrar un disco con el escaneo sin acabar tampoco vacía la papelera.
func TestBorrarDiscoConEscaneoSinAcabarNoVacia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.discoDePrueba()
	ent.plex.escaneoSinAcabar = true

	ent.terminada(ent.json("DELETE", "/api/edicion/disco/100", nil), http.StatusAccepted)
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("vaciadas %v", ent.plex.vaciadas)
	}
}

// La reimportación de un artista tampoco vacía con un escaneo sin acabar.
func TestArtistaReimportarConEscaneoSinAcabarNoVacia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.plex.hijos = map[int64][]plexed.Disco{claveArtista: {{Clave: claveDisco}, {Clave: 999}}}
	ent.plex.escaneoSinAcabar = true

	op := ent.cambiarArtista("Otro")
	if op.Estado != estadoFallo || !strings.Contains(op.Error, "no acabó a tiempo") {
		t.Errorf("operación %+v", op)
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("vaciadas %v", ent.plex.vaciadas)
	}
	if !existe(carpeta) {
		t.Error("la carpeta tiene que tener su nombre")
	}
}

// Los ficheros sin casar llegan resumidos a la operación que consulta el
// navegador.
func TestAvisosSinCasarEnLaOperacion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, _, _ := ent.carpetasDePrueba()
	for i := range topeSinCasarEnAviso + 2 {
		ent.ident.sinCasar = append(ent.ident.sinCasar, filepath.Join(a, fmt.Sprintf("%d.flac", i)))
	}

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}), http.StatusAccepted)
	if len(op.Avisos) != 2 {
		t.Fatalf("avisos %v", op.Avisos)
	}
	aviso := op.Avisos[0]
	if !strings.Contains(aviso, "7 ficheros") || !strings.Contains(aviso, "0.flac") || !strings.Contains(aviso, "y 2 más") || strings.Contains(aviso, "6.flac") {
		t.Errorf("aviso %q", aviso)
	}
}

// Lo que no está en la lista blanca sobrevive al borrado del disco; las pistas
// se van siempre.
func TestBorrarDiscoConservaLoAjeno(t *testing.T) {
	for _, relativo := range []string{
		"libreto.pdf", "video.mkv", "notas.txt", "otro.mka", "otro.m4b", "otro.mp4", "otro.mpc", "otro.tta", "otro.flac",
		"sinextension", filepath.Join("Scans", "portada.jpg"), filepath.Join("Extras", "directo.mkv"), filepath.Join("CD1", "libreto.pdf"),
	} {
		t.Run(relativo, func(t *testing.T) {
			ent := nuevoEntorno(t, true)
			carpeta := ent.discoDePrueba()
			ajeno := filepath.Join(carpeta, relativo)
			ent.escribirExtra(ajeno)

			op := ent.terminada(ent.json("DELETE", "/api/edicion/disco/100", nil), http.StatusAccepted)
			if op.Estado != estadoListo {
				t.Fatalf("operación %+v", op)
			}
			if !existe(ajeno) {
				t.Fatalf("se perdió %s", relativo)
			}
			for _, pista := range []string{"CD1/01.flac", "CD1/02.flac", "CD2/01.mp3"} {
				if existe(filepath.Join(carpeta, filepath.FromSlash(pista))) {
					t.Errorf("la pista %s tenía que borrarse", pista)
				}
			}
		})
	}
}

// Con solo prescindibles al lado de las pistas, la carpeta entera se va.
func TestBorrarDiscoQuitaLaCarpetaConSoloPrescindibles(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	for _, relativo := range []string{
		"cover.jpg", "Folder.PNG", "disco.cue", "ripeo.log", "lista.m3u8", "Thumbs.db", "desktop.ini", ".DS_Store", "._cover.jpg",
		filepath.Join("CD1", "folder.jpg"), filepath.Join("@eaDir", "cover.jpg@SynoEAStream"),
		filepath.Join("CD2", "@eaDir", "01.mp3", "SYNOINDEX_MEDIA_INFO"),
	} {
		ent.escribirExtra(filepath.Join(carpeta, relativo))
	}
	if err := os.Mkdir(filepath.Join(carpeta, "Vacia"), 0o755); err != nil {
		t.Fatal(err)
	}

	op := ent.terminada(ent.json("DELETE", "/api/edicion/disco/100", nil), http.StatusAccepted)
	if op.Estado != estadoListo || existe(carpeta) {
		t.Errorf("operación %+v; ¿sigue la carpeta? %v", op, existe(carpeta))
	}
}

// En una carpeta compartida la carátula solo se incrusta: el cover de la
// carpeta es también de los otros discos.
func TestCaratulaEnCarpetaCompartidaSoloIncrusta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := ent.discoDePrueba()
	ent.escribirExtra(filepath.Join(carpeta, "otro-disco.mka"))
	coverJPG, coverPNG := filepath.Join(carpeta, "cover.jpg"), filepath.Join(carpeta, "cover.png")
	if err := os.WriteFile(coverJPG, jpegDePrueba(), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ent.pedir(peticion{metodo: "PUT", ruta: "/api/edicion/disco/100/caratula", cuerpo: pngDePrueba(), tipo: "image/png"})
	op := ent.terminada(res, http.StatusAccepted)
	if op.Estado != estadoListo {
		t.Fatalf("operación %+v", op)
	}
	if len(op.Avisos) != 1 || !strings.Contains(op.Avisos[0], "cover.jpg") {
		t.Errorf("avisos = %q, se esperaba el del cover.jpg que sigue en la carpeta", op.Avisos)
	}
	if !existe(coverJPG) {
		t.Error("el cover.jpg de la carpeta compartida se ha borrado")
	}
	if existe(coverPNG) {
		t.Error("no se tenía que escribir cover.png en la carpeta compartida")
	}
	if !ent.etiquetasDe(filepath.Join(carpeta, "CD1", "01.flac")).Caratula {
		t.Error("imagen sin incrustar")
	}
}

// Sin carpeta propia ni pistas en las que incrustar no hay dónde ponerla: se
// dice en vez de dar la operación por buena.
func TestCaratulaSinSitioDondePonerla(t *testing.T) {
	ent := nuevoEntorno(t, true)
	carpeta := filepath.Join(ent.raiz, "ROCK", "Mezcla")
	ent.escribirExtra(filepath.Join(carpeta, "uno.m4a"))
	ent.escribirExtra(filepath.Join(carpeta, "de-otro.m4a"))
	ent.plex.pistas[claveDisco] = []plexed.Pista{pistaPlexDe(clavePista1, filepath.Join(carpeta, "uno.m4a"), "Uno", 1, 1)}

	ent.pedir(peticion{metodo: "PUT", ruta: "/api/edicion/disco/100/caratula", cuerpo: pngDePrueba(), tipo: "image/png"}).
		esperarError(t, http.StatusConflict, mensajeCaratulaSinSitio)
	if existe(filepath.Join(carpeta, "cover.png")) {
		t.Error("no se tenía que escribir cover.png")
	}
}

// Si un paso del deshacer falla tras otro ya hecho, lo hecho se asienta en Plex
// y la operación acaba en fallo diciendo hasta dónde llegó.
func TestDeshacerAMediasAsientaLoHecho(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, b, destino := ent.carpetasDePrueba()
	movida := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{a, b}, "destino": destino}), http.StatusAccepted)
	escaneos, vaciadas := len(ent.plex.escaneos), len(ent.plex.vaciadas)
	// El segundo paso devuelve B a POP: algo ocupa ya su sitio.
	if err := os.Mkdir(b, 0o755); err != nil {
		t.Fatal(err)
	}

	op := ent.terminada(ent.deshacerPeticion(movida.ID), http.StatusAccepted)
	if op.Estado != estadoFallo || !strings.Contains(op.Error, "1 de 2") || op.Deshacible {
		t.Fatalf("operación %+v", op)
	}
	if !existe(a) || existe(filepath.Join(destino, "A")) {
		t.Error("el primer paso tenía que quedar hecho")
	}
	if !existe(filepath.Join(destino, "B")) {
		t.Error("el segundo paso no tenía que hacerse")
	}
	if len(ent.plex.escaneos) == escaneos {
		t.Error("lo ya deshecho se tenía que escanear")
	}
	if ultima := ent.ident.reasignaciones[len(ent.ident.reasignaciones)-1]; ultima[filepath.Join(destino, "A")] != a {
		t.Errorf("lo ya deshecho se tenía que reasignar: %v", ultima)
	}
	if len(ent.plex.vaciadas) != vaciadas {
		t.Error("a medias no se vacía la papelera")
	}
	if asiento := ent.ultimoAsiento(); asiento.Tipo != tipoDeshacer || asiento.Estado != estadoFallo || asiento.Inversa != nil {
		t.Errorf("asiento %+v", asiento)
	}
}

// Un fallo en el primer paso sigue siendo un error de la petición, sin asentar.
func TestDeshacerFallaEnElPrimerPasoNoAsienta(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, b, destino := ent.carpetasDePrueba()
	movida := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/mover", map[string]any{"rutas": []string{a, b}, "destino": destino}), http.StatusAccepted)
	escaneos := len(ent.plex.escaneos)
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}

	res := ent.deshacerPeticion(movida.ID)
	if res.estado != http.StatusConflict {
		t.Fatalf("estado %d: %s", res.estado, res.cuerpo)
	}
	ent.rutas.esperarFondo()
	if len(ent.plex.escaneos) != escaneos {
		t.Error("no había nada que asentar")
	}
}

// nombreNoValido se puede crear en cualquier sistema pero no pasa
// ComprobarNombre, como `R.E.M.` (que Windows no deja crear).
func nombreNoValido() string {
	return strings.Repeat("n", 210)
}

// Una carpeta con un nombre que lauds no dejaría poner vuelve a él al deshacer.
func TestDeshacerRenombrarDevuelveNombreNoValido(t *testing.T) {
	ent := nuevoEntorno(t, true)
	original := filepath.Join(ent.raiz, "ROCK", nombreNoValido())
	ent.escribirExtra(filepath.Join(original, "x.txt"))
	renombrada := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": original, "nombre": "REM"}), http.StatusAccepted)

	op := ent.terminada(ent.deshacerPeticion(renombrada.ID), http.StatusAccepted)
	if op.Estado != estadoListo || !existe(filepath.Join(original, "x.txt")) {
		t.Errorf("operación %+v; ¿volvió? %v", op, existe(original))
	}
}

// Lo mismo cuando el nombre de carpeta viaja en la inversa de una edición.
func TestDeshacerEdicionDevuelveNombreNoValido(t *testing.T) {
	ent := nuevoEntorno(t, true)
	primera := ent.discoDePrueba()
	original := filepath.Join(filepath.Dir(primera), nombreNoValido())
	nueva := filepath.Join(filepath.Dir(primera), "REM")
	if err := os.Rename(primera, original); err != nil {
		t.Fatal(err)
	}
	ponerCarpeta := func(de, a string) {
		for i, p := range ent.plex.pistas[claveDisco] {
			ent.plex.pistas[claveDisco][i].Fichero = filepath.Join(a, strings.TrimPrefix(p.Fichero, de))
		}
	}
	ponerCarpeta(primera, original)
	ent.plex.porCarpeta[nueva] = claveDisco
	ent.plex.porCarpeta[original] = claveDisco

	editada := ent.terminada(ent.json("PUT", "/api/edicion/disco/100", map[string]any{"nombreCarpeta": "REM"}), http.StatusAccepted)
	if !existe(nueva) || !editada.Deshacible {
		t.Fatalf("operación %+v; ¿renombrada? %v", editada, existe(nueva))
	}
	ponerCarpeta(original, nueva)

	op := ent.terminada(ent.deshacerPeticion(editada.ID), http.StatusAccepted)
	if op.Estado != estadoListo || !existe(original) || existe(nueva) {
		t.Errorf("operación %+v; ¿volvió? %v", op, existe(original))
	}
}

// Un nombre nuevo sigue pasando la validación fuera del deshacer.
func TestRenombrarSigueValidandoElNombreNuevo(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, _, _ := ent.carpetasDePrueba()
	ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": nombreNoValido()}).
		esperarError(t, http.StatusBadRequest, "El nombre es demasiado largo (máximo 200 bytes)")
}

// Un vídeo extra no hace «ajena» la carpeta, y las letras se van con el disco.
func TestVideoNoEsAudioAjenoYLetrasPrescindibles(t *testing.T) {
	carpeta := t.TempDir()
	if err := os.WriteFile(filepath.Join(carpeta, "directo.mp4"), []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hayAudioAjeno(carpeta, nil) {
		t.Error("un .mp4 no cuenta como audio de otro disco")
	}
	if !extensionesPrescindibles[".lrc"] {
		t.Error("un .lrc se va con la carpeta del disco")
	}
}
