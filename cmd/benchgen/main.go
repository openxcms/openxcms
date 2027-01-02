// Command benchgen writes the judges' bench page (ADR 0065, internal/bench),
// a static page of the workspace that reads the court's API beside it.
//
//	benchgen -out web/dist/clerk/bench -home-href /
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"openxcms/internal/bench"
	"openxcms/internal/binder"
	"openxcms/internal/office"
	"openxcms/internal/webclient"
)

func main() {
	out := flag.String("out", "", "output directory, beside the workspace's other pages")
	home := flag.String("home-href", "/", "link the page's OPEN x CMS mark to this address")
	flag.Parse()
	if err := run(*out, *home); err != nil {
		fmt.Fprintln(os.Stderr, "benchgen:", err)
		os.Exit(1)
	}
}

func run(out, home string) error {
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	files, err := bench.Page(home)
	if err != nil {
		return err
	}
	files["styles.css"] = binder.Styles()
	files["office.css"] = office.Styles()
	files["session.css"] = webclient.SessionStyles
	files["commands.js"] = webclient.WithCommands(nil)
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
