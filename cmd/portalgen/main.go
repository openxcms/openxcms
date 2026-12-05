// Command portalgen generates the public portal from a portal spec
// (ui/portal/portal.yaml, internal/portal): a search page with suggestions
// on every keypress, results and record pages, and an advanced search, all
// reading the public API (schemas/public.openapi.yaml).
//
//	portalgen -out web/dist/clerk/portal -api-base /workspace -home-href /
//	portalgen -check
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"openxcms/internal/portal"
)

func main() {
	specPath := flag.String("spec", "ui/portal/portal.yaml", "portal spec")
	out := flag.String("out", "", "output directory")
	apiBase := flag.String("api-base", "", "prefix for API paths when the API is not at the site root, such as /workspace")
	home := flag.String("home-href", "", "link the footer's OPEN x CMS mark to this address")
	catalog := flag.String("catalog", "", "translation catalog (JSON keyed by English text)")
	lang := flag.String("lang", "en", "language of the pages")
	check := flag.Bool("check", false, "validate the spec and exit")
	flag.Parse()
	if err := run(*specPath, *out, *apiBase, *home, *catalog, *lang, *check); err != nil {
		fmt.Fprintln(os.Stderr, "portalgen:", err)
		os.Exit(1)
	}
}

func run(specPath, out, apiBase, home, catalog, lang string, check bool) error {
	spec, err := portal.Load(specPath)
	if err != nil {
		return err
	}
	opt := portal.Options{APIBase: apiBase, HomeHref: home, Lang: lang}
	if catalog != "" {
		b, err := os.ReadFile(catalog)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &opt.Catalog); err != nil {
			return fmt.Errorf("%s: %w", catalog, err)
		}
	}
	files, err := portal.Generate(spec, opt)
	if err != nil {
		return err
	}
	if check {
		fmt.Printf("%s: %d search types, valid\n", specPath, len(spec.SearchTypes))
		return nil
	}
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	for name, b := range files {
		p := filepath.Join(out, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("wrote %d files to %s\n", len(files), out)
	return nil
}
