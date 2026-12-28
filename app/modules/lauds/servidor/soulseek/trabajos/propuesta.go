package trabajos

import (
	"context"
	"fmt"
	"log"

	"lauds/modules/lauds/servidor/soulseek/procesado"
)

// calcularPropuestas es la cola de propuestas: consume en segundo plano los
// trabajos que acaban de quedar listos para procesar, sin bloquear su ciclo.
func (g *Gestor) calcularPropuestas(ctx context.Context, red Red) {
	defer g.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-g.propuestas:
			g.calcularPropuesta(ctx, red, id)
		}
	}
}

// anotarPropuesta encola el cálculo de la propuesta de un trabajo recién
// terminado. No bloquea: si la cola está llena, el trabajo la recalculará al
// pedirla y queda el aviso en el log.
func (g *Gestor) anotarPropuesta(red Red, id string) {
	if red.Proponer == nil {
		return
	}
	select {
	case g.propuestas <- id:
	default:
		log.Printf("soulseek: la cola de propuestas está llena; el trabajo %s recalculará su propuesta al pedirla", id)
	}
}

// calcularPropuesta calcula y guarda la propuesta de un trabajo con su firma.
func (g *Gestor) calcularPropuesta(ctx context.Context, red Red, id string) {
	g.mu.Lock()
	i := g.buscar(id)
	if i < 0 {
		g.mu.Unlock()
		return
	}
	r := g.regs[i]
	g.mu.Unlock()
	v := g.ver(r)
	carpeta := carpetaPropuesta(v)
	// La firma se toma antes de proponer: si la carpeta cambia durante la
	// consulta, la propuesta vieja no quedará con una firma nueva que la valide.
	firma := firmaDe(carpeta)
	propuesta, err := red.Proponer(ctx, id, carpeta, v.Trabajo.Disco)
	if err != nil {
		log.Printf("soulseek: no se pudo proponer el trabajo %s: %v", id, err)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if i = g.buscar(id); i < 0 {
		return
	}
	g.regs[i].Propuesta = &propuesta
	g.regs[i].FirmaPropuesta = firma
	g.guardarTrabajos()
}

// PropuestaGuardada devuelve la propuesta guardada de un trabajo si sus
// ficheros no cambiaron desde que se calculó (T40). Si no, ok es false y hay
// que recalcularla.
func (g *Gestor) PropuestaGuardada(id string) (procesado.Propuesta, bool) {
	g.mu.Lock()
	i := g.buscar(id)
	if i < 0 || g.regs[i].Propuesta == nil {
		g.mu.Unlock()
		return procesado.Propuesta{}, false
	}
	guardada := *g.regs[i].Propuesta
	firma := g.regs[i].FirmaPropuesta
	carpeta := carpetaPropuesta(*g.regs[i])
	g.mu.Unlock()
	if firma == "" || firmaDe(carpeta) != firma {
		return procesado.Propuesta{}, false
	}
	return guardada, true
}

// FirmaDe devuelve la firma actual de la carpeta de un trabajo ("" si no existe
// o no se puede resumir). El llamante la captura antes de calcular la
// propuesta, para no validar una propuesta vieja con una firma nueva.
func (g *Gestor) FirmaDe(id string) string {
	g.mu.Lock()
	i := g.buscar(id)
	if i < 0 {
		g.mu.Unlock()
		return ""
	}
	carpeta := carpetaPropuesta(*g.regs[i])
	g.mu.Unlock()
	return firmaDe(carpeta)
}

// GuardarPropuesta guarda la propuesta de un trabajo con la firma que capturó
// el llamante antes de calcularla, para poder reutilizarla mientras los
// ficheros no cambien.
func (g *Gestor) GuardarPropuesta(id string, propuesta procesado.Propuesta, firma string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.buscar(id)
	if i < 0 {
		return
	}
	g.regs[i].Propuesta = &propuesta
	g.regs[i].FirmaPropuesta = firma
	g.guardarTrabajos()
}

// PonerCaratula completa el RGMBID y la carátula de un trabajo (la pestaña
// Transferencias) cuando aún no tiene ninguna.
func (g *Gestor) PonerCaratula(id, rgmbid, caratula string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.buscar(id)
	if i < 0 || g.regs[i].Trabajo.Caratula != "" {
		return
	}
	g.regs[i].Trabajo.RGMBID = rgmbid
	g.regs[i].Trabajo.Caratula = caratula
	g.guardarTrabajos()
}

// CarpetaDe devuelve un trabajo de cualquier estado y la carpeta donde están
// sus ficheros: la de descargas mientras baja y la final una vez movido.
func (g *Gestor) CarpetaDe(id string) (Trabajo, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.buscar(id)
	if i < 0 {
		return Trabajo{}, "", fmt.Errorf("%w: %s", ErrNoExiste, id)
	}
	r := g.regs[i]
	return g.paraAPI(r), carpetaPropuesta(*r), nil
}

// carpetaPropuesta es la carpeta cuyos ficheros resumen la propuesta: la final
// si el trabajo ya se movió, si no la de descargas.
func carpetaPropuesta(v registro) string {
	if v.Trabajo.RutaFinal != "" {
		return v.Trabajo.RutaFinal
	}
	return carpetaTrabajo(&v)
}

// firmaDe resume una carpeta; un fallo devuelve "" (nunca valida una propuesta).
func firmaDe(carpeta string) string {
	firma, err := procesado.FirmaCarpeta(carpeta)
	if err != nil {
		return ""
	}
	return firma
}
