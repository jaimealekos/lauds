// Identificador de cliente de la instalación.
//
// Plex y plex.tv exigen que cada cliente se identifique con un X-Plex-Client-
// Identifier estable; lauds lo guarda en config.json y lo crea la primera vez,
// para no cambiar de identidad en cada arranque.
package plex

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"

	"lauds/modules/lauds/servidor/disco"
)

// CargarIDCliente devuelve el clientId de <datos>/config.json y lo crea si
// falta.
func CargarIDCliente(carpetaDatos string) (string, error) {
	ruta := filepath.Join(carpetaDatos, "config.json")

	config := map[string]any{}
	// Un fichero ausente, ilegible, con JSON roto o con un null en la raíz
	// cuenta como configuración vacía: el JavaScript también arrancaba con {}
	// en esos casos.
	if err := disco.LeerJSON(ruta, &config); err != nil {
		config = map[string]any{}
	}
	if config == nil {
		config = map[string]any{}
	}
	if id, ok := config["clientId"].(string); ok && id != "" {
		return id, nil
	}

	crudo := make([]byte, 12)
	if _, err := rand.Read(crudo); err != nil {
		return "", fmt.Errorf("no se pudo guardar %s: %w", ruta, err)
	}
	id := "lauds-" + hex.EncodeToString(crudo)
	// Las demás claves del fichero se conservan.
	config["clientId"] = id
	if err := disco.GuardarJSON(ruta, config); err != nil {
		return "", fmt.Errorf("no se pudo guardar %s: %w", ruta, err)
	}
	return id, nil
}
