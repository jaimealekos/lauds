package descargas

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/podcasts/feed"
	"lauds/modules/lauds/servidor/podcasts/red"
)

const pidPrueba = "0123456789abcdef"

// nuevoAlmacen crea un almacén temporal.
func nuevoAlmacen(t *testing.T) *almacen.Almacen {
	t.Helper()
	a, avisos, err := almacen.Cargar(t.TempDir())
	if err != nil {
		t.Fatalf("Cargar: %v", err)
	}
	if len(avisos) != 0 {
		t.Fatalf("avisos: %v", avisos)
	}
	return a
}

// sembrar añade un podcast con un episodio por cada fecha.
func sembrar(t *testing.T, a *almacen.Almacen, audio string, fechas ...int64) []feed.Episodio {
	t.Helper()
	episodios := make([]feed.Episodio, 0, len(fechas))
	for i, fecha := range fechas {
		guid := fmt.Sprintf("g%d", i)
		episodios = append(episodios, feed.Episodio{
			ID:      feed.IDDeEpisodio(pidPrueba, guid, audio),
			Podcast: pidPrueba,
			GUID:    guid,
			Titulo:  fmt.Sprintf("Episodio %d", i),
			Audio:   audio,
			Tipo:    "audio/mpeg",
			Fecha:   fecha,
		})
	}
	if _, err := a.Anadir(feed.Canal{ID: pidPrueba, Feed: "http://feed", Titulo: "Mi Podcast", Episodios: episodios}, 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	return episodios
}

// servidorAudio levanta un servidor que sirve bytes en /audio.mp3.
func servidorAudio(t *testing.T, datos string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio.mp3" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte(datos))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestDescargaCompleta cubre el camino feliz: fichero final, sin .parte y
// entrada en «lista».
func TestDescargaCompleta(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := servidorAudio(t, strings.Repeat("audio", 100))
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	if _, err := d.Encolar(episodios[0].ID); err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	d.descargar(context.Background(), episodios[0].ID)

	entrada, ok := a.Descarga(episodios[0].ID)
	if !ok || entrada.Estado != almacen.DescargaLista {
		t.Fatalf("estado = %+v, quería lista", entrada)
	}
	if entrada.Bytes == 0 {
		t.Error("bytes = 0")
	}
	if _, err := os.Stat(entrada.Ruta); err != nil {
		t.Fatalf("el fichero final no está: %v", err)
	}
	if _, err := os.Stat(entrada.Ruta + ".parte"); !os.IsNotExist(err) {
		t.Errorf("quedó un .parte: %v", err)
	}
	if !strings.Contains(entrada.Ruta, "Mi Podcast") || !strings.HasSuffix(entrada.Ruta, ".mp3") {
		t.Errorf("ruta inesperada: %s", entrada.Ruta)
	}
}

// TestFalloMid descarga: si el servidor responde error, no queda fichero final.
func TestFalloHTTP(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	if _, err := d.Encolar(episodios[0].ID); err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	d.descargar(context.Background(), episodios[0].ID)

	entrada, _ := a.Descarga(episodios[0].ID)
	if entrada.Estado != almacen.DescargaFallo {
		t.Fatalf("estado = %+v, quería fallo", entrada)
	}
	if _, err := os.Stat(entrada.Ruta); !os.IsNotExist(err) {
		t.Errorf("quedó el fichero final tras un fallo: %v", err)
	}
	if entrada.Error == "" {
		t.Error("el fallo no trae motivo")
	}
}

// TestFalloAMitad corta la descarga a medias: no debe quedar fichero final.
func TestFalloAMitad(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conexion, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conexion.Close()
		fmt.Fprint(buf, "HTTP/1.1 200 OK\r\nContent-Type: audio/mpeg\r\nContent-Length: 100000\r\n\r\n")
		fmt.Fprint(buf, "solo-un-trozo")
		buf.Flush()
	}))
	t.Cleanup(srv.Close)
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	if _, err := d.Encolar(episodios[0].ID); err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	d.descargar(context.Background(), episodios[0].ID)

	entrada, _ := a.Descarga(episodios[0].ID)
	if entrada.Estado != almacen.DescargaFallo {
		t.Fatalf("estado = %+v, quería fallo", entrada)
	}
	if _, err := os.Stat(entrada.Ruta); !os.IsNotExist(err) {
		t.Errorf("quedó el fichero final tras un corte: %v", err)
	}
}

// TestNombresRaros cubre el saneado de nombres con caracteres prohibidos.
func TestNombresRaros(t *testing.T) {
	casos := []struct {
		nombre string
		malo   string
		quiero string
	}{
		{`a/b:c*?"<>|`, `/\:*?"<>|`, ""},
		{"  con espacios  ", "", "con espacios"},
		{"salto\nlinea", "\n", ""},
		{"", "", "porDefecto"},
	}
	for _, caso := range casos {
		limpio := saneado(caso.nombre, "porDefecto")
		if limpio == "" {
			t.Errorf("saneado(%q) quedó vacío", caso.nombre)
		}
		for _, malo := range caso.malo {
			if strings.ContainsRune(limpio, malo) {
				t.Errorf("saneado(%q) = %q todavía lleva %q", caso.nombre, limpio, string(malo))
			}
		}
		if caso.quiero != "" && limpio != caso.quiero {
			t.Errorf("saneado(%q) = %q, quería %q", caso.nombre, limpio, caso.quiero)
		}
	}
}

// TestExtension cubre la elección de extensión por MIME y URL.
func TestExtension(t *testing.T) {
	casos := []struct{ tipo, url, quiero string }{
		{"audio/mpeg", "http://x/a", "mp3"},
		{"audio/mp4", "http://x/a", "m4a"},
		{"", "http://x/a.ogg?token=1", "ogg"},
		{"", "http://x/a", "mp3"},
	}
	for _, caso := range casos {
		if got := extensionDe(caso.tipo, caso.url); got != caso.quiero {
			t.Errorf("extensionDe(%q,%q) = %q, quería %q", caso.tipo, caso.url, got, caso.quiero)
		}
	}
}

// TestBorrar quita el fichero y la entrada.
func TestBorrar(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := servidorAudio(t, "datos")
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	d.Encolar(episodios[0].ID)
	d.descargar(context.Background(), episodios[0].ID)
	entrada, _ := a.Descarga(episodios[0].ID)

	if err := d.Borrar(episodios[0].ID); err != nil {
		t.Fatalf("Borrar: %v", err)
	}
	if _, ok := a.Descarga(episodios[0].ID); ok {
		t.Error("la entrada sigue tras borrar")
	}
	if _, err := os.Stat(entrada.Ruta); !os.IsNotExist(err) {
		t.Errorf("el fichero sigue tras borrar: %v", err)
	}
	if err := d.Borrar(episodios[0].ID); err == nil {
		t.Error("borrar dos veces debería dar 404")
	}
}

// TestAutoDescarga encola los N más nuevos y nunca borra lo ya descargado.
func TestAutoDescarga(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := servidorAudio(t, "datos")
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 1000, 3000, 2000)

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	dos := 2
	if _, err := a.CambiarAjustes(pidPrueba, almacen.CambiosAjustes{AutoDescargar: &dos}); err != nil {
		t.Fatalf("CambiarAjustes: %v", err)
	}
	d.AutoDescargar()

	// Los dos más nuevos son el de fecha 3000 y el de 2000.
	if _, ok := a.Descarga(episodios[1].ID); !ok {
		t.Error("no se encoló el más nuevo")
	}
	if _, ok := a.Descarga(episodios[2].ID); !ok {
		t.Error("no se encoló el segundo más nuevo")
	}
	if _, ok := a.Descarga(episodios[0].ID); ok {
		t.Error("se encoló uno más viejo del cupo")
	}

	// Con los ficheros ya bajados, la auto-descarga no borra nada.
	entrada, _ := a.Descarga(episodios[1].ID)
	if err := os.MkdirAll(filepath.Dir(entrada.Ruta), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(entrada.Ruta, []byte("audio"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	a.GuardarDescarga(episodios[1].ID, almacen.Descarga{Ruta: entrada.Ruta, Estado: almacen.DescargaLista})
	d.AutoDescargar()
	if _, err := os.Stat(entrada.Ruta); err != nil {
		t.Errorf("la auto-descarga borró un fichero: %v", err)
	}
}

// servidorBloqueado sirve audio y se queda a medias del cuerpo hasta que se
// cierra el canal `soltar`, para poder mirar el estado mientras baja.
func servidorBloqueado(t *testing.T) (*httptest.Server, chan struct{}) {
	t.Helper()
	soltar := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "a-medio")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-soltar
		fmt.Fprint(w, "-final")
	}))
	t.Cleanup(srv.Close)
	return srv, soltar
}

// TestParteDuranteDescarga comprueba que mientras baja existe `Ruta+".parte"` y
// no `Ruta`: la prueba que faltaba de la revisión.
func TestParteDuranteDescarga(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv, soltar := servidorBloqueado(t)
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)
	eid := episodios[0].ID

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	entrada, err := d.Encolar(eid)
	if err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	hecho := make(chan struct{})
	go func() {
		defer close(hecho)
		d.descargar(context.Background(), eid)
	}()

	parte := entrada.Ruta + ".parte"
	var visto bool
	for i := 0; i < 300; i++ {
		if _, err := os.Stat(parte); err == nil {
			visto = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !visto {
		close(soltar)
		<-hecho
		t.Fatal("no apareció el .parte mientras bajaba")
	}
	if _, err := os.Stat(entrada.Ruta); !os.IsNotExist(err) {
		t.Errorf("el fichero final existe mientras baja: %v", err)
	}
	close(soltar)
	<-hecho
	if _, err := os.Stat(entrada.Ruta); err != nil {
		t.Errorf("el fichero final no se renombró: %v", err)
	}
	if _, err := os.Stat(parte); !os.IsNotExist(err) {
		t.Errorf("quedó el .parte tras terminar: %v", err)
	}
}

// TestReencolarPendientes cubre el arranque tras un apagón: las entradas «cola»
// y «bajando» se reencolan, se borra su `.parte` huérfano y no se duplican.
func TestReencolarPendientes(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := servidorAudio(t, strings.Repeat("audio", 50))
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)
	eid := episodios[0].ID

	preparador := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	entrada, err := preparador.Encolar(eid)
	if err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(entrada.Ruta), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(entrada.Ruta+".parte", []byte("a medias"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	entrada.Estado = almacen.DescargaBajando
	if err := a.GuardarDescarga(eid, entrada); err != nil {
		t.Fatalf("GuardarDescarga: %v", err)
	}

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	d.reencolarPendientes()

	if _, err := os.Stat(entrada.Ruta + ".parte"); !os.IsNotExist(err) {
		t.Errorf("no se borró el .parte huérfano: %v", err)
	}
	d.mu.Lock()
	enCurso := d.enCurso[eid]
	d.mu.Unlock()
	if !enCurso {
		t.Error("el pendiente no quedó en curso al reencolar")
	}
	if len(d.cola) != 1 {
		t.Fatalf("la cola tiene %d elementos, quería 1", len(d.cola))
	}
	d.reencolarPendientes()
	if len(d.cola) != 1 {
		t.Errorf("la segunda pasada duplicó el pendiente: %d", len(d.cola))
	}
}

// TestColaLlenaNoDejaEnCurso comprueba que con la cola llena el episodio no
// queda enEnCurso: se puede reintentar.
func TestColaLlenaNoDejaEnCurso(t *testing.T) {
	a := nuevoAlmacen(t)
	srv := servidorAudio(t, "datos")
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)
	d := Nuevo(a, Opciones{Carpeta: func() string { return t.TempDir() }, Cliente: srv.Client()})
	for i := 0; i < topeCola; i++ {
		d.cola <- "relleno"
	}
	if _, err := d.Encolar(episodios[0].ID); err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	d.mu.Lock()
	enCurso := d.enCurso[episodios[0].ID]
	d.mu.Unlock()
	if enCurso {
		t.Error("enCurso quedó puesto con la cola llena")
	}

	// Al liberar un hueco, un nuevo Encolar sí lo mete en la cola.
	<-d.cola
	if _, err := d.Encolar(episodios[0].ID); err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	d.mu.Lock()
	enCurso = d.enCurso[episodios[0].ID]
	d.mu.Unlock()
	if !enCurso {
		t.Error("el reintento no quedó en curso")
	}
	if len(d.cola) != topeCola {
		t.Errorf("el reintento no llegó a la cola: %d elementos", len(d.cola))
	}
}

// TestBorradoDuranteDescarga cubre que, si la entrada desaparece mientras baja,
// el fichero recién bajado se borra y la entrada no se recrea.
func TestBorradoDuranteDescarga(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv, soltar := servidorBloqueado(t)
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)
	eid := episodios[0].ID

	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	entrada, err := d.Encolar(eid)
	if err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	hecho := make(chan struct{})
	go func() {
		defer close(hecho)
		d.descargar(context.Background(), eid)
	}()

	empezado := false
	for i := 0; i < 300; i++ {
		if _, err := os.Stat(entrada.Ruta + ".parte"); err == nil {
			empezado = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !empezado {
		close(soltar)
		<-hecho
		t.Fatal("la descarga no empezó")
	}
	if _, _, err := a.QuitarDescarga(eid); err != nil {
		t.Fatalf("QuitarDescarga: %v", err)
	}
	close(soltar)
	<-hecho

	if _, ok := a.Descarga(eid); ok {
		t.Error("se recreó la entrada de descarga")
	}
	if _, err := os.Stat(entrada.Ruta); !os.IsNotExist(err) {
		t.Errorf("quedó el fichero tras borrarse la descarga: %v", err)
	}
}

// TestRutaRepetida comprueba que dos episodios con la misma fecha y título no
// comparten ruta: la segunda lleva el id corto.
func TestRutaRepetida(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := servidorAudio(t, "datos")
	audio := srv.URL + "/audio.mp3"
	episodios := []feed.Episodio{
		{ID: feed.IDDeEpisodio(pidPrueba, "g1", audio), Podcast: pidPrueba, GUID: "g1", Titulo: "Repetido", Audio: audio, Tipo: "audio/mpeg", Fecha: 2000},
		{ID: feed.IDDeEpisodio(pidPrueba, "g2", audio), Podcast: pidPrueba, GUID: "g2", Titulo: "Repetido", Audio: audio, Tipo: "audio/mpeg", Fecha: 2000},
	}
	if _, err := a.Anadir(feed.Canal{ID: pidPrueba, Feed: "http://feed", Titulo: "Mi Podcast", Episodios: episodios}, 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: srv.Client()})
	primera, err := d.Encolar(episodios[0].ID)
	if err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	segunda, err := d.Encolar(episodios[1].ID)
	if err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	if primera.Ruta == segunda.Ruta {
		t.Fatalf("las dos descargas comparten ruta: %s", primera.Ruta)
	}
	if !strings.Contains(segunda.Ruta, idCorto(episodios[1].ID)) {
		t.Errorf("la segunda ruta no lleva el id corto: %s", segunda.Ruta)
	}
}

// TestGuardiaDescarga comprueba el guardián SSRF con el cliente de descargas.
func TestGuardiaDescarga(t *testing.T) {
	a := nuevoAlmacen(t)
	carpeta := t.TempDir()
	srv := servidorAudio(t, "datos")
	episodios := sembrar(t, a, srv.URL+"/audio.mp3", 2000)
	d := Nuevo(a, Opciones{Carpeta: func() string { return carpeta }, Cliente: red.Cliente()})
	if _, err := d.Encolar(episodios[0].ID); err != nil {
		t.Fatalf("Encolar: %v", err)
	}
	d.descargar(context.Background(), episodios[0].ID)

	entrada, _ := a.Descarga(episodios[0].ID)
	if entrada.Estado != almacen.DescargaFallo {
		t.Fatalf("estado = %+v, quería fallo", entrada)
	}
	if !strings.Contains(entrada.Error, "red local") {
		t.Errorf("motivo = %q, quería el de la red local", entrada.Error)
	}
}
