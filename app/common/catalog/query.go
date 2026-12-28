package catalog

import (
	"strings"
	"time"

	"lauds/common/model"
)

// Query filtra, ordena y pagina los elementos del catálogo.
type Query struct {
	LibraryID string // "" = todas
	Kind      string // "" = todos; si no, un model.ItemKind
	ParentID  string // "" = cualquiera; si no, solo hijos directos de ese elemento
	Text      string // "" = sin filtro; ver «Búsqueda de texto»
	Sort      string // "" = "title", salvo con ParentID: entonces orden de hijos (Index y título); "title", "added" (más reciente primero), "size" (mayor primero), "year" (más reciente primero)
	Offset    int    // ≥ 0
	Limit     int    // 1..500; 0 = 50; más de 500 = 500
}

// Page es el resultado paginado de una búsqueda.
type Page struct {
	Total int           `json:"total"` // coincidencias antes de paginar
	Items []ItemSummary `json:"items"`
}

// ItemSummary es la vista resumida de un elemento para listados.
type ItemSummary struct {
	ID          string         `json:"id"`
	LibraryID   string         `json:"library_id"`
	Kind        model.ItemKind `json:"kind"`
	Title       string         `json:"title"`
	ParentID    string         `json:"parent_id"`
	ParentTitle string         `json:"parent_title"` // título del padre ("" si no hay)
	ShowTitle   string         `json:"show_title"`   // episodios: título de la serie (abuelo); "" en el resto
	Year        *int64         `json:"year"`
	Index       *int64         `json:"index"`
	DurationMs  *int64         `json:"duration_ms"`
	SizeBytes   int64          `json:"size_bytes"`  // suma de partes conocidas
	VideoCodec  string         `json:"video_codec"` // del primer MediaVersion; "" si no hay
	Width       *int64         `json:"width"`       // del primer MediaVersion
	Height      *int64         `json:"height"`
	Poster      string         `json:"poster"`
	AddedAt     *time.Time     `json:"added_at"`
	ChildCount  int            `json:"child_count"` // hijos directos
}

// ItemDetail es la ficha completa de un elemento con sus relaciones.
type ItemDetail struct {
	Item        model.Item         `json:"item"`
	Parent      *ItemSummary       `json:"parent"`      // nil si no hay
	Children    []ItemSummary      `json:"children"`    // hijos directos, ordenados por Index y luego título
	Extras      []ItemSummary      `json:"extras"`      // extras con este id en ExtraOf
	Collections []model.Collection `json:"collections"` // colecciones que lo contienen
	States      []model.UserState  `json:"states"`      // estado de visionado de cada usuario
}

const (
	defaultLimit = 50
	maxLimit     = 500
)

// Search devuelve la página de elementos que cumplen q.
func (c *Catalog) Search(q Query) Page {
	idx := c.current()
	if idx == nil {
		return Page{Items: []ItemSummary{}}
	}
	order := idx.orderTitle
	switch q.Sort {
	case "":
		if q.ParentID != "" {
			order = idx.orderChildren
		}
	case "added":
		order = idx.orderAdded
	case "size":
		order = idx.orderSize
	case "year":
		order = idx.orderYear
	}

	words := searchWords(q.Text)
	matched := make([]*entry, 0)
	for _, e := range order {
		if q.LibraryID != "" && e.item.LibraryID != q.LibraryID {
			continue
		}
		if q.Kind != "" && string(e.item.Kind) != q.Kind {
			continue
		}
		if q.ParentID != "" && e.item.ParentID != q.ParentID {
			continue
		}
		if !matchesWords(e.searchText, words) {
			continue
		}
		matched = append(matched, e)
	}

	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	} else if limit > maxLimit {
		limit = maxLimit
	}

	total := len(matched)
	items := make([]ItemSummary, 0)
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		for _, e := range matched[offset:end] {
			items = append(items, e.summary)
		}
	}
	return Page{Total: total, Items: items}
}

// Item devuelve la ficha del elemento con ese id, o false si no existe.
func (c *Catalog) Item(id string) (ItemDetail, bool) {
	idx := c.current()
	if idx == nil {
		return ItemDetail{}, false
	}
	e := idx.byID[id]
	if e == nil {
		return ItemDetail{}, false
	}
	detail := ItemDetail{
		Item:        *e.item,
		Children:    make([]ItemSummary, 0),
		Extras:      make([]ItemSummary, 0),
		Collections: append([]model.Collection{}, idx.collections[id]...),
		States:      append([]model.UserState{}, idx.states[id]...),
	}
	if e.item.ParentID != "" {
		if p := idx.byID[e.item.ParentID]; p != nil {
			parent := p.summary
			detail.Parent = &parent
		}
	}
	for _, cid := range idx.children[id] {
		if child := idx.byID[cid]; child != nil {
			detail.Children = append(detail.Children, child.summary)
		}
	}
	for _, xid := range idx.extras[id] {
		if extra := idx.byID[xid]; extra != nil {
			detail.Extras = append(detail.Extras, extra.summary)
		}
	}
	return detail, true
}

func searchWords(text string) []string {
	fields := strings.Fields(text)
	words := make([]string, 0, len(fields))
	for _, f := range fields {
		w := Normalize(f)
		if w != "" {
			words = append(words, w)
		}
	}
	return words
}

func matchesWords(haystack string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(haystack, w) {
			return false
		}
	}
	return true
}

func copyTime(p *time.Time) *time.Time {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
