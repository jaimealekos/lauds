package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("escribir configuración: %v", err)
	}
	return path
}

func TestLoadRutaInexistenteDevuelveDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-existe.json")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load = %+v, se esperaba Default() = %+v", got, Default())
	}
}

func TestLoadObjetoVacioDevuelveDefault(t *testing.T) {
	path := writeConfig(t, `{}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load = %+v, se esperaba Default() = %+v", got, Default())
	}
}

func TestLoadCambiaSoloClavesPresentes(t *testing.T) {
	path := writeConfig(t, `{"listen":"127.0.0.1:9000","refresh_interval":"30m"}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Listen = "127.0.0.1:9000"
	want.RefreshInterval = Duration(30 * time.Minute)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadCompressionAnidadaCampoACampo(t *testing.T) {
	path := writeConfig(t, `{"compression":{"min_size_bytes":1}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Compression.MinSizeBytes = 1
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadTargetBPPReemplazaMapaEntero(t *testing.T) {
	path := writeConfig(t, `{"compression":{"target_bpp":{"sd":0.05}}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Compression.TargetBPP = map[string]float64{"sd": 0.05}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("target_bpp = %v, se esperaba exactamente %v", got.Compression.TargetBPP, want.Compression.TargetBPP)
	}
}

func TestLoadRefreshIntervalCeroYAceptaNegativoNo(t *testing.T) {
	zeroPath := writeConfig(t, `{"refresh_interval":"0s"}`)
	got, err := Load(zeroPath)
	if err != nil {
		t.Fatalf("Load 0s: %v", err)
	}
	if got.RefreshInterval != 0 {
		t.Errorf("refresh_interval = %v, se esperaba 0", time.Duration(got.RefreshInterval))
	}

	negPath := writeConfig(t, `{"refresh_interval":"-1m"}`)
	if _, err := Load(negPath); err == nil {
		t.Fatal("Load -1m debía fallar")
	} else if !strings.Contains(err.Error(), "refresh_interval") || !strings.Contains(err.Error(), "-1m0s") {
		t.Errorf("el error no nombra clave y valor: %v", err)
	}
}

func TestLoadClaveDesconocidaNombraLaClave(t *testing.T) {
	path := writeConfig(t, `{"lisen":"x"}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con clave desconocida debía fallar")
	}
	if !strings.Contains(err.Error(), "lisen") {
		t.Errorf("el error no nombra lisen: %v", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("el error no contiene la ruta %q: %v", path, err)
	}
}

func TestLoadCIDRInvalidoFallaYNombraValor(t *testing.T) {
	path := writeConfig(t, `{"trusted_networks":["300.0.0.0/8"]}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con CIDR inválido debía fallar")
	}
	if !strings.Contains(err.Error(), "300.0.0.0/8") || !strings.Contains(err.Error(), "trusted_networks") {
		t.Errorf("el error no nombra clave y valor: %v", err)
	}
}

func TestDurationIdaYVueltaJSON(t *testing.T) {
	raw, err := json.Marshal(Duration(6 * time.Hour))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(raw) != `"6h0m0s"` {
		t.Errorf("Marshal = %s, se esperaba \"6h0m0s\"", raw)
	}
	var got Duration
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if time.Duration(got) != 6*time.Hour {
		t.Errorf("Unmarshal = %v, se esperaba 6h", time.Duration(got))
	}
}

func TestLoadClaveDesconocidaEnCompression(t *testing.T) {
	path := writeConfig(t, `{"compression":{"min_size":1}}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con clave desconocida en compression debía fallar")
	}
	if !strings.Contains(err.Error(), "min_size") {
		t.Errorf("el error no nombra min_size: %v", err)
	}
}

func TestLoadNullEquivaleAusente(t *testing.T) {
	path := writeConfig(t, `{"listen":null,"trusted_networks":null,"refresh_interval":null,"compression":{"min_size_bytes":null,"target_bpp":null,"efficient_codecs":null}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load = %+v, se esperaba Default() = %+v", got, Default())
	}
}

func TestLoadJSONRotoErrorConRuta(t *testing.T) {
	path := writeConfig(t, `{"listen":`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con JSON roto debía fallar")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("el error no contiene la ruta %q: %v", path, err)
	}
	if !strings.Contains(err.Error(), "corrige el JSON o borra el fichero") {
		t.Errorf("el error no sugiere corregir o borrar: %v", err)
	}
}

func TestLoadValidaciones(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantSub string
	}{
		{"listen vacío", `{"listen":""}`, "listen"},
		{"url descargas inválida", `{"downloads_url":"ftp://host"}`, "downloads_url"},
		{"url compresión sin host", `{"compression_url":"http://"}`, "compression_url"},
		{"clase target_bpp desconocida", `{"compression":{"target_bpp":{"4k":0.05}}}`, "4k"},
		{"target_bpp no positivo", `{"compression":{"target_bpp":{"sd":0}}}`, "sd"},
		{"target_bpp negativo", `{"compression":{"target_bpp":{"sd":-1}}}`, "target_bpp"},
		{"refresh_interval texto inválido", `{"refresh_interval":"abc"}`, "duración inválida"},
		{"refresh_interval número", `{"refresh_interval":5}`, "duración debe ser texto"},
		{"fps no positivo", `{"compression":{"fps_per_megapixel":0}}`, "fps_per_megapixel"},
		{"min_size_bytes negativo", `{"compression":{"min_size_bytes":-1}}`, "min_size_bytes"},
		{"min_saving_bytes negativo", `{"compression":{"min_saving_bytes":-1}}`, "min_saving_bytes"},
		{"image_widths vacío", `{"image_widths":[]}`, "image_widths: lista vacía"},
		{"image_widths pequeño", `{"image_widths":[8]}`, "ancho 8 fuera"},
		{"image_widths grande", `{"image_widths":[4096]}`, "ancho 4096 fuera"},
		{"image_widths repetido", `{"image_widths":[240,240]}`, "repetido"},
		{"sync_chunk_rows bajo", `{"sync_chunk_rows":10}`, "sync_chunk_rows"},
		{"sync_chunk_rows alto", `{"sync_chunk_rows":200000}`, "sync_chunk_rows"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.content)
			_, err := Load(path)
			if err == nil {
				t.Fatal("Load debía fallar")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("el error %q no contiene %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestDefaultValores(t *testing.T) {
	want := Config{
		Listen:          "0.0.0.0:8097",
		TrustedNetworks: []string{"127.0.0.0/8", "::1/128", "100.64.0.0/10", "fd7a:115c:a1e0::/48"},
		PlexDB:          "/volume1/PlexMediaServer/AppData/Plex Media Server/Plug-in Support/Databases/com.plexapp.plugins.library.db",
		PlexCopy:        "",
		WorkDir:         "tmp",
		ExportDir:       "exportacion/plex",
		SQLite:          "sqlite3",
		RefreshInterval: Duration(6 * time.Hour),
		DownloadsURL:    "http://127.0.0.1:8096",
		CompressionURL:  "http://127.0.0.1:8098",
		Compression: Compression{
			EfficientCodecs:  []string{"hevc", "h265", "av1", "vp9"},
			TargetBPP:        map[string]float64{"2160p": 0.0479, "1080p": 0.0479, "720p": 0.0532, "sd": 0.0484},
			MinSizeBytes:     20971520,
			MinSavingBytes:   0,
			AudioBitsPerChan: 128000,
			FPSPerMegapixel:  70,
		},
		PlexDataDir:   "/volume1/PlexMediaServer/AppData/Plex Media Server",
		ImagesDir:     "/volume1/apps/bibliotecario/imagenes",
		ImageWidths:   []int{240, 480},
		WebDir:        "/volume1/apps/bibliotecario/web",
		SyncChunkRows: 4000,
		Health: Health{
			LowResWidth:    1200,
			LowResHeight:   700,
			YearTolerance:  1,
			Languages:      []string{"es", "spa", "esp", "es-es", "es-419", "es-mx", "spanish", "español", "espanol", "castellano"},
			VideoExts:      []string{".mkv", ".mp4", ".avi", ".m4v", ".mov", ".wmv", ".mpg", ".mpeg", ".ts", ".m2ts", ".webm", ".flv", ".divx", ".ogm", ".vob", ".iso"},
			CheckFiles:     true,
			RemovalEnabled: true,
			RemovalLog:     "/volume1/apps/bibliotecario/datos/borrados.jsonl",
		},
		Cine: Cine{
			Enabled:         true,
			Dir:             "/volume1/apps/bibliotecario/cine",
			BaseURL:         "https://datasets.imdbws.com",
			RefreshInterval: Duration(720 * time.Hour),
			MinInterval:     Duration(24 * time.Hour),
			MinRatio:        0.9,
			Nice:            19,
			TMDb: CineTMDb{
				Enabled:   true,
				TokenPath: "",
				BaseURL:   "https://api.themoviedb.org/3",
				ImageURL:  "https://image.tmdb.org/t/p/w185",
				RPS:       20,
				Refresh:   Duration(720 * time.Hour),
			},
		},
		Play: Play{
			Enabled: true, PlexURL: "http://127.0.0.1:32400", PlexPreferences: "/volume1/PlexMediaServer/AppData/Plex Media Server/Preferences.xml",
			ClientID: "bibliotecario-nas", RemuxURL: "http://127.0.0.1:8099", MaxSessions: 6, SessionTTL: Duration(6 * time.Hour),
			WatchedRatio: 0.9, MaxBitrateKbps: 20000, Resolution: "1920x1080",
		},
	}
	if got := Default(); !reflect.DeepEqual(got, want) {
		t.Errorf("Default() = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadTerceraEntrega(t *testing.T) {
	path := writeConfig(t, `{"plex_data_dir":"/p","images_dir":"/i","image_widths":[320],"web_dir":"","sync_chunk_rows":500}`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.PlexDataDir != "/p" || c.ImagesDir != "/i" || len(c.ImageWidths) != 1 || c.ImageWidths[0] != 320 || c.WebDir != "" || c.SyncChunkRows != 500 {
		t.Fatalf("valores leídos inesperados: %+v", c)
	}
}

func TestLoadHealthAnidadaCampoACampo(t *testing.T) {
	path := writeConfig(t, `{"health":{"low_res_width":1000}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Health.LowResWidth = 1000
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadHealthVariosCampos(t *testing.T) {
	path := writeConfig(t, `{"health":{"check_files":false,"languages":["fr"],"video_exts":[".mkv"],"removal_enabled":false,"removal_log":""}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Health.CheckFiles = false
	want.Health.Languages = []string{"fr"}
	want.Health.VideoExts = []string{".mkv"}
	want.Health.RemovalEnabled = false
	want.Health.RemovalLog = ""
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadHealthClaveDesconocida(t *testing.T) {
	path := writeConfig(t, `{"health":{"low_res":1000}}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con clave desconocida en health debía fallar")
	}
	if !strings.Contains(err.Error(), "low_res") {
		t.Errorf("el error no nombra low_res: %v", err)
	}
}

func TestLoadHealthNullEquivaleAusente(t *testing.T) {
	path := writeConfig(t, `{"health":null}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load = %+v, se esperaba Default() = %+v", got, Default())
	}
}

func TestLoadHealthValidaciones(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantSub string
	}{
		{"low_res_width cero", `{"health":{"low_res_width":0}}`, "low_res_width"},
		{"low_res_width negativo", `{"health":{"low_res_width":-1}}`, "low_res_width"},
		{"low_res_height cero", `{"health":{"low_res_height":0}}`, "low_res_height"},
		{"year_tolerance negativo", `{"health":{"year_tolerance":-1}}`, "year_tolerance"},
		{"languages vacío", `{"health":{"languages":[]}}`, "languages"},
		{"video_exts vacío", `{"health":{"video_exts":[]}}`, "video_exts"},
		{"video_exts sin punto", `{"health":{"video_exts":["mkv"]}}`, "video_exts"},
		{"video_exts solo punto", `{"health":{"video_exts":["."]}}`, "video_exts"},
		{"removal_log vacío", `{"health":{"removal_enabled":true,"removal_log":""}}`, "removal_log"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.content)
			_, err := Load(path)
			if err == nil {
				t.Fatal("Load debía fallar")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("el error %q no contiene %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestLoadCineAnidadaCampoACampo(t *testing.T) {
	path := writeConfig(t, `{"cine":{"enabled":false}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Cine.Enabled = false
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadCineVariosCampos(t *testing.T) {
	path := writeConfig(t, `{"cine":{"dir":"/c","base_url":"http://host/imdb","refresh_interval":"48h","min_interval":"2h","min_ratio":0.5,"nice":10}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Cine.Dir = "/c"
	want.Cine.BaseURL = "http://host/imdb"
	want.Cine.RefreshInterval = Duration(48 * time.Hour)
	want.Cine.MinInterval = Duration(2 * time.Hour)
	want.Cine.MinRatio = 0.5
	want.Cine.Nice = 10
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadCineClaveDesconocida(t *testing.T) {
	path := writeConfig(t, `{"cine":{"ratio":0.5}}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con clave desconocida en cine debía fallar")
	}
	if !strings.Contains(err.Error(), "ratio") {
		t.Errorf("el error no nombra ratio: %v", err)
	}
}

func TestLoadCineNullEquivaleAusente(t *testing.T) {
	path := writeConfig(t, `{"cine":null}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load = %+v, se esperaba Default() = %+v", got, Default())
	}
}

func TestLoadCineValidaciones(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantSub string
	}{
		{"dir vacío", `{"cine":{"dir":""}}`, "cine.dir"},
		{"base_url vacía", `{"cine":{"base_url":""}}`, "cine.base_url"},
		{"base_url inválida", `{"cine":{"base_url":"ftp://host"}}`, "cine.base_url"},
		{"refresh_interval cero", `{"cine":{"refresh_interval":"0s"}}`, "cine.refresh_interval"},
		{"min_interval negativo", `{"cine":{"min_interval":"-1h"}}`, "cine.min_interval"},
		{"min_ratio cero", `{"cine":{"min_ratio":0}}`, "cine.min_ratio"},
		{"min_ratio mayor que uno", `{"cine":{"min_ratio":1.5}}`, "cine.min_ratio debe estar entre 0 y 1"},
		{"nice negativo", `{"cine":{"nice":-1}}`, "cine.nice"},
		{"nice fuera de rango", `{"cine":{"nice":20}}`, "cine.nice"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.content)
			_, err := Load(path)
			if err == nil {
				t.Fatal("Load debía fallar")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("el error %q no contiene %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestDefaultPlay(t *testing.T) {
	p := Default().Play
	if !p.Enabled || p.PlexURL != "http://127.0.0.1:32400" || p.RemuxURL != "http://127.0.0.1:8099" ||
		p.ClientID != "bibliotecario-nas" || p.MaxSessions != 6 || p.SessionTTL != Duration(6*time.Hour) ||
		p.WatchedRatio != 0.9 || p.MaxBitrateKbps != 20000 || p.Resolution != "1920x1080" ||
		p.PlexPreferences != "/volume1/PlexMediaServer/AppData/Plex Media Server/Preferences.xml" {
		t.Errorf("Default().Play = %+v", p)
	}
}

func TestLoadPlayAnidadaCampoACampo(t *testing.T) {
	path := writeConfig(t, `{"play":{"enabled":false}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Play.Enabled = false
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadPlayVariosCampos(t *testing.T) {
	path := writeConfig(t, `{"play":{"plex_url":"http://h:1","plex_preferences":"/p.xml","client_id":"c","remux_url":"http://r:2","max_sessions":2,"session_ttl":"1h","watched_ratio":0.8,"max_bitrate_kbps":8000,"resolution":"1280x720"}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Play = Play{Enabled: true, PlexURL: "http://h:1", PlexPreferences: "/p.xml", ClientID: "c", RemuxURL: "http://r:2",
		MaxSessions: 2, SessionTTL: Duration(time.Hour), WatchedRatio: 0.8, MaxBitrateKbps: 8000, Resolution: "1280x720"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadPlayClaveDesconocida(t *testing.T) {
	path := writeConfig(t, `{"play":{"token":"x"}}`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("Load con clave desconocida en play: err = %v", err)
	}
}

func TestLoadPlayValidaciones(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantSub string
	}{
		{"watched_ratio 0", `{"play":{"watched_ratio":0}}`, "play.watched_ratio"},
		{"watched_ratio 1.5", `{"play":{"watched_ratio":1.5}}`, "play.watched_ratio"},
		{"resolution 1080p", `{"play":{"resolution":"1080p"}}`, "play.resolution"},
		{"plex_url sin esquema", `{"play":{"plex_url":"127.0.0.1:32400"}}`, "play.plex_url"},
		{"remux_url vacía", `{"play":{"remux_url":""}}`, "play.remux_url"},
		{"preferences vacío", `{"play":{"plex_preferences":""}}`, "play.plex_preferences"},
		{"client_id vacío", `{"play":{"client_id":""}}`, "play.client_id"},
		{"max_sessions 0", `{"play":{"max_sessions":0}}`, "play.max_sessions"},
		{"session_ttl 0", `{"play":{"session_ttl":"0s"}}`, "play.session_ttl"},
		{"max_bitrate 0", `{"play":{"max_bitrate_kbps":0}}`, "play.max_bitrate_kbps"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.content))
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("err = %v, se esperaba que nombrase %s", err, tc.wantSub)
			}
		})
	}
	if _, err := Load(writeConfig(t, `{"play":{"enabled":false,"watched_ratio":0}}`)); err != nil {
		t.Errorf("con play.enabled false no se valida: %v", err)
	}
}

func TestLoadCineTMDbAnidadaCampoACampo(t *testing.T) {
	path := writeConfig(t, `{"cine":{"tmdb":{"rps":10}}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Cine.TMDb.RPS = 10
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadCineTMDbVariosCampos(t *testing.T) {
	path := writeConfig(t, `{"cine":{"tmdb":{"enabled":false,"token_path":"/t.token","base_url":"http://api","image_url":"https://img","rps":5,"refresh":"24h"}}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	want.Cine.TMDb = CineTMDb{
		Enabled:   false,
		TokenPath: "/t.token",
		BaseURL:   "http://api",
		ImageURL:  "https://img",
		RPS:       5,
		Refresh:   Duration(24 * time.Hour),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, se esperaba %+v", got, want)
	}
}

func TestLoadCineTMDbClaveDesconocida(t *testing.T) {
	path := writeConfig(t, `{"cine":{"tmdb":{"rate":5}}}`)
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load con clave desconocida en tmdb debía fallar")
	}
	if !strings.Contains(err.Error(), "rate") {
		t.Errorf("el error no nombra rate: %v", err)
	}
}

func TestLoadCineTMDbNullEquivaleAusente(t *testing.T) {
	path := writeConfig(t, `{"cine":{"tmdb":null}}`)
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load = %+v, se esperaba Default() = %+v", got, Default())
	}
}

func TestLoadCineTMDbValidaciones(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantSub string
	}{
		{"rps cero", `{"cine":{"tmdb":{"rps":0}}}`, "cine.tmdb.rps"},
		{"rps negativo", `{"cine":{"tmdb":{"rps":-1}}}`, "cine.tmdb.rps"},
		{"rps demasiado alto", `{"cine":{"tmdb":{"rps":51}}}`, "cine.tmdb.rps"},
		{"base_url inválida", `{"cine":{"tmdb":{"base_url":"ftp://host"}}}`, "cine.tmdb.base_url"},
		{"base_url vacía", `{"cine":{"tmdb":{"base_url":""}}}`, "cine.tmdb.base_url"},
		{"image_url sin esquema", `{"cine":{"tmdb":{"image_url":"image.tmdb.org"}}}`, "cine.tmdb.image_url"},
		{"refresh cero", `{"cine":{"tmdb":{"refresh":"0s"}}}`, "cine.tmdb.refresh"},
		{"refresh negativo", `{"cine":{"tmdb":{"refresh":"-1h"}}}`, "cine.tmdb.refresh"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.content))
			if err == nil {
				t.Fatal("Load debía fallar")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("el error %q no contiene %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestLoadCineTMDbSeValidaSoloSiAmbosActivos(t *testing.T) {
	if _, err := Load(writeConfig(t, `{"cine":{"tmdb":{"enabled":false,"rps":0,"refresh":"0s"}}}`)); err != nil {
		t.Errorf("con cine.tmdb.enabled false no se valida: %v", err)
	}
	if _, err := Load(writeConfig(t, `{"cine":{"enabled":false,"tmdb":{"rps":0,"refresh":"0s"}}}`)); err != nil {
		t.Errorf("con cine.enabled false no se valida: %v", err)
	}
}

func TestCineTMDbTokenPath(t *testing.T) {
	c := Default().Cine
	c.Dir = "/cine"
	if got, want := c.TMDbTokenPath(), filepath.Join("/cine", "tmdb.token"); got != want {
		t.Errorf("TMDbTokenPath sin token_path = %q, se esperaba %q", got, want)
	}
	c.TMDb.TokenPath = "/otro/tmdb.token"
	if got := c.TMDbTokenPath(); got != "/otro/tmdb.token" {
		t.Errorf("TMDbTokenPath con token_path = %q, se esperaba /otro/tmdb.token", got)
	}
}
