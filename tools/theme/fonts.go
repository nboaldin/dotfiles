package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FontFamily is a font family and the (non-italic) styles Ghostty can select in it.
type FontFamily struct {
	Name   string
	Styles []string
}

// FontConfig is the font selection written to <ghostty config dir>/font.
type FontConfig struct {
	Family, Style string
	Size          int
}

var styleOrder = []string{
	"default", "Thin", "ExtraLight", "Light", "Regular", "Text", "Book", "Medium",
	"SemiBold", "Bold", "ExtraBold", "Black",
}

func styleRank(s string) int {
	for i, o := range styleOrder {
		if o == s {
			return i
		}
	}
	return len(styleOrder)
}

// parseFontList parses `ghostty +list-fonts` output: unindented lines start a family and
// indented lines are its faces. Italic/oblique faces are skipped since Ghostty derives them.
func parseFontList(text string) []FontFamily {
	var out []FontFamily
	var cur *FontFamily
	seen := map[string]bool{}
	finish := func() {
		if cur == nil {
			return
		}
		if len(cur.Styles) == 0 {
			cur.Styles = []string{"default"}
		}
		sort.SliceStable(cur.Styles, func(i, j int) bool {
			a, b := cur.Styles[i], cur.Styles[j]
			ra, rb := styleRank(a), styleRank(b)
			if ra != rb {
				return ra < rb
			}
			return a < b
		})
		out = append(out, *cur)
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			finish()
			cur = &FontFamily{Name: strings.TrimSpace(line)}
			seen = map[string]bool{}
			continue
		}
		if cur == nil {
			continue
		}
		face := strings.TrimSpace(line)
		var style string
		switch {
		case face == cur.Name:
			style = "default"
		case strings.HasPrefix(face, cur.Name+" "):
			style = strings.TrimPrefix(face, cur.Name+" ")
		default:
			continue
		}
		lower := strings.ToLower(style)
		if strings.Contains(lower, "italic") || strings.Contains(lower, "oblique") {
			continue
		}
		if !seen[style] {
			seen[style] = true
			cur.Styles = append(cur.Styles, style)
		}
	}
	finish()
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// loadFonts lists the fonts Ghostty can see.
func loadFonts() ([]FontFamily, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ghostty", "+list-fonts").Output()
	if err != nil {
		return nil, err
	}
	return parseFontList(string(out)), nil
}

func resolveFont(all []FontFamily, want string) *FontFamily {
	for i := range all {
		if all[i].Name == want {
			return &all[i]
		}
	}
	for i := range all {
		if strings.EqualFold(all[i].Name, want) {
			return &all[i]
		}
	}
	return nil
}

// pickStyle chooses the best style in f for the preferred one.
func pickStyle(f *FontFamily, preferred string) string {
	for _, s := range f.Styles {
		if s == preferred {
			return s
		}
	}
	for _, s := range f.Styles {
		if strings.EqualFold(s, preferred) {
			return s
		}
	}
	for _, want := range []string{"Regular", "default"} {
		for _, s := range f.Styles {
			if s == want {
				return s
			}
		}
	}
	if len(f.Styles) > 0 {
		return f.Styles[0]
	}
	return "default"
}

// parseFontConfig reads the last font-family, font-style and font-size from Ghostty config text.
func parseFontConfig(text string) FontConfig {
	var fc FontConfig
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"`)
		switch k {
		case "font-family":
			fc.Family = v
		case "font-style":
			fc.Style = v
		case "font-size":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				fc.Size = n
			}
		}
	}
	return fc
}

// currentFont reads the main config, overlaid with the font override file.
func currentFont() FontConfig {
	dir := ghosttyConfigDir()
	var fc FontConfig
	if data, err := os.ReadFile(filepath.Join(dir, "config")); err == nil {
		fc = parseFontConfig(string(data))
	}
	if data, err := os.ReadFile(filepath.Join(dir, "font")); err == nil {
		o := parseFontConfig(string(data))
		if o.Family != "" {
			fc.Family = o.Family
		}
		if o.Style != "" {
			fc.Style = o.Style
		}
		if o.Size > 0 {
			fc.Size = o.Size
		}
	}
	if fc.Size == 0 {
		fc.Size = 14
	}
	return fc
}

func renderFontFile(fc FontConfig) string {
	var b strings.Builder
	if fc.Family != "" {
		b.WriteString("font-family = " + fc.Family + "\n")
	}
	if fc.Style != "" {
		b.WriteString("font-style = " + fc.Style + "\n")
	}
	if fc.Size > 0 {
		b.WriteString("font-size = " + strconv.Itoa(fc.Size) + "\n")
	}
	return b.String()
}

func writeFontFile(fc FontConfig) error {
	return writeFileAtomic(filepath.Join(ghosttyConfigDir(), "font"), []byte(renderFontFile(fc)))
}
