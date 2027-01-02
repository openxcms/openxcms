package demo

import (
	"strings"
	"testing"
)

func TestTileText(t *testing.T) {
	for _, tc := range []struct {
		name string
		got  string
		want []string
		not  []string
	}{
		{"markup in a title is text", card("", "", "<b>&", "d", "/", false, ""), []string{"&lt;b&gt;&amp;"}, []string{"<b>", "data-id", "tile-icon"}},
		{"a quote cannot leave an attribute", card(`a" onclick="x`, "", "t", "d", `/"><script>`, false, ""), []string{`data-id="a&#34; onclick=&#34;x"`, `href="/&#34;&gt;&lt;script&gt;"`}, []string{"<script>"}},
		{"a planned tile opens nothing", card("p", "<svg/>", "t", "d", "/x", true, "Soon & later"), []string{"Soon &amp; later", `<span class="tile-icon" aria-hidden="true"><svg/></span>`}, []string{"href", "<a "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, w := range tc.want {
				if !strings.Contains(tc.got, w) {
					t.Errorf("no %q in %s", w, tc.got)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(tc.got, n) {
					t.Errorf("%q in %s", n, tc.got)
				}
			}
			for _, tag := range []string{"li", "span", "a", "div"} {
				if o, c := strings.Count(tc.got, "<"+tag+">")+strings.Count(tc.got, "<"+tag+" "), strings.Count(tc.got, "</"+tag+">"); o != c {
					t.Errorf("%d <%s> and %d </%s>", o, tag, c, tag)
				}
			}
		})
	}
}
