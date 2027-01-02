package e2e

import (
	"fmt"
	"testing"
	"time"
)

// A judge goes from the open case to the same case on the bench (ADR 0065).
// The bench itself is tested in tests/integration, over the real API.
func TestCaseOpensOnTheBench(t *testing.T) {
	base := site(t, true)
	judge := browser(t, base, celiaID, `window.opened = []; window.open = (url, target, features) => { window.opened.push([url, target, features].join(' ')); return null; };`)
	c := data.Cases[0]
	for _, x := range data.Cases {
		if !x.Confidential {
			c = x
			break
		}
	}
	openCase(t, judge, c)
	run(t, judge, clickCommand(`#menu-case [data-command="bench.case"]`))
	eventually(t, judge, "the case on the bench", fmt.Sprintf(`window.opened.at(-1) === %q`, "bench/#case="+c.ID+" _blank noopener"), 5*time.Second)
	run(t, judge, clickCommand(`#menu-view [data-command="bench.open"]`))
	eventually(t, judge, "the bench", `window.opened.at(-1) === 'bench/ _blank noopener'`, 5*time.Second)
}
