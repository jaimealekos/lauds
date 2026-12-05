// Nombre y versión que lauds anuncia a Plex y en /api/meta.
//
// Estaban en server.js como APP_NAME y APP_VERSION; se centralizan aquí para
// que el resto de paquetes los cite sin repetir literales.
package version

// Nombre es el nombre de la aplicación, como en el JavaScript.
const Nombre = "lauds"

// Numero es la versión de lauds, como en el JavaScript.
const Numero = "0.1.0"

// Agente es el principio del User-Agent de todas las peticiones de lauds, para
// que la versión que se anuncia sea siempre Numero.
const Agente = Nombre + "/" + Numero
