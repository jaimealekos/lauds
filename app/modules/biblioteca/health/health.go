// Módulo health: revisa la salud de la biblioteca a partir de una snapshot
// y, opcionalmente, del disco. No cambia nada: solo informa.
package health

import (
	"sort"
	"time"

	"lauds/common/model"
)

type Options struct {
	LowResWidth   int64    // por debajo de este ancho Y de LowResHeight es baja resolución; 0 = 1200
	LowResHeight  int64    // 0 = 700
	Languages     []string // códigos que cuentan como español, en minúsculas; nil = {"es","spa","esp","es-es","es-419","es-mx","spanish","español","espanol","castellano"}
	VideoExts     []string // extensiones de vídeo para buscar huérfanos, en minúsculas con punto; nil = {".mkv",".mp4",".avi",".m4v",".mov",".wmv",".mpg",".mpeg",".ts",".m2ts",".webm",".flv",".divx",".ogm",".vob",".iso"}
	YearTolerance int64    // diferencia de años permitida entre fichero y ficha; 0 = 1
	Deleted       []string // rutas borradas por bibliotecario (módulo removal); no cuentan como perdidas
}

// FS es lo que necesita AnalyzeFiles del disco. OSFS lo implementa con el sistema real.
type FS interface {
	Stat(path string) (size int64, isDir bool, err error)           // err con errors.Is(err, fs.ErrNotExist) si no existe
	Walk(root string, fn func(path string, size int64) error) error // solo ficheros normales, recursivo; no sigue enlaces simbólicos
}

type Check string

const (
	CheckUnidentified Check = "sin_identificar" // sin id externo o con agente nulo
	CheckDoubtful     Check = "dudosa"          // el id o el año del fichero no cuadran con la ficha
	CheckTitle        Check = "titulo_distinto" // solo el título del fichero no cuadra (poco fiable: suele ser el título en inglés)
	CheckMissing      Check = "perdido"         // Plex lo tiene pero no está en el disco
	CheckOrphan       Check = "huerfano"        // está en el disco pero Plex no lo conoce
	CheckBroken       Check = "roto"            // vacío, sin vídeo o sin duración
	CheckDuplicate    Check = "duplicado"       // mismo id en varias fichas, o varias versiones
	CheckLowRes       Check = "baja_resolucion"
	CheckLanguage     Check = "idioma" // sin audio ni subtítulo en español
	CheckIncomplete   Check = "ficha_incompleta"
)

var allChecks = []Check{
	CheckUnidentified,
	CheckDoubtful,
	CheckTitle,
	CheckMissing,
	CheckOrphan,
	CheckBroken,
	CheckDuplicate,
	CheckLowRes,
	CheckLanguage,
	CheckIncomplete,
}

// Finding es un problema. Reason distingue variantes dentro de un Check.
type Finding struct {
	Check     Check    `json:"check"`
	Reason    string   `json:"reason"`  // ver «Comprobaciones»
	ItemID    string   `json:"item_id"` // "" en huérfanos
	LibraryID string   `json:"library_id"`
	Detail    string   `json:"detail"`          // frase en castellano para la interfaz
	Paths     []string `json:"paths"`           // rutas afectadas
	Group     *Group   `json:"group,omitempty"` // solo en duplicados
}

type Group struct {
	ID       string    `json:"id"`       // "imdb:tt0123456", "tmdb:123" o "versiones:<item id>"
	Versions []Version `json:"versions"` // todas las copias del grupo, la recomendada primero
	Keep     string    `json:"keep"`     // MediaVersion.ID recomendada para quedarse
}

type Version struct {
	ItemID    string   `json:"item_id"`
	MediaID   string   `json:"media_id"`
	Width     int64    `json:"width"`
	Height    int64    `json:"height"`
	Codec     string   `json:"codec"`
	Bitrate   int64    `json:"bitrate"` // kbps, 0 si no se sabe
	SizeBytes int64    `json:"size_bytes"`
	Audio     []string `json:"audio"` // idiomas de audio
	Subs      []string `json:"subs"`  // idiomas de subtítulos (internos y externos)
	Spanish   bool     `json:"spanish"`
	Paths     []string `json:"paths"`
}

type FilesState string

const (
	FilesPending FilesState = "pendiente" // aún no se ha mirado el disco
	FilesOK      FilesState = "ok"
	FilesError   FilesState = "error" // AnalyzeFiles falló; Error lo dice
)

type Report struct {
	CheckedAt time.Time     `json:"checked_at"`
	Files     FilesState    `json:"files"`
	Error     string        `json:"error,omitempty"`
	Counts    map[Check]int `json:"counts"`   // hallazgos por comprobación; las diez claves siempre presentes
	Findings  []Finding     `json:"findings"` // orden: Check (en el orden de las constantes), LibraryID, ItemID, primera ruta
}

// Analyze hace las comprobaciones que no necesitan disco. Nunca falla.
func Analyze(snap *model.Snapshot, opts Options) *Report {
	rep := emptyReport()
	if snap == nil {
		return rep
	}
	cfg := resolveOptions(opts)
	view := filterDeletedVersions(snap, cfg)
	libs := librariesByID(view)
	byID := itemsByID(view)

	var findings []Finding
	findings = append(findings, checkUnidentified(view, libs)...)
	findings = append(findings, checkDoubtful(view, libs, cfg)...)
	findings = append(findings, checkBroken(view, libs)...)
	findings = append(findings, checkDuplicates(view, libs, byID, cfg)...)
	findings = append(findings, checkLowRes(view, libs, byID, cfg)...)
	findings = append(findings, checkLanguage(view, libs, byID, cfg)...)
	findings = append(findings, checkIncomplete(view, libs)...)
	finishReport(rep, findings)
	return rep
}

// filterDeletedVersions devuelve una vista de la snapshot sin las versiones
// cuyas partes están todas en Deleted, y sin los elementos que se quedan sin
// versiones por eso. No modifica snap.
func filterDeletedVersions(snap *model.Snapshot, cfg config) *model.Snapshot {
	filtered := *snap
	items := make([]model.Item, 0, len(snap.Items))
	for _, item := range snap.Items {
		if len(item.Media) == 0 {
			items = append(items, item)
			continue
		}
		media := make([]model.MediaVersion, 0, len(item.Media))
		for _, version := range item.Media {
			if !allPartsDeleted(version, cfg) {
				media = append(media, version)
			}
		}
		if len(media) == 0 {
			continue
		}
		item.Media = media
		items = append(items, item)
	}
	filtered.Items = items
	return &filtered
}

func allPartsDeleted(version model.MediaVersion, cfg config) bool {
	if len(version.Parts) == 0 {
		return false
	}
	for _, part := range version.Parts {
		if !cfg.deleted[part.Path] {
			return false
		}
	}
	return true
}

func emptyReport() *Report {
	counts := make(map[Check]int, len(allChecks))
	for _, c := range allChecks {
		counts[c] = 0
	}
	return &Report{
		CheckedAt: time.Now(),
		Files:     FilesPending,
		Counts:    counts,
		Findings:  []Finding{},
	}
}

func finishReport(rep *Report, findings []Finding) {
	if findings == nil {
		findings = []Finding{}
	}
	sortFindings(findings)
	rep.Findings = findings
	counts := make(map[Check]int, len(allChecks))
	for _, c := range allChecks {
		counts[c] = 0
	}
	for _, f := range findings {
		counts[f.Check]++
	}
	rep.Counts = counts
}

func sortFindings(findings []Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if oa, ob := checkOrder(a.Check), checkOrder(b.Check); oa != ob {
			return oa < ob
		}
		if a.LibraryID != b.LibraryID {
			return a.LibraryID < b.LibraryID
		}
		if a.ItemID != b.ItemID {
			return a.ItemID < b.ItemID
		}
		return firstPath(a) < firstPath(b)
	})
}

func checkOrder(c Check) int {
	for i, candidate := range allChecks {
		if c == candidate {
			return i
		}
	}
	return len(allChecks)
}

func firstPath(f Finding) string {
	if len(f.Paths) > 0 {
		return f.Paths[0]
	}
	return ""
}

func librariesByID(snap *model.Snapshot) map[string]model.Library {
	libs := make(map[string]model.Library, len(snap.Libraries))
	for _, lib := range snap.Libraries {
		libs[lib.ID] = lib
	}
	return libs
}

func itemsByID(snap *model.Snapshot) map[string]*model.Item {
	byID := make(map[string]*model.Item, len(snap.Items))
	for i := range snap.Items {
		byID[snap.Items[i].ID] = &snap.Items[i]
	}
	return byID
}
