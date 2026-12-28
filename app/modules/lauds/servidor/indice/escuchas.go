// Las escuchas anotadas desde lauds, aplicadas a la caché sin reconstruirla.
//
// El scrobble a Plex ya se hizo; Plex tarda un momento en devolver la escucha
// en las siguientes peticiones, así que se apunta aquí y se parchea el índice
// cacheado. Se lanza sin esperar: la respuesta al navegador no tiene que pagar
// el parseo y la recompresión del índice entero. Comparte con las notas un
// único parche, que las aplica juntas (ver notas.go).
package indice

import (
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// ApuntarEscucha es la parte de POST /api/escucha que sigue al scrobble a Plex:
// apunta la escucha de la pista con el momento dado y lanza sin esperar el
// parche de los índices en caché del servidor.
func (a *Almacen) ApuntarEscucha(servidor plex.Servidor, clavePista int64, en int64) {
	a.mu.Lock()
	a.escuchasDe(servidor.MachineID)[clavePista] = modelo.EscuchaReciente{En: en}
	a.mu.Unlock()
	a.lanzarParche(servidor)
}
