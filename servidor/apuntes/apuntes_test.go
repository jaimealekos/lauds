package apuntes

import "testing"

func TestSeparar(t *testing.T) {
	casos := []struct {
		nombre  string
		summary string
		apunte  string
		texto   string
	}{
		{"vacío", "", "", ""},
		{"sin marca", "reseña", "", "reseña"},
		{"solo apunte con marca al final", "hola\n\n--- lauds ---", "hola", ""},
		{"apunte y reseña", "hola\n\n--- lauds ---\n\nreseña", "hola", "reseña"},
		{"marca con espacios alrededor", "x\n  --- lauds ---  \nr", "x", "r"},
		{"marca con finales crlf", "a\r\n\r\n--- lauds ---\r\n\r\nb", "a", "b"},
		{"marca repetida manda la primera", "a\n--- lauds ---\nb\n--- lauds ---\nc", "a", "b\n--- lauds ---\nc"},
		{"marca en la primera línea", "--- lauds ---\ntexto", "", "texto"},
		{"marca sola", "--- lauds ---", "", ""},
		{"marca no es línea entera", "esto no es --- lauds --- una marca", "", "esto no es --- lauds --- una marca"},
		{"varias líneas vacías tras la marca", "a\n--- lauds ---\n\n\n\nb", "a", "b"},
		{"apunte con espacios alrededor", "  hola  \n\n--- lauds ---\n\nreseña", "hola", "reseña"},
		{"texto de plex intacto byte a byte", "ap\n\n--- lauds ---\n\ntexto  con  espacios  ", "ap", "texto  con  espacios  "},
		{"sin marca se conserva todo", "  solo texto\ncon saltos  ", "", "  solo texto\ncon saltos  "},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			apunte, texto := Separar(caso.summary)
			if apunte != caso.apunte || texto != caso.texto {
				t.Errorf("Separar(%q) = (%q, %q), se esperaba (%q, %q)",
					caso.summary, apunte, texto, caso.apunte, caso.texto)
			}
		})
	}
}

func TestJuntar(t *testing.T) {
	casos := []struct {
		nombre   string
		apunte   string
		texto    string
		esperado string
	}{
		{"apunte sin texto", "hola", "", "hola\n\n--- lauds ---"},
		{"apunte y texto", "hola", "reseña", "hola\n\n--- lauds ---\n\nreseña"},
		{"sin apunte no hay marca", "", "reseña", "reseña"},
		{"apunte en blanco no hay marca", "   ", "reseña", "reseña"},
		{"sin apunte ni texto", "", "", ""},
		{"apunte y texto en blanco", "  hola  ", "  ", "hola\n\n--- lauds ---"},
		{"texto recortado por los dos extremos", "hola", "  reseña  ", "hola\n\n--- lauds ---\n\nreseña"},
		{"apunte recortado por los dos extremos", "  hola  ", "reseña", "hola\n\n--- lauds ---\n\nreseña"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			if obtenido := Juntar(caso.apunte, caso.texto); obtenido != caso.esperado {
				t.Errorf("Juntar(%q, %q) = %q, se esperaba %q",
					caso.apunte, caso.texto, obtenido, caso.esperado)
			}
		})
	}
}

// TestIdaYVuelta comprueba que separar lo juntado devuelve el apunte y el texto
// recortados, con textos de varias líneas, tildes y comillas.
func TestIdaYVuelta(t *testing.T) {
	casos := []struct {
		apunte string
		texto  string
	}{
		{"l1\nl2", "r1\nr2"},
		{"reseña con tildes: «canción», ¿qué?", "texto de Plex con \"comillas\" y…"},
		{"apunte", ""},
		{"apunte", "línea 1\n\nlínea 3"},
	}
	for _, caso := range casos {
		apunte, texto := Separar(Juntar(caso.apunte, caso.texto))
		if apunte != caso.apunte || texto != caso.texto {
			t.Errorf("Separar(Juntar(%q, %q)) = (%q, %q), se esperaba (%q, %q)",
				caso.apunte, caso.texto, apunte, texto, caso.apunte, caso.texto)
		}
	}
}

func TestDeFicha(t *testing.T) {
	casos := []struct {
		summary  string
		esperado string
	}{
		{"", ""},
		{"reseña", ""},
		{"apunte\n\n--- lauds ---\n\nreseña", "apunte"},
		{"  apunte  \n\n--- lauds ---\n\nreseña", "apunte"},
		{"  apunte  ", ""},
	}
	for _, caso := range casos {
		if obtenido := DeFicha(caso.summary); obtenido != caso.esperado {
			t.Errorf("DeFicha(%q) = %q, se esperaba %q", caso.summary, obtenido, caso.esperado)
		}
	}
}

func TestDePista(t *testing.T) {
	casos := []struct {
		summary  string
		esperado string
	}{
		{"", ""},
		{"hola", "hola"},
		{"  hola  ", "hola"},
		{"hola\nmundo", "hola\nmundo"},
	}
	for _, caso := range casos {
		if obtenido := DePista(caso.summary); obtenido != caso.esperado {
			t.Errorf("DePista(%q) = %q, se esperaba %q", caso.summary, obtenido, caso.esperado)
		}
	}
}
