package servidor

import (
	"os"
	"os/exec"

	"lauds/modules/lauds/servidor/cuenta"
)

// capacidadesDe dice qué funciones puede ofrecer esta instalación según lo que
// haya en esta máquina. No registra los fallos: que falte la base de Plex o
// sqlite3 es lo normal en el .exe público, y la web ya oculta lo que no hay.
func capacidadesDe(c Configuracion) cuenta.Capacidades {
	conBase := c.BasePlex != ""
	if conBase {
		if _, err := os.Stat(c.BasePlex); err != nil {
			conBase = false
		}
	}
	if conBase {
		if _, err := exec.LookPath(oPorDefecto(c.Sqlite, "sqlite3")); err != nil {
			conBase = false
		}
	}
	return cuenta.Capacidades{
		Laudstats:  conBase,
		FechasAlta: conBase,
		Contrasena: !c.ModoLocal,
		Local:      c.ModoLocal,
	}
}
