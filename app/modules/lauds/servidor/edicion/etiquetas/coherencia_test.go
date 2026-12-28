package etiquetas

import (
	"testing"

	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
)

func ptrTexto(s string) *string { return &s }

// TestCoherenciaArtistaDisco: el MBID del artista del álbum nunca contradice
// el nombre que queda escrito (tarea 44).
func TestCoherenciaArtistaDisco(t *testing.T) {
	const otro = "125ec42a-7229-4250-afc5-e057484327fe"
	casos := []struct {
		nombre                   string
		c                        Cambios
		nombreActual, mbidActual string
		quiere                   *string // nil = el MBID no se toca
	}{
		{"sin cambios de artista", Cambios{Titulo: ptrTexto("x")}, "James Holden", otro, nil},
		{"cambia el nombre: MBID viejo fuera", Cambios{ArtistaDisco: ptrTexto("Tiësto")}, "DJ Tiësto", otro, ptrTexto("")},
		{"mismo nombre: MBID intacto", Cambios{ArtistaDisco: ptrTexto("Air")}, "Air", otro, nil},
		{"nombre y MBID nuevos", Cambios{ArtistaDisco: ptrTexto("Air"), MBIDArtistaDisco: ptrTexto(otro)}, "Wink", "", ptrTexto(otro)},
		{"recopilatorio lleva el MBID de VA", Cambios{ArtistaDisco: ptrTexto("Various Artists")}, "James Holden", otro, ptrTexto(MBIDVariosArtistas)},
		{"MBID de VA con otro nombre: fuera", Cambios{MBIDArtistaDisco: ptrTexto(MBIDVariosArtistas)}, "James Holden", "", ptrTexto("")},
		{"fichero ya contradictorio y se toca el nombre", Cambios{ArtistaDisco: ptrTexto("James Holden")}, "James Holden", MBIDVariosArtistas, ptrTexto("")},
		{"VA ya coherente", Cambios{ArtistaDisco: ptrTexto("various artists")}, "Various Artists", MBIDVariosArtistas, nil},
	}
	for _, k := range casos {
		t.Run(k.nombre, func(t *testing.T) {
			got := coherenciaArtistaDisco(k.c, k.nombreActual, k.mbidActual).MBIDArtistaDisco
			switch {
			case k.quiere == nil && got != nil:
				t.Fatalf("MBID tocado: %q", *got)
			case k.quiere != nil && (got == nil || *got != *k.quiere):
				t.Fatalf("MBID = %v, se esperaba %q", got, *k.quiere)
			}
		})
	}
}

// TestEscribirQuitaMBIDDeVariosAjeno: el caso real de «Fear Of A Silver
// Planet»: ALBUMARTIST «James Holden» con el MBID de Various Artists.
func TestEscribirQuitaMBIDDeVariosAjeno(t *testing.T) {
	ruta := flacDePrueba(t, []flac.Campo{
		{Clave: "ALBUMARTIST", Valor: "James Holden"},
		{Clave: "MUSICBRAINZ_ALBUMARTISTID", Valor: MBIDVariosArtistas},
	}, nil)
	if err := Escribir(ruta, Cambios{Titulo: ptrTexto("Intro")}); err != nil {
		t.Fatal(err)
	}
	e, err := Leer(ruta)
	if err != nil {
		t.Fatal(err)
	}
	if e.ArtistaDisco != "James Holden" || e.MBIDArtistaDisco != "" {
		t.Fatalf("artista %q MBID %q; se esperaba James Holden sin MBID", e.ArtistaDisco, e.MBIDArtistaDisco)
	}
}

// TestEscribirQuitaMBIDDeVariosAjenoMP3: la misma guarda en ID3 (TPE2 y el
// TXXX «MusicBrainz Album Artist Id»).
func TestEscribirQuitaMBIDDeVariosAjenoMP3(t *testing.T) {
	ruta := mp3DePrueba(t, []framePrueba{
		{"TPE2", textoUTF8("James Holden")},
		{"TXXX", txxx(descMBIDArtistaDisco, MBIDVariosArtistas)},
	})
	if err := Escribir(ruta, Cambios{Titulo: ptrTexto("Intro")}); err != nil {
		t.Fatal(err)
	}
	e, err := Leer(ruta)
	if err != nil {
		t.Fatal(err)
	}
	if e.ArtistaDisco != "James Holden" || e.MBIDArtistaDisco != "" {
		t.Fatalf("artista %q MBID %q; se esperaba James Holden sin MBID", e.ArtistaDisco, e.MBIDArtistaDisco)
	}
}
