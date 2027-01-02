package objstore

import (
	"testing"
	"time"
)

func TestDirClock(t *testing.T) {
	fixed := time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)
	if !(Dir{Now: func() time.Time { return fixed }}).now().Equal(fixed) || time.Since(Dir{}.now()) > time.Minute {
		t.Error("the wrong clock")
	}
}
