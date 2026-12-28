// Lectura del token de Plex desde Preferences.xml.
package plexapi

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
)

// ErrNoToken indica que Preferences.xml no tiene un token utilizable.
var ErrNoToken = errors.New("Plex no tiene token en Preferences.xml (¿servidor sin cuenta de Plex?)")

// ReadToken lee el atributo PlexOnlineToken del elemento raíz <Preferences>
// (encoding/xml). Errores: fichero ilegible → envuelve el error de os; XML no
// válido o sin atributo o vacío → ErrNoToken.
func ReadToken(prefsPath string) (string, error) {
	data, err := os.ReadFile(prefsPath)
	if err != nil {
		return "", fmt.Errorf("no se puede leer %s: %w", prefsPath, err)
	}
	var prefs struct {
		XMLName xml.Name `xml:"Preferences"`
		Token   string   `xml:"PlexOnlineToken,attr"`
	}
	if err := xml.Unmarshal(data, &prefs); err != nil {
		return "", ErrNoToken
	}
	if prefs.Token == "" {
		return "", ErrNoToken
	}
	return prefs.Token, nil
}
