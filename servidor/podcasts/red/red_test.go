package red

import (
	"errors"
	"testing"
)

// D10: internet pasa; la red local, Tailscale incluida, y lo que no se entienda
// no pasan.
func TestControl(t *testing.T) {
	publicas := []string{
		"93.184.216.34:80", "8.8.8.8:443", "100.63.255.255:80", "100.128.0.0:80",
		"1.0.0.0:80", "[2606:4700::1111]:443",
	}
	for _, direccion := range publicas {
		if err := Control("tcp", direccion, nil); err != nil {
			t.Errorf("Control(%s) = %v, quería paso", direccion, err)
		}
	}
	locales := []string{
		"127.0.0.1:80", "10.0.0.1:80", "172.16.0.1:80", "192.168.1.1:80",
		"169.254.169.254:80", "100.64.0.1:80", "100.100.100.100:80", "100.127.255.255:80",
		"0.0.0.0:80", "0.1.2.3:80", "[::]:80", "[::1]:80", "[fc00::1]:80",
		"[fd7a:115c:a1e0::1]:80", "[fe80::1]:80", "[fe80::1%eth0]:80", "[ff02::1]:80",
		"[::ffff:127.0.0.1]:80", "[::ffff:100.64.0.1]:80",
		"sin-puerto", "no-es-ip:80",
	}
	for _, direccion := range locales {
		if err := Control("tcp", direccion, nil); !errors.Is(err, ErrLocal) {
			t.Errorf("Control(%s) = %v, quería ErrLocal", direccion, err)
		}
	}
}

// PermitirLoopback abre solo el bucle local: las pruebas pueden comprobar que el
// resto de la red sigue cerrado.
func TestPermitirLoopbackSoloAbreElBucle(t *testing.T) {
	PermitirLoopback = true
	defer func() { PermitirLoopback = false }()
	if err := Control("tcp", "127.0.0.1:80", nil); err != nil {
		t.Errorf("Control(127.0.0.1) = %v", err)
	}
	if err := Control("tcp", "10.0.0.1:80", nil); !errors.Is(err, ErrLocal) {
		t.Errorf("Control(10.0.0.1) = %v, quería ErrLocal", err)
	}
}
