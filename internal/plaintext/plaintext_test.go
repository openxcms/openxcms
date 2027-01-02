package plaintext

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestAddress(t *testing.T) {
	for path, want := range map[string]bool{
		"/a": true, "/a?q=%C3%B1&x=%E5%AD%97": true, "/%00": false, "/a%FF/b": false, "/a?q=%00": false, "/a?%00=q": false,
		"/a?q=ok&r=%C3": false, "/a?q=%C3&r=%B1": false, "/a?q=%ED%A0%80": false, "/a?q=%5C0": true, "/a?q=%zz": true, "/a?q=%EF%BF%BD": true, "/a?q=%0A": true,
		"/a?q=%zz&r=%00": false,
	} {
		if got := Address(httptest.NewRequest("GET", path, nil)); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
}

func TestValue(t *testing.T) {
	for text, want := range map[string]bool{
		`{"a":["x",{"b":"ñ"}],"n":1,"t":true,"z":null}`: true, `"\u0000"`: false, `["a",["b","c\u0000"]]`: false, `{"a":{"b\u0000":1}}`: false,
		`"\\u0000"`: true, `"\ud83d\ude00"`: true,
	} {
		var v any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			t.Fatal(err)
		}
		if JSON([]byte(text)) != want {
			t.Errorf("%s as JSON", text)
		}
		if got := Value(v); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	for _, raw := range []string{"", "{", `{"a":1} {"b":2}`, `"\x00"`} {
		if JSON([]byte(raw)) {
			t.Errorf("%q was accepted as one value", raw)
		}
	}
	if Value("\xc3") {
		t.Error("half a character was accepted")
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{{"señor", 3, "señ"}, {"字字字", 2, "字字"}, {"ab", 2, "ab"}, {"", 0, ""}, {"👩‍⚖️x", 1, "👩"}} {
		if got := Cut(c.in, c.n); got != c.want {
			t.Errorf("%q", got)
		}
	}
}
