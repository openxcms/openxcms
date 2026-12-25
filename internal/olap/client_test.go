package olap

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestEndpoint(t *testing.T) {
	for _, url := range []string{"http://localhost:8123/analytics", "https://host", "https://host/my/db", "https://host/db?user=x", "https://host/db;test", "https://name:private@host/db", "http://host/db"} {
		if _, err := NewReader(Config{URL: url, User: "reader", Password: "private"}); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("bad URL accepted or error exposed credentials")
		}
	}
	if _, err := NewLoader(Config{URL: "https://host/db", User: "loader"}); err == nil {
		t.Error("allowed missing password")
	}
	if _, err := NewReader(Config{URL: "https://host/db", User: "reader", Password: "private"}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewReader(Config{URL: "http://host/db", Dev: true, User: "reader"}); err == nil {
		t.Error("allowed remote HTTP in DEV")
	}
}

func TestFlowRequest(t *testing.T) {
	const id = "47fc5f3c-47c6-418d-bff8-5d0a21a5521e"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "reader" || pass != "test-secret" || strings.Contains(r.RequestURI, id) || strings.Contains(r.RequestURI, pass) {
			t.Error("unsafe credentials or record identifier")
		}
		if r.Method != "POST" || r.URL.Query().Get("database") != "analytics" || r.URL.Query().Get("wait_end_of_query") != "1" {
			t.Error("incorrect ClickHouse HTTP options")
		}
		f, _, err := r.FormFile("visible")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil || string(b) != id+"\t17\n" {
			t.Error("wrong case revision")
		}
		http.Error(w, "private row "+id, http.StatusBadGateway)
	}))
	defer s.Close()
	r, err := NewReader(Config{URL: s.URL + "/analytics", User: "reader", Password: "test-secret", Dev: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Flow(context.Background(), map[string]int{id: 17}, time.Now(), time.UTC); err == nil || strings.Contains(err.Error(), id) {
		t.Fatal("failed to suppress remote response")
	}
}

func TestValidateCounts(t *testing.T) {
	zeros := strings.Repeat("0,", 12) + "0"
	valid := fmt.Sprintf(`{"practice":"civil","cases":"1","filed":[%s],"disposed":[%s]}`, zeros, zeros)
	if _, err := decodeFlow([]byte(valid), 1); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"", valid + valid, valid + "Code: failure", strings.Replace(valid, "civil", "", 1), strings.Replace(valid, zeros, "0", 1), strings.Replace(valid, "0,", "2,", 1)} {
		if _, err := decodeFlow([]byte(b), 1); err == nil {
			t.Error("incomplete or invalid response accepted")
		}
	}
	if bound(time.Unix(1, 0)) != "toInt64(1000000)" || bound(time.Unix(1, 1)) != "toInt64(1000001)" {
		t.Fatal("microsecond boundary")
	}
}
