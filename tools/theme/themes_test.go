package main

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const darkTheme = `# comment
palette = 0=#26233a
palette = 15=#e0def4
palette = 99=#ffffff
background = #191724
foreground = #e0def4
cursor-color = #ff0000
selection-background = #403d52
selection-foreground = #00ff00
`

const lightTheme = "background = #faf4ed\nforeground = #575279\r\n"

func TestParseTheme(t *testing.T) {
	th := parseThemeText(darkTheme)
	if th.Bg != (RGB{0x19, 0x17, 0x24}) || th.Fg != (RGB{0xe0, 0xde, 0xf4}) {
		t.Fatalf("bg/fg: %v %v", th.Bg, th.Fg)
	}
	if th.Cursor.Hex() != "#ff0000" || th.SelBg.Hex() != "#403d52" || th.SelFg.Hex() != "#00ff00" {
		t.Fatalf("cursor/sel: %v %v %v", th.Cursor, th.SelBg, th.SelFg)
	}
	if th.Palette[0].Hex() != "#26233a" || th.Palette[15].Hex() != "#e0def4" {
		t.Fatalf("palette: %v", th.Palette)
	}
	if th.IsLight {
		t.Fatal("dark theme classified as light")
	}
	l := parseThemeText(lightTheme)
	if !l.IsLight {
		t.Fatal("light theme classified as dark")
	}
	if l.Cursor != l.Fg {
		t.Fatalf("cursor should default to fg, got %v", l.Cursor)
	}
}

func TestLuminanceThreshold(t *testing.T) {
	if parseThemeText("background = #808080").IsLight != true {
		t.Error("#808080 (lum 128) should be light")
	}
	if parseThemeText("background = #7f7f7f").IsLight != false {
		t.Error("#7f7f7f should be dark")
	}
}

func TestLoadThemesPrecedenceAndSort(t *testing.T) {
	root := t.TempDir()
	user, res := filepath.Join(root, "u"), filepath.Join(root, "r")
	os.MkdirAll(user, 0o755)
	os.MkdirAll(res, 0o755)
	write := func(dir, name, body string) { os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644) }
	write(res, "beta", darkTheme)
	write(res, "Alpha", darkTheme)
	write(res, "shared", darkTheme)
	write(user, "shared", lightTheme)
	write(user, "Charlie", lightTheme)
	write(user, ".hidden", lightTheme)

	ts := loadThemes(user, res)
	var names []string
	for _, th := range ts {
		names = append(names, th.Name)
	}
	if got := strings.Join(names, ","); got != "Alpha,beta,Charlie,shared" {
		t.Fatalf("names: %s", got)
	}
	if !sort.SliceIsSorted(ts, func(i, j int) bool { return strings.ToLower(ts[i].Name) < strings.ToLower(ts[j].Name) }) {
		t.Fatal("not sorted")
	}
	for _, th := range ts {
		if th.Name == "shared" && (th.Source != "user" || !th.IsLight) {
			t.Fatalf("user theme should win: %+v", th)
		}
	}
}

func TestFuzzyMatch(t *testing.T) {
	if ok, _ := fuzzyMatch("xyz", "Patina"); ok {
		t.Error("xyz should not match Patina")
	}
	if ok, _ := fuzzyMatch("", "anything"); !ok {
		t.Error("empty query matches everything")
	}
	names := []string{"Catppuccin Frappe", "Catppuccin Mocha", "Moccha Cat", "Patina Dark", "Spatina", "Patina", "Pat"}
	rank := func(q string) []string {
		type s struct {
			n string
			s int
		}
		var l []s
		for _, n := range names {
			if ok, sc := fuzzyMatch(q, n); ok {
				l = append(l, s{n, sc})
			}
		}
		sort.SliceStable(l, func(i, j int) bool { return l[i].s > l[j].s })
		var out []string
		for _, x := range l {
			out = append(out, x.n)
		}
		return out
	}
	if r := rank("cat moc"); len(r) == 0 || r[0] != "Catppuccin Mocha" {
		t.Errorf("cat moc: %v", r)
	}
	r := rank("pat")
	if len(r) < 3 || r[0] != "Pat" || r[1] != "Patina" || r[len(r)-1] != "Spatina" {
		t.Errorf("pat: %v", r)
	}
}

func TestEmitOSC(t *testing.T) {
	th := parseThemeText(darkTheme)
	var b bytes.Buffer
	EmitOSC(&b, th)
	s := b.String()
	if !strings.HasPrefix(s, "\033]11;#191724\007\033]10;#e0def4\007\033]12;#ff0000\007\033]4;0;#26233a\007") {
		t.Fatalf("prefix: %q", s)
	}
	if !strings.HasSuffix(s, "\033]4;15;#e0def4\007") || strings.Count(s, "\033]4;") != 16 {
		t.Fatalf("palette: %q", s)
	}
	b.Reset()
	EmitOSC(&b, nil)
	if b.String() != "\033]104\007\033]110\007\033]111\007\033]112\007" {
		t.Fatalf("reset: %q", b.String())
	}
}

func TestParseKeys(t *testing.T) {
	cases := []struct {
		in   string
		want []keyKind
	}{
		{"\x1b", []keyKind{kEsc}},
		{"\x1b[A", []keyKind{kUp}},
		{"\x1bOB", []keyKind{kDown}},
		{"\x1b[B\x1b[B\x1b[B", []keyKind{kDown, kDown, kDown}},
		{"\x1b[5~\x1b[6~\x1b[H\x1b[F", []keyKind{kPgUp, kPgDn, kHome, kEnd}},
		{"a\r\t\x03", []keyKind{kRune, kEnter, kTab, kCancel}},
	}
	for _, c := range cases {
		var got []keyKind
		for _, k := range parseKeys([]byte(c.in)) {
			got = append(got, k.kind)
		}
		if len(got) != len(c.want) {
			t.Errorf("%q: got %v want %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%q: got %v want %v", c.in, got, c.want)
			}
		}
	}
}

func TestRenderPreviewShape(t *testing.T) {
	th := parseThemeText(darkTheme)
	for _, sz := range [][2]int{{60, 40}, {30, 10}, {80, 5}} {
		lines := renderPreview(th, sz[0], sz[1])
		if len(lines) != sz[1] {
			t.Fatalf("rows: got %d want %d", len(lines), sz[1])
		}
	}
}
