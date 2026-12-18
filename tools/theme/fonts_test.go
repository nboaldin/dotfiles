package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

const sampleFontList = `Menlo
  Menlo
  Menlo Bold
  Menlo Bold Italic
  Menlo Italic

Maple Mono NF
  Maple Mono NF Bold
  Maple Mono NF Bold Italic
  Maple Mono NF ExtraLight
  Maple Mono NF Italic
  Maple Mono NF Medium
  Maple Mono NF Regular
  Maple Mono NF Thin
  Maple Mono NF Thin Italic

Monaco
  Monaco

BlexMono Nerd Font Mono
  BlexMono Nerd Font Mono
  BlexMono Nerd Font Mono Bold
  BlexMono Nerd Font Mono Text
  BlexMono Nerd Font Mono Light Italic
  BlexMono Nerd Font Mono Light
  BlexMono Nerd Font Mono Bold
`

func TestParseFontList(t *testing.T) {
	got := parseFontList(sampleFontList)
	want := []FontFamily{
		{"BlexMono Nerd Font Mono", []string{"default", "Light", "Text", "Bold"}},
		{"Maple Mono NF", []string{"Thin", "ExtraLight", "Regular", "Medium", "Bold"}},
		{"Menlo", []string{"default", "Bold"}},
		{"Monaco", []string{"default"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	onlyItalic := parseFontList("Foo\n  Foo Italic\n")
	if len(onlyItalic) != 1 || !reflect.DeepEqual(onlyItalic[0].Styles, []string{"default"}) {
		t.Errorf("italic-only family: %+v", onlyItalic)
	}
}

func TestResolveFontAndPickStyle(t *testing.T) {
	all := parseFontList(sampleFontList)
	if f := resolveFont(all, "maple mono nf"); f == nil || f.Name != "Maple Mono NF" {
		t.Errorf("case-insensitive resolve: %v", f)
	}
	if resolveFont(all, "Nope") != nil {
		t.Error("expected nil")
	}
	maple := resolveFont(all, "Maple Mono NF")
	menlo := resolveFont(all, "Menlo")
	cases := []struct {
		f    *FontFamily
		pref string
		want string
	}{
		{maple, "Thin", "Thin"},
		{maple, "bold", "Bold"},
		{maple, "Black", "Regular"},
		{menlo, "Thin", "default"},
		{&FontFamily{Name: "X", Styles: []string{"Zeta", "Alpha"}}, "Thin", "Zeta"},
		{&FontFamily{Name: "X"}, "Thin", "default"},
	}
	for _, c := range cases {
		if got := pickStyle(c.f, c.pref); got != c.want {
			t.Errorf("pickStyle(%s,%q) = %q want %q", c.f.Name, c.pref, got, c.want)
		}
	}
}

func TestParseFontConfigAndRender(t *testing.T) {
	text := "# comment\nfont-family = Old\n\nfont-family = Maple Mono NF\nfont-style = Thin\nfont-size = 14\nfont-size = abc\nfont-style-bold = Bold\n"
	got := parseFontConfig(text)
	if want := (FontConfig{"Maple Mono NF", "Thin", 14}); got != want {
		t.Errorf("got %+v want %+v", got, want)
	}
	if s := renderFontFile(got); s != "font-family = Maple Mono NF\nfont-style = Thin\nfont-size = 14\n" {
		t.Errorf("render = %q", s)
	}
	if s := renderFontFile(FontConfig{Family: "A"}); s != "font-family = A\n" {
		t.Errorf("render partial = %q", s)
	}
}

func TestCurrentFontOverlay(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	writeFile(t, dir+"/ghostty/config", "font-family = Maple Mono NF\nfont-style = Thin\n")
	if fc := currentFont(); fc != (FontConfig{"Maple Mono NF", "Thin", 14}) {
		t.Errorf("base: %+v", fc)
	}
	if err := writeFontFile(FontConfig{Family: "Menlo", Size: 18}); err != nil {
		t.Fatal(err)
	}
	if fc := currentFont(); fc != (FontConfig{"Menlo", "Thin", 18}) {
		t.Errorf("overlay: %+v", fc)
	}
}

func TestParseKeysFont(t *testing.T) {
	cases := []struct {
		in   string
		want keyKind
	}{
		{"\x1b[D", kLeft}, {"\x1b[C", kRight}, {"\x1bOD", kLeft}, {"\x1bOC", kRight},
		{"\x06", kSwitchFont}, {"\x14", kSwitchTheme},
	}
	for _, c := range cases {
		ks := parseKeys([]byte(c.in))
		if len(ks) != 1 || ks[0].kind != c.want {
			t.Errorf("%q: got %+v want kind %v", c.in, ks, c.want)
		}
	}
}

func visibleWidth(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case r == 0x1b:
			esc = true
		case esc:
			if r == 'm' {
				esc = false
			}
		default:
			n++
		}
	}
	return n
}

func TestRenderFontPreview(t *testing.T) {
	f := &FontFamily{Name: "Maple Mono NF", Styles: []string{"Thin", "Regular", "Bold"}}
	for _, dim := range [][2]int{{60, 40}, {30, 5}, {80, 12}} {
		lines := renderFontPreview(f, "Thin", 14, dim[0], dim[1])
		if len(lines) != dim[1] {
			t.Fatalf("h=%d: got %d lines", dim[1], len(lines))
		}
		for i, l := range lines {
			if w := visibleWidth(l); w != dim[0] {
				t.Errorf("%v line %d: width %d", dim, i, w)
			}
		}
	}
	joined := strings.Join(renderFontPreview(f, "Thin", 14, 80, 40), "\n")
	for _, want := range []string{"Thin \u00b7 14pt", "\033[7m", "\033[1m", "\033[3m", "\033[1;3m", "0O o1lI", "=== <= >="} {
		if !strings.Contains(joined, want) {
			t.Errorf("preview missing %q", want)
		}
	}
	if lines := renderFontPreview(nil, "", 14, 20, 4); len(lines) != 4 || !utf8.ValidString(lines[0]) {
		t.Errorf("nil family: %v", lines)
	}
}
