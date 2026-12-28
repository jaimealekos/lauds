// Autocuración de las emisoras: comprobar que suenan, renovar su URL desde el
// catálogo cuando se caen y repasarlas todas una vez al día.
package radio

import (
	"context"
	"log"
	"time"

	"lauds/modules/lauds/servidor/radio/emisoras"
)

const (
	// esperaCuracion es el mínimo entre dos curaciones de la misma emisora.
	esperaCuracion = 10 * time.Minute
	// pausaCuracion es lo que se espera entre dos emisoras del repaso diario.
	pausaCuracion = 2 * time.Second
	// antiguedadLogo es la edad mínima de un intento de logo para reintentarlo.
	antiguedadLogo = 7 * 24 * time.Hour
	// esperaRepaso es el mínimo desde la última comprobación para que el repaso
	// diario vuelva a curar una emisora.
	esperaRepaso = 24 * time.Hour
)

// curar comprueba una emisora y, si no suena, prueba a renovarla desde la URL
// vigente del catálogo (cuando tiene uuid). Como mucho actúa una vez cada
// esperaCuracion por emisora y nunca a la vez con otra curación de la misma.
func (r *Rutas) curar(ctx context.Context, id string) {
	r.curarCon(ctx, id, false)
}

// curarCon es curar con la opción de saltarse el mínimo entre curaciones: el
// aviso de caída cura siempre, aunque se acabe de comprobar.
func (r *Rutas) curarCon(ctx context.Context, id string, forzar bool) {
	if !r.empezarCuracion(id) {
		return
	}
	defer r.acabarCuracion(id)

	emisora, ok := r.emisoras.Obtener(id)
	if !ok {
		return
	}
	ahora := time.Now()
	if !forzar && emisora.Comprobada != 0 && ahora.Sub(time.Unix(emisora.Comprobada, 0)) < esperaCuracion {
		return
	}

	sonda, err := r.probarURL(ctx, emisora.URL)
	if err == nil {
		r.anotarSiSigue(id, emisora.URL, func(x *emisoras.Emisora) {
			x.Caida = false
			x.Comprobada = ahora.Unix()
			x.Codec = sonda.Codec
			x.Bitrate = sonda.Bitrate
		})
		return
	}

	if emisora.UUID == "" {
		r.anotarCaida(id, emisora.URL, ahora)
		return
	}
	delCatalogo, err := r.catalogo.PorUUID(ctx, emisora.UUID)
	if err != nil || delCatalogo.URL == "" || delCatalogo.URL == emisora.URL {
		r.anotarCaida(id, emisora.URL, ahora)
		return
	}
	nueva, err := r.probarURL(ctx, delCatalogo.URL)
	if err != nil {
		r.anotarCaida(id, emisora.URL, ahora)
		return
	}

	// Solo se renueva si la URL guardada sigue siendo la que se probó: el
	// usuario pudo cambiarla mientras se comprobaba el catálogo.
	if !r.anotarSiSigue(id, emisora.URL, func(x *emisoras.Emisora) {
		x.URLAnterior = x.URL
		x.URL = delCatalogo.URL
		x.Renovada = ahora.Unix()
		x.Caida = false
		x.Comprobada = ahora.Unix()
		x.Codec = nueva.Codec
		x.Bitrate = nueva.Bitrate
	}) {
		return
	}
	r.directo.Parar(id)
	log.Printf("radio: URL de «%s» renovada: %s → %s", emisora.Nombre, emisora.URL, delCatalogo.URL)
}

// empezarCuracion marca una curación en curso; false si ya había una.
func (r *Rutas) empezarCuracion(id string) bool {
	r.curandoMu.Lock()
	defer r.curandoMu.Unlock()
	if r.curando[id] {
		return false
	}
	r.curando[id] = true
	return true
}

// acabarCuracion quita la marca de curación en curso.
func (r *Rutas) acabarCuracion(id string) {
	r.curandoMu.Lock()
	defer r.curandoMu.Unlock()
	delete(r.curando, id)
}

// revisarEmisoras encola el repaso de todas las emisoras: la curación de las
// que no se hayan comprobado en las últimas 24 h y la búsqueda de logo de las
// que lo tengan viejo o sin intentar. El trabajo lo hacen las colas de segundo
// plano, no este repaso; el contexto lo corta al apagar.
func (r *Rutas) revisarEmisoras(ctx context.Context) {
	for _, emisora := range r.emisoras.Leer().Emisoras {
		if ctx.Err() != nil {
			return
		}
		if emisora.Comprobada == 0 || time.Since(time.Unix(emisora.Comprobada, 0)) >= esperaRepaso {
			r.encolar(tareaCola{id: emisora.ID, curar: true})
		}
		if tocaLogo(emisora) {
			r.encolar(tareaCola{id: emisora.ID, logo: true})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pausaCuracion):
		}
	}
}

// tocaLogo dice si a una emisora le toca la búsqueda automática de logo: no lo
// tiene, no es manual y su último intento ya tiene más de antiguedadLogo.
func tocaLogo(e emisoras.Emisora) bool {
	if e.LogoManual || e.Logo != "" {
		return false
	}
	return e.LogoIntento == 0 || time.Since(time.Unix(e.LogoIntento, 0)) >= antiguedadLogo
}

// anotarCaida marca la emisora como caída y anota cuándo se comprobó, si su URL
// sigue siendo la que se probó.
func (r *Rutas) anotarCaida(id, url string, ahora time.Time) {
	r.anotarSiSigue(id, url, func(x *emisoras.Emisora) {
		x.Caida = true
		x.Comprobada = ahora.Unix()
	})
}

// anotarSiSigue aplica los cambios a la emisora solo si su URL sigue siendo la
// que se probó; devuelve false si cambió mientras tanto o si no se pudo anotar.
func (r *Rutas) anotarSiSigue(id, url string, f func(*emisoras.Emisora)) bool {
	aplicado := false
	if _, err := r.emisoras.Anotar(id, func(x *emisoras.Emisora) {
		if x.URL != url {
			return
		}
		f(x)
		aplicado = true
	}); err != nil {
		log.Printf("radio: no se pudo anotar el estado de %s: %v", id, err)
		return false
	}
	return aplicado
}
