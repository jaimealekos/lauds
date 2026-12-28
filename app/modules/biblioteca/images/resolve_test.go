package images

import (
	"net/http"
	"testing"

	"lauds/common/model"
)

func TestResolveReferenceFamilies(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()

	guidMovie := "plex://movie/test-movie"
	guidUpload := "plex://movie/test-upload"
	guidShow := "plex://show/test-show"
	guidArtist := "plex://artist/test-artist"
	guidAlbum := "plex://album/test-album"

	img := solidImage(30, 45, 200, 80, 40)

	moviePath := metadataCombinedPath(plexDir, "Movies", guidMovie, "posters/m.jpg")
	uploadPath := metadataUploadsPath(plexDir, "Movies", guidUpload, "posters/u.jpg")
	mediaPath := mediaLocalPath(plexDir, "2/ab.bundle/Contents/Thumbnails/thumb1.jpg")
	showPath := metadataCombinedPath(plexDir, "TV Shows", guidShow, "posters/s.jpg")
	episodePath := metadataCombinedPath(plexDir, "TV Shows", guidShow, "posters/x.jpg")
	artistPath := metadataCombinedPath(plexDir, "Artists", guidArtist, "posters/a.jpg")
	albumPath := metadataCombinedPath(plexDir, "Albums", guidAlbum, "posters/b.jpg")
	trackPath := metadataCombinedPath(plexDir, "Albums", guidAlbum, "posters/t.jpg")
	for _, path := range []string{moviePath, uploadPath, mediaPath, showPath, episodePath, artistPath, albumPath, trackPath} {
		writeImageFile(t, path, img, "jpeg")
	}

	items := []model.Item{
		{ID: "movie", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/m.jpg"}, Details: map[string]string{"guid": guidMovie}},
		{ID: "upload-movie", Kind: model.KindMovie, Images: model.Images{Poster: "upload://posters/u.jpg"}, Details: map[string]string{"guid": guidUpload}},
		{ID: "media-movie", Kind: model.KindMovie, Images: model.Images{Poster: "media://2/ab.bundle/Contents/Thumbnails/thumb1.jpg"}},
		{ID: "show", Kind: model.KindShow, Images: model.Images{Poster: "metadata://posters/s.jpg"}, Details: map[string]string{"guid": guidShow}},
		{ID: "season", Kind: model.KindSeason, ParentID: "show"},
		{ID: "episode", Kind: model.KindEpisode, ParentID: "season", Images: model.Images{Poster: "metadata://posters/x.jpg"}},
		{ID: "artist", Kind: model.KindArtist, Images: model.Images{Poster: "metadata://posters/a.jpg"}, Details: map[string]string{"guid": guidArtist}},
		{ID: "album", Kind: model.KindAlbum, Images: model.Images{Poster: "metadata://posters/b.jpg"}, Details: map[string]string{"guid": guidAlbum}},
		{ID: "track", Kind: model.KindTrack, ParentID: "album", Images: model.Images{Poster: "metadata://posters/t.jpg"}},
		{ID: "extra", Kind: model.KindExtra, Images: model.Images{Poster: "metadata://posters/e.jpg"}, Details: map[string]string{"guid": guidMovie}},
	}
	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(items...))
	h := st.Handler()

	for _, item := range items {
		if item.ID == "extra" {
			if key := st.Key(item.ID); key != "" {
				t.Fatalf("extra con metadata:// no debería tener portada; key=%q", key)
			}
			continue
		}
		key := st.Key(item.ID)
		if key == "" {
			t.Fatalf("elemento %s:%s sin clave de portada", item.ID, item.Kind)
		}
		rec := getImage(h, "/img/240/"+key+".jpg", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET miniatura de %s:%s dio %d, cuerpo=%s", item.ID, item.Kind, rec.Code, rec.Body.String())
		}
	}
	if st.Key("season") != st.Key("show") {
		t.Fatalf("la temporada sin portada debe resolver la del padre: season=%q show=%q", st.Key("season"), st.Key("show"))
	}
}

func TestRealNasGuidBundlePath(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	guid := "plex://movie/5d776b3afb0d55001f560b67"
	realPath := plexDir + "/Metadata/Movies/8/92e4b6183456f94edcc0f417ef261039f96a399.bundle/Contents/_combined/posters/portada.jpg"
	writeImageFile(t, realPath, solidImage(20, 30, 10, 20, 30), "jpeg")

	item := model.Item{
		ID:      "movie-real",
		Kind:    model.KindMovie,
		Images:  model.Images{Poster: "metadata://posters/portada.jpg"},
		Details: map[string]string{"guid": guid},
	}
	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(item))
	key := st.Key("movie-real")
	if key == "" {
		t.Fatal("la película con guid real del NAS debería tener clave")
	}
	rec := getImage(st.Handler(), "/img/240/"+key+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("no se encontró la portada en la ruta del NAS real: %d %s", rec.Code, rec.Body.String())
	}
}

func TestKeyStabilitySharingAndChange(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	st := newTestStore(t, plexDir, cacheDir, []int{240})

	guid := "plex://movie/shared"
	snap := snapshotWith(
		model.Item{ID: "m1", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/same.jpg"}, Details: map[string]string{"guid": guid}},
		model.Item{ID: "m2", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/same.jpg"}, Details: map[string]string{"guid": guid}},
		model.Item{ID: "m3", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/other.jpg"}, Details: map[string]string{"guid": guid}},
	)
	st.Update(snap)
	k1 := st.Key("m1")
	if k1 == "" {
		t.Fatal("clave vacía para m1")
	}
	if st.Key("m2") != k1 {
		t.Fatalf("dos elementos con la misma portada deben compartir clave: %q != %q", st.Key("m2"), k1)
	}
	if st.Key("m3") == k1 {
		t.Fatal("referencias distintas no deben compartir clave")
	}
	st.Update(snap)
	if st.Key("m1") != k1 {
		t.Fatalf("la clave cambió entre dos Update con la misma snapshot: %q -> %q", k1, st.Key("m1"))
	}

	snap2 := snapshotWith(
		model.Item{ID: "m1", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/other.jpg"}, Details: map[string]string{"guid": guid}},
		model.Item{ID: "m2", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/same.jpg"}, Details: map[string]string{"guid": guid}},
		model.Item{ID: "m3", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/other.jpg"}, Details: map[string]string{"guid": guid}},
	)
	st.Update(snap2)
	if st.Key("m1") == k1 {
		t.Fatal("la clave debe cambiar si cambia la referencia")
	}
	if st.Key("m2") != k1 {
		t.Fatal("m2 debería conservar la clave al no cambiar su portada")
	}
	if st.Key("m1") != st.Key("m3") {
		t.Fatal("m1 y m3 ahora tienen la misma portada y deben compartir clave")
	}
}

func TestResolveRejectsPathTraversal(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	guid := "plex://movie/traversal"
	items := []model.Item{
		{ID: "meta", Kind: model.KindMovie, Images: model.Images{Poster: "metadata://posters/../../fuera.jpg"}, Details: map[string]string{"guid": guid}},
		{ID: "upload", Kind: model.KindMovie, Images: model.Images{Poster: "upload://posters/../../fuera.jpg"}, Details: map[string]string{"guid": guid}},
		{ID: "media", Kind: model.KindMovie, Images: model.Images{Poster: "media://../fuera.jpg"}},
		{ID: "media2", Kind: model.KindMovie, Images: model.Images{Poster: "media://2/../../fuera.jpg"}},
	}
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(items...))
	for _, item := range items {
		if key := st.Key(item.ID); key != "" {
			t.Fatalf("%s con .. no debería resolver portada; key=%q", item.ID, key)
		}
	}
}

func TestLocalSeasonAndEpisodeUseTheirOwnBundle(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	// Casos reales del NAS (2026-12-20): sha1("local://113650") y
	// sha1("local://8716") dan el bundle propio en el que Plex guarda la imagen.
	writeImageFile(t, plexDir+"/Metadata/TV Shows/c/dc9dd33d31eb8bbfc94bd917223f86fab0fe2d6.bundle/Uploads/posters/seasons/3/s.jpg", solidImage(20, 30, 200, 0, 0), "jpeg")
	writeImageFile(t, plexDir+"/Metadata/TV Shows/b/e0b49354f40556d3532594c250e91b525ac03b3.bundle/Contents/_combined/posters/e.jpg", solidImage(20, 30, 0, 200, 0), "jpeg")
	items := []model.Item{
		{ID: "show", Kind: model.KindShow, Details: map[string]string{"guid": "plex://show/abc"}},
		{ID: "season", Kind: model.KindSeason, ParentID: "show", Images: model.Images{Poster: "upload://posters/seasons/3/s.jpg"}, Details: map[string]string{"guid": "local://113650"}},
		{ID: "episode", Kind: model.KindEpisode, ParentID: "season", Images: model.Images{Poster: "metadata://posters/e.jpg"}, Details: map[string]string{"guid": "local://8716"}},
		{ID: "inherits", Kind: model.KindEpisode, ParentID: "season", Details: map[string]string{"guid": "plex://episode/x"}},
		// Temporada local:// sin portada propia: hereda la de la serie y la
		// busca en el bundle de la serie, no en el suyo.
		{ID: "show2", Kind: model.KindShow, Images: model.Images{Poster: "metadata://posters/sh.jpg"}, Details: map[string]string{"guid": "plex://show/def"}},
		{ID: "bare-season", Kind: model.KindSeason, ParentID: "show2", Details: map[string]string{"guid": "local://999"}},
	}
	show2Bundle := sha1Hex("plex://show/def")
	writeImageFile(t, plexDir+"/Metadata/TV Shows/"+show2Bundle[:1]+"/"+show2Bundle[1:]+".bundle/Contents/_combined/posters/sh.jpg", solidImage(20, 30, 0, 0, 200), "jpeg")
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(items...))
	for _, id := range []string{"season", "episode", "inherits", "bare-season"} {
		key := st.Key(id)
		if key == "" {
			t.Fatalf("%s: sin clave", id)
		}
		if rec := getImage(st.Handler(), "/img/240/"+key+".jpg", nil); rec.Code != http.StatusOK {
			t.Fatalf("%s: no se encontró la portada en el bundle propio: %d %s", id, rec.Code, rec.Body.String())
		}
	}
}
