package plex

import (
	"encoding/json"
	"testing"
)

// TestServidorJSON fija las claves con las que el servidor viaja a
// sessions.json.
func TestServidorJSON(t *testing.T) {
	datos, err := json.Marshal(Servidor{BaseURI: "u", Token: "t", Nombre: "n", MachineID: "m"})
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	esperado := `{"baseUri":"u","token":"t","name":"n","machineId":"m"}`
	if string(datos) != esperado {
		t.Errorf("JSON = %s, se esperaba %s", datos, esperado)
	}
}

// TestConexionJSON descodifica una conexión de plex.tv con campos de más, que
// es como llegan de verdad.
func TestConexionJSON(t *testing.T) {
	crudo := `{"uri":"https://a:1","local":true,"relay":false,"protocol":"https","address":"a","port":1,"IPv6":false}`
	var c Conexion
	if err := json.Unmarshal([]byte(crudo), &c); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if c.URI != "https://a:1" || !c.Local || c.Relay || c.Protocol != "https" || c.Address != "a" || c.Port != 1 {
		t.Errorf("descodificada = %#v", c)
	}
}
