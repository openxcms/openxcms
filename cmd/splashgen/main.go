// Command splashgen generates the openxcms.org home page from a splash spec
// (ui/splash/splash.yaml, internal/splash), with links to try the system,
// read the documentation, and download it.
//
//	splashgen -out ../websites/openxcms -try-href /try/ -docs-href /docs/
//	splashgen -download-href https://github.com/<org>/<repo>
//	splashgen -check
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"openxcms/internal/splash"
)

func main() {
	specPath := flag.String("spec", "ui/splash/splash.yaml", "splash spec")
	out := flag.String("out", "", "output directory")
	try := flag.String("try-href", "/try/", "the demo start page")
	docs := flag.String("docs-href", "/docs/", "the documentation binder")
	download := flag.String("download-href", "", "the source repository; overrides the spec's download.href")
	catalog := flag.String("catalog", "", "translation catalog (JSON keyed by English text)")
	lang := flag.String("lang", "en", "language of the page")
	check := flag.Bool("check", false, "validate the spec and exit")
	flag.Parse()
	if err := run(*specPath, *out, *try, *docs, *download, *catalog, *lang, *check); err != nil {
		fmt.Fprintln(os.Stderr, "splashgen:", err)
		os.Exit(1)
	}
}

func run(specPath, out, try, docs, download, catalog, lang string, check bool) error {
	spec, err := splash.Load(specPath)
	if err != nil {
		return err
	}
	opt := splash.Options{TryHref: try, DocsHref: docs, DownloadHref: download, Lang: lang}
	if catalog != "" {
		b, err := os.ReadFile(catalog)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &opt.Catalog); err != nil {
			return fmt.Errorf("%s: %w", catalog, err)
		}
	}
	files, err := splash.Generate(spec, opt)
	if err != nil {
		return err
	}
	if check {
		fmt.Printf("%s: valid\n", specPath)
		return nil
	}
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("wrote %d files to %s\n", len(files), out)
	return nil
}
