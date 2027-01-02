package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
)

// Firefox gives a worker less stack than Chrome, so a query that runs in
// Chrome can fail there with "too much recursion". Every report's query must
// run in both. Set OPENXCMS_FIREFOX to a Firefox binary for this test.
func TestReportQueriesInFirefox(t *testing.T) {
	firefox := os.Getenv("OPENXCMS_FIREFOX")
	if firefox == "" {
		t.Skip("set OPENXCMS_FIREFOX to a Firefox binary")
	}
	queries, err := dataarea.ReportQueries()
	if err != nil {
		t.Fatal(err)
	}
	inner := http.NewServeMux()
	dataarea.MountPage(inner)
	inner.HandleFunc("GET /data/firefox-test.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<script src="firefox-test.js"></script>`)
	})
	inner.HandleFunc("GET /data/firefox-test.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		q, _ := json.Marshal(queries)
		_, _ = io.WriteString(w, "const queries = "+string(q)+";\n"+firefoxTest)
	})
	got := make(chan string, 1)
	inner.HandleFunc("POST /data/firefox-test", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
	})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { configarea.ServeProtected(w, r, inner) }))
	defer hs.Close()
	home := t.TempDir()
	cmd := exec.Command(firefox, "--headless", "--no-remote", "--profile", home, hs.URL+"/data/firefox-test.html")
	cmd.Env = append(os.Environ(), "HOME="+home)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	select {
	case b := <-got:
		var results map[string]string
		if err := json.Unmarshal([]byte(b), &results); err != nil {
			t.Fatal(err)
		}
		if len(results) != len(queries) {
			t.Errorf("%d of %d queries ran", len(results), len(queries))
		}
		for id, problem := range results {
			if problem != "" {
				t.Errorf("%s: %s", id, strings.TrimSpace(problem))
			}
		}
	case <-time.After(90 * time.Second):
		t.Fatal("Firefox did not finish")
	}
}

// firefoxTest makes the tables the queries name, with a few rows, and runs
// each query in the editor's own worker.
const firefoxTest = `
const all = Object.values(queries).join("\n"), tables = [];
const names = name => [...all.matchAll(new RegExp("\\b"+name+"\\.(\\w+)","g"))].map(m => m[1]);
for (const name of new Set([...all.matchAll(/(?:FROM|JOIN) (\w+)/g)].map(m => m[1]))) {
  const fields = [...new Set([...names(name),...[...all.matchAll(new RegExp(name+" AS (\\w+)","g"))].flatMap(m => names(m[1]))])];
  const value = (key,i) => /_id$/.test(key) ? "id"+i : /_(at|on)$/.test(key) ? "2027-01-02T00:00:00Z" : key === "definition" ? '{"states":[]}' : "x";
  if (fields.length && name !== "json_each") tables.push({name,fields,rows:Array.from({length:50},(_,i) => Object.fromEntries(fields.map(k => [k,value(k,i)])))});
}
(async () => {
  const results = {};
  for (const [id,sql] of Object.entries(queries)) results[id] = await new Promise(done => {
    const worker = new Worker("query-worker.js");
    worker.onmessage = e => done(e.data.names ? "" : e.data.error || "failed");
    worker.onerror = e => done(e.message || "the worker did not start");
    worker.postMessage({tables,sql,asOf:"2027-03-16T17:00:00Z",zone:"America/Los_Angeles"});
  });
  fetch("firefox-test",{method:"POST",body:JSON.stringify(results)});
})();`
