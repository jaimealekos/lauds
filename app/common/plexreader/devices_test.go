package plexreader

import (
	"context"
	"os/exec"
	"testing"

	"lauds/common/sqlitecli"
)

func TestHistoryDeviceNameAndPlatform(t *testing.T) {
	snapshot := readFixture(t)
	if len(snapshot.History) != 3 {
		t.Fatalf("historial = %d; se esperaban 3", len(snapshot.History))
	}
	shared, known, unknown := snapshot.History[0], snapshot.History[1], snapshot.History[2]
	if _, exists := shared.Details["device"]; exists {
		t.Errorf("el device_id 999 no está en devices y no debía poner device: %v", shared.Details)
	}
	if shared.Details["device_id"] != "999" {
		t.Errorf("device_id del compartido = %q; se esperaba 999", shared.Details["device_id"])
	}
	if known.Details["device_id"] != "5" || known.Details["device"] != "Samsung TV" {
		t.Errorf("aparato del conocido = device_id %q, device %q; se esperaba 5 y Samsung TV",
			known.Details["device_id"], known.Details["device"])
	}
	if unknown.Details["device_id"] != "6" || unknown.Details["device"] != "Android" {
		t.Errorf("aparato sin nombre = device_id %q, device %q; debía usar platform",
			unknown.Details["device_id"], unknown.Details["device"])
	}
}

func TestHistoryWithoutDevicesTable(t *testing.T) {
	binary := sqliteBinary(t)
	db := createFixtureDB(t, binary)
	if output, err := exec.Command(binary, db, "DROP TABLE devices;").CombinedOutput(); err != nil {
		t.Fatalf("borrar tabla devices: %v: %s", err, output)
	}
	snapshot, err := Read(context.Background(), sqlitecli.New(binary), "file:"+db+"?immutable=1")
	if err != nil {
		t.Fatalf("Read sin tabla devices: %v", err)
	}
	if len(snapshot.History) != 3 {
		t.Fatalf("historial = %d; se esperaban 3", len(snapshot.History))
	}
	for _, entry := range snapshot.History {
		if _, exists := entry.Details["device"]; exists {
			t.Errorf("sin tabla devices no debía poner device: %v", entry.Details)
		}
	}
	if snapshot.History[1].Details["device_id"] != "5" {
		t.Errorf("sin tabla devices se pierde device_id: %v", snapshot.History[1].Details)
	}
}
