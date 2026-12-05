package catalogo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Si Radio Browser cae y hay caché caducada, Paises la sirve en vez de fallar.
func TestPaisesSirveCacheCaducadaSiElRefrescoFalla(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(servidor.Close)

	cliente := &Cliente{
		HTTP:          servidor.Client(),
		Servidores:    func() []string { return []string{servidor.URL} },
		cachePaises:   []Pais{{Codigo: "ES", Nombre: "España", Emisoras: 12}},
		cachePaisesEn: time.Now().Add(-duracionPaises - time.Minute),
	}

	paises, err := cliente.Paises(context.Background())
	if err != nil {
		t.Fatalf("Paises devolvió error con caché caducada: %v", err)
	}
	if len(paises) != 1 || paises[0].Codigo != "ES" || paises[0].Nombre != "España" {
		t.Fatalf("paises = %+v", paises)
	}
}
