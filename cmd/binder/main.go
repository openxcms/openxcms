// Command binder builds the OPEN x CMS documentation binder: a static,
// read-only site of tiles, in groups, over the project's documents listed in
// docs/binder.json (docs/binder.md). Any web server can serve it; there is
// no service and no sign-in.
//
//	binder -root . -catalog docs/binder.json -out ../websites/openxcms/docs
//	binder -check    # validate the catalog and exit
package main

import (
	"flag"
	"fmt"
	"os"

	"openxcms/internal/binder"
)

func main() {
	root := flag.String("root", ".", "the repository; tile filenames are relative to it")
	catalog := flag.String("catalog", "docs/binder.json", "the binder's catalog")
	out := flag.String("out", "", "directory to write the site into, such as ../websites/openxcms/docs")
	check := flag.Bool("check", false, "validate the catalog and exit")
	flag.Parse()

	site, err := binder.Load(*root, *catalog)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *check {
		fmt.Printf("%s is valid\n", *catalog)
		return
	}
	if *out == "" {
		fmt.Fprintln(os.Stderr, "binder: -out is required")
		os.Exit(2)
	}
	if err := site.Build(*out); err != nil {
		fmt.Fprintln(os.Stderr, "binder:", err)
		os.Exit(1)
	}
	fmt.Printf("wrote the binder (%d documents) to %s\n", len(site.Documents()), *out)
}
