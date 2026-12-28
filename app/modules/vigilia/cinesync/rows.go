// Columnas y filas de cada familia de paquetes de cine.
package cinesync

import (
	"lauds/modules/vigilia/cine"
)

var peopleColumns = []string{
	"id", "name", "birth", "death", "professions", "credits", "owned", "photo",
}

var castsColumns = []string{
	"title", "person", "role", "order", "part", "extra",
}

var fullcastsColumns = []string{
	"title", "person", "name", "photo", "role", "order", "part", "extra",
}

var creditsColumns = []string{
	"person", "title", "role", "order", "part",
	"type", "name", "original", "year", "runtime", "rating", "votes",
}

func personRow(p *cine.LibraryPerson) []any {
	professions := p.Professions
	if professions == nil {
		professions = []string{}
	}
	return []any{
		p.ID,
		p.Name,
		p.Birth,
		p.Death,
		professions,
		p.CreditCount,
		p.Owned,
		p.Photo,
	}
}

func castRow(c *cine.Cast) []any {
	return []any{c.Title, c.Person, c.Role, c.Order, c.Part, false}
}

func fullCastRow(c *cine.FullCast) []any {
	return []any{
		c.Title,
		c.Person,
		c.Name,
		c.Photo,
		c.Role,
		c.Order,
		c.Part,
		c.Extra,
	}
}

func creditRow(c *cine.LibraryCredit, title *cine.Title) []any {
	var titleType, name, original string
	var year, runtime, votes int
	var rating float64
	if title != nil {
		titleType = title.Type
		name = title.Name
		original = title.Original
		year = title.Year
		runtime = title.Runtime
		rating = title.Rating
		votes = title.Votes
	}
	return []any{
		c.Person, c.Title, c.Role, c.Order, c.Part,
		titleType, name, original, year, runtime, rating, votes,
	}
}
