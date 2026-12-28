package indice

import (
	"context"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/plex"
)

// construirSeccion deja publicado el índice de la sección con esas pistas.
func construirSeccion(t *testing.T, a *Almacen, p *plexDePrueba, seccion Seccion, pistas ...string) {
	t.Helper()
	p.paginas("10", pagina(len(pistas), pistas...))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	if _, err := a.Obtener(context.Background(), p.servidor, seccion, false); err != nil {
		t.Fatalf("no se pudo construir la sección %d: %v", seccion.ID, err)
	}
}

// TestFicheroDeParteEnServidor busca la parte en todas las secciones cargadas
// del servidor, aplica la capa y no confunde otros servidores.
func TestFicheroDeParteEnServidor(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	const parteOtra = "/library/parts/2/1/y.flac"
	construirConPistas(t, a, p, pistaConFichero(1, parteUno, "/m/Uno/x.flac"))
	construirSeccion(t, a, p, Seccion{ID: 2, Titulo: "Otra", Ubicaciones: []string{"/o"}},
		pistaConFichero(2, parteOtra, "/o/y.flac"))
	peticionesAntes := len(p.peticiones())

	if fichero, ok := a.FicheroDeParteEnServidor(p.servidor, parteUno); !ok || fichero != "/m/Uno/x.flac" {
		t.Errorf("parte de la sección 1 = (%q, %v)", fichero, ok)
	}
	if fichero, ok := a.FicheroDeParteEnServidor(p.servidor, parteOtra); !ok || fichero != "/o/y.flac" {
		t.Errorf("parte de la sección 2 = (%q, %v)", fichero, ok)
	}
	if fichero, ok := a.FicheroDeParteEnServidor(p.servidor, "/library/parts/999/1/z.flac"); ok || fichero != "" {
		t.Errorf("parte desconocida = (%q, %v), se esperaba no encontrada", fichero, ok)
	}
	if fichero, ok := a.FicheroDeParteEnServidor(plex.Servidor{MachineID: "m2"}, parteUno); ok || fichero != "" {
		t.Errorf("parte de otro servidor = (%q, %v), se esperaba no encontrada", fichero, ok)
	}

	if err := a.ApuntarRutas(p.servidor, 1, []CambioRuta{{"op1", "/m/Uno", "/m/Nuevo"}}); err != nil {
		t.Fatalf("ApuntarRutas devolvió error: %v", err)
	}
	if fichero, ok := a.FicheroDeParteEnServidor(p.servidor, parteUno); !ok || fichero != "/m/Nuevo/x.flac" {
		t.Errorf("parte tras el cambio = (%q, %v), se esperaba /m/Nuevo/x.flac", fichero, ok)
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("FicheroDeParteEnServidor pidió algo a Plex")
	}
}

// TestFicheroDeParteEnServidorSoloCargadas: una sección que solo está en el
// disco no se lee para resolver una parte.
func TestFicheroDeParteEnServidorSoloCargadas(t *testing.T) {
	p := plexFalso(t)
	carpeta := t.TempDir()

	// Otro almacén deja la sección en disco.
	b, _ := almacenEn(t, carpeta)
	construirConPistas(t, b, p, pistaConFichero(1, parteUno, "/m/x.flac"))

	a, _ := almacenEn(t, carpeta)
	peticionesAntes := len(p.peticiones())
	if fichero, ok := a.FicheroDeParteEnServidor(p.servidor, parteUno); ok || fichero != "" {
		t.Errorf("parte solo en disco = (%q, %v), se esperaba no encontrada", fichero, ok)
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("FicheroDeParteEnServidor pidió algo a Plex o leyó del disco")
	}
}

// TestFicheroDeParteEnServidorHuella: al cambiar los pares, la entrada cargada
// con la huella anterior ya no resuelve.
func TestFicheroDeParteEnServidorHuella(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.windows = false
	construirConPistas(t, a, p, pistaConFichero(1, parteUno, "/m/x.flac"))
	peticionesAntes := len(p.peticiones())

	a.Traductor = carpetas.Fuente(func() carpetas.Traductor {
		return carpetas.Nuevo([]carpetas.Par{{Plex: "/m", Local: t.TempDir()}})
	})
	if fichero, ok := a.FicheroDeParteEnServidor(p.servidor, parteUno); ok || fichero != "" {
		t.Errorf("parte con la huella vieja = (%q, %v), se esperaba no encontrada", fichero, ok)
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("FicheroDeParteEnServidor pidió algo a Plex")
	}
}
