package uigen

// DarkTokens is the dark theme and LightTokens the light one. The spec's
// theme is the one a user sees first; each user may switch (View menu),
// and the browser remembers the choice. A spec may override any token of
// its own theme with `tokens:`. Text tokens meet WCAG 2.1 AA contrast
// (4.5:1) on every background token of their theme; TestTokenContrast
// enforces this for both.
var DarkTokens = map[string]string{
	"chrome":      "#151517", // menu bar, rail, status bar
	"commandBar":  "#1d1d20", // command bar under the menu bar
	"navBg":       "#1f1f22", // folder (nav) pane
	"listBg":      "#1b1b1e", // list pane
	"readingBg":   "#19191b", // reading (detail) pane
	"card":        "#232327", // detail sections, menus, dialogs
	"border":      "#34343a",
	"hover":       "#2a2a30",
	"selected":    "#26364b", // selected row or folder
	"input":       "#26262b",
	"text":        "#ececf1",
	"textMuted":   "#a9a9b4",
	"accent":      "#6aa8ff",
	"accentText":  "#0d1b2e", // text on an accent fill
	"focus":       "#9ec5ff",
	"success":     "#5fd08a",
	"warning":     "#f2b45c",
	"warningText": "#1c1606", // text on a warning fill, such as an annotation
	"danger":      "#ff7f8a",
	"dangerText":  "#1a0d0f", // text on a danger fill, such as an unread count
}

// LightTokens is the light theme, with the same tokens as DarkTokens.
var LightTokens = map[string]string{
	"chrome":      "#ececf0",
	"commandBar":  "#f4f4f7",
	"navBg":       "#f2f2f5",
	"listBg":      "#f8f8fa",
	"readingBg":   "#ffffff",
	"card":        "#ffffff",
	"border":      "#c4c4cc",
	"hover":       "#e6e6ec",
	"selected":    "#dbe7f7",
	"input":       "#ffffff",
	"text":        "#18181c",
	"textMuted":   "#55555f",
	"accent":      "#1d5bb8",
	"accentText":  "#ffffff",
	"focus":       "#1d5bb8",
	"success":     "#1b6e3c",
	"warning":     "#7a4f00",
	"warningText": "#ffffff",
	"danger":      "#b0241c",
	"dangerText":  "#ffffff",
}

// Themes are the themes by name.
var Themes = map[string]map[string]string{"dark": DarkTokens, "light": LightTokens}

// BackgroundTokens are the tokens text is drawn on.
var BackgroundTokens = []string{"chrome", "commandBar", "navBg", "listBg", "readingBg", "card", "hover", "selected", "input"}

// TextTokens are the tokens used for text and must stay readable on every background.
var TextTokens = []string{"text", "textMuted", "accent", "success", "warning", "danger"}

// OnFillTokens pairs each fill with the text drawn on it.
var OnFillTokens = map[string]string{"accentText": "accent", "warningText": "warning", "dangerText": "danger"}

// TokensResolved returns a theme with the spec's overrides applied, which
// change only the spec's own theme.
func (s *Spec) TokensResolved(theme string) map[string]string {
	base := Themes[theme]
	if base == nil {
		base = DarkTokens
	}
	out := make(map[string]string, len(base))
	for k, v := range base {
		out[k] = v
	}
	if theme == s.Theme {
		for k, v := range s.Tokens {
			out[k] = v
		}
	}
	return out
}
