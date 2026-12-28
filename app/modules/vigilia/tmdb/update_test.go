package tmdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type reqRecord struct {
	Method string
	Path   string
	Query  string
	Auth   string
}

type requestLog struct {
	mu   sync.Mutex
	rows []reqRecord
}

func (l *requestLog) record(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rows = append(l.rows, reqRecord{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  r.URL.RawQuery,
		Auth:   r.Header.Get("Authorization"),
	})
}

func (l *requestLog) snapshot() []reqRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]reqRecord, len(l.rows))
	copy(out, l.rows)
	return out
}

func writeTokenFile(t *testing.T, dir, token string) string {
	t.Helper()
	path := filepath.Join(dir, "tmdb.token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readTSVRows(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", path, err)
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	rows := make([][]string, len(lines))
	for i, line := range lines {
		rows[i] = strings.Split(line, "\t")
	}
	return rows
}

const credits101 = `{
 "cast":[
  {"id":1,"name":"Actor Uno","character":"Neo","order":0,"profile_path":"/aaa111.jpg"},
  {"id":2,"name":"Figurante Uno","character":"Party Guest (uncredited)","order":1,"profile_path":"/bbb222.jpg"},
  {"id":3,"name":"Sin Foto","character":"Trinity","order":2,"profile_path":""},
  {"id":11,"name":"Perfil Malo","character":"Morpheus","order":3,"profile_path":"/mal_nombre.jpg"}
 ],
 "crew":[
  {"id":4,"name":"Efectos","job":"VFX Supervisor","department":"Visual Effects","profile_path":"/ccc333.jpg"},
  {"id":5,"name":"Sonido","job":"Sound Designer","department":"Sound","profile_path":""},
  {"id":6,"name":"Musica","job":"Original Music Composer","department":"Sound","profile_path":"/musica.jpg"},
  {"id":7,"name":"Director","job":"Director","department":"Directing","profile_path":""}
 ]
}`

const credits102 = `{
 "cast":[
  {"id":8,"name":"Figurante Dos","character":"Extra","order":0,"profile_path":"/ddd444.jpg"},
  {"id":9,"name":"Actor Dos","character":"Héroe","order":1,"profile_path":""}
 ],
 "crew":[
  {"id":10,"name":"Sonido Dos","job":"Boom Operator","department":"Sound","profile_path":""}
 ]
}`

func TestUpdatePassAndRerun(t *testing.T) {
	dir := t.TempDir()
	token := "fake-token"
	opts := Options{
		TokenPath: writeTokenFile(t, dir, token),
		Dir:       filepath.Join(dir, "tmdb"),
		RPS:       1000,
		Refresh:   30 * 24 * time.Hour,
	}
	t0 := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	opts.Now = func() time.Time { return t0 }

	apiLog := &requestLog{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiLog.record(r)
		switch r.URL.Path {
		case "/movie/101/credits":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(credits101))
		case "/movie/102/credits":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(credits102))
		case "/movie/103/credits":
			w.WriteHeader(http.StatusNotFound)
		case "/person/1/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"nm0000001"}`))
		case "/person/3/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"no-valido"}`))
		case "/person/4/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"nm0000004"}`))
		case "/person/5/external_ids":
			w.WriteHeader(http.StatusNotFound)
		case "/person/9/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"nm0000009"}`))
		case "/person/10/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":""}`))
		case "/person/11/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"nm0000011"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	imgLog := &requestLog{}
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		imgLog.record(r)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	}))
	defer img.Close()

	opts.BaseURL = api.URL
	opts.ImageURL = img.URL + "/w185"
	movies := []Movie{
		{TMDb: 101, IMDb: "tt0100101"},
		{TMDb: 102, IMDb: "tt0100102"},
		{TMDb: 103, IMDb: "tt0100103"},
	}
	var progressLines []string
	var progMu sync.Mutex
	opts.Progress = func(line string) {
		progMu.Lock()
		progressLines = append(progressLines, line)
		progMu.Unlock()
	}

	report, err := Update(context.Background(), opts, movies)
	if err != nil {
		t.Fatalf("Update falló: %v", err)
	}
	if report.Movies != 3 || report.MoviesFetched != 3 || report.MoviesMissing != 1 {
		t.Fatalf("películas del informe: %+v", report)
	}
	if report.People != 7 || report.PeopleFetched != 7 || report.PeopleIMDb != 4 {
		t.Fatalf("personas del informe: %+v", report)
	}
	if report.Photos != 2 || report.PhotosFetched != 2 || report.Errors != 0 || !report.Changed {
		t.Fatalf("resto del informe: %+v", report)
	}

	// Caché de películas.
	for _, id := range []int{101, 102} {
		data, err := os.ReadFile(filepath.Join(opts.Dir, "peliculas", strconv.Itoa(id)+".json"))
		if err != nil {
			t.Fatalf("falta caché de %d: %v", id, err)
		}
		var cache movieCache
		if err := json.Unmarshal(data, &cache); err != nil {
			t.Fatalf("caché de %d inválida: %v", id, err)
		}
		if cache.Status != "ok" || cache.FetchedAt != t0.Format(time.RFC3339) {
			t.Fatalf("caché de %d = %+v", id, cache)
		}
	}
	data101, _ := os.ReadFile(filepath.Join(opts.Dir, "peliculas", "101.json"))
	var cache101 movieCache
	_ = json.Unmarshal(data101, &cache101)
	if len(cache101.Crew) != 2 || cache101.Crew[0].ID != 4 || cache101.Crew[1].ID != 5 {
		t.Fatalf("crew guardado = %+v", cache101.Crew)
	}
	for _, c := range cache101.Crew {
		if strings.Contains(strings.ToLower(c.Job), "music") || strings.Contains(strings.ToLower(c.Job), "composer") {
			t.Fatalf("se guardó música en crew: %+v", c)
		}
	}
	data103, err := os.ReadFile(filepath.Join(opts.Dir, "peliculas", "103.json"))
	if err != nil {
		t.Fatalf("falta caché missing de 103: %v", err)
	}
	var cache103 movieCache
	_ = json.Unmarshal(data103, &cache103)
	if cache103.Status != "missing" || cache103.IMDb != "tt0100103" {
		t.Fatalf("caché de 103 = %+v", cache103)
	}

	// personas.tsv de caché: solo no figurantes; ids extra 2 y 8 no pedidos.
	personasRows := readTSVRows(t, filepath.Join(opts.Dir, "personas.tsv"))
	if len(personasRows) != 7 {
		t.Fatalf("personas.tsv de caché tiene %d líneas: %v", len(personasRows), personasRows)
	}
	cachedPeople := map[int]string{}
	for _, row := range personasRows {
		if len(row) != 3 {
			t.Fatalf("línea de personas.tsv = %v", row)
		}
		id, _ := strconv.Atoi(row[0])
		cachedPeople[id] = row[1]
		if row[2] != strconv.FormatInt(t0.Unix(), 10) {
			t.Fatalf("fetched_at de %d = %q", id, row[2])
		}
	}
	for _, extra := range []int{2, 8} {
		if _, ok := cachedPeople[extra]; ok {
			t.Fatalf("se pidió la persona figurante %d", extra)
		}
	}
	if cachedPeople[1] != "nm0000001" || cachedPeople[3] != "" || cachedPeople[5] != "" || cachedPeople[11] != "nm0000011" {
		t.Fatalf("ids de IMDb cacheados = %+v", cachedPeople)
	}

	// Retratos.
	for _, name := range []string{"aaa111.jpg", "ccc333.jpg"} {
		if _, err := os.Stat(filepath.Join(opts.Dir, "fotos", name)); err != nil {
			t.Fatalf("falta retrato %s: %v", name, err)
		}
	}
	for _, name := range []string{"bbb222.jpg", "ddd444.jpg", "mal_nombre.jpg", "musica.jpg"} {
		if _, err := os.Stat(filepath.Join(opts.Dir, "fotos", name)); err == nil {
			t.Fatalf("no debía bajarse %s", name)
		}
	}

	// Salida.
	out := filepath.Join(opts.Dir, "salida")
	personasOut := readTSVRows(t, filepath.Join(out, "personas.tsv"))
	if strings.Join(personasOut[0], "\t") != "tmdb\timdb\tname\tphoto" {
		t.Fatalf("cabecera personas = %v", personasOut[0])
	}
	if len(personasOut) != 10 {
		t.Fatalf("personas.tsv de salida tiene %d filas: %v", len(personasOut)-1, personasOut)
	}
	personasByID := map[string][]string{}
	for _, row := range personasOut[1:] {
		personasByID[row[0]] = row
	}
	wantPerson := map[string][3]string{
		"1":  {"nm0000001", "Actor Uno", "tmdb-aaa111"},
		"2":  {"", "Figurante Uno", ""},
		"4":  {"nm0000004", "Efectos", "tmdb-ccc333"},
		"8":  {"", "Figurante Dos", ""},
		"9":  {"nm0000009", "Actor Dos", ""},
		"11": {"nm0000011", "Perfil Malo", ""},
	}
	for id, want := range wantPerson {
		row, ok := personasByID[id]
		if !ok {
			t.Fatalf("falta persona %s en personas.tsv de salida", id)
		}
		if row[1] != want[0] || row[2] != want[1] || row[3] != want[2] {
			t.Fatalf("persona %s = %v, quiero %v", id, row, want)
		}
	}
	var order []string
	for _, row := range personasOut[1:] {
		order = append(order, row[0])
	}
	if strings.Join(order, ",") != "1,2,3,4,5,8,9,10,11" {
		t.Fatalf("orden de personas = %v", order)
	}

	creditosOut := readTSVRows(t, filepath.Join(out, "creditos.tsv"))
	if strings.Join(creditosOut[0], "\t") != "title\tperson\trole\tord\tpart\textra" {
		t.Fatalf("cabecera creditos = %v", creditosOut[0])
	}
	creditSet := map[string]bool{}
	for _, row := range creditosOut[1:] {
		creditSet[strings.Join(row, "|")] = true
	}
	wantCredits := []string{
		"tt0100101|1|actor|0|Neo|0",
		"tt0100101|2|actor|1|Party Guest (uncredited)|1",
		"tt0100101|3|actor|2|Trinity|0",
		"tt0100101|11|actor|3|Morpheus|0",
		"tt0100101|4|visual_effects|10000|VFX Supervisor|0",
		"tt0100101|5|sound_department|10001|Sound Designer|0",
		"tt0100102|8|actor|0|Extra|1",
		"tt0100102|9|actor|1|Héroe|0",
		"tt0100102|10|sound_department|10000|Boom Operator|0",
	}
	if len(creditSet) != len(wantCredits) {
		t.Fatalf("creditos.tsv tiene %d filas, quiero %d: %v", len(creditSet), len(wantCredits), creditosOut)
	}
	for _, want := range wantCredits {
		if !creditSet[want] {
			t.Fatalf("falta crédito %q en %v", want, creditosOut)
		}
	}
	if strings.Contains(strings.Join(creditosOut[5], "|"), "Music") {
		t.Fatalf("aparece música en créditos")
	}

	titulosOut := readTSVRows(t, filepath.Join(out, "titulos.tsv"))
	if len(titulosOut) != 3 || titulosOut[0][0] != "title" || titulosOut[1][0] != "tt0100101" || titulosOut[2][0] != "tt0100102" {
		t.Fatalf("titulos.tsv = %v", titulosOut)
	}

	// meta.json y huella.
	metaData, err := os.ReadFile(filepath.Join(out, "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta metaFile
	if err := json.Unmarshal(metaData, &meta); err != nil {
		t.Fatalf("meta.json inválido: %v", err)
	}
	if meta.UpdatedAt != t0.Format(time.RFC3339) || meta.Movies != 2 || meta.People != 9 || meta.Credits != 9 || meta.Photos != 2 {
		t.Fatalf("meta.json = %+v", meta)
	}
	h := sha256.New()
	for _, name := range []string{"personas.tsv", "creditos.tsv", "titulos.tsv"} {
		part, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = h.Write(part)
	}
	if meta.Fingerprint != hex.EncodeToString(h.Sum(nil)) {
		t.Fatalf("huella = %s, quiero %s", meta.Fingerprint, hex.EncodeToString(h.Sum(nil)))
	}

	// Token solo en peticiones a BaseURL; ninguna salida lo contiene.
	for _, rec := range apiLog.snapshot() {
		if rec.Auth != "Bearer "+token {
			t.Fatalf("petición API sin token: %+v", rec)
		}
		if strings.Contains(rec.Path+rec.Query, token) {
			t.Fatalf("token en la URL: %+v", rec)
		}
	}
	for _, rec := range imgLog.snapshot() {
		if rec.Auth != "" {
			t.Fatalf("petición de imagen con token: %+v", rec)
		}
		if strings.Contains(rec.Path+rec.Query, token) {
			t.Fatalf("token en la URL de imagen: %+v", rec)
		}
	}
	for _, line := range progressLines {
		if strings.Contains(line, token) {
			t.Fatalf("Progress contiene el token: %q", line)
		}
	}
	if len(progressLines) < 3 {
		t.Fatalf("faltan líneas de progreso: %v", progressLines)
	}

	// Segunda pasada sin cambios: ninguna petición.
	apiBefore := len(apiLog.snapshot())
	imgBefore := len(imgLog.snapshot())
	report2, err := Update(context.Background(), opts, movies)
	if err != nil {
		t.Fatalf("segunda pasada falló: %v", err)
	}
	if report2.Changed || report2.MoviesFetched != 0 || report2.PeopleFetched != 0 || report2.PhotosFetched != 0 || report2.Errors != 0 {
		t.Fatalf("segunda pasada = %+v", report2)
	}
	if len(apiLog.snapshot()) != apiBefore || len(imgLog.snapshot()) != imgBefore {
		t.Fatalf("la segunda pasada hizo peticiones: API %d→%d, imágenes %d→%d",
			apiBefore, len(apiLog.snapshot()), imgBefore, len(imgLog.snapshot()))
	}

	// 31 días después: se vuelven a pedir las películas, no personas ni retratos.
	t1 := t0.Add(31 * 24 * time.Hour)
	opts.Now = func() time.Time { return t1 }
	report3, err := Update(context.Background(), opts, movies)
	if err != nil {
		t.Fatalf("tercera pasada falló: %v", err)
	}
	if report3.MoviesFetched != 3 || report3.PeopleFetched != 0 || report3.PhotosFetched != 0 || report3.Errors != 0 || report3.Changed {
		t.Fatalf("tercera pasada = %+v", report3)
	}
	newAPI := apiLog.snapshot()[apiBefore:]
	if len(newAPI) != 3 {
		t.Fatalf("peticiones API de la tercera pasada = %d, quiero 3: %+v", len(newAPI), newAPI)
	}
	for _, rec := range newAPI {
		if !strings.HasPrefix(rec.Path, "/movie/") || !strings.HasSuffix(rec.Path, "/credits") {
			t.Fatalf("petición inesperada tras 31 días: %+v", rec)
		}
	}
	if len(imgLog.snapshot()) != imgBefore {
		t.Fatalf("se volvieron a pedir retratos: %d→%d", imgBefore, len(imgLog.snapshot()))
	}
}

func TestUpdateRetriesAndContinues(t *testing.T) {
	dir := t.TempDir()
	var c201, c202, c203 atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/201/credits":
			if c201.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"cast":[],"crew":[]}`))
		case "/movie/202/credits":
			if c202.Add(1) <= 3 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`{"cast":[],"crew":[]}`))
		case "/movie/203/credits":
			c203.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	opts := Options{
		BaseURL:   srv.URL,
		ImageURL:  srv.URL + "/img",
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       filepath.Join(dir, "tmdb"),
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       time.Now,
	}
	movies := []Movie{
		{TMDb: 201, IMDb: "tt0000201"},
		{TMDb: 202, IMDb: "tt0000202"},
		{TMDb: 203, IMDb: "tt0000203"},
	}
	report, err := Update(context.Background(), opts, movies)
	if err != nil {
		t.Fatalf("Update falló: %v", err)
	}
	if report.MoviesFetched != 3 || report.Errors != 1 {
		t.Fatalf("informe = %+v", report)
	}
	if c201.Load() != 2 || c202.Load() != 4 || c203.Load() != 4 {
		t.Fatalf("llamadas = 201:%d 202:%d 203:%d", c201.Load(), c202.Load(), c203.Load())
	}
	for _, id := range []int{201, 202} {
		if _, err := os.Stat(filepath.Join(opts.Dir, "peliculas", strconv.Itoa(id)+".json")); err != nil {
			t.Fatalf("falta caché de %d: %v", id, err)
		}
	}
	if _, err := os.Stat(filepath.Join(opts.Dir, "peliculas", "203.json")); err == nil {
		t.Fatal("no debía cachearse la película que siempre falla")
	}
	titulos := readTSVRows(t, filepath.Join(opts.Dir, "salida", "titulos.tsv"))
	if len(titulos) != 3 {
		t.Fatalf("titulos.tsv = %v", titulos)
	}
}

func TestUpdateBadToken(t *testing.T) {
	dir := t.TempDir()
	secret := "SECRETO-TOKEN-123456"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	var progress []string
	opts := Options{
		BaseURL:   srv.URL,
		TokenPath: writeTokenFile(t, dir, secret),
		Dir:       filepath.Join(dir, "tmdb"),
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       time.Now,
		Progress: func(line string) {
			progress = append(progress, line)
		},
	}
	_, err := Update(context.Background(), opts, []Movie{{TMDb: 1, IMDb: "tt0000001"}})
	if !errors.Is(err, ErrBadToken) {
		t.Fatalf("error = %v, quiero ErrBadToken", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("el error contiene el token: %v", err)
	}
	if !strings.Contains(err.Error(), "TMDb rechaza el token de") || !strings.Contains(err.Error(), opts.TokenPath) {
		t.Fatalf("mensaje de error inesperado: %v", err)
	}
	for _, line := range progress {
		if strings.Contains(line, secret) {
			t.Fatalf("Progress contiene el token: %q", line)
		}
	}
}

func TestUpdateCancelMidPeople(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var personRequests []int
	var calls int
	var cancel context.CancelFunc

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/movie/500/credits" {
			_, _ = w.Write([]byte(`{"cast":[
			 {"id":1,"name":"P1","character":"A","order":0,"profile_path":""},
			 {"id":2,"name":"P2","character":"B","order":1,"profile_path":""},
			 {"id":3,"name":"P3","character":"C","order":2,"profile_path":""},
			 {"id":4,"name":"P4","character":"D","order":3,"profile_path":""},
			 {"id":5,"name":"P5","character":"E","order":4,"profile_path":""}
			],"crew":[]}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/person/") {
			idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/person/"), "/external_ids")
			id, _ := strconv.Atoi(idStr)
			mu.Lock()
			personRequests = append(personRequests, id)
			calls++
			n := calls
			mu.Unlock()
			if n == 3 && cancel != nil {
				cancel()
			}
			_, _ = fmt.Fprintf(w, `{"imdb_id":"nm%07d"}`, id)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	opts := Options{
		BaseURL:   srv.URL,
		ImageURL:  srv.URL + "/img",
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       filepath.Join(dir, "tmdb"),
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       time.Now,
	}
	movies := []Movie{{TMDb: 500, IMDb: "tt0000500"}}
	ctx, cancelFn := context.WithCancel(context.Background())
	cancel = cancelFn
	_, err := Update(ctx, opts, movies)
	cancelFn()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, quiero context.Canceled", err)
	}

	cacheRows := readTSVRows(t, filepath.Join(opts.Dir, "personas.tsv"))
	if len(cacheRows) == 0 || len(cacheRows) >= 5 {
		t.Fatalf("personas apuntadas antes del corte = %d", len(cacheRows))
	}
	done := map[int]bool{}
	for _, row := range cacheRows {
		id, _ := strconv.Atoi(row[0])
		done[id] = true
	}

	mu.Lock()
	before := len(personRequests)
	mu.Unlock()
	report, err := Update(context.Background(), opts, movies)
	if err != nil {
		t.Fatalf("pasada siguiente falló: %v", err)
	}
	mu.Lock()
	after := append([]int(nil), personRequests[before:]...)
	mu.Unlock()
	for _, id := range after {
		if done[id] {
			t.Fatalf("se repitió la persona %d ya apuntada", id)
		}
	}
	if report.PeopleFetched != 5-len(done) {
		t.Fatalf("PeopleFetched = %d, quiero %d", report.PeopleFetched, 5-len(done))
	}
	finalRows := readTSVRows(t, filepath.Join(opts.Dir, "personas.tsv"))
	if len(finalRows) != 5 {
		t.Fatalf("personas.tsv final tiene %d líneas", len(finalRows))
	}
}

func TestUpdateReparaPersonasDanadas(t *testing.T) {
	dir := t.TempDir()
	tmdbDir := filepath.Join(dir, "tmdb")
	if err := os.MkdirAll(tmdbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	personasPath := filepath.Join(tmdbDir, "personas.tsv")
	if err := os.WriteFile(personasPath, []byte("123\tnm12"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/600/credits":
			_, _ = w.Write([]byte(`{"cast":[{"id":456,"name":"Nueva","character":"A","order":0,"profile_path":""}],"crew":[]}`))
		case "/person/456/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":"nm0000456"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	var progress []string
	opts := Options{
		BaseURL:   api.URL,
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       tmdbDir,
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) },
		Progress:  func(line string) { progress = append(progress, line) },
	}
	if _, err := Update(context.Background(), opts, []Movie{{TMDb: 600, IMDb: "tt0600600"}}); err != nil {
		t.Fatalf("Update falló: %v", err)
	}
	personas, err := loadPersonas(personasPath, nil)
	if err != nil {
		t.Fatalf("loadPersonas: %v", err)
	}
	if _, ok := personas[123]; ok {
		t.Fatalf("personas[123] no debía existir: %v", personas)
	}
	if personas[456] != "nm0000456" {
		t.Fatalf("personas[456] = %q; se esperaba nm0000456", personas[456])
	}
	foundWarning := false
	for _, line := range progress {
		if strings.Contains(line, "personas.tsv línea 1 dañada: se volverá a pedir") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("falta el aviso de línea dañada: %v", progress)
	}
}

func TestUpdateCacheDanadaSeVuelveAPedir(t *testing.T) {
	dir := t.TempDir()
	tmdbDir := filepath.Join(dir, "tmdb")
	if err := os.MkdirAll(filepath.Join(tmdbDir, "peliculas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmdbDir, "peliculas", "700.json"), []byte("{roto"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/movie/700/credits" {
			_, _ = w.Write([]byte(`{"cast":[],"crew":[]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()
	var progress []string
	opts := Options{
		BaseURL:   api.URL,
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       tmdbDir,
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       time.Now,
		Progress:  func(line string) { progress = append(progress, line) },
	}
	report, err := Update(context.Background(), opts, []Movie{{TMDb: 700, IMDb: "tt0700700"}})
	if err != nil {
		t.Fatalf("Update con caché dañada falló: %v", err)
	}
	if report.MoviesFetched != 1 || !report.Changed {
		t.Fatalf("informe = %+v", report)
	}
	foundWarning := false
	for _, line := range progress {
		if strings.Contains(line, "caché dañada de 700: se vuelve a pedir") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("falta el aviso de caché dañada: %v", progress)
	}
	data, err := os.ReadFile(filepath.Join(tmdbDir, "peliculas", "700.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cache movieCache
	if err := json.Unmarshal(data, &cache); err != nil || cache.Status != "ok" {
		t.Fatalf("caché tras Update = %q, %v", data, err)
	}
}

func TestUpdateRetratoVacioSeRebaja(t *testing.T) {
	dir := t.TempDir()
	tmdbDir := filepath.Join(dir, "tmdb")
	fotosDir := filepath.Join(tmdbDir, "fotos")
	if err := os.MkdirAll(fotosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fotosDir, "aaa111.jpg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/701/credits":
			_, _ = w.Write([]byte(`{"cast":[{"id":1,"name":"Uno","character":"A","order":0,"profile_path":"/aaa111.jpg"}],"crew":[]}`))
		case "/person/1/external_ids":
			_, _ = w.Write([]byte(`{"imdb_id":""}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	var imageRequests atomic.Int32
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		imageRequests.Add(1)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	}))
	defer img.Close()
	opts := Options{
		BaseURL:   api.URL,
		ImageURL:  img.URL,
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       tmdbDir,
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       time.Now,
	}
	report, err := Update(context.Background(), opts, []Movie{{TMDb: 701, IMDb: "tt0700701"}})
	if err != nil {
		t.Fatalf("Update falló: %v", err)
	}
	if report.PhotosFetched != 1 || report.Photos != 1 || imageRequests.Load() != 1 {
		t.Fatalf("retratos = %+v, peticiones = %d", report, imageRequests.Load())
	}
	info, err := os.Stat(filepath.Join(fotosDir, "aaa111.jpg"))
	if err != nil || info.Size() == 0 {
		t.Fatalf("el retrato no se volvió a bajar: %v, %v", info, err)
	}
	personasOut := readTSVRows(t, filepath.Join(tmdbDir, "salida", "personas.tsv"))
	if len(personasOut) != 2 || personasOut[1][3] != "tmdb-aaa111" {
		t.Fatalf("personas.tsv de salida = %v", personasOut)
	}
}

func TestUpdateLimiteNoTocaSalida(t *testing.T) {
	dir := t.TempDir()
	tmdbDir := filepath.Join(dir, "tmdb")
	salida := filepath.Join(tmdbDir, "salida")
	if err := os.MkdirAll(salida, 0o755); err != nil {
		t.Fatal(err)
	}
	originalMeta := `{"updated_at":"2026-12-19T09:30:00Z","fingerprint":"huella-vieja","movies":2}`
	if err := os.WriteFile(filepath.Join(salida, "meta.json"), []byte(originalMeta), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(salida, "marca.txt"), []byte("intacto"), 0o644); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/movie/") {
			_, _ = w.Write([]byte(`{"cast":[],"crew":[]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()
	opts := Options{
		BaseURL:   api.URL,
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       tmdbDir,
		RPS:       1000,
		Refresh:   time.Hour,
		Limit:     1,
		Now:       time.Now,
	}
	report, err := Update(context.Background(), opts, []Movie{
		{TMDb: 801, IMDb: "tt0800801"},
		{TMDb: 802, IMDb: "tt0800802"},
	})
	if err != nil {
		t.Fatalf("Update falló: %v", err)
	}
	if report.Movies != 1 || report.Changed {
		t.Fatalf("informe = %+v", report)
	}
	data, err := os.ReadFile(filepath.Join(salida, "meta.json"))
	if err != nil || string(data) != originalMeta {
		t.Fatalf("salida/meta.json cambió: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(salida, "marca.txt")); err != nil {
		t.Fatalf("la salida se tocó: %v", err)
	}
	limitedMeta := readTSVRows(t, filepath.Join(tmdbDir, "salida-limite", "titulos.tsv"))
	if len(limitedMeta) != 2 || limitedMeta[1][0] != "tt0800801" {
		t.Fatalf("salida-limite/titulos.tsv = %v", limitedMeta)
	}
}

func TestUpdateSalidaEncogeNoSeSustituye(t *testing.T) {
	dir := t.TempDir()
	tmdbDir := filepath.Join(dir, "tmdb")
	salida := filepath.Join(tmdbDir, "salida")
	if err := os.MkdirAll(salida, 0o755); err != nil {
		t.Fatal(err)
	}
	originalMeta := `{"updated_at":"2026-12-19T09:30:00Z","fingerprint":"huella-vieja","movies":10}`
	if err := os.WriteFile(filepath.Join(salida, "meta.json"), []byte(originalMeta), 0o644); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/movie/") {
			_, _ = w.Write([]byte(`{"cast":[],"crew":[]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()
	opts := Options{
		BaseURL:   api.URL,
		TokenPath: writeTokenFile(t, dir, "token"),
		Dir:       tmdbDir,
		RPS:       1000,
		Refresh:   time.Hour,
		Now:       time.Now,
	}
	movies := make([]Movie, 5)
	for i := range movies {
		movies[i] = Movie{TMDb: 900 + i, IMDb: "tt00009" + strconv.Itoa(i)}
	}
	_, err := Update(context.Background(), opts, movies)
	if err == nil || !strings.Contains(err.Error(), "la salida de TMDb encoge de 10 a 5 películas; no se sustituye") {
		t.Fatalf("error = %v", err)
	}
	data, readErr := os.ReadFile(filepath.Join(salida, "meta.json"))
	if readErr != nil || string(data) != originalMeta {
		t.Fatalf("salida/meta.json cambió: %q, %v", data, readErr)
	}
}
