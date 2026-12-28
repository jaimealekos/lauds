// Conversiones comunes de la lectura de Plex: identificadores, fechas, guid y
// extra_data.
package plexreader

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// plexID arma el identificador propio de una entidad de Plex.
func plexID(kind string, n int64) string {
	return model.ID(model.ServerPlex, kind, strconv.FormatInt(n, 10))
}

// plexSource arma el origen de una entidad de Plex.
func plexSource(n int64) model.Source {
	return model.Source{Server: model.ServerPlex, NativeID: strconv.FormatInt(n, 10)}
}

// text lee una columna de texto; NULL o ausente queda "".
func text(row sqlitecli.Row, key string) string {
	s, _ := row.String(key)
	return s
}

// intPtr lee una columna entera; NULL o ausente queda nil.
func intPtr(row sqlitecli.Row, key string) *int64 {
	if v, ok := row.Int(key); ok {
		return &v
	}
	return nil
}

// floatPtr lee una columna decimal; NULL o ausente queda nil.
func floatPtr(row sqlitecli.Row, key string) *float64 {
	if v, ok := row.Float(key); ok {
		return &v
	}
	return nil
}

// intOrZero lee una columna entera; NULL o ausente queda 0.
func intOrZero(row sqlitecli.Row, key string) int64 {
	v, _ := row.Int(key)
	return v
}

// parseInstant convierte un instante de Plex: entero Unix o texto UTC
// «AAAA-MM-DD HH:MM:SS». NULL, 0 o texto vacío dan nil; un texto ilegible da
// nil y un aviso.
func parseInstant(row sqlitecli.Row, key, owner string, report *model.Report) *time.Time {
	if n, ok := row.Int(key); ok {
		if n == 0 {
			return nil
		}
		t := time.Unix(n, 0).UTC()
		return &t
	}
	if s, ok := row.String(key); ok {
		if s == "" {
			return nil
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC)
		if err != nil {
			report.AddWarning(fmt.Sprintf("%s: fecha %s ilegible: %q", owner, key, s))
			return nil
		}
		return &t
	}
	return nil
}

// releaseDate convierte originally_available_at a AAAA-MM-DD; "" si no hay.
func releaseDate(row sqlitecli.Row, owner string, report *model.Report) string {
	t := parseInstant(row, "originally_available_at", owner, report)
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// detailsInstant guarda un instante como RFC 3339 en Details si existe.
func detailsInstant(details map[string]string, row sqlitecli.Row, key, owner string, report *model.Report) {
	t := parseInstant(row, key, owner, report)
	if t != nil {
		details[key] = t.Format(time.RFC3339)
	}
}

// detailsInt guarda un entero no nulo y distinto de cero en Details.
func detailsInt(details map[string]string, row sqlitecli.Row, key string) {
	if v, ok := row.Int(key); ok && v != 0 {
		details[key] = strconv.FormatInt(v, 10)
	}
}

// detailsFloat guarda un decimal no nulo y distinto de cero en Details.
func detailsFloat(details map[string]string, row sqlitecli.Row, key string) {
	if v, ok := row.Float(key); ok && v != 0 {
		details[key] = strconv.FormatFloat(v, 'g', -1, 64)
	}
}

// detailsBool guarda un booleano SQLite (0/1) si es distinto de cero.
func detailsBool(details map[string]string, row sqlitecli.Row, key string) {
	if v, ok := row.Int(key); ok && v != 0 {
		details[key] = strconv.FormatInt(v, 10)
	}
}

// detailsText guarda un texto no vacío en Details.
func detailsText(details map[string]string, row sqlitecli.Row, key string) {
	if v := text(row, key); v != "" {
		details[key] = v
	}
}

// addExtraData carga en details las claves de extra_data salvo «url». Los
// textos quedan tal cual y el resto como JSON compacto; si no es un objeto JSON
// válido se guarda el texto crudo en details["extra_data"] y se avisa.
func addExtraData(details map[string]string, raw, owner string, report *model.Report) {
	if raw == "" {
		return
	}
	values, ok := parseExtraData(raw)
	if !ok {
		details["extra_data"] = raw
		report.AddWarning(fmt.Sprintf("%s: extra_data no es un objeto JSON válido", owner))
		return
	}
	for k, v := range values {
		details[k] = v
	}
}

// parseExtraData interpreta extra_data como objeto JSON y devuelve sus claves
// salvo «url», ya convertidas a texto.
func parseExtraData(raw string) (map[string]string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]string{}, true
	}
	if trimmed[0] != '{' {
		return nil, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &object); err != nil {
		return nil, false
	}
	values := make(map[string]string, len(object))
	for key, value := range object {
		if key == "url" {
			continue
		}
		var asText string
		if err := json.Unmarshal(value, &asText); err == nil {
			values[key] = asText
			continue
		}
		var compact bytes.Buffer
		_ = json.Compact(&compact, value)
		values[key] = compact.String()
	}
	return values, true
}

// appendUnique añade un valor a una lista de textos si no estaba ya.
func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

// containsText dice si un texto está en la lista.
func containsText(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// externalIDsFromGuid extrae los identificadores externos del guid de Plex.
func externalIDsFromGuid(guid string, external map[string]string) {
	switch {
	case strings.HasPrefix(guid, "plex://"):
		external["plex"] = guid
	case strings.HasPrefix(guid, "com.plexapp.agents."):
		rest := strings.TrimPrefix(guid, "com.plexapp.agents.")
		idx := strings.Index(rest, "://")
		if idx <= 0 {
			return
		}
		agent := rest[:idx]
		value := rest[idx+3:]
		if q := strings.Index(value, "?"); q >= 0 {
			value = value[:q]
		}
		if value == "" || strings.Contains(value, "/") {
			return
		}
		key := ""
		switch agent {
		case "imdb":
			key = "imdb"
		case "themoviedb":
			key = "tmdb"
		case "thetvdb":
			key = "tvdb"
		case "musicbrainz":
			key = "musicbrainz"
		}
		if key != "" {
			external[key] = value
		}
	}
}
