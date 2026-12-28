// Tipos de Plex que viajan entre paquetes del servidor.
//
// Este fichero solo declara las estructuras compartidas: el servidor guardado
// en la sesión y las conexiones que llegan de plex.tv. El cliente que habla con
// Plex vive en otros ficheros del mismo paquete.
package plex

// Servidor es el servidor de Plex elegido y guardado en la sesión; viaja a
// sessions.json con las claves baseUri, token, name y machineId.
type Servidor struct {
	BaseURI   string `json:"baseUri"`
	Token     string `json:"token"`
	Nombre    string `json:"name"`
	MachineID string `json:"machineId"`
}

// Conexion es una conexión de un recurso de plex.tv. Protocol, Address y Port
// solo van en el JSON cuando tienen valor, como en el JavaScript.
type Conexion struct {
	URI      string `json:"uri"`
	Local    bool   `json:"local"`
	Relay    bool   `json:"relay"`
	Protocol string `json:"protocol,omitempty"`
	Address  string `json:"address,omitempty"`
	Port     int    `json:"port,omitempty"`
}
