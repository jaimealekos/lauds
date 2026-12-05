// El guardián de direcciones de lo que pide lauds a terceros (podcasts, logos y
// emisoras de radio): solo se alcanza internet, nunca la red local del NAS.
//
// Un feed (o su portada, capítulos o transcripción), un logo o una emisora
// podrían apuntar a 127.0.0.1, a la red privada del NAS, a la de Tailscale o a
// una dirección link-local. El guardián comprueba la IP que ya viene resuelta
// antes de conectar, así que cubre también las redirecciones y el DNS que cambia
// de respuesta. El cliente de Plex es otro y no pasa por aquí.
package red

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
)

// ErrLocal es el error del guardián cuando el destino es la red local.
var ErrLocal = errors.New("La dirección apunta a la red local; lauds no la sigue")

// Rangos que net/netip no clasifica como locales.
var (
	redCGNAT   = netip.MustParsePrefix("100.64.0.0/10") // la que usa Tailscale
	redEstaRed = netip.MustParsePrefix("0.0.0.0/8")     // Linux trata 0.0.0.0 como esta máquina
)

// PermitirLoopback solo lo pone la suite de pruebas: los servidores httptest
// escuchan en 127.0.0.1. Deja pasar solo el bucle local, el resto de la red local
// sigue cerrado. En producción queda en false.
var PermitirLoopback bool

// Control rechaza las direcciones de loopback, link-local, privadas (RFC 1918 y
// ULA fc00::/7), CGNAT (100.64.0.0/10, Tailscale), 0.0.0.0/8 y no especificadas.
// `address` ya trae la IP resuelta; lo que no se entienda se rechaza.
func Control(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrLocal
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return ErrLocal
	}
	ip = ip.Unmap().WithZone("")
	if PermitirLoopback && ip.IsLoopback() {
		return nil
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || redCGNAT.Contains(ip) || redEstaRed.Contains(ip) {
		return ErrLocal
	}
	return nil
}

// Transporte devuelve una copia del transporte por defecto cuyo dial pasa por
// el guardián.
func Transporte() *http.Transport {
	transporte := http.DefaultTransport.(*http.Transport).Clone()
	transporte.DialContext = (&net.Dialer{Control: Control}).DialContext
	return transporte
}

// Cliente es un http.Client con el guardián aplicado.
func Cliente() *http.Client {
	return &http.Client{Transport: Transporte()}
}
