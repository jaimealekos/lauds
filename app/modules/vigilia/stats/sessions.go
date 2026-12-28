package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// Sessions agrupa visionados seguidos y sus hallazgos.
type Sessions struct {
	Count         int           `json:"count"`
	MinutesMedian float64       `json:"minutes_median"`
	TitlesMedian  float64       `json:"titles_median"`
	DoubleBills   int           `json:"double_bills"`
	Marathons     []Marathon    `json:"marathons"`
	Doubles       []Double      `json:"doubles"`
	Thread        []ThreadEntry `json:"thread"`
}

// Marathon es una sesión con tres o más episodios de una serie.
type Marathon struct {
	At       int64   `json:"at"`
	Title    string  `json:"title"`
	Episodes int     `json:"episodes"`
	Minutes  float64 `json:"minutes"`
}

// Double es una sesión con dos o más películas distintas.
type Double struct {
	At     int64 `json:"at"`
	Titles []Ref `json:"titles"`
}

// ThreadEntry es un eslabón del hilo de películas encadenadas.
type ThreadEntry struct {
	Ref  Ref    `json:"ref"`
	At   int64  `json:"at"`
	Link string `json:"link"`
}

type session struct {
	userID   string
	start    time.Time
	plays    []play
	minutes  float64
	titles   map[string]bool
	movies   map[string]Ref
	movieSeq []string
	series   map[string]*marathonAcc
}

type marathonAcc struct {
	title    string
	episodes int
	minutes  float64
}

// Sessions analiza sesiones, maratones, dobles y el hilo.
func (d *Dataset) Sessions(f Filter, now time.Time) (Sessions, error) {
	if err := validateFilter(f); err != nil {
		return Sessions{}, err
	}
	plays := d.periodPlays(f, now)
	byUser := make(map[string][]play)
	for _, p := range plays {
		byUser[p.userID] = append(byUser[p.userID], p)
	}
	userIDs := make([]string, 0, len(byUser))
	for id := range byUser {
		userIDs = append(userIDs, id)
	}
	sort.Strings(userIDs)
	sessions := splitSessions(plays)
	out := Sessions{
		Count:     len(sessions),
		Marathons: make([]Marathon, 0),
		Doubles:   make([]Double, 0),
		Thread:    make([]ThreadEntry, 0),
	}
	minVals := make([]float64, 0, len(sessions))
	titleVals := make([]float64, 0, len(sessions))
	for _, s := range sessions {
		minVals = append(minVals, s.minutes)
		titleVals = append(titleVals, float64(len(s.titles)))
		if len(s.movies) >= 2 {
			out.DoubleBills++
			titles := make([]Ref, 0, len(s.movieSeq))
			for _, key := range s.movieSeq {
				titles = append(titles, s.movies[key])
			}
			out.Doubles = append(out.Doubles, Double{At: unix(s.start), Titles: titles})
		}
		for _, acc := range s.series {
			if acc.episodes >= 3 {
				out.Marathons = append(out.Marathons, Marathon{
					At:       unix(s.start),
					Title:    acc.title,
					Episodes: acc.episodes,
					Minutes:  round2(acc.minutes),
				})
			}
		}
	}
	out.MinutesMedian = median(minVals)
	out.TitlesMedian = median(titleVals)
	sort.Slice(out.Marathons, func(i, j int) bool {
		if out.Marathons[i].Minutes != out.Marathons[j].Minutes {
			return out.Marathons[i].Minutes > out.Marathons[j].Minutes
		}
		if out.Marathons[i].At != out.Marathons[j].At {
			return out.Marathons[i].At > out.Marathons[j].At
		}
		return out.Marathons[i].Title < out.Marathons[j].Title
	})
	if len(out.Marathons) > 12 {
		out.Marathons = out.Marathons[:12]
	}
	sort.SliceStable(out.Doubles, func(i, j int) bool {
		if out.Doubles[i].At != out.Doubles[j].At {
			return out.Doubles[i].At > out.Doubles[j].At
		}
		return firstRefTitle(out.Doubles[i].Titles) < firstRefTitle(out.Doubles[j].Titles)
	})
	if len(out.Doubles) > 12 {
		out.Doubles = out.Doubles[:12]
	}
	out.Thread = sessionsThread(byUser, userIDs)
	return out, nil
}

func splitSessions(plays []play) []*session {
	byUser := make(map[string][]play)
	for _, p := range plays {
		byUser[p.userID] = append(byUser[p.userID], p)
	}
	userIDs := make([]string, 0, len(byUser))
	for id := range byUser {
		userIDs = append(userIDs, id)
	}
	sort.Strings(userIDs)
	sessions := make([]*session, 0)
	for _, id := range userIDs {
		list := byUser[id]
		var cur *session
		for _, p := range list {
			join := false
			if cur != nil {
				prev := cur.plays[len(cur.plays)-1]
				maxDur := prev.minutes
				if p.minutes > maxDur {
					maxDur = p.minutes
				}
				limit := time.Duration(maxDur)*time.Minute + 45*time.Minute
				if p.at.Sub(prev.at) <= limit {
					join = true
				}
			}
			if !join {
				cur = &session{
					userID: id,
					start:  p.at,
					titles: make(map[string]bool),
					movies: make(map[string]Ref),
					series: make(map[string]*marathonAcc),
				}
				sessions = append(sessions, cur)
			}
			cur.plays = append(cur.plays, p)
			cur.minutes += p.minutes
			cur.titles[p.workKey()] = true
			if p.kind == model.KindMovie {
				key := p.workKey()
				if _, ok := cur.movies[key]; !ok {
					cur.movies[key] = p.ref
					cur.movieSeq = append(cur.movieSeq, key)
				}
			}
			if p.kind == model.KindEpisode {
				key := p.workKey()
				acc := cur.series[key]
				if acc == nil {
					acc = &marathonAcc{title: p.workTitle()}
					cur.series[key] = acc
				}
				acc.episodes++
				acc.minutes += p.minutes
			}
		}
	}
	return sessions
}

func firstRefTitle(refs []Ref) string {
	if len(refs) == 0 {
		return ""
	}
	return refs[0].Title
}

func sessionsThread(byUser map[string][]play, userIDs []string) []ThreadEntry {
	best := make([]ThreadEntry, 0)
	bestStart := time.Time{}
	for _, id := range userIDs {
		movies := make([]play, 0)
		for _, p := range byUser[id] {
			if p.kind == model.KindMovie {
				movies = append(movies, p)
			}
		}
		chain := make([]ThreadEntry, 0)
		var prev play
		chainStart := time.Time{}
		for i, p := range movies {
			if i > 0 && p.itemID != "" && p.itemID == prev.itemID {
				chain = nil
			} else if i > 0 {
				link := sharedPerson(prev.meta, p.meta)
				if link == "" {
					chain = nil
				} else {
					chain = append(chain, ThreadEntry{Ref: p.ref, At: unix(p.at), Link: link})
					if len(chain) > len(best) || (len(chain) == len(best) && chainStart.Before(bestStart)) {
						best = append([]ThreadEntry(nil), chain...)
						bestStart = chainStart
					}
					prev = p
					continue
				}
			}
			chainStart = p.at
			chain = []ThreadEntry{{Ref: p.ref, At: unix(p.at), Link: ""}}
			prev = p
		}
	}
	if len(best) < 2 {
		return []ThreadEntry{}
	}
	return best
}

func sharedPerson(a, b *itemMeta) string {
	if a == nil || b == nil {
		return ""
	}
	for _, name := range a.directors {
		if containsString(b.directors, name) {
			return name
		}
	}
	for _, name := range a.actors {
		if containsString(b.actors, name) {
			return name
		}
	}
	return ""
}

func containsString(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}
