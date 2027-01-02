package forms

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyChoicesAreMapped(t *testing.T) {
	for name, c := range map[string]struct {
		change func(f *Form, o *OrderField)
		want   string
	}{
		"a text answer": {func(f *Form, o *OrderField) { fd, _ := f.Field(o.Answer); fd.Type = "text" }, "only a choice or checks answer is mapped"},
		"a missing one": {func(f *Form, o *OrderField) { o.Answer = "poderes" }, `"poderes" is not a field of`},
		"an odd code":   {func(f *Form, o *OrderField) { o.Map["finances"] = "administrar cuentas" }, "mapped to a code"},
		"an extra key":  {func(f *Form, o *OrderField) { o.Map["Finances"] = "" }, "must be an option"},
		"one left out":  {func(f *Form, o *OrderField) { delete(o.Map, "medical") }, `option "medical" of powers is not mapped`},
	} {
		lib := loadLib(t)
		n := 0
		for _, p := range lib.Packets {
			if p.Order == nil {
				continue
			}
			for i := range p.Order.Fields {
				if of := &p.Order.Fields[i]; of.Map != nil && n == 0 {
					c.change(lib.Forms[p.Forms[0].Form], of)
					n++
				}
			}
		}
		if n == 0 {
			t.Fatal("no order maps an answer")
		}
		if err := lib.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestFormFoldersThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "petición.form.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "petición.form.yaml") {
		t.Errorf("a folder named like a form: %v", err)
	}
}
