package services_test

import (
	"context"
	"net/http"
	"testing"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/services"
	"lauds/common/syncpack"
)

type fakeCatalog struct{}

func (fakeCatalog) Loaded() bool                           { return true }
func (fakeCatalog) Snapshot() *model.Snapshot              { return nil }
func (fakeCatalog) Item(string) (catalog.ItemDetail, bool) { return catalog.ItemDetail{}, false }
func (fakeCatalog) Deleted() (map[string]bool, error)      { return nil, nil }
func (fakeCatalog) Generation() uint64                     { return 0 }

type fakeSync struct{}

func (fakeSync) SetExtension(string, *syncpack.Extension) bool { return false }
func (fakeSync) ChunkRows() int                                { return 4000 }

type fakeImages struct{}

func (fakeImages) AddSource(string, http.Handler) {}

type fakeRefresher struct{}

func (fakeRefresher) Refresh(context.Context) error { return nil }
func (fakeRefresher) RefreshInBackground() bool     { return false }

func TestServiceInterfaces(t *testing.T) {
	var (
		_ services.Catalog   = fakeCatalog{}
		_ services.Sync      = fakeSync{}
		_ services.Images    = fakeImages{}
		_ services.Refresher = fakeRefresher{}
	)
}
