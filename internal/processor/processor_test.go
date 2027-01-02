package processor

import (
	"encoding/json"
	"testing"
	"time"

	"openxcms/internal/queue"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestProcessorDefaults(t *testing.T) {
	if nullJSON(nil) != nil || nullJSON(json.RawMessage("")) != nil || string(nullJSON(json.RawMessage("null")).([]byte)) != "null" {
		t.Error("JSON null is a value, and no JSON is none")
	}
	p := &Processor{}
	if p.fault("commit", queue.Command{}) != nil || time.Since(p.now()) > time.Minute || p.log() == nil || p.retry().MaxAttempts < 1 {
		t.Error("a processor with nothing set")
	}
}
