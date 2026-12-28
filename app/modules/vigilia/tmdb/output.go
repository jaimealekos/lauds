// Escritura de los intermedios de salida y meta.json.
package tmdb

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const minOutputRatio = 0.9

type metaFile struct {
	UpdatedAt   string `json:"updated_at"`
	Fingerprint string `json:"fingerprint"`
	Movies      int    `json:"movies"`
	People      int    `json:"people"`
	Credits     int    `json:"credits"`
	Photos      int    `json:"photos"`
}

type creditRow struct {
	title  string
	person int
	role   string
	ord    int
	part   string
	extra  int
}

type personRow struct {
	id    int
	imdb  string
	name  string
	photo string
}

func cleanField(s string) string {
	return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func writeOutput(dir string, limited bool, fotosDir string, movies []Movie, caches map[int]*movieCache, personas map[int]string, personNames map[int]string, photoBase map[int]string, now time.Time) (bool, error) {
	outName := "salida"
	if limited {
		outName = "salida-limite"
	}
	outDir := filepath.Join(dir, outName)
	prevMeta, hadPrev := readPrevMeta(outDir)
	prevFingerprint := prevMeta.Fingerprint

	var credits []creditRow
	var titles []string
	personSet := map[int]bool{}

	for _, m := range movies {
		cache := caches[m.TMDb]
		if cache == nil || cache.Status != "ok" {
			continue
		}
		titles = append(titles, m.IMDb)
		for _, c := range cache.Cast {
			credits = append(credits, creditRow{
				title:  m.IMDb,
				person: c.ID,
				role:   "actor",
				ord:    c.Order,
				part:   cleanField(c.Character),
				extra:  boolInt(IsExtra(c.Character)),
			})
			personSet[c.ID] = true
		}
		for i, c := range cache.Crew {
			var role string
			switch c.Department {
			case "Visual Effects":
				role = "visual_effects"
			case "Sound":
				role = "sound_department"
			default:
				continue
			}
			credits = append(credits, creditRow{
				title:  m.IMDb,
				person: c.ID,
				role:   role,
				ord:    10000 + i,
				part:   cleanField(c.Job),
				extra:  boolInt(IsExtra(c.Job)),
			})
			personSet[c.ID] = true
		}
	}
	sort.Strings(titles)
	sort.SliceStable(credits, func(i, j int) bool {
		if credits[i].title != credits[j].title {
			return credits[i].title < credits[j].title
		}
		return credits[i].ord < credits[j].ord
	})

	personIDs := make([]int, 0, len(personSet))
	for id := range personSet {
		personIDs = append(personIDs, id)
	}
	sort.Ints(personIDs)
	peopleRows := make([]personRow, 0, len(personIDs))
	photoCount := 0
	for _, id := range personIDs {
		photo := ""
		if base := photoBase[id]; base != "" {
			exists, err := photoFileExists(filepath.Join(fotosDir, base+".jpg"))
			if err != nil {
				return false, fmt.Errorf("no se pudo consultar el retrato de %d: %w", id, err)
			}
			if exists {
				photo = "tmdb-" + base
			}
		}
		if photo != "" {
			photoCount++
		}
		peopleRows = append(peopleRows, personRow{
			id:    id,
			imdb:  personas[id],
			name:  cleanField(personNames[id]),
			photo: photo,
		})
	}

	if !limited && hadPrev && float64(len(titles)) < minOutputRatio*float64(prevMeta.Movies) {
		return false, fmt.Errorf("la salida de TMDb encoge de %d a %d películas; no se sustituye", prevMeta.Movies, len(titles))
	}

	personasTSV := buildPersonasTSV(peopleRows)
	creditosTSV := buildCreditosTSV(credits)
	titulosTSV := buildTitulosTSV(titles)

	fingerprint := fingerprintOf(personasTSV, creditosTSV, titulosTSV)
	changed := !limited && (!hadPrev || fingerprint != prevFingerprint)

	meta := metaFile{
		UpdatedAt:   now.Format(time.RFC3339),
		Fingerprint: fingerprint,
		Movies:      len(titles),
		People:      len(peopleRows),
		Credits:     len(credits),
		Photos:      photoCount,
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return false, fmt.Errorf("no se pudo serializar meta.json: %w", err)
	}
	metaJSON = append(metaJSON, '\n')

	salidaNuevo := outDir + ".nuevo"
	if err := os.RemoveAll(salidaNuevo); err != nil {
		return false, fmt.Errorf("no se pudo limpiar %s: %w", salidaNuevo, err)
	}
	if err := os.MkdirAll(salidaNuevo, 0o755); err != nil {
		return false, fmt.Errorf("no se pudo crear %s: %w", salidaNuevo, err)
	}
	files := []struct {
		name string
		data []byte
	}{
		{"personas.tsv", personasTSV},
		{"creditos.tsv", creditosTSV},
		{"titulos.tsv", titulosTSV},
		{"meta.json", metaJSON},
	}
	for _, f := range files {
		path := filepath.Join(salidaNuevo, f.name)
		if err := os.WriteFile(path, f.data, 0o644); err != nil {
			return false, fmt.Errorf("no se pudo escribir %s: %w", path, err)
		}
	}

	salida := outDir
	viejo := outDir + ".viejo"
	if err := os.RemoveAll(viejo); err != nil {
		return false, fmt.Errorf("no se pudo limpiar %s: %w", viejo, err)
	}
	if _, err := os.Stat(salida); err == nil {
		if err := os.Rename(salida, viejo); err != nil {
			return false, fmt.Errorf("no se pudo mover %s a %s: %w", salida, viejo, err)
		}
		if err := os.Rename(salidaNuevo, salida); err != nil {
			_ = os.Rename(viejo, salida)
			return false, fmt.Errorf("no se pudo cambiar %s por %s: %w", viejo, salida, err)
		}
		if err := os.RemoveAll(viejo); err != nil {
			return false, fmt.Errorf("no se pudo borrar %s: %w", viejo, err)
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(salidaNuevo, salida); err != nil {
			return false, fmt.Errorf("no se pudo renombrar %s a %s: %w", salidaNuevo, salida, err)
		}
	} else {
		return false, fmt.Errorf("no se pudo consultar %s: %w", salida, err)
	}
	return changed, nil
}

func readPrevMeta(outDir string) (metaFile, bool) {
	path := filepath.Join(outDir, "meta.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return metaFile{}, false
	}
	var meta metaFile
	if err := json.Unmarshal(data, &meta); err != nil {
		return metaFile{}, false
	}
	return meta, true
}

func fingerprintOf(files ...[]byte) string {
	h := sha256.New()
	for _, f := range files {
		_, _ = h.Write(f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func buildPersonasTSV(rows []personRow) []byte {
	var b strings.Builder
	b.WriteString("tmdb\timdb\tname\tphoto\n")
	for _, r := range rows {
		b.WriteString(strconv.Itoa(r.id))
		b.WriteByte('\t')
		b.WriteString(cleanField(r.imdb))
		b.WriteByte('\t')
		b.WriteString(cleanField(r.name))
		b.WriteByte('\t')
		b.WriteString(cleanField(r.photo))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func buildCreditosTSV(rows []creditRow) []byte {
	var b strings.Builder
	b.WriteString("title\tperson\trole\tord\tpart\textra\n")
	for _, r := range rows {
		b.WriteString(cleanField(r.title))
		b.WriteByte('\t')
		b.WriteString(strconv.Itoa(r.person))
		b.WriteByte('\t')
		b.WriteString(cleanField(r.role))
		b.WriteByte('\t')
		b.WriteString(strconv.Itoa(r.ord))
		b.WriteByte('\t')
		b.WriteString(cleanField(r.part))
		b.WriteByte('\t')
		b.WriteString(strconv.Itoa(r.extra))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func buildTitulosTSV(titles []string) []byte {
	var b strings.Builder
	b.WriteString("title\n")
	for _, t := range titles {
		b.WriteString(cleanField(t))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}
