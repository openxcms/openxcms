package pdfa

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

// A font file that is damaged or of another kind is refused with the reason,
// and never read past its end.
func TestDamagedFonts(t *testing.T) {
	fonts, err := LoadFonts(os.Getenv("OPENXCMS_FONT_DIR"))
	if err != nil {
		t.Skip(err)
	}
	good := fonts.Regular.data
	n := int(binary.BigEndian.Uint16(good[4:]))
	entry := func(b []byte, tag string) []byte {
		for i := range n {
			if e := b[12+16*i:]; string(e[:4]) == tag {
				return e[:16]
			}
		}
		t.Fatal(tag)
		return nil
	}
	for _, tc := range []struct {
		name   string
		damage func(b []byte) []byte
		want   string
	}{
		{"empty", func(b []byte) []byte { return nil }, ""},
		{"text", func(b []byte) []byte { return []byte("Fictional petition, page 1 of 2") }, ""},
		{"cut in its directory", func(b []byte) []byte { return b[:30] }, ""},
		{"another kind of outline", func(b []byte) []byte { copy(b, "OTTO"); return b }, ""},
		{"a table beyond the end", func(b []byte) []byte { binary.BigEndian.PutUint32(entry(b, "glyf")[8:], 0xFFFFFFF0); return b }, ""},
		{"no outlines table", func(b []byte) []byte { copy(entry(b, "glyf"), "gly_"); return b }, "glyf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.damage(bytes.Clone(good))
			if _, err := ParseFont(b); err == nil {
				t.Error("accepted")
			}
			if _, err := tableDir(b); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("tables: %v", err)
			}
		})
	}
	if _, err := LoadFonts(t.TempDir()); err == nil {
		t.Error("an empty font folder was accepted")
	}
}
