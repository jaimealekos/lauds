package stats_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"lauds/common/model"
)

func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("cargar Europe/Madrid: %v", err)
	}
	return loc
}

func int64p(v int64) *int64        { return &v }
func float64p(v float64) *float64  { return &v }
func timep(v time.Time) *time.Time { return &v }

func movieItem(id, title, lib string, year, minutes int) model.Item {
	y := int64(year)
	d := int64(minutes) * 60000
	return model.Item{
		ID:         id,
		Kind:       model.KindMovie,
		LibraryID:  lib,
		Title:      title,
		Year:       &y,
		DurationMs: &d,
	}
}

func showItem(id, title, lib string, year int) model.Item {
	y := int64(year)
	return model.Item{
		ID:        id,
		Kind:      model.KindShow,
		LibraryID: lib,
		Title:     title,
		Year:      &y,
	}
}

func seasonItem(id, parent, title, lib string, index int) model.Item {
	i := int64(index)
	return model.Item{
		ID:        id,
		Kind:      model.KindSeason,
		LibraryID: lib,
		ParentID:  parent,
		Title:     title,
		Index:     &i,
	}
}

func episodeItem(id, parent, title, lib string, index, minutes int) model.Item {
	i := int64(index)
	d := int64(minutes) * 60000
	return model.Item{
		ID:         id,
		Kind:       model.KindEpisode,
		LibraryID:  lib,
		ParentID:   parent,
		Title:      title,
		Index:      &i,
		DurationMs: &d,
	}
}

func videoItem(id, title, lib string, minutes int) model.Item {
	d := int64(minutes) * 60000
	return model.Item{
		ID:         id,
		Kind:       model.KindVideo,
		LibraryID:  lib,
		Title:      title,
		DurationMs: &d,
	}
}

func historyAt(user, item string, kind model.ItemKind, title string, at time.Time) model.HistoryEntry {
	return model.HistoryEntry{
		UserID:   user,
		ItemID:   item,
		Kind:     kind,
		Title:    title,
		ViewedAt: timep(at),
	}
}

func setMediaSize(it *model.Item, size int64) {
	it.Media = []model.MediaVersion{{SizeBytes: int64p(size)}}
}

func assertNoNilOrNonFinite(t *testing.T, v any) {
	t.Helper()
	checkReflectValue(t, reflect.ValueOf(v), "respuesta")
	if _, err := json.Marshal(v); err != nil {
		t.Fatalf("la respuesta no se puede serializar a JSON: %v", err)
	}
}

func checkReflectValue(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		checkReflectValue(t, v.Elem(), path)
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			return
		}
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			checkReflectValue(t, v.Field(i), path+"."+field.Name)
		}
	case reflect.Slice:
		if v.IsNil() {
			t.Errorf("%s es nil (debía ser [] o no estar)", path)
			return
		}
		for i := 0; i < v.Len(); i++ {
			checkReflectValue(t, v.Index(i), path+"[]")
		}
	case reflect.Map:
		if v.IsNil() {
			t.Errorf("%s es un mapa nil", path)
			return
		}
		for _, key := range v.MapKeys() {
			checkReflectValue(t, v.MapIndex(key), path+"["+key.String()+"]")
		}
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			t.Errorf("%s = %v; no puede ser NaN ni Inf", path, f)
		}
	}
}
