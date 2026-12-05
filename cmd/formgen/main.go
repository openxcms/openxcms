// Command formgen generates the court forms filing page from form and packet
// definitions (internal/forms, docs/forms.md): every packet, each form as SVG
// pages fillable in the browser, submitted together as one filing.
//
//	formgen -forms definitions/forms -out web/dist/clerk/forms -api-base /workspace
//	formgen -forms definitions/forms -orders -out web/dist/clerk/orders -clerk-href ../ -api-base /workspace
//	formgen -forms definitions/forms -check
//	formgen -forms definitions/forms -extract > ui/i18n/forms-template.json
//	formgen -forms definitions/forms -document GC-PETITION > petition.svg   # blank rendition
//	formgen -forms definitions/forms -document GC-ORDER -values order.json > order.svg
//
// With -values, the document is generated filled: the JSON object's keys are
// field ids (such as "appointee_name") or shared keys (such as
// "respondent.name" or "court.today"), and its values are strings, or lists
// of option values for checks fields.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"openxcms/internal/forms"
)

func main() {
	dir := flag.String("forms", "definitions/forms", "directory of *.form.yaml and *.packet.yaml files")
	out := flag.String("out", "", "output directory")
	apiBase := flag.String("api-base", "", "prefix for API paths when the API is not at the site root, such as /workspace")
	homeHref := flag.String("home-href", "", "link the logo and product name to this address")
	clerkHref := flag.String("clerk-href", "../", "link to the clerk workspace (empty for none)")
	logo := flag.String("logo", forms.BuiltinLogo, "use the built-in mark, a custom logo image URL, or an empty value for none")
	catalog := flag.String("catalog", "", "translation catalog (JSON keyed by English text)")
	lang := flag.String("lang", "en", "language of the page (with -catalog, the catalog's language)")
	check := flag.Bool("check", false, "validate the definitions and exit")
	extract := flag.Bool("extract", false, "print a catalog template of every translatable string and exit")
	document := flag.String("document", "", "print this form code as an SVG document and exit (blank, or filled with -values)")
	values := flag.String("values", "", "with -document: JSON file of values by field id or shared key")
	show := flag.String("show", "", "print this completed .form document as SVG, with its transaction ID, and exit")
	orders := flag.Bool("orders", false, "generate the judicial officers' order page (order packets, signed for a case) instead of the filing page")
	flag.Parse()
	if *show != "" {
		if err := showForm(*dir, *show); err != nil {
			fmt.Fprintln(os.Stderr, "formgen:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*dir, *out, *apiBase, *homeHref, *clerkHref, *logo, *catalog, *lang, *document, *values, *check, *extract, *orders); err != nil {
		fmt.Fprintln(os.Stderr, "formgen:", err)
		os.Exit(1)
	}
}

func run(dir, out, apiBase, homeHref, clerkHref, logo, catalog, lang, document, values string, check, extract, orders bool) error {
	lib, err := forms.Load(dir)
	if err != nil {
		return err
	}
	switch {
	case check:
		fmt.Printf("%s: %d forms, %d packets, valid\n", dir, len(lib.Forms), len(lib.Packets))
		return nil
	case extract:
		tmpl := map[string]string{}
		for _, s := range lib.ExtractTexts() {
			tmpl[s] = ""
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(tmpl)
	case document != "":
		f, ok := lib.Forms[document]
		if !ok {
			return fmt.Errorf("no form %q", document)
		}
		if values == "" {
			svg, _ := forms.RenderDocument(f, nil, nil)
			_, err := os.Stdout.WriteString(svg)
			return err
		}
		data, err := os.ReadFile(values)
		if err != nil {
			return err
		}
		var all map[string]forms.Value
		if err := json.Unmarshal(data, &all); err != nil {
			return fmt.Errorf("%s: %w", values, err)
		}
		byField, byShared := map[string]forms.Value{}, map[string]forms.Value{}
		for k, v := range all {
			if strings.Contains(k, ".") {
				byShared[k] = v
			} else {
				byField[k] = v
			}
		}
		doc, err := lib.Issue(document, byField, byShared, nil)
		if err != nil {
			return err
		}
		_, err = os.Stdout.WriteString(doc.SVG)
		return err
	}
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	var msgs, pageMsgs map[string]string
	if catalog != "" {
		data, err := os.ReadFile(catalog)
		if err != nil {
			return err
		}
		var cat map[string]string
		if err := json.Unmarshal(data, &cat); err != nil {
			return fmt.Errorf("%s: %w", catalog, err)
		}
		msgs, pageMsgs = lib.Localize(cat)
	}
	files, err := forms.GeneratePage(lib, forms.PageOptions{APIBase: apiBase, HomeHref: homeHref, ClerkHref: clerkHref, Logo: logo, Lang: lang, Orders: orders}, msgs, pageMsgs)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("wrote %d files to %s\n", len(files), out)
	return nil
}

// showForm draws a completed .form document with the definition of its
// form at its edition (ADR 0020).
func showForm(dir, file string) error {
	lib, err := forms.Load(dir)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	doc, err := forms.ReadCompleted(data)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	svg, _, err := doc.Render(lib, nil)
	if err != nil {
		return err
	}
	_, err = os.Stdout.WriteString(svg)
	return err
}
