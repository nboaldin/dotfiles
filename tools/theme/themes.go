package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// RGB is an 8-bit color.
type RGB struct{ R, G, B uint8 }

// Hex returns "#rrggbb".
func (c RGB) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Theme is one parsed Ghostty theme file.
type Theme struct {
	Name    string
	Source  string // "user" or "resources"
	Path    string
	Bg, Fg  RGB
	Cursor  RGB
	SelBg   RGB
	SelFg   RGB
	Palette [16]RGB
	IsLight bool
}

func parseHex(s string) (RGB, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return RGB{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return RGB{}, false
	}
	return RGB{uint8(v >> 16), uint8(v >> 8), uint8(v)}, true
}

// parseThemeText fills a Theme from the text of a theme file.
func parseThemeText(text string) *Theme {
	t := &Theme{Bg: RGB{0, 0, 0}, Fg: RGB{255, 255, 255}, SelBg: RGB{0x44, 0x44, 0x44}}
	for i := range t.Palette {
		t.Palette[i] = RGB{0x80, 0x80, 0x80}
	}
	var haveCursor, haveSelFg bool
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "background":
			if c, ok := parseHex(v); ok {
				t.Bg = c
			}
		case "foreground":
			if c, ok := parseHex(v); ok {
				t.Fg = c
			}
		case "cursor-color":
			if c, ok := parseHex(v); ok {
				t.Cursor, haveCursor = c, true
			}
		case "selection-background":
			if c, ok := parseHex(v); ok {
				t.SelBg = c
			}
		case "selection-foreground":
			if c, ok := parseHex(v); ok {
				t.SelFg, haveSelFg = c, true
			}
		case "palette":
			idx, hex, ok := strings.Cut(v, "=")
			if !ok {
				continue
			}
			n, err := strconv.Atoi(strings.TrimSpace(idx))
			c, cok := parseHex(hex)
			if err == nil && cok && n >= 0 && n < 16 {
				t.Palette[n] = c
			}
		}
	}
	if !haveCursor {
		t.Cursor = t.Fg
	}
	if !haveSelFg {
		t.SelFg = t.Fg
	}
	t.IsLight = 299*int(t.Bg.R)+587*int(t.Bg.G)+114*int(t.Bg.B) >= 128000 // (0.299R + 0.587G + 0.114B) >= 128
	return t
}

func parseThemeFile(path, name, source string) (*Theme, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t := parseThemeText(string(data))
	t.Name, t.Source, t.Path = name, source, path
	return t, nil
}

func configHome() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return x
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config")
}

func ghosttyConfigDir() string { return filepath.Join(configHome(), "ghostty") }

func themeDirs() (user, resources string) {
	user = filepath.Join(ghosttyConfigDir(), "themes")
	res := os.Getenv("GHOSTTY_RESOURCES_DIR")
	if res == "" {
		res = "/Applications/Ghostty.app/Contents/Resources/ghostty"
	}
	return user, filepath.Join(res, "themes")
}

// loadThemes reads every theme in both directories. User themes win on name collisions.
// The result is sorted case-insensitively by name.
func loadThemes(userDir, resDir string) []*Theme {
	seen := map[string]bool{}
	var out []*Theme
	for _, d := range []struct{ dir, source string }{{userDir, "user"}, {resDir, "resources"}} {
		entries, err := os.ReadDir(d.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || seen[name] {
				continue
			}
			p := filepath.Join(d.dir, name)
			if e.IsDir() {
				continue
			}
			t, err := parseThemeFile(p, name, d.source)
			if err != nil {
				continue
			}
			seen[name] = true
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// EmitOSC writes the theme's colors to w as OSC 10/11/12 and OSC 4 (palette 0-15) in a single
// write. With a nil theme it writes OSC 104/110/111/112 so the terminal reverts to its config.
func EmitOSC(w io.Writer, t *Theme) {
	var sb strings.Builder
	if t == nil {
		sb.WriteString("\033]104\007\033]110\007\033]111\007\033]112\007")
	} else {
		fmt.Fprintf(&sb, "\033]11;%s\007\033]10;%s\007\033]12;%s\007", t.Bg.Hex(), t.Fg.Hex(), t.Cursor.Hex())
		for i, c := range t.Palette {
			fmt.Fprintf(&sb, "\033]4;%d;%s\007", i, c.Hex())
		}
	}
	io.WriteString(w, sb.String())
}

// fuzzyMatch reports whether query is a case-insensitive subsequence of candidate (whitespace
// in the query is ignored) and scores the best alignment. Prefix, word-start and consecutive
// matches score higher; shorter candidates win ties.
func fuzzyMatch(query, candidate string) (bool, int) {
	q := []rune(strings.ToLower(strings.Join(strings.Fields(query), "")))
	if len(q) == 0 {
		return true, 0
	}
	orig := []rune(candidate)
	c := []rune(strings.ToLower(candidate))
	if len(q) > len(c) {
		return false, 0
	}
	bonus := func(j int) int {
		switch {
		case j == 0:
			return 16
		case !unicode.IsLetter(orig[j-1]) && !unicode.IsDigit(orig[j-1]):
			return 10
		case unicode.IsLower(orig[j-1]) && unicode.IsUpper(orig[j]):
			return 8
		}
		return 0
	}
	const neg = -1 << 30
	prev := make([]int, len(c))
	cur := make([]int, len(c))
	for j := range c {
		prev[j] = neg
		if c[j] == q[0] {
			prev[j] = 1 + bonus(j)
		}
	}
	for i := 1; i < len(q); i++ {
		best := neg // best prev[k] for k < j-1 (a gap)
		for j := range c {
			cur[j] = neg
			if j > 0 && c[j] == q[i] {
				if j >= 2 && prev[j-2] > best {
					best = prev[j-2]
				}
				v := neg
				if best > neg {
					v = best + 1 + bonus(j)
				}
				if prev[j-1] > neg {
					if w := prev[j-1] + 1 + bonus(j) + 8; w > v {
						v = w
					}
				}
				cur[j] = v
			} else if j >= 2 && prev[j-2] > best {
				best = prev[j-2]
			}
		}
		prev, cur = cur, prev
	}
	score := neg
	for _, v := range prev {
		if v > score {
			score = v
		}
	}
	if score <= neg {
		return false, 0
	}
	lc, lq := strings.ToLower(candidate), string(q)
	if lc == lq {
		score += 200
	} else if strings.HasPrefix(lc, lq) {
		score += 40
	}
	return true, score*10 - len(c)
}
