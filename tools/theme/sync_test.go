package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacOSAppearanceScript(t *testing.T) {
	cases := []struct {
		isLight bool
		want    string
	}{
		{true, `tell application "System Events" to tell appearance preferences to set dark mode to false`},
		{false, `tell application "System Events" to tell appearance preferences to set dark mode to true`},
	}
	for _, c := range cases {
		if got := macOSAppearanceScript(c.isLight); got != c.want {
			t.Errorf("isLight=%v: got %q want %q", c.isLight, got, c.want)
		}
	}
}

func obsidianTestTheme(light bool) *Theme {
	th := &Theme{IsLight: light}
	if light {
		th.Bg, th.Fg = RGB{0xfa, 0xf4, 0xed}, RGB{0x57, 0x52, 0x79}
		th.SelBg = RGB{0xdf, 0xda, 0xd9}
		th.Palette[1], th.Palette[2], th.Palette[3] = RGB{0xb4, 0x63, 0x7a}, RGB{0x28, 0x69, 0x83}, RGB{0xea, 0x9d, 0x34}
		th.Palette[4], th.Palette[5], th.Palette[6] = RGB{0x56, 0x94, 0x9f}, RGB{0x90, 0x7a, 0xa9}, RGB{0xd7, 0x82, 0x7e}
		th.Palette[12] = RGB{0x6a, 0xa8, 0xb3}
		th.Palette[11], th.Palette[13] = RGB{0x11, 0x22, 0x33}, RGB{0x44, 0x55, 0x66}
	} else {
		th.Bg, th.Fg = RGB{0x19, 0x17, 0x24}, RGB{0xe0, 0xde, 0xf4}
		th.SelBg = RGB{0x40, 0x3d, 0x52}
		th.Palette[1], th.Palette[2], th.Palette[3] = RGB{0xeb, 0x6f, 0x92}, RGB{0x31, 0x74, 0x8f}, RGB{0xf6, 0xc1, 0x77}
		th.Palette[4], th.Palette[5], th.Palette[6] = RGB{0x9c, 0xcf, 0xd8}, RGB{0xc4, 0xa7, 0xe7}, RGB{0xeb, 0xbc, 0xba}
		th.Palette[12] = RGB{0xa8, 0xdd, 0xe5}
		th.Palette[11], th.Palette[13] = RGB{0x11, 0x22, 0x33}, RGB{0x44, 0x55, 0x66}
	}
	return th
}

func TestRenderObsidianCSS(t *testing.T) {
	cases := []struct {
		name     string
		light    bool
		selector string
		other    string
		want     []string
	}{
		{"dark", false, "body.theme-dark.theme-dark", "body.theme-light", []string{
			"--background-primary: #191724;", "--background-secondary: #252330;",
			"--text-normal: #e0def4;", "--text-muted: #9a98ab;",
			"--text-accent: #9ccfd8;", "--interactive-accent: #9ccfd8;", "--text-selection: #403d52;",
			"--color-red: #eb6f92;", "--color-green: #31748f;", "--color-yellow: #f6c177;",
			"--color-blue: #9ccfd8;", "--color-purple: #c4a7e7;", "--color-cyan: #ebbcba;",
			"--bg1: #191724;", "--bg2: #252330;", "--bg3: #312f3d;",
			"--tx1: #e0def4;", "--tx2: #9a98ab;", "--tx3: #737182;",
			"--ui1: #312f3d;", "--ui2: #3d3b49;", "--ui3: #494756;",
			"--ax1: #9ccfd8;", "--ax2: #a8dde5;", "--ax3: #a8dde5;",
			"--color-orange: #112233;", "--color-pink: #445566;", "--code-keyword: #c4a7e7;", "--code-string: #31748f;", "--link-color: #9ccfd8;", "--h1-color: var(--color-red);", "--h2-color: var(--color-orange);", "--titlebar-background: #252330;",
		}},
		{"light", true, "body.theme-light.theme-light", "body.theme-dark", []string{
			"--background-primary: #faf4ed;", "--background-secondary: #f0eae6;",
			"--text-normal: #575279;", "--text-muted: #908ba2;",
			"--text-accent: #56949f;", "--interactive-accent: #56949f;", "--text-selection: #dfdad9;",
			"--color-red: #b4637a;", "--color-green: #286983;", "--color-yellow: #ea9d34;",
			"--color-blue: #56949f;", "--color-purple: #907aa9;", "--color-cyan: #d7827e;",
			"--bg1: #faf4ed;", "--bg2: #f0eae6;", "--bg3: #e6e1df;",
			"--tx1: #575279;", "--tx2: #908ba2;", "--tx3: #b1abb9;",
			"--ui1: #e6e1df;", "--ui2: #ddd7d8;", "--ui3: #d3cdd1;",
			"--ax1: #56949f;", "--ax2: #6aa8b3;", "--ax3: #6aa8b3;",
			"--color-orange: #112233;", "--color-pink: #445566;", "--code-keyword: #907aa9;", "--code-string: #286983;", "--link-color: #56949f;", "--h1-color: var(--color-red);", "--h2-color: var(--color-orange);", "--titlebar-background: #f0eae6;",
		}},
	}
	for _, c := range cases {
		css := renderObsidianCSS(obsidianTestTheme(c.light))
		if !strings.Contains(css, c.selector+" {") {
			t.Errorf("%s: missing selector %s in:\n%s", c.name, c.selector, css)
		}
		if strings.Contains(css, c.other) {
			t.Errorf("%s: unexpected selector %s", c.name, c.other)
		}
		for _, w := range c.want {
			if !strings.Contains(css, w) {
				t.Errorf("%s: missing %q in:\n%s", c.name, w, css)
			}
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAppearance(t *testing.T, vault string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(vault, ".obsidian", "appearance.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func setupVault(t *testing.T) (obsidianJSON, vault string) {
	t.Helper()
	dir := t.TempDir()
	vault = filepath.Join(dir, "vault")
	missing := filepath.Join(dir, "gone")
	writeFile(t, filepath.Join(vault, ".obsidian", "appearance.json"),
		`{"cssTheme":"Minimal","textFontFamily":"BlexMono Nerd Font","enabledCssSnippets":["fix-kanban-font-size"],"theme":"system"}`)
	obsidianJSON = filepath.Join(dir, "obsidian.json")
	cfg, _ := json.Marshal(map[string]any{"vaults": map[string]any{
		"a": map[string]any{"path": vault, "ts": 1},
		"b": map[string]any{"path": missing, "ts": 2},
	}})
	writeFile(t, obsidianJSON, string(cfg))
	return obsidianJSON, vault
}

func TestSyncObsidian(t *testing.T) {
	for _, light := range []bool{false, true} {
		obsJSON, vault := setupVault(t)
		th := obsidianTestTheme(light)
		if err := syncObsidian(obsJSON, th); err != nil {
			t.Fatalf("light=%v: %v", light, err)
		}
		css, err := os.ReadFile(filepath.Join(vault, ".obsidian", "snippets", "terminal-theme.css"))
		if err != nil || string(css) != renderObsidianCSS(th) {
			t.Fatalf("light=%v: snippet not written correctly (err=%v)", light, err)
		}
		m := readAppearance(t, vault)
		wantTheme := "obsidian"
		if light {
			wantTheme = "moonstone"
		}
		if m["theme"] != wantTheme || m["cssTheme"] != "Minimal" || m["textFontFamily"] != "BlexMono Nerd Font" {
			t.Errorf("light=%v: appearance = %v", light, m)
		}
		snips, _ := m["enabledCssSnippets"].([]any)
		if len(snips) != 2 || snips[0] != "fix-kanban-font-size" || snips[1] != "terminal-theme" {
			t.Errorf("light=%v: snippets = %v", light, snips)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(vault), "gone")); !os.IsNotExist(err) {
			t.Errorf("missing vault was created")
		}
	}
}

func TestSyncObsidianIdempotentAndMissing(t *testing.T) {
	obsJSON, vault := setupVault(t)
	th := obsidianTestTheme(false)
	for i := 0; i < 2; i++ {
		if err := syncObsidian(obsJSON, th); err != nil {
			t.Fatal(err)
		}
	}
	snips, _ := readAppearance(t, vault)["enabledCssSnippets"].([]any)
	if len(snips) != 2 {
		t.Errorf("snippets duplicated: %v", snips)
	}
	if err := syncObsidian(filepath.Join(t.TempDir(), "nope.json"), th); err != nil {
		t.Errorf("missing obsidian.json should be nil, got %v", err)
	}
}

func TestSyncObsidianFont(t *testing.T) {
	obsJSON, vault := setupVault(t)
	fc := FontConfig{Family: "Maple Mono NF", Style: "Thin", Size: 15}
	if err := syncObsidianFont(obsJSON, fc); err != nil {
		t.Fatal(err)
	}
	m := readAppearance(t, vault)
	for _, k := range []string{"interfaceFontFamily", "textFontFamily", "monospaceFontFamily"} {
		if m[k] != "Maple Mono NF" {
			t.Errorf("%s = %v", k, m[k])
		}
	}
	if m["baseFontSize"] != float64(15) {
		t.Errorf("baseFontSize = %v", m["baseFontSize"])
	}
	if m["cssTheme"] != "Minimal" || m["theme"] != "system" {
		t.Errorf("other fields not preserved: %v", m)
	}
	if snips, _ := m["enabledCssSnippets"].([]any); len(snips) != 1 || snips[0] != "fix-kanban-font-size" {
		t.Errorf("snippets = %v", snips)
	}
	// Size 0 leaves baseFontSize alone.
	if err := syncObsidianFont(obsJSON, FontConfig{Family: "Menlo"}); err != nil {
		t.Fatal(err)
	}
	m = readAppearance(t, vault)
	if m["textFontFamily"] != "Menlo" || m["baseFontSize"] != float64(15) {
		t.Errorf("size-less update: %v", m)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(vault), "gone")); !os.IsNotExist(err) {
		t.Errorf("missing vault was created")
	}
	if err := syncObsidianFont(filepath.Join(t.TempDir(), "nope.json"), fc); err != nil {
		t.Errorf("missing obsidian.json should be nil, got %v", err)
	}
}

func TestRenderDiscordCSS(t *testing.T) {
	dark := obsidianTestTheme(false)
	dark.Name = "Dark One"
	css := renderDiscordCSS(dark)
	for _, want := range []string{
		"@name Terminal Theme", "(Dark One)", "@version 1.0.0",
		".theme-dark, .visual-refresh.theme-dark {",
		"--background-primary: " + dark.Bg.Hex() + ";",
		"--text-normal: " + dark.Fg.Hex() + ";",
		"--background-modifier-selected: " + dark.SelBg.Hex() + ";",
		"--brand-500: " + dark.Palette[4].Hex() + ";",
		"--brand-560: " + dark.Palette[12].Hex() + ";",
		"--status-danger: " + dark.Palette[1].Hex() + ";",
		"--background-secondary: " + mix(dark.Bg, dark.Fg, 0.05).Hex() + ";",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("dark css missing %q", want)
		}
	}
	light := renderDiscordCSS(obsidianTestTheme(true))
	if !strings.Contains(light, ".theme-light, .visual-refresh.theme-light {") || strings.Contains(light, ".theme-dark") {
		t.Errorf("light selector wrong:\n%s", light)
	}
}

func TestSyncDiscord(t *testing.T) {
	root := t.TempDir()
	th := obsidianTestTheme(false)
	present := filepath.Join(root, "Vencord", "themes")
	missing := filepath.Join(root, "vesktop", "themes")
	if err := os.MkdirAll(filepath.Join(root, "Vencord", "settings"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(root, "Vencord", "settings", "settings.json")
	os.WriteFile(settings, []byte(`{"autoUpdate":true,"enabledThemes":["other.css"]}`), 0o644)

	for i := 0; i < 2; i++ {
		if err := syncDiscord([]string{present, missing}, th); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(present, discordThemeFile))
	if err != nil || string(got) != renderDiscordCSS(th) {
		t.Errorf("css not written correctly: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "vesktop")); !os.IsNotExist(err) {
		t.Errorf("missing mod dir was created")
	}
	data, _ := os.ReadFile(settings)
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m["autoUpdate"] != true {
		t.Errorf("other keys not preserved: %v", m)
	}
	en, _ := m["enabledThemes"].([]any)
	if len(en) != 2 || en[0] != "other.css" || en[1] != discordThemeFile {
		t.Errorf("enabledThemes = %v", en)
	}
}

func TestRenderSlackTheme(t *testing.T) {
	th := obsidianTestTheme(false)
	want := th.Bg.Hex() + "," + th.SelBg.Hex() + "," + th.Palette[4].Hex() + "," + th.Palette[1].Hex()
	if got := renderSlackTheme(th); got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got := renderSlackTheme(th); got != "#191724,#403d52,#9ccfd8,#eb6f92" {
		t.Errorf("got %q", got)
	}
}
