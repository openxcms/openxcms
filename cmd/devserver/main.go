// Command devserver runs the development stand-in for the OPEN x CMS API:
// generated cases and parties with instant search, development users,
// messaging with instant updates over a WebSocket, and preview data for
// everything else. It refuses to start unless OPENXCMS_ENV=DEV.
//
//	OPENXCMS_ENV=DEV devserver -preview ui/preview/clerk.preview.json -base /workspace -addr 127.0.0.1:9095
//	OPENXCMS_ENV=DEV devserver -preview ui/preview/clerk.preview.json -web web/dist/clerk   # serve the UI too
//
// Filings from the court forms page (cmd/formgen) are checked against the
// definitions in -forms and join the intake queue.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"openxcms/internal/devdata"
	"openxcms/internal/devserver"
	"openxcms/internal/forms"
	"openxcms/internal/testenv"
	"openxcms/internal/uigen"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9095", "listen address (keep it on localhost; put a proxy in front)")
	base := flag.String("base", "", "path prefix, such as /workspace")
	preview := flag.String("preview", "ui/preview/clerk.preview.json", "preview data (JSON keyed by API path)")
	web := flag.String("web", "", "also serve this generated UI directory at the base path")
	cases := flag.Int("cases", 5000, "number of cases to generate")
	seed := flag.Uint64("seed", 7, "seed for generated data")
	specPath := flag.String("spec", "ui/specs/clerk.ui.yaml", "UI spec the roles apply to")
	rolesPath := flag.String("roles", "ui/roles/clerk.roles.json", "role configuration: each user's role limits their commands and reads (empty for none)")
	formsDir := flag.String("forms", "definitions/forms", "court form and packet definitions accepted as filings (empty for none)")
	flag.Parse()

	if !testenv.Enabled() {
		fmt.Fprintf(os.Stderr, "devserver: refusing to start: %s=%q; it runs only when %s=DEV\n", testenv.Var, os.Getenv(testenv.Var), testenv.Var)
		os.Exit(2)
	}
	raw, err := os.ReadFile(*preview)
	if err != nil {
		log.Fatal(err)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw, &data); err != nil {
		log.Fatalf("%s: %v", *preview, err)
	}
	var lib *forms.Library
	if *formsDir != "" {
		if lib, err = forms.Load(*formsDir); err != nil {
			log.Fatal(err)
		}
	}
	var spec *uigen.Spec
	var roles *uigen.Roles
	if *rolesPath != "" {
		if spec, err = uigen.Load(*specPath); err != nil {
			log.Fatal(err)
		}
		if roles, err = uigen.LoadRoles(*rolesPath); err != nil {
			log.Fatal(err)
		}
	}
	start := time.Now()
	gen := devdata.Generate(*seed, *cases)
	// The fixture's world is mid-March 2027: new activity is stamped just after
	// the generated data, so it sorts as the latest.
	started := time.Now()
	clock := func() time.Time { return devdata.FixtureNow.Add(time.Since(started)) }
	srv, err := devserver.New(devserver.Config{Base: *base, Preview: data, Web: *web, Data: gen, Now: clock, Forms: lib, FormFinder: devserver.NewFormFinder(lib, os.Getenv("DEEPSEEK_KEY")), Spec: spec, Roles: roles})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("generated %d cases and %d parties in %v", len(gen.Cases), len(gen.Parties), time.Since(start).Round(time.Millisecond))
	log.Printf("listening on http://%s%s/", *addr, *base)
	hs := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(hs.ListenAndServe())
}
