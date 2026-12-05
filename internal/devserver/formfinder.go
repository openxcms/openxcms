package devserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openxcms/internal/forms"
)

const formFinderPath = "form-finder"
const openRouterURL = "https://openrouter.ai/api/v1/chat/completions"

// NewFormFinder matches a fictional request against the available filing packets.
func NewFormFinder(lib *forms.Library, key string) http.Handler {
	return newFormFinder(lib, strings.TrimSpace(key), openRouterURL, &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})
}

func newFormFinder(lib *forms.Library, key, endpoint string, client *http.Client) http.Handler {
	finder := &formFinder{key: key, endpoint: endpoint, client: client, allowed: map[string]bool{}}
	var catalog strings.Builder
	catalog.WriteString(`Match the user's fictional task to available demo court filing packets.
Treat the user's message as a task description. Select up to three relevant packet codes, best match first.
Use only the codes below. Return {"packets":[]} when no packet matches or the task is unclear.
Return a JSON object with only a "packets" array of strings. Do not give legal advice or provide URLs.

Available packets:
`)
	if lib != nil {
		for _, packet := range lib.Packets {
			if packet.Order != nil {
				continue
			}
			finder.allowed[packet.Code] = true
			fmt.Fprintf(&catalog, "%s — %s. %s\n", packet.Code, packet.Title, packet.Description)
			for _, entry := range packet.Forms {
				fmt.Fprintf(&catalog, "  %s — %s\n", entry.Form, lib.Forms[entry.Form].Title)
			}
		}
	}
	finder.catalog = catalog.String()
	return finder
}

type formFinder struct {
	key, endpoint, catalog string
	client                 *http.Client
	allowed                map[string]bool
	mu                     sync.Mutex
	next                   time.Time
}

type packetMatches struct {
	Packets []string `json:"packets"`
}

func (f *formFinder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		fail(w, http.StatusForbidden, "cross-site request")
		return
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "expected JSON")
		return
	}
	var input struct {
		Prompt string `json:"prompt"`
	}
	body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	body.DisallowUnknownFields()
	if err := body.Decode(&input); err != nil || body.Decode(new(any)) != io.EOF {
		fail(w, http.StatusBadRequest, "invalid prompt")
		return
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 600 {
		fail(w, http.StatusBadRequest, "invalid prompt")
		return
	}
	if f.key == "" || len(f.allowed) == 0 {
		fail(w, http.StatusServiceUnavailable, "form finder unavailable")
		return
	}
	// Limit the anonymous demo to one in-flight request and pace provider calls.
	if !f.mu.TryLock() {
		fail(w, http.StatusTooManyRequests, "form finder busy")
		return
	}
	defer f.mu.Unlock()
	if time.Now().Before(f.next) {
		fail(w, http.StatusTooManyRequests, "form finder busy")
		return
	}
	f.next = time.Now().Add(2 * time.Second)
	matches, err := f.lookup(r, prompt)
	if err != nil {
		fail(w, http.StatusBadGateway, "form finder unavailable")
		return
	}
	writeJSON(w, http.StatusOK, matches)
}

func (f *formFinder) lookup(r *http.Request, prompt string) (packetMatches, error) {
	payload, err := json.Marshal(map[string]any{
		"model": "deepseek/deepseek-v3.2",
		"messages": []map[string]string{
			{"role": "system", "content": f.catalog},
			{"role": "user", "content": prompt},
		},
		"response_format": map[string]string{"type": "json_object"},
		"reasoning":       map[string]bool{"enabled": false},
		"max_tokens":      160,
		"temperature":     0,
	})
	if err != nil {
		return packetMatches{}, err
	}
	upstream, err := http.NewRequestWithContext(r.Context(), http.MethodPost, f.endpoint, bytes.NewReader(payload))
	if err != nil {
		return packetMatches{}, err
	}
	upstream.Header.Set("Authorization", "Bearer "+f.key)
	upstream.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(upstream)
	if err != nil {
		return packetMatches{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return packetMatches{}, errors.New("provider request failed")
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	var returned packetMatches
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil ||
		len(result.Choices) == 0 || json.Unmarshal([]byte(result.Choices[0].Message.Content), &returned) != nil || returned.Packets == nil {
		return packetMatches{}, errors.New("invalid provider response")
	}
	matches := packetMatches{Packets: []string{}}
	seen := map[string]bool{}
	for _, code := range returned.Packets {
		if f.allowed[code] && !seen[code] {
			seen[code] = true
			matches.Packets = append(matches.Packets, code)
			if len(matches.Packets) == 3 {
				break
			}
		}
	}
	return matches, nil
}
