package logos

import "testing"

// TestAgenteParaWikimedia cubre que las descargas de Wikimedia usan el
// User-Agent descriptivo y que Agente manda cuando viene.
func TestAgenteParaWikimedia(t *testing.T) {
	b := &Buscador{}
	for _, direccion := range []string{
		"https://commons.wikimedia.org/wiki/Special:FilePath/Logo.png",
		"https://www.wikidata.org/w/api.php",
		"https://en.wikipedia.org/w/api.php",
	} {
		if got := b.agentePara(direccion); got != AgenteWikimedia {
			t.Errorf("agentePara(%q) = %q, quería %q", direccion, got, AgenteWikimedia)
		}
	}
	if got := b.agentePara("https://emisora.example/logo.png"); got != agentePorDefecto {
		t.Errorf("agentePara de una web normal = %q, quería %q", got, agentePorDefecto)
	}
	b.Agente = "pruebas/1"
	if got := b.agentePara("https://commons.wikimedia.org/logo.png"); got != "pruebas/1" {
		t.Errorf("Agente configurado = %q, quería respetarlo", got)
	}
}
