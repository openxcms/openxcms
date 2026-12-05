package devserver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/devdata"
)

// publicGet reads a public API path with no session and checks the body
// against the contract's schema when the answer is 200.
func publicGet(t *testing.T, h *harness, path, def string, out any) int {
	t.Helper()
	res, err := http.Get(h.srv.URL + "/workspace/api/v1/public/" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode == 200 && def != "" {
		schema, err := jsonschema.Compile("../../schemas/public.v1.schema.json#/$defs/" + def)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(body, &v); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(v); err != nil {
			t.Fatalf("%s does not match %s: %v", path, def, err)
		}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return res.StatusCode
}

func TestPublicRecordsAndContract(t *testing.T) {
	h := newHarness(t)
	var res struct {
		Total   int                 `json:"total"`
		Results []devdata.PublicHit `json:"results"`
	}
	if code := publicGet(t, h, "search?limit=suggest&q=a", "searchResults", &res); code != 200 || len(res.Results) != publicSuggestLimit || res.Total <= publicSuggestLimit {
		t.Fatalf("suggestions: %d, %d of %d", code, len(res.Results), res.Total)
	}
	kinds := map[string]string{}
	for _, q := range []string{"a", "hearing", "po-20"} {
		publicGet(t, h, "search?q="+q, "searchResults", &res)
		for _, hit := range res.Results {
			kinds[hit.Kind] = hit.ID
		}
	}
	for kind, def := range map[string]string{"case": "cases/%s", "party": "parties/%s", "hearing": "hearings/%s", "po": "protective-orders/%s"} {
		id, ok := kinds[kind]
		if !ok {
			t.Fatalf("no %s found by search", kind)
		}
		schema := map[string]string{"case": "case", "party": "party", "hearing": "hearing", "po": "protectiveOrder"}[kind]
		if code := publicGet(t, h, strings.Replace(def, "%s", url.PathEscape(id), 1), schema, nil); code != 200 {
			t.Fatalf("%s %s: %d", kind, id, code)
		}
	}
	var counties []string
	if publicGet(t, h, "counties", "counties", &counties); len(counties) != len(devdata.Counties) {
		t.Fatalf("counties %v", counties)
	}
}

// Restricted records answer 404 like missing ones, and search never finds them.
func TestPublicHidesRestrictedRecords(t *testing.T) {
	h := newHarness(t)
	checked := map[string]bool{}
	for _, c := range testData.Cases {
		public := !c.Confidential && c.Practice != "family" && c.Practice != "guardianship_conservatorship"
		key := c.Practice + "/" + map[bool]string{true: "public", false: "restricted"}[public]
		if checked[key] {
			continue
		}
		checked[key] = true
		want := map[bool]int{true: 200, false: 404}[public]
		if code := publicGet(t, h, "cases/"+c.ID, "", nil); code != want {
			t.Errorf("%s case %s: %d, want %d", key, c.Number, code, want)
		}
		if hs := testData.HearingsOf(c.ID); len(hs) > 0 {
			if code := publicGet(t, h, "hearings/"+testData.Hearings[hs[0]].ID, "", nil); code != want {
				t.Errorf("%s hearing: %d, want %d", key, code, want)
			}
		}
		if !public {
			var res struct {
				Results []devdata.PublicHit `json:"results"`
			}
			publicGet(t, h, "search?q="+url.QueryEscape(c.Number), "searchResults", &res)
			for _, hit := range res.Results {
				if hit.CaseNumber == c.Number || hit.ID == c.ID {
					t.Errorf("search found restricted case %s: %+v", c.Number, hit)
				}
			}
			publicGet(t, h, "search/advanced?type=case&q="+url.QueryEscape(c.Number), "searchResults", &res)
			if len(res.Results) != 0 {
				t.Errorf("advanced search found restricted case %s", c.Number)
			}
		}
	}
	if len(checked) < 5 { // three public practice areas; family and confidential guardianship restricted
		t.Fatalf("checked only %v", checked)
	}
	if code := publicGet(t, h, "cases/no-such-case", "", nil); code != 404 {
		t.Fatalf("missing case: %d", code)
	}
	if code := publicGet(t, h, "anything-else", "", nil); code != 404 {
		t.Fatalf("unknown public path: %d", code)
	}
}

func TestPublicAdvancedSearchValidation(t *testing.T) {
	h := newHarness(t)
	for q, want := range map[string]int{
		"type=case&county=Harrow":                               200,
		"type=po&filedFrom=2025-01-01&filedTo=2025-12-31":       200,
		"type=party&q=garcia":                                   200,
		"type=case":                                             400, // no criteria
		"type=bailiff&q=a":                                      400,
		"type=case&county=Atlantis":                             400,
		"type=case&filedFrom=01/02/2025":                        400,
		"type=hearing&q=motion&county=Alder&filedTo=2026-12-31": 200,
	} {
		var res struct {
			Total   int                 `json:"total"`
			Results []devdata.PublicHit `json:"results"`
		}
		code := publicGet(t, h, "search/advanced?"+q, "searchResults", &res)
		if code != want {
			t.Errorf("%s: %d, want %d", q, code, want)
		}
		if code == 200 && (res.Total == 0 || len(res.Results) > publicAdvancedLimit) {
			t.Errorf("%s: %d results of %d", q, len(res.Results), res.Total)
		}
	}
}

// The public API ignores the session: a signed-in clerk sees the same.
func TestPublicIgnoresSession(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	var c devdata.Case
	for _, x := range testData.Cases {
		if x.Confidential {
			c = x
			break
		}
	}
	if code := rosa.do("GET", "/public/cases/"+c.ID, nil, nil); code != 404 {
		t.Fatalf("clerk read a confidential case on the public API: %d", code)
	}
}
