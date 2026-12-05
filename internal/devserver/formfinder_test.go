package devserver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openxcms/internal/forms"
)

func TestFormFinderMatchesCatalog(t *testing.T) {
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	const prompt = "I need to account for someone’s finances as their fictional conservator."
	for name, tc := range map[string]struct {
		upstream int
		content  string
		status   int
		want     string
	}{
		"catalog matches": {200, `{"packets":["GC-ACCOUNT-PACKET","invented","GC-ACCOUNT-PACKET","GC-ORDER-PACKET"]}`, 200, `{"packets":["GC-ACCOUNT-PACKET"]}`},
		"no match":        {200, `{"packets":[]}`, 200, `{"packets":[]}`},
		"malformed":       {200, `{"answer":"unexpected"}`, 502, `{"error":"form finder unavailable"}`},
		"provider error":  {401, `private provider error`, 502, `{"error":"form finder unavailable"}`},
	} {
		t.Run(name, func(t *testing.T) {
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fictional-key" || r.Header.Get("Cookie") != "" {
					t.Error("unexpected provider request")
				}
				var payload struct {
					Model    string
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
					payload.Model != "deepseek/deepseek-v3.2" || len(payload.Messages) != 2 ||
					payload.Messages[0].Role != "system" || !strings.Contains(payload.Messages[0].Content, "GC-ACCOUNT-PACKET") ||
					strings.Contains(payload.Messages[0].Content, "GC-ORDER-PACKET") ||
					payload.Messages[1].Role != "user" || payload.Messages[1].Content != prompt {
					t.Error("provider request did not contain the expected catalog and prompt")
				}
				w.WriteHeader(tc.upstream)
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": tc.content}}}})
			}))
			defer provider.Close()
			finder := newFormFinder(lib, "fictional-key", provider.URL, provider.Client())
			server := (&Server{cfg: Config{Base: "/workspace", FormFinder: finder}}).publicHandler()
			body, _ := json.Marshal(map[string]string{"prompt": prompt})
			for i, want := range []int{tc.status, http.StatusTooManyRequests} {
				r := httptest.NewRequest("POST", "/workspace/api/v1/public/form-finder", strings.NewReader(string(body)))
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				server.ServeHTTP(w, r)
				if w.Code != want || (i == 0 && strings.TrimSpace(w.Body.String()) != tc.want) {
					t.Errorf("response %d %s, want status %d", w.Code, w.Body.String(), want)
				}
			}
		})
	}
}

func TestFormFinderRejectsInvalidRequests(t *testing.T) {
	finder := NewFormFinder(nil, "")
	for _, tc := range []struct {
		body, media, site string
		status            int
	}{
		{`{"prompt":"example"}`, "application/json", "cross-site", 403},
		{`{"prompt":"example"}`, "text/plain", "", 415},
		{`{"prompt":"example","key":"ignore"}`, "application/json", "", 400},
		{`{"prompt":"   "}`, "application/json", "", 400},
		{`{"prompt":"` + strings.Repeat("a", 601) + `"}`, "application/json", "", 400},
		{`{"prompt":"example"} {}`, "application/json", "", 400},
		{`{"prompt":"example"}`, "application/json", "", 503},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		finder.ServeHTTP(w, r)
		if w.Code != tc.status {
			result, _ := io.ReadAll(w.Result().Body)
			t.Errorf("got %d %s, want %d", w.Code, result, tc.status)
		}
	}
}
