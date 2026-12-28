//go:build race

package indice

// conRace dice si las pruebas corren con el detector de carreras, que hace el
// código varias veces más lento: las pruebas de tiempo no valen entonces.
const conRace = true
