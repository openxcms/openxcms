package configarea

import (
	"errors"
	"testing"
	"time"
)

func TestSettingsOfAnItem(t *testing.T) {
	var primary *Item
	for _, a := range repoCatalog(t).Areas {
		for _, it := range a.Items {
			if it.Kind == "primary" {
				primary = it
			}
		}
	}
	if primary == nil {
		t.Fatal("no primary in the catalog")
	}
	if s, ok := primary.Setting("wal_limit.ghost"); ok || s.Key != "" {
		t.Errorf("found a setting that is not there: %+v", s)
	}
	// Limits of zero, negative limits, and text give nothing to apply.
	for _, v := range []any{0.0, -5.0, "4096", nil} {
		vals := map[string]Value{}
		for _, sec := range primary.Sections() {
			for _, st := range sec.Settings {
				vals[st.Key] = Value{Value: v}
			}
		}
		if got := derived(primary, vals); got != nil {
			t.Errorf("%v: %v", v, got)
		}
	}
}

func TestStoreClockAndFieldError(t *testing.T) {
	fixed := time.Date(2028, 2, 29, 23, 59, 59, 0, time.UTC)
	if got := (&Store{Now: func() time.Time { return fixed }}).now(); !got.Equal(fixed) {
		t.Error(got)
	}
	if got := (&Store{}).now(); time.Since(got) > time.Minute {
		t.Error(got)
	}
	if got := (&FieldError{Key: "host", Err: errors.New("must be a host name, not “a b”")}).Error(); got != "host: must be a host name, not “a b”" {
		t.Error(got)
	}
}
