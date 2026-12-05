// Command uigen generates the SVG-in-HTML front end from a UI specification.
//
//	uigen -spec ui/specs/clerk.ui.yaml -out web/dist/clerk
//	uigen -spec ui/specs/clerk.ui.yaml -out web/dist/clerk -preview ui/preview/clerk.preview.json
//	uigen -spec ui/specs/clerk.ui.yaml -out web/dist/clerk-es -catalog ui/i18n/es.json
//	uigen -spec ui/specs/clerk.ui.yaml -out web/dist/clerk -home-href / -assets ui/assets
//	OPENXCMS_ENV=DEV uigen …   (or -dev) adds development-only features such as the user switcher
//	uigen -spec ui/specs/clerk.ui.yaml -check
//	uigen -spec ui/specs/clerk.ui.yaml -extract > ui/i18n/template.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"openxcms/internal/uigen"
)

func main() {
	specPath := flag.String("spec", "", "UI specification (*.ui.yaml)")
	out := flag.String("out", "", "output directory")
	preview := flag.String("preview", "", "preview data (JSON keyed by API path); commands are simulated")
	catalog := flag.String("catalog", "", "translation catalog (JSON keyed by English text)")
	homeHref := flag.String("home-href", "", "link the logo and product name to this address (overrides app.homeHref)")
	apiBase := flag.String("api-base", "", "prefix for API paths when the API is not at the site root, such as /workspace")
	assets := flag.String("assets", "ui/assets", "directory copied into the output as assets/ (the logo and avatars); empty copies none")
	dev := flag.Bool("dev", os.Getenv("OPENXCMS_ENV") == "DEV", "generate development-only features such as the user switcher (default: OPENXCMS_ENV=DEV)")
	roles := flag.String("roles", "", "role configuration (*.roles.json): what each user's role sees")
	check := flag.Bool("check", false, "validate the spec (and -roles) and exit")
	extract := flag.Bool("extract", false, "print a catalog template of every translatable string and exit")
	flag.Parse()
	if err := run(*specPath, *out, *preview, *catalog, *homeHref, *apiBase, *assets, *roles, *dev, *check, *extract); err != nil {
		fmt.Fprintln(os.Stderr, "uigen:", err)
		os.Exit(1)
	}
}

func run(specPath, out, preview, catalog, homeHref, apiBase, assets, rolesPath string, dev, check, extract bool) error {
	if specPath == "" {
		return fmt.Errorf("-spec is required")
	}
	s, err := uigen.Load(specPath)
	if err != nil {
		return err
	}
	if err := uigen.Validate(s); err != nil {
		return fmt.Errorf("%s is invalid:\n%w", specPath, err)
	}
	var roles *uigen.Roles
	if rolesPath != "" {
		if roles, err = uigen.LoadRoles(rolesPath); err != nil {
			return fmt.Errorf("%s: %w", rolesPath, err)
		}
		if err := uigen.ValidateRoles(s, roles); err != nil {
			return fmt.Errorf("%s is invalid:\n%w", rolesPath, err)
		}
	}
	if check {
		if roles != nil {
			fmt.Printf("%s is valid\n", rolesPath)
		}
		fmt.Printf("%s is valid\n", specPath)
		return nil
	}
	if extract {
		tmpl := map[string]string{}
		for _, t := range s.ExtractTexts() {
			tmpl[t] = ""
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(tmpl)
	}
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	opt := uigen.Options{HomeHref: homeHref, Dev: dev, APIBase: apiBase, Roles: roles}
	if assets != "" {
		files, err := readAssets(assets)
		if err != nil {
			return err
		}
		opt.Assets = files
	}
	if preview != "" {
		data, err := os.ReadFile(preview)
		if err != nil {
			return err
		}
		if !json.Valid(data) {
			return fmt.Errorf("%s is not valid JSON", preview)
		}
		opt.Preview = data
	}
	if catalog != "" {
		data, err := os.ReadFile(catalog)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &opt.Catalog); err != nil {
			return fmt.Errorf("%s: %w", catalog, err)
		}
	}
	files, err := uigen.Generate(s, opt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for name, data := range files {
		path := filepath.Join(out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	mode := "production"
	if dev {
		mode = "development"
	}
	fmt.Printf("wrote %d files to %s (%s build)\n", len(files), out, mode)
	return nil
}

// readAssets reads every regular file under dir, keyed by "assets/<relative path>".
func readAssets(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files["assets/"+filepath.ToSlash(rel)] = data
		return nil
	})
	return files, err
}
