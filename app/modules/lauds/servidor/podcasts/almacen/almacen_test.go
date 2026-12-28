package almacen

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/feed"
)

const pidPrueba = "0123456789abcdef"

// nuevoAlmacen crea un almacén temporal con el reloj fijo en 1000.
func nuevoAlmacen(t *testing.T) (*Almacen, string) {
	t.Helper()
	dir := t.TempDir()
	a, avisos, err := Cargar(dir)
	if err != nil {
		t.Fatalf("Cargar: %v", err)
	}
	if len(avisos) != 0 {
		t.Fatalf("avisos inesperados: %v", avisos)
	}
	a.ahora = func() time.Time { return time.Unix(1000, 0) }
	return a, dir
}

// episodio arma un episodio con su id como lo haría el feed.
func episodio(t *testing.T, pid, guid, audio string, fecha int64) feed.Episodio {
	t.Helper()
	return feed.Episodio{
		ID:      feed.IDDeEpisodio(pid, guid, audio),
		Podcast: pid,
		GUID:    guid,
		Titulo:  "Episodio " + guid,
		Audio:   audio,
		Tipo:    "audio/mpeg",
		Fecha:   fecha,
	}
}

// canal arma un canal con los episodios dados.
func canal(pid string, episodios ...feed.Episodio) feed.Canal {
	return feed.Canal{ID: pid, Feed: "http://feed/" + pid, Titulo: "Podcast", Episodios: episodios}
}

// TestAnadirYDuplicado cubre el alta, la lista y el 409 de repetido.
func TestAnadirYDuplicado(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	canal := canal(pidPrueba, episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000))

	podcast, err := a.Anadir(canal, 42)
	if err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	if podcast.Alta != 1000 || podcast.Ajustes.Orden != OrdenNuevos || podcast.Ajustes.Velocidad != 1 {
		t.Fatalf("alta o ajustes por defecto mal: %+v", podcast)
	}
	if _, err := a.Anadir(canal, 42); err == nil {
		t.Fatal("el alta repetida no falló")
	} else {
		var propio *fallo.Error
		if !errors.As(err, &propio) || propio.Estado != 409 {
			t.Fatalf("se esperaba 409, fue %v", err)
		}
	}
	if len(a.Podcasts()) != 1 {
		t.Fatalf("la lista tiene %d podcasts, quería 1", len(a.Podcasts()))
	}
}

// TestNuevosRegla cubre la regla «nuevo si es posterior al alta; visto si no».
func TestNuevosRegla(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	nuevo := episodio(t, pidPrueba, "nuevo", "http://audio/n.mp3", 2000)
	viejo := episodio(t, pidPrueba, "viejo", "http://audio/v.mp3", 500)
	if _, err := a.Anadir(canal(pidPrueba, nuevo, viejo), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}

	if got := a.EstadoDe(viejo).Estado; got != EstadoVisto {
		t.Errorf("el episodio viejo es %q, quería %q", got, EstadoVisto)
	}
	if got := a.EstadoDe(nuevo).Estado; got != EstadoNuevo {
		t.Errorf("el episodio nuevo es %q, quería %q", got, EstadoNuevo)
	}
	if got := a.Nuevos(pidPrueba); got != 1 {
		t.Errorf("Nuevos = %d, quería 1", got)
	}
	if _, err := a.Estados([]string{nuevo.ID}, ptrEstado(EstadoEscuchado), nil); err != nil {
		t.Fatalf("Estados: %v", err)
	}
	if got := a.Nuevos(pidPrueba); got != 0 {
		t.Errorf("Nuevos tras escuchado = %d, quería 0", got)
	}
}

// TestFusionarEpisodios cubre el recuento de nuevos y la conservación del id.
func TestFusionarEpisodios(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	uno := episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000)
	if _, err := a.Anadir(canal(pidPrueba, uno), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}

	dos := episodio(t, pidPrueba, "g2", "http://audio/2.mp3", 3000)
	// El episodio uno cambia de URL de audio pero conserva el guid: mismo id.
	unoCambiado := episodio(t, pidPrueba, "g1", "http://audio/1b.mp3", 2000)
	if unoCambiado.ID != uno.ID {
		t.Fatalf("el id cambió al cambiar la URL conservando el guid")
	}
	nuevos, err := a.FusionarEpisodios(pidPrueba, `"etag"`, "Mon", []feed.Episodio{unoCambiado, dos})
	if err != nil {
		t.Fatalf("FusionarEpisodios: %v", err)
	}
	if nuevos != 1 {
		t.Errorf("nuevos = %d, quería 1", nuevos)
	}
	if len(a.EpisodiosDe(pidPrueba)) != 2 {
		t.Errorf("episodios = %d, quería 2", len(a.EpisodiosDe(pidPrueba)))
	}
	etag, modificado := a.Cabeceras(pidPrueba)
	if etag != `"etag"` || modificado != "Mon" {
		t.Errorf("cabeceras = %q %q", etag, modificado)
	}
}

// TestEstadosLote cubre el lote, la posición y los rechazos.
func TestEstadosLote(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	uno := episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000)
	dos := episodio(t, pidPrueba, "g2", "http://audio/2.mp3", 3000)
	if _, err := a.Anadir(canal(pidPrueba, uno, dos), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}

	if _, err := a.Estados([]string{}, nil, nil); err == nil {
		t.Error("un lote sin ids debería fallar")
	}
	if _, err := a.Estados([]string{uno.ID, dos.ID}, nil, ptrInt(5)); err == nil {
		t.Error("la posición con dos ids debería fallar")
	}
	if _, err := a.Estados([]string{uno.ID}, ptrEstado("inventado"), nil); err == nil {
		t.Error("un estado inventado debería fallar")
	}

	resultado, err := a.Estados([]string{uno.ID, dos.ID}, ptrEstado(EstadoEscuchado), nil)
	if err != nil {
		t.Fatalf("Estados: %v", err)
	}
	if resultado[uno.ID].Estado != EstadoEscuchado || resultado[dos.ID].Estado != EstadoEscuchado {
		t.Fatalf("el lote no marcó escuchados: %+v", resultado)
	}

	resultado, err = a.Estados([]string{dos.ID}, nil, ptrInt(30))
	if err != nil {
		t.Fatalf("Estados posición: %v", err)
	}
	if resultado[dos.ID].Pos != 30 {
		t.Errorf("pos = %d, quería 30", resultado[dos.ID].Pos)
	}
	if resultado[dos.ID].Estado != EstadoEscuchado {
		t.Errorf("guardar posición bajó de escuchado a %q", resultado[dos.ID].Estado)
	}

	// Un episodio nuevo con posición pasa a empezado.
	if _, err := a.Estados([]string{uno.ID}, ptrEstado(EstadoNuevo), nil); err != nil {
		t.Fatalf("Estados: %v", err)
	}
	resultado, err = a.Estados([]string{uno.ID}, nil, ptrInt(10))
	if err != nil {
		t.Fatalf("Estados posición: %v", err)
	}
	if resultado[uno.ID].Estado != EstadoEmpezado {
		t.Errorf("estado tras posición = %q, quería %q", resultado[uno.ID].Estado, EstadoEmpezado)
	}
}

// TestCola cubre ver y guardar la cola.
func TestCola(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	if cola, sonando := a.Cola(); len(cola) != 0 || sonando != "" {
		t.Fatalf("cola inicial = %v %q", cola, sonando)
	}
	sonando := "abc"
	cola, sonandoGuardado, err := a.GuardarCola([]string{"a", "b"}, &sonando)
	if err != nil {
		t.Fatalf("GuardarCola: %v", err)
	}
	if len(cola) != 2 || sonandoGuardado != "abc" {
		t.Fatalf("guardado = %v %q", cola, sonandoGuardado)
	}
}

// TestDescargas cubre el alta, la consulta y el borrado de entradas.
func TestDescargas(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	d := Descarga{Ruta: "/tmp/a.mp3", Bytes: 10, Fecha: 5, Estado: DescargaLista}
	if err := a.GuardarDescarga("e1", d); err != nil {
		t.Fatalf("GuardarDescarga: %v", err)
	}
	if _, ok := a.Descarga("e1"); !ok {
		t.Fatal("la descarga no se guardó")
	}
	quitada, ok, err := a.QuitarDescarga("e1")
	if err != nil || !ok || quitada.Ruta != "/tmp/a.mp3" {
		t.Fatalf("QuitarDescarga = %+v %v %v", quitada, ok, err)
	}
	if _, ok := a.Descarga("e1"); ok {
		t.Fatal("la descarga no se borró")
	}
}

// TestTiempo cubre la suma por día y el filtro por rango.
func TestTiempo(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	if err := a.SumarTiempo(pidPrueba, 30); err != nil {
		t.Fatalf("SumarTiempo: %v", err)
	}
	if err := a.SumarTiempo(pidPrueba, 15); err != nil {
		t.Fatalf("SumarTiempo: %v", err)
	}
	filas := a.Tiempo("", "")
	if len(filas) != 1 || filas[0].Segundos != 45 {
		t.Fatalf("tiempo = %+v, quería una fila de 45 s", filas)
	}
	dia := time.Unix(1000, 0).Format(formatoDia)
	if got := a.Tiempo(dia, dia); len(got) != 1 {
		t.Fatalf("filtro dentro del rango = %+v", got)
	}
	if got := a.Tiempo("2999-01-01", ""); len(got) != 0 {
		t.Fatalf("filtro fuera del rango = %+v", got)
	}
}

// TestQuitar cubre la baja: borra episodios y estado, y las descargas solo con
// conDescargas.
func TestQuitar(t *testing.T) {
	a, _ := nuevoAlmacen(t)
	uno := episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000)
	if _, err := a.Anadir(canal(pidPrueba, uno), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	if err := a.GuardarDescarga(uno.ID, Descarga{Ruta: "/tmp/x.mp3", Estado: DescargaLista}); err != nil {
		t.Fatalf("GuardarDescarga: %v", err)
	}
	if _, err := a.Estados([]string{uno.ID}, ptrEstado(EstadoEscuchado), nil); err != nil {
		t.Fatalf("Estados: %v", err)
	}

	quitadas, err := a.Quitar(pidPrueba, false)
	if err != nil {
		t.Fatalf("Quitar: %v", err)
	}
	if len(quitadas) != 0 {
		t.Errorf("sin descargas se quitaron %d entradas", len(quitadas))
	}
	if _, ok := a.Descarga(uno.ID); !ok {
		t.Error("la descarga se borró sin pedirlo")
	}
	if _, _, ok := a.Episodio(uno.ID); ok {
		t.Error("el episodio sigue tras la baja")
	}

	// Segunda vuelta con descargas.
	if _, err := a.Anadir(canal(pidPrueba, uno), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	quitadas, err = a.Quitar(pidPrueba, true)
	if err != nil {
		t.Fatalf("Quitar con descargas: %v", err)
	}
	if len(quitadas) != 1 || quitadas[0].Ruta != "/tmp/x.mp3" {
		t.Errorf("quitadas = %+v, quería una", quitadas)
	}
}

// TestConcurrenciaYAtomicidad lanza muchas operaciones a la vez y comprueba que
// el fichero queda como JSON válido y sin perder sumas.
func TestConcurrenciaYAtomicidad(t *testing.T) {
	a, dir := nuevoAlmacen(t)
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.SumarTiempo(pidPrueba, 1); err != nil {
				t.Errorf("SumarTiempo: %v", err)
			}
		}()
	}
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			eid := string(rune('a' + i%26))
			if err := a.GuardarDescarga(eid, Descarga{Ruta: eid, Estado: DescargaEnCola}); err != nil {
				t.Errorf("GuardarDescarga: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if filas := a.Tiempo("", ""); len(filas) != 1 || filas[0].Segundos != 30 {
		t.Fatalf("tiempo tras concurrencia = %+v", filas)
	}
	datos, err := os.ReadFile(filepath.Join(dir, FicheroTiempo))
	if err != nil {
		t.Fatalf("leyendo tiempo.json: %v", err)
	}
	var leido []Tiempo
	if err := json.Unmarshal(datos, &leido); err != nil {
		t.Fatalf("tiempo.json no es JSON válido: %v", err)
	}
}

// TestCargarRelee comprueba que lo guardado se relee.
func TestCargarRelee(t *testing.T) {
	a, dir := nuevoAlmacen(t)
	uno := episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000)
	if _, err := a.Anadir(canal(pidPrueba, uno), 7); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	if _, err := a.Estados([]string{uno.ID}, ptrEstado(EstadoEmpezado), nil); err != nil {
		t.Fatalf("Estados: %v", err)
	}

	otro, avisos, err := Cargar(dir)
	if err != nil {
		t.Fatalf("Cargar: %v", err)
	}
	if len(avisos) != 0 {
		t.Fatalf("avisos: %v", avisos)
	}
	if len(otro.Podcasts()) != 1 || otro.Podcasts()[0].AppleID != 7 {
		t.Fatalf("podcasts releídos = %+v", otro.Podcasts())
	}
	if got := otro.EstadoDe(uno); got.Estado != EstadoEmpezado {
		t.Fatalf("estado releído = %+v", got)
	}
}

func ptrEstado(estado string) *string { return &estado }
func ptrInt(n int) *int               { return &n }

// D3: un fichero con JSON roto se aparta a .roto-<marca>, con su contenido y un
// aviso, y el arranque sigue con esa parte vacía.
func TestCargarApartaLoRoto(t *testing.T) {
	for _, nombre := range []string{FicheroSuscripciones, FicheroEstado, FicheroDescargas, FicheroTiempo} {
		t.Run(nombre, func(t *testing.T) {
			dir := t.TempDir()
			ruta := filepath.Join(dir, nombre)
			if err := os.WriteFile(ruta, []byte("{roto"), 0o644); err != nil {
				t.Fatal(err)
			}
			a, avisos, err := Cargar(dir)
			if err != nil {
				t.Fatalf("Cargar: %v", err)
			}
			if len(avisos) != 1 {
				t.Fatalf("avisos = %v, quería uno", avisos)
			}
			if _, err := os.Stat(ruta); !os.IsNotExist(err) {
				t.Errorf("el roto sigue en su sitio: %v", err)
			}
			apartados, _ := filepath.Glob(ruta + ".roto-*")
			if len(apartados) != 1 {
				t.Fatalf("apartados = %v", apartados)
			}
			if datos, _ := os.ReadFile(apartados[0]); string(datos) != "{roto" {
				t.Errorf("contenido apartado = %q", datos)
			}
			if len(a.Podcasts()) != 0 {
				t.Errorf("podcasts = %+v", a.Podcasts())
			}
		})
	}
}

// D3: unos episodios rotos se apartan sin perder la suscripción.
func TestCargarApartaEpisodiosRotos(t *testing.T) {
	a, dir := nuevoAlmacen(t)
	if _, err := a.Anadir(canal(pidPrueba, episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000)), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	ruta := a.rutaEpisodios(pidPrueba)
	if err := os.WriteFile(ruta, []byte("{roto"), 0o644); err != nil {
		t.Fatal(err)
	}
	otro, avisos, err := Cargar(dir)
	if err != nil {
		t.Fatalf("Cargar: %v", err)
	}
	if len(avisos) != 1 || len(otro.Podcasts()) != 1 || len(otro.EpisodiosDe(pidPrueba)) != 0 {
		t.Fatalf("avisos = %v, podcasts = %d, episodios = %d", avisos, len(otro.Podcasts()), len(otro.EpisodiosDe(pidPrueba)))
	}
	if apartados, _ := filepath.Glob(ruta + ".roto-*"); len(apartados) != 1 {
		t.Fatalf("apartados = %v", apartados)
	}
}

// D3: un error de E/S aborta la carga en vez de arrancar vacío. Un directorio en
// lugar del fichero da error al leerlo en cualquier sistema.
func TestCargarAbortaConErrorDeLectura(t *testing.T) {
	for _, nombre := range []string{FicheroSuscripciones, FicheroEstado, FicheroDescargas, FicheroTiempo} {
		t.Run(nombre, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, nombre), 0o755); err != nil {
				t.Fatal(err)
			}
			if a, _, err := Cargar(dir); err == nil || a != nil {
				t.Fatalf("Cargar = %v, %v; quería error", a, err)
			}
		})
	}
}

// D8: lo que desaparece del feed se conserva si tiene descarga o estado, y se
// olvida si no; sigue encontrándose y sobrevive a releer el disco.
func TestFusionarConservaDesaparecidos(t *testing.T) {
	a, dir := nuevoAlmacen(t)
	descargado := episodio(t, pidPrueba, "g1", "http://audio/1.mp3", 2000)
	escuchado := episodio(t, pidPrueba, "g2", "http://audio/2.mp3", 2100)
	olvidado := episodio(t, pidPrueba, "g3", "http://audio/3.mp3", 2200)
	if _, err := a.Anadir(canal(pidPrueba, descargado, escuchado, olvidado), 0); err != nil {
		t.Fatalf("Anadir: %v", err)
	}
	if err := a.GuardarDescarga(descargado.ID, Descarga{Ruta: "x.mp3", Estado: DescargaLista}); err != nil {
		t.Fatalf("GuardarDescarga: %v", err)
	}
	if _, err := a.Estados([]string{escuchado.ID}, ptrEstado(EstadoEscuchado), nil); err != nil {
		t.Fatalf("Estados: %v", err)
	}

	nuevo := episodio(t, pidPrueba, "g4", "http://audio/4.mp3", 3000)
	nuevos, err := a.FusionarEpisodios(pidPrueba, "", "", []feed.Episodio{nuevo})
	if err != nil {
		t.Fatalf("FusionarEpisodios: %v", err)
	}
	if nuevos != 1 {
		t.Errorf("nuevos = %d, quería 1", nuevos)
	}
	comprobar := func(a *Almacen) {
		t.Helper()
		ids := map[string]bool{}
		for _, e := range a.EpisodiosDe(pidPrueba) {
			ids[e.ID] = true
		}
		if len(ids) != 3 || !ids[nuevo.ID] || !ids[descargado.ID] || !ids[escuchado.ID] {
			t.Errorf("episodios = %v", ids)
		}
	}
	comprobar(a)
	if _, _, ok := a.Episodio(descargado.ID); !ok {
		t.Error("el episodio descargado ya no se encuentra")
	}
	otro, _, err := Cargar(dir)
	if err != nil {
		t.Fatalf("Cargar: %v", err)
	}
	comprobar(otro)

	if _, err := a.FusionarEpisodios(pidPrueba, "", "", nil); err != nil {
		t.Fatalf("FusionarEpisodios sin episodios: %v", err)
	}
	if got := a.EpisodiosDe(pidPrueba); len(got) != 2 {
		t.Errorf("con el feed vacío quedan %d, quería 2", len(got))
	}
}
