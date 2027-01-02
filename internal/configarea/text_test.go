package configarea

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type cutBody struct{}

func (cutBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// Text no database can hold is refused before any handler, and what passes
// reaches the handler whole.
func TestTextIsCheckedBeforeEveryHandler(t *testing.T) {
	var got string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	})
	for _, c := range []struct {
		method, path string
		body         io.Reader
		status       int
	}{
		{"POST", "/config/api/v1/x", strings.NewReader(`{"valor":"ñ\u00e9 \\u0000"}`), 200},
		{"POST", "/config/api/v1/x", strings.NewReader(`not JSON`), 200}, // the handler says what is wrong
		{"POST", "/config/api/v1/x", strings.NewReader(`{"valor":"a\u0000"}`), 400},
		{"POST", "/config/api/v1/x", strings.NewReader(`{"a":[{"\u0000":1}]}`), 400},
		{"POST", "/config/api/v1/x", cutBody{}, 413},
		{"POST", "/config/api/v1/x", strings.NewReader(`"` + strings.Repeat("ñ", maxChange/2) + `"`), 413},
		{"GET", "/config/api/v1/x?q=%00", nil, 400},
		{"GET", "/config/api/v1/%FF", nil, 400},
		{"GET", "/config/api/v1/x?q=%C3%B1", nil, 200},
		{"POST", "/config/ñ", strings.NewReader(`{}`), 200},
	} {
		got = ""
		r := httptest.NewRequest(c.method, c.path, c.body)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ServeProtected(w, r, next)
		if w.Code != c.status {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
		if s, ok := c.body.(*strings.Reader); ok && c.status == 200 && int64(len(got)) != s.Size() {
			t.Errorf("%s: the handler read %q", c.path, got)
		}
	}
}
