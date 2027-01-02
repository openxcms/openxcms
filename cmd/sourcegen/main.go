// Command sourcegen writes one page for each source of the requirements,
// with the requirements that cite it, into docs/requirements/sources/
// (internal/sources). Run it after changing a requirement or
// docs/requirements/sources.yaml.
//
//	sourcegen
//	sourcegen -check   # say which pages are out of date, and write nothing
package main

import (
	"flag"
	"fmt"
	"os"

	"openxcms/internal/sources"
)

func main() {
	root := flag.String("root", ".", "the repository")
	check := flag.Bool("check", false, "check the pages and write nothing")
	flag.Parse()
	if *check {
		if err := sources.Check(*root); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("the source pages are up to date")
		return
	}
	n, err := sources.Write(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d pages to %s\n", n, sources.Dir)
}
