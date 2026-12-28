package web

import (
	"encoding/json"
	"io"
	"net/http"

	"lauds/modules/lauds/servidor/fallo"
)

const (
	// topeCuerpo es el máximo que se lee cuando quien llama no fija otro.
	topeCuerpo = 15 * 1024 * 1024
	// topeJSON es el máximo para los cuerpos que se analizan como JSON.
	topeJSON = 5 * 1024 * 1024
)

// LeerCuerpo lee el cuerpo entero de la petición con un tope de limite bytes.
// Un limite menor o igual que cero usa el tope por defecto de 15 MB. Si el
// cuerpo se pasa del tope devuelve un fallo 413 sin leer más que limite+1 bytes;
// los errores de lectura se devuelven tal cual.
func LeerCuerpo(r *http.Request, limite int64) ([]byte, error) {
	if limite <= 0 {
		limite = topeCuerpo
	}
	// Un byte de más para distinguir «justo en el tope» de «se pasa».
	datos, err := io.ReadAll(io.LimitReader(r.Body, limite+1))
	if err != nil {
		return nil, err
	}
	if int64(len(datos)) > limite {
		return nil, fallo.Nuevo(http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande")
	}
	return datos, nil
}

// LeerJSON lee un cuerpo JSON con el tope de 5 MB y lo descodifica en destino.
// Un cuerpo vacío no es un fallo y deja destino como estaba; cualquier cuerpo
// que no sea JSON válido para destino devuelve un fallo 400.
func LeerJSON(r *http.Request, destino any) error {
	datos, err := LeerCuerpo(r, topeJSON)
	if err != nil {
		return err
	}
	if len(datos) == 0 {
		return nil
	}
	if err := json.Unmarshal(datos, destino); err != nil {
		return fallo.Nuevo(http.StatusBadRequest, "JSON inválido")
	}
	return nil
}
