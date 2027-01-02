package bench

import (
	"bytes"
	"embed"
	"html"
	"io/fs"
	"path"
)

//go:embed web
var web embed.FS

// Page is the bench's own files, by name. homeHref is where its mark leads.
func Page(homeHref string) (map[string][]byte, error) {
	out := map[string][]byte{}
	list, err := fs.ReadDir(web, "web")
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		b, err := web.ReadFile(path.Join("web", f.Name()))
		if err != nil {
			return nil, err
		}
		if f.Name() == "index.html" {
			b = bytes.ReplaceAll(b, []byte("{{HOME}}"), []byte(html.EscapeString(homeHref)))
		}
		out[f.Name()] = b
	}
	return out, nil
}
