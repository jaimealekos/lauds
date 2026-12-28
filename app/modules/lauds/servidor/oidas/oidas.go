// Ajustes de las oídas («cheat codes»), por usuario, servidor de Plex y pista.
//
// Plex no deja fijar el contador de reproducciones de una pista: solo suma
// escuchas de una en una o lo pone a cero. lauds guarda aquí la diferencia
// entre lo que se quiere ver y lo que dice Plex, y la suma al enseñar el
// número. Las escuchas nuevas siguen contando y Plex no se toca.
package oidas

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"lauds/modules/lauds/servidor/disco"
)

// documento es la forma de oidas.json: usuario → servidor (MachineID) → clave
// de pista → ajuste.
type documento map[string]map[string]map[string]int

// Almacen guarda los ajustes en memoria y los persiste en su fichero.
type Almacen struct {
	ruta string

	mu    sync.Mutex
	datos documento
}

// Cargar lee el fichero de ajustes de oídas. Un fichero ausente es un almacén
// vacío; uno ilegible o corrupto devuelve un error que dice qué hacer.
func Cargar(ruta string) (*Almacen, error) {
	a := &Almacen{ruta: ruta, datos: documento{}}
	var datos documento
	if err := disco.LeerJSON(ruta, &datos); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return a, nil
		}
		return nil, fmt.Errorf("no se pudieron leer los ajustes de oídas de %s: %w; arréglalo o borra el fichero para empezar de cero", ruta, err)
	}
	if datos == nil {
		return nil, fmt.Errorf("no se pudieron leer los ajustes de oídas de %s: no contiene un objeto JSON; arréglalo o borra el fichero para empezar de cero", ruta)
	}
	a.datos = datos
	return a, nil
}

// De devuelve una copia de los ajustes de (usuario, servidor). Nunca es nil:
// sin ajustes devuelve un mapa vacío.
func (a *Almacen) De(usuario, maquina string) map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	salida := make(map[string]int)
	for clave, valor := range a.datos[usuario][maquina] {
		salida[clave] = valor
	}
	return salida
}

// Fijar guarda el ajuste de (usuario, servidor, clave) y escribe el fichero.
// Un ajuste 0 borra la entrada. Si la escritura falla, la memoria no cambia.
func (a *Almacen) Fijar(usuario, maquina, clave string, ajuste int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Se trabaja sobre una copia: así un fallo de escritura deja intacto lo
	// que ya había en memoria.
	nuevo := copiar(a.datos)
	if ajuste == 0 {
		if maquinas := nuevo[usuario]; maquinas != nil {
			if claves := maquinas[maquina]; claves != nil {
				delete(claves, clave)
				if len(claves) == 0 {
					delete(maquinas, maquina)
				}
			}
			if len(maquinas) == 0 {
				delete(nuevo, usuario)
			}
		}
	} else {
		if nuevo[usuario] == nil {
			nuevo[usuario] = make(map[string]map[string]int)
		}
		if nuevo[usuario][maquina] == nil {
			nuevo[usuario][maquina] = make(map[string]int)
		}
		nuevo[usuario][maquina][clave] = ajuste
	}
	if err := disco.GuardarJSON(a.ruta, nuevo); err != nil {
		return fmt.Errorf("no se pudieron guardar los ajustes de oídas en %s: %w", a.ruta, err)
	}
	a.datos = nuevo
	return nil
}

// copiar devuelve una copia profunda del documento.
func copiar(d documento) documento {
	nuevo := make(documento, len(d))
	for usuario, maquinas := range d {
		if maquinas == nil {
			continue
		}
		copiaMaquinas := make(map[string]map[string]int, len(maquinas))
		for maquina, claves := range maquinas {
			copiaClaves := make(map[string]int, len(claves))
			for clave, valor := range claves {
				copiaClaves[clave] = valor
			}
			copiaMaquinas[maquina] = copiaClaves
		}
		nuevo[usuario] = copiaMaquinas
	}
	return nuevo
}
