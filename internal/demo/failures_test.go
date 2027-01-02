package demo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpecsThatAreRefusedAndWhy(t *testing.T) {
	const top = "demoSpec: 1\ntitle: D\nheading: H\n"
	const formsPart = "forms: {title: F, heading: H}\n"
	for name, c := range map[string]struct{ body, want string }{
		"empty":               {"", "EOF"},
		"no title":            {"demoSpec: 1\nheading: H\n" + formsPart, "are required"},
		"no forms heading":    {top + "forms: {title: F}\n", "are required"},
		"id in capitals":      {top + "more: [{id: Portal, title: X, description: Y, href: x/}]\n" + formsPart, `id "Portal" must be unique`},
		"id with an accent":   {top + "more: [{id: búsqueda, title: X, description: Y, href: x/}]\n" + formsPart, `id "búsqueda" must be unique`},
		"id twice":            {top + "more: [{id: a, title: X, description: Y, href: x/}, {id: a, title: X, description: Y, href: y/}]\n" + formsPart, "more[1]"},
		"no description":      {top + "more: [{id: a, title: X, href: x/}]\n" + formsPart, "title and description are required"},
		"folder with a dot":   {top + "forms: {title: F, heading: H, library: {heading: L, areas: [{folder: ../civil, title: C}]}}\n", "unique folder and a title"},
		"folder twice":        {top + "forms: {title: F, heading: H, library: {heading: L, areas: [{folder: civil, title: C}, {folder: civil, title: D}]}}\n", "areas[1]"},
		"library, no heading": {top + "forms: {title: F, heading: H, library: {areas: [{folder: civil, title: C}]}}\n", "forms.library.heading is required"},
		"use case, no area":   {top + "forms: {title: F, heading: H, useCases: [{packet: P}]}\n", "area is required"},
		"use case, no packet": {top + "forms: {title: F, heading: H, useCases: [{area: Civil}]}\n", "name a packet or mark it planned"},
	} {
		p := filepath.Join(t.TempDir(), "demo.yaml")
		if err := os.WriteFile(p, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "nada.yaml")); !os.IsNotExist(err) {
		t.Errorf("a missing spec: %v", err)
	}
}

func TestExamplesThatCannotBeRead(t *testing.T) {
	if _, err := LoadExamples("[a-"); err == nil {
		t.Error("a pattern that is not one")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "civil", "carpeta.form"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadExamples(dir); err == nil {
		t.Error("a folder named like a form was read")
	}
	if err := os.Remove(filepath.Join(dir, "civil", "carpeta.form")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "civil", "año.form"), []byte("no es un formulario"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadExamples(dir); err == nil || !strings.Contains(err.Error(), "año.form") {
		t.Errorf("a damaged form: %v", err)
	}
}

func TestUserTiles(t *testing.T) {
	s, users, roles, lib := load(t)
	opt := Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/"}
	one := users[:1:1]
	try := func(change func(u *User)) (string, error) {
		u := append([]User(nil), one...)
		change(&u[0])
		files, err := Generate(s, u, roles, lib, opt)
		return string(files["index.html"]), err
	}
	for _, bad := range []string{`x" onerror="alert(1)`, "a b.svg", "<svg>", "//", `/a'b`} {
		if page, err := try(func(u *User) { u.AvatarURL = bad }); bad != "//" && err == nil {
			t.Errorf("%q was accepted: %t", bad, strings.Contains(page, bad))
		}
	}
	page, err := try(func(u *User) {
		u.RoleTitle, u.AvatarURL, u.DisplayName, u.Initials = "", "", `Zoë <"Fictional">`, "Z&F"
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<span class="tile-title">` + roles.Roles[one[0].Role].Label + `</span><span class="tile-who">Zoë &lt;&#34;Fictional&#34;&gt;</span>`, `aria-hidden="true">Z&amp;F</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the tile lacks %s", want)
		}
	}
}
