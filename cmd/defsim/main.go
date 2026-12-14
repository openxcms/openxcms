// Command defsim runs case type definition scenarios with no database:
//
//	go run ./cmd/defsim definitions/examples/*.scenario.yaml
//	go run ./cmd/defsim -check definitions/examples/conservatorship-estate.v3.yaml
//	go run ./cmd/defsim -check definitions/examples/*.v[0-9]*.yaml  (also check 6: no overlapping versions)
//	go run ./cmd/defsim -json definitions/examples/conservatorship-estate.v3.yaml
//
// With no arguments it runs every *.scenario.yaml under definitions/. It
// exits non-zero if a definition is invalid or an expectation fails.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"openxcms/internal/defsim"
	"openxcms/internal/engine"
)

func main() {
	check := flag.Bool("check", false, "only validate the definition files given")
	quiet := flag.Bool("q", false, "print only failures")
	asJSON := flag.Bool("json", false, "print the one definition file given as JSON, for caseType.publish")
	flag.Parse()
	files := flag.Args()
	if *asJSON {
		if len(files) != 1 {
			fmt.Fprintln(os.Stderr, "-json takes one definition file")
			os.Exit(2)
		}
		v, err := engine.LoadVersion(files[0], defsim.UseCases())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		b, _ := json.Marshal(v.Def)
		fmt.Println(string(b))
		return
	}
	if *check {
		ok := true
		var versions []*engine.Version
		for _, f := range files {
			v, err := engine.LoadVersion(f, defsim.UseCases())
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				ok = false
				continue
			}
			versions = append(versions, v)
			fmt.Printf("%s: %s valid, digest %s\n", f, v.Def.ID(), v.Digest)
		}
		// Check 6, before publishing: the files are one court's versions,
		// and no two of one case type may be effective on the same day.
		if err := engine.CheckOverlaps(versions); err != nil {
			fmt.Fprintln(os.Stderr, err)
			ok = false
		}
		if !ok {
			os.Exit(1)
		}
		return
	}
	if len(files) == 0 {
		var err error
		if files, err = defsim.Find("definitions"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	failed := 0
	for _, f := range files {
		out := &strings.Builder{}
		res, err := defsim.RunFile(f, out)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed++
			continue
		}
		if !res.OK() {
			failed++
		}
		if !*quiet || !res.OK() {
			fmt.Print(out.String())
		}
	}
	if failed > 0 {
		fmt.Fprintf(os.Stderr, "%d of %d scenarios failed\n", failed, len(files))
		os.Exit(1)
	}
}
