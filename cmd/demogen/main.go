// Command demogen generates the demo start page from a demo spec
// (ui/demo/demo.yaml, internal/demo): a tile for each development user that
// opens the clerk workspace signed in as that user, a Forms tile that opens a
// page of court form use cases, and planned tiles such as the public portal.
//
// The forms page also lists every form of the research collection, each
// drawn as its fictional completed example (-examples).
//
//	demogen -out web/dist/demo -workspace-href /workspace/ -forms-href /workspace/forms/
//	demogen -check
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"openxcms/internal/demo"
	"openxcms/internal/forms"
	"openxcms/internal/uigen"
)

func main() {
	specPath := flag.String("spec", "ui/demo/demo.yaml", "demo spec")
	preview := flag.String("preview", "ui/preview/clerk.preview.json", "preview data: its /api/v1/dev/users are the user tiles")
	rolesPath := flag.String("roles", "ui/roles/clerk.roles.json", "roles file: each user's role name and description")
	formsDir := flag.String("forms", "definitions/forms", "court form and packet definitions")
	examplesDir := flag.String("examples", "docs/research/legal-forms/examples", "fictional completed forms (<area>/<code>.form) for the forms page's library; empty for none")
	out := flag.String("out", "", "output directory")
	workspace := flag.String("workspace-href", "/workspace/", "the clerk workspace")
	formsHref := flag.String("forms-href", "/workspace/forms/", "the court forms filing page")
	home := flag.String("home-href", "", "link the logo and product name to this address")
	catalog := flag.String("catalog", "", "translation catalog (JSON keyed by English text)")
	lang := flag.String("lang", "en", "language of the pages")
	check := flag.Bool("check", false, "validate the spec and exit")
	flag.Parse()
	if err := run(*specPath, *preview, *rolesPath, *formsDir, *examplesDir, *out, *workspace, *formsHref, *home, *catalog, *lang, *check); err != nil {
		fmt.Fprintln(os.Stderr, "demogen:", err)
		os.Exit(1)
	}
}

func run(specPath, preview, rolesPath, formsDir, examplesDir, out, workspace, formsHref, home, catalog, lang string, check bool) error {
	spec, err := demo.Load(specPath)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(preview)
	if err != nil {
		return err
	}
	var data struct {
		Users []demo.User `json:"/api/v1/dev/users"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("%s: %w", preview, err)
	}
	roles, err := uigen.LoadRoles(rolesPath)
	if err != nil {
		return err
	}
	lib, err := forms.Load(formsDir)
	if err != nil {
		return err
	}
	opt := demo.Options{WorkspaceHref: workspace, FormsHref: formsHref, HomeHref: home, Lang: lang}
	if examplesDir != "" {
		if opt.Examples, err = demo.LoadExamples(examplesDir); err != nil {
			return err
		}
	}
	if catalog != "" {
		b, err := os.ReadFile(catalog)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &opt.Catalog); err != nil {
			return fmt.Errorf("%s: %w", catalog, err)
		}
	}
	files, err := demo.Generate(spec, data.Users, roles, lib, opt)
	if err != nil {
		return err
	}
	if check {
		fmt.Printf("%s: %d users, %d tiles, %d form use cases, %d example forms, valid\n", specPath, len(data.Users), len(spec.More), len(spec.Forms.UseCases), len(opt.Examples))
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
