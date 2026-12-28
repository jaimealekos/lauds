package playback_test

import (
	"encoding/hex"
	"fmt"
	"sync"
	"testing"
	"time"

	"lauds/modules/vigilia/playback"
)

func isHex32(s string) bool {
	if len(s) != 32 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func TestRegistryAddIDAndFields(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reg := playback.NewRegistry(10, time.Hour, clock)

	seen := make(map[string]bool)
	for i := 0; i < 3; i++ {
		got, expelled := reg.Add(playback.Session{
			ItemID:   fmt.Sprintf("item-%d", i),
			PartPath: "/media/x.mkv",
			Plan:     playback.Plan{Mode: playback.ModeDirect},
		})
		if len(expelled) != 0 {
			t.Errorf("Add %d expulsó %d sesiones, se esperaba 0", i, len(expelled))
		}
		if !isHex32(got.ID) {
			t.Errorf("ID = %q, se esperaba 32 caracteres hex", got.ID)
		}
		if seen[got.ID] {
			t.Errorf("ID repetido: %q", got.ID)
		}
		seen[got.ID] = true
		if !got.Created.Equal(now) || !got.LastUsed.Equal(now) {
			t.Errorf("Created/LastUsed = %v / %v, se esperaba %v", got.Created, got.LastUsed, now)
		}
		if got.PlexSession != "" {
			t.Errorf("PlexSession en direct = %q, se esperaba vacío", got.PlexSession)
		}
	}

	got, _ := reg.Add(playback.Session{Plan: playback.Plan{Mode: playback.ModeTranscode}})
	if got.PlexSession != got.ID {
		t.Errorf("PlexSession = %q, se esperaba el ID %q", got.PlexSession, got.ID)
	}
	got, _ = reg.Add(playback.Session{Plan: playback.Plan{Mode: playback.ModeRemux}})
	if got.PlexSession != "" {
		t.Errorf("PlexSession en remux = %q, se esperaba vacío", got.PlexSession)
	}
}

func TestRegistryMaxEvictsOldest(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reg := playback.NewRegistry(2, time.Hour, clock)

	s1, _ := reg.Add(playback.Session{ItemID: "1"})
	now = now.Add(time.Minute)
	s2, _ := reg.Add(playback.Session{ItemID: "2"})
	now = now.Add(time.Minute)
	s3, expelled := reg.Add(playback.Session{ItemID: "3"})

	if len(expelled) != 1 || expelled[0].ID != s1.ID {
		t.Fatalf("expulsadas = %+v, se esperaba solo %q", expelled, s1.ID)
	}
	if _, ok := reg.Get(s1.ID); ok {
		t.Errorf("la sesión expulsada %q sigue en el registro", s1.ID)
	}
	if _, ok := reg.Get(s2.ID); !ok {
		t.Errorf("la sesión %q no debería haberse expulsado", s2.ID)
	}
	if _, ok := reg.Get(s3.ID); !ok {
		t.Errorf("la sesión nueva %q no está en el registro", s3.ID)
	}
}

func TestRegistryEvictsByLastUsed(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reg := playback.NewRegistry(2, time.Hour, clock)

	s1, _ := reg.Add(playback.Session{ItemID: "1"})
	now = now.Add(time.Minute)
	s2, _ := reg.Add(playback.Session{ItemID: "2"})
	now = now.Add(time.Minute)
	if _, ok := reg.Get(s1.ID); !ok {
		t.Fatalf("Get(%q) = false", s1.ID)
	}
	now = now.Add(time.Minute)
	_, expelled := reg.Add(playback.Session{ItemID: "3"})
	if len(expelled) != 1 || expelled[0].ID != s2.ID {
		t.Fatalf("expulsadas = %+v, se esperaba %q (la menos usada)", expelled, s2.ID)
	}
}

func TestRegistryExpiredGetAndExpire(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reg := playback.NewRegistry(10, 10*time.Minute, clock)

	s, _ := reg.Add(playback.Session{ItemID: "1"})
	now = now.Add(11 * time.Minute)
	if _, ok := reg.Get(s.ID); ok {
		t.Errorf("Get pasado el ttl = true, se esperaba false")
	}
	expired := reg.Expire()
	if len(expired) != 1 || expired[0].ID != s.ID {
		t.Fatalf("Expire = %+v, se esperaba %q", expired, s.ID)
	}
	if again := reg.Expire(); len(again) != 0 {
		t.Errorf("Expire tras caducar = %d, se esperaba 0", len(again))
	}

	t.Run("justo en el ttl sigue viva", func(t *testing.T) {
		now = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
		reg2 := playback.NewRegistry(10, 10*time.Minute, clock)
		s2, _ := reg2.Add(playback.Session{ItemID: "2"})
		now = now.Add(10 * time.Minute)
		if _, ok := reg2.Get(s2.ID); !ok {
			t.Errorf("Get justo en el ttl = false, se esperaba true")
		}
		now = now.Add(11 * time.Minute)
		if _, ok := reg2.Get(s2.ID); ok {
			t.Errorf("Get pasado el ttl = true, se esperaba false")
		}
	})
}

func TestRegistryAddPurgesExpiredFirst(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reg := playback.NewRegistry(2, 10*time.Minute, clock)

	a, _ := reg.Add(playback.Session{ItemID: "a"})
	b, _ := reg.Add(playback.Session{ItemID: "b"})
	now = now.Add(11 * time.Minute)
	c, expelled := reg.Add(playback.Session{ItemID: "c"})

	if len(expelled) != 2 {
		t.Fatalf("Add con dos caducadas expulsó %d, se esperaban 2", len(expelled))
	}
	ids := map[string]bool{expelled[0].ID: true, expelled[1].ID: true}
	if !ids[a.ID] || !ids[b.ID] {
		t.Errorf("expulsadas = %+v, se esperaban %q y %q", expelled, a.ID, b.ID)
	}
	if _, ok := reg.Get(c.ID); !ok {
		t.Errorf("la sesión nueva %q no está en el registro", c.ID)
	}

	t.Run("caducada y activa", func(t *testing.T) {
		now = time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
		reg2 := playback.NewRegistry(2, 10*time.Minute, clock)
		x, _ := reg2.Add(playback.Session{ItemID: "x"})
		now = now.Add(6 * time.Minute)
		y, _ := reg2.Add(playback.Session{ItemID: "y"})
		now = now.Add(6 * time.Minute)
		_, expelled2 := reg2.Add(playback.Session{ItemID: "z"})
		if len(expelled2) != 1 || expelled2[0].ID != x.ID {
			t.Fatalf("expulsadas = %+v, se esperaba solo %q", expelled2, x.ID)
		}
		if _, ok := reg2.Get(y.ID); !ok {
			t.Errorf("la sesión activa %q no debería expulsarse", y.ID)
		}
	})
}

func TestRegistryUpdateRemoveAndMissing(t *testing.T) {
	reg := playback.NewRegistry(5, time.Hour, nil)
	s, _ := reg.Add(playback.Session{ItemID: "1"})

	if !reg.Update(s.ID, func(x *playback.Session) { x.Scrobbled = true }) {
		t.Fatalf("Update(%q) = false", s.ID)
	}
	got, ok := reg.Get(s.ID)
	if !ok || !got.Scrobbled {
		t.Errorf("Get tras Update = %+v / %v, se esperaba Scrobbled true", got, ok)
	}

	missing := "no-existe"
	if reg.Update(missing, func(*playback.Session) { t.Error("no debe llamarse fn") }) {
		t.Errorf("Update(%q) = true, se esperaba false", missing)
	}
	if _, ok := reg.Get(missing); ok {
		t.Errorf("Get(%q) = true, se esperaba false", missing)
	}
	if _, ok := reg.Remove(missing); ok {
		t.Errorf("Remove(%q) = true, se esperaba false", missing)
	}

	removed, ok := reg.Remove(s.ID)
	if !ok || removed.ID != s.ID || !removed.Scrobbled {
		t.Errorf("Remove(%q) = %+v / %v", s.ID, removed, ok)
	}
	if _, ok := reg.Get(s.ID); ok {
		t.Errorf("Get tras Remove = true, se esperaba false")
	}
	if _, ok := reg.Remove(s.ID); ok {
		t.Errorf("segundo Remove = true, se esperaba false")
	}
}

func TestRegistryConcurrent(t *testing.T) {
	reg := playback.NewRegistry(1000, time.Hour, nil)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				s, _ := reg.Add(playback.Session{
					ItemID: fmt.Sprintf("g%d-i%d", g, i),
					Plan:   playback.Plan{Mode: playback.ModeDirect},
				})
				if _, ok := reg.Get(s.ID); !ok {
					t.Errorf("Get(%q) = false", s.ID)
				}
				reg.Update(s.ID, func(x *playback.Session) { x.Scrobbled = true })
				if i%5 == 0 {
					reg.Remove(s.ID)
				}
				if i%11 == 0 {
					reg.Expire()
				}
			}
		}(g)
	}
	wg.Wait()
}
