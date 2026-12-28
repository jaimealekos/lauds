package stats

import (
	"sort"
)

// Status resume el estado general del catálogo de vídeo.
type Status struct {
	Owner     string          `json:"owner"`
	Accounts  []StatusAccount `json:"accounts"`
	Libraries []LibraryInfo   `json:"libraries"`
	ReadAt    int64           `json:"read_at"`
	FirstAt   int64           `json:"first_at"`
	Years     []int           `json:"years"`
	Bulk      int             `json:"bulk"`
}

// StatusAccount cuenta los visionados de una cuenta.
type StatusAccount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Plays int    `json:"plays"`
}

// LibraryInfo describe una biblioteca de vídeo.
type LibraryInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Status devuelve el resumen general.
func (d *Dataset) Status() Status {
	accounts := make(map[string]int)
	for _, p := range d.plays {
		accounts[p.userID]++
	}
	accs := make([]StatusAccount, 0, len(accounts))
	for id, n := range accounts {
		accs = append(accs, StatusAccount{ID: id, Name: d.accountName(id), Plays: n})
	}
	sort.Slice(accs, func(i, j int) bool {
		if accs[i].Plays != accs[j].Plays {
			return accs[i].Plays > accs[j].Plays
		}
		if accs[i].Name != accs[j].Name {
			return accs[i].Name < accs[j].Name
		}
		return accs[i].ID < accs[j].ID
	})
	libs := make([]LibraryInfo, 0, len(d.libraries))
	for _, lib := range d.libraries {
		libs = append(libs, LibraryInfo{ID: lib.ID, Name: lib.Name, Kind: string(lib.Kind)})
	}
	yearSet := make(map[int]bool)
	for _, p := range d.plays {
		yearSet[p.at.In(d.loc).Year()] = true
	}
	years := make([]int, 0, len(yearSet))
	for y := range yearSet {
		years = append(years, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(years)))
	return Status{
		Owner:     ownerUserID,
		Accounts:  accs,
		Libraries: libs,
		ReadAt:    unix(d.snap.ReadAt),
		FirstAt:   unix(d.firstAt),
		Years:     years,
		Bulk:      d.bulk,
	}
}
