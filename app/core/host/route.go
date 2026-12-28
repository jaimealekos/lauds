package host

import "net/http"

// RouteKind indica en qué escucha se sirve una ruta registrada por un módulo.
type RouteKind int

const (
	// RouteAPI es una ruta nueva bajo /api/<id>/ (Handle).
	RouteAPI RouteKind = iota
	// RouteOwnListener es una ruta de la escucha heredada del módulo (HandleOwnListener).
	RouteOwnListener
)

// Route es una ruta registrada por un módulo, ya envuelta con el control de
// disponibilidad y pánico del módulo.
type Route struct {
	Module  string
	Pattern string
	Handler http.Handler
	Kind    RouteKind
}
