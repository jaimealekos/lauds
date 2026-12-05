// Paquete fallo define los errores que llevan un estado HTTP y un mensaje
// pensado para quien usa lauds.
//
// Sustituye a la clase HttpError del servidor Node: los manejadores devuelven
// un *Error cuando quieren que la respuesta tenga un estado y un texto
// concretos, y el enrutador se encarga de traducirlo al JSON de siempre.
package fallo

// Error es un fallo con el estado HTTP y el mensaje que verá quien usa lauds.
// Necesita2FA añade «needs2fa»: true a la respuesta, para que el cliente sepa
// que debe pedir el segundo factor.
type Error struct {
	Estado      int    // estado HTTP
	Mensaje     string // texto para quien usa lauds, literal del JavaScript
	Necesita2FA bool   // añade "needs2fa": true a la respuesta
}

// Nuevo crea un fallo con el estado y el mensaje indicados.
func Nuevo(estado int, mensaje string) *Error {
	return &Error{Estado: estado, Mensaje: mensaje}
}

// Error cumple la interfaz error y devuelve el mensaje para quien usa lauds.
func (e *Error) Error() string {
	return e.Mensaje
}
