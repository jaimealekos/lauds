package stats

import (
	"sort"
	"strconv"
	"time"

	"lauds/common/model"
)

// Findings reúne descubrimientos y curiosidades del periodo.
type Findings struct {
	NewDirectorsPct float64         `json:"new_directors_pct"`
	ByMonth         []MonthFinding  `json:"by_month"`
	Decades         []DecadePlays   `json:"decades"`
	Machine         []MachineMovie  `json:"machine"`
	Wait            WaitFinding     `json:"wait"`
	Passport        []PassportEntry `json:"passport"`
	Twins           []Twin          `json:"twins"`
}

// MonthFinding cuenta primeras veces por mes.
type MonthFinding struct {
	Key       string `json:"key"`
	Movies    int    `json:"movies"`
	Series    int    `json:"series"`
	Directors int    `json:"directors"`
}

// DecadePlays cuenta visionados por década.
type DecadePlays struct {
	Key   string `json:"key"`
	Plays int    `json:"plays"`
}

// maxMachinePoints limita los puntos de la gráfica «máquina del tiempo».
const maxMachinePoints = 1500

// MachineMovie es un visionado de película: At, cuándo se vio; Year, de cuándo es.
type MachineMovie struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Year  int    `json:"year"`
	At    int64  `json:"at"`
}

// WaitFinding mide lo que tarda una película en verse desde que se añadió.
type WaitFinding struct {
	MedianDays float64      `json:"median_days"`
	Buckets    []WaitBucket `json:"buckets"`
}

// WaitBucket cuenta películas en un tramo de espera.
type WaitBucket struct {
	Key string `json:"key"`
	N   int    `json:"n"`
}

// PassportEntry marca el primer visionado de un país.
type PassportEntry struct {
	Key string `json:"key"`
	At  int64  `json:"at"`
	Ref Ref    `json:"ref"`
}

// Twin compara las películas vistas por otra cuenta con la filtrada.
type Twin struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Shared  int    `json:"shared"`
	Theirs  int    `json:"theirs"`
	Mine    int    `json:"mine"`
}

// Findings calcula los hallazgos del periodo.
func (d *Dataset) Findings(f Filter, now time.Time) (Findings, error) {
	if err := validateFilter(f); err != nil {
		return Findings{}, err
	}
	period := d.periodPlays(f, now)
	all := d.filteredPlays(f, time.Time{}, now, time.Time{}, true)
	from, to, bounded := d.inPeriod(f, now)
	inWindow := func(t time.Time) bool {
		if !bounded {
			return !t.After(now)
		}
		return !t.Before(from) && !t.After(to)
	}
	out := Findings{
		ByMonth:  make([]MonthFinding, 0),
		Decades:  make([]DecadePlays, 0),
		Machine:  make([]MachineMovie, 0),
		Passport: make([]PassportEntry, 0),
		Twins:    make([]Twin, 0),
	}
	out.Wait.Buckets = []WaitBucket{
		{Key: "day"}, {Key: "week"}, {Key: "month"},
		{Key: "season"}, {Key: "year"}, {Key: "more"},
	}

	firstDirector := make(map[string]time.Time)
	for _, p := range all {
		if p.meta == nil {
			continue
		}
		for _, name := range p.meta.directors {
			if _, ok := firstDirector[name]; !ok {
				firstDirector[name] = p.at
			}
		}
	}
	moviePlays := 0
	newDirectors := 0
	for _, p := range period {
		if p.kind != model.KindMovie {
			continue
		}
		moviePlays++
		if p.meta == nil {
			continue
		}
		for _, name := range p.meta.directors {
			first, ok := firstDirector[name]
			if !ok {
				first = p.at
				firstDirector[name] = p.at
			}
			if inWindow(first) {
				newDirectors++
				break
			}
		}
	}
	if moviePlays > 0 {
		out.NewDirectorsPct = round2(float64(newDirectors) * 100 / float64(moviePlays))
	}
	out.ByMonth = d.findingsByMonth(all, period, from, to, bounded, firstDirector, now, inWindow)
	out.Decades = findingsDecades(period)
	out.Machine = findingsMachine(period)
	out.Wait = d.findingsWait(all, period, inWindow)
	out.Passport = findingsPassport(all, inWindow)
	out.Twins = d.findingsTwins(f, now)
	return out, nil
}

func (d *Dataset) findingsByMonth(all, period []play, from, to time.Time, bounded bool, firstDirector map[string]time.Time, now time.Time, inWindow func(time.Time) bool) []MonthFinding {
	movieFirst := make(map[string]time.Time)
	seriesFirst := make(map[string]time.Time)
	for _, p := range all {
		switch p.kind {
		case model.KindMovie:
			key := p.workKey()
			if first, ok := movieFirst[key]; !ok || p.at.Before(first) {
				movieFirst[key] = p.at
			}
		case model.KindEpisode:
			key := p.workKey()
			if first, ok := seriesFirst[key]; !ok || p.at.Before(first) {
				seriesFirst[key] = p.at
			}
		}
	}
	startT := from
	if !bounded {
		if len(all) == 0 {
			return []MonthFinding{}
		}
		startT = all[0].at
	}
	startLocal := startT.In(d.loc)
	nowLocal := now.In(d.loc)
	startMonth := time.Date(startLocal.Year(), startLocal.Month(), 1, 0, 0, 0, 0, d.loc)
	endMonth := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, d.loc)
	index := make(map[string]int)
	out := make([]MonthFinding, 0)
	for m := startMonth; !m.After(endMonth); m = m.AddDate(0, 1, 0) {
		key := m.Format(monthLayout)
		index[key] = len(out)
		out = append(out, MonthFinding{Key: key})
	}
	for _, t := range movieFirst {
		if inWindow(t) {
			if i, ok := index[t.In(d.loc).Format(monthLayout)]; ok {
				out[i].Movies++
			}
		}
	}
	for _, t := range seriesFirst {
		if inWindow(t) {
			if i, ok := index[t.In(d.loc).Format(monthLayout)]; ok {
				out[i].Series++
			}
		}
	}
	for _, t := range firstDirector {
		if inWindow(t) {
			if i, ok := index[t.In(d.loc).Format(monthLayout)]; ok {
				out[i].Directors++
			}
		}
	}
	return out
}

func findingsDecades(plays []play) []DecadePlays {
	counts := make(map[string]int)
	for _, p := range plays {
		if p.meta == nil || p.meta.year <= 0 {
			continue
		}
		key := strconv.Itoa(p.meta.year / 10 * 10)
		counts[key]++
	}
	out := make([]DecadePlays, 0, len(counts))
	for key, n := range counts {
		out = append(out, DecadePlays{Key: key, Plays: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// findingsMachine da un punto por visionado de película, el más reciente primero.
func findingsMachine(plays []play) []MachineMovie {
	out := make([]MachineMovie, 0)
	for i := len(plays) - 1; i >= 0 && len(out) < maxMachinePoints; i-- {
		p := plays[i]
		if p.kind != model.KindMovie || p.meta == nil {
			continue
		}
		out = append(out, MachineMovie{
			ID:    p.meta.item.ID,
			Title: p.meta.item.Title,
			Year:  p.meta.year,
			At:    p.at.Unix(),
		})
	}
	return out
}

func (d *Dataset) findingsWait(all, period []play, inWindow func(time.Time) bool) WaitFinding {
	out := WaitFinding{Buckets: []WaitBucket{
		{Key: "day"}, {Key: "week"}, {Key: "month"},
		{Key: "season"}, {Key: "year"}, {Key: "more"},
	}}
	first := make(map[string]time.Time)
	for _, p := range all {
		if p.kind != model.KindMovie || p.itemID == "" {
			continue
		}
		if t, ok := first[p.itemID]; !ok || p.at.Before(t) {
			first[p.itemID] = p.at
		}
	}
	seenMovies := make(map[string]bool)
	waits := make([]float64, 0)
	for _, p := range period {
		if p.kind != model.KindMovie || p.meta == nil || p.meta.addedAt == nil {
			continue
		}
		key := p.itemID
		if key == "" || seenMovies[key] {
			continue
		}
		firstAt, ok := first[key]
		if !ok || !inWindow(firstAt) {
			continue
		}
		seenMovies[key] = true
		days := firstAt.Sub(*p.meta.addedAt).Hours() / 24
		if days < 0 {
			continue
		}
		waits = append(waits, days)
		switch {
		case days <= 1:
			out.Buckets[0].N++
		case days <= 7:
			out.Buckets[1].N++
		case days <= 30:
			out.Buckets[2].N++
		case days <= 90:
			out.Buckets[3].N++
		case days <= 365:
			out.Buckets[4].N++
		default:
			out.Buckets[5].N++
		}
	}
	out.MedianDays = round2(median(waits))
	return out
}

func findingsPassport(all []play, inWindow func(time.Time) bool) []PassportEntry {
	first := make(map[string]play)
	for _, p := range all {
		if p.meta == nil {
			continue
		}
		for _, country := range p.meta.countries {
			if _, ok := first[country]; !ok {
				first[country] = p
			}
		}
	}
	out := make([]PassportEntry, 0)
	for country, p := range first {
		if !inWindow(p.at) {
			continue
		}
		out = append(out, PassportEntry{Key: country, At: unix(p.at), Ref: p.ref})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func (d *Dataset) findingsTwins(f Filter, now time.Time) []Twin {
	mineAccount := f.AccountID
	if mineAccount == "" {
		mineAccount = ownerUserID
	}
	// Las otras cuentas no se filtran por AccountID: solo por biblioteca.
	allAccounts := d.filteredPlays(Filter{LibraryID: f.LibraryID}, time.Time{}, now, time.Time{}, true)
	sets := make(map[string]map[string]bool)
	for _, p := range allAccounts {
		if p.kind != model.KindMovie {
			continue
		}
		set := sets[p.userID]
		if set == nil {
			set = make(map[string]bool)
			sets[p.userID] = set
		}
		set[p.workKey()] = true
	}
	mine := sets[mineAccount]
	out := make([]Twin, 0)
	for account, theirs := range sets {
		if account == mineAccount {
			continue
		}
		shared := 0
		for key := range theirs {
			if mine[key] {
				shared++
			}
		}
		if shared == 0 {
			continue
		}
		out = append(out, Twin{
			Account: account,
			Name:    d.accountName(account),
			Shared:  shared,
			Theirs:  len(theirs),
			Mine:    len(mine),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Shared != out[j].Shared {
			return out[i].Shared > out[j].Shared
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Account < out[j].Account
	})
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}
