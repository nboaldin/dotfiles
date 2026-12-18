// Command theme switches the Ghostty theme.
//
// It writes `theme = <name>` to ~/.config/ghostty/theme, which the main Ghostty config pulls
// in with `config-file = ?theme`.
package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usageText = `Usage: theme [options] [name]

  theme               pick a theme (live preview in the terminal)
  theme <name>        switch to <name> (case-insensitive fallback)
  theme font          pick a font (see: theme font --help); ^F / ^T switch pickers

Options:
  -d, --dark          only dark themes
  -l, --light         only light themes
  -r, --random        apply a random theme and print its name
      --list          print theme names, one per line
  -c, --current       print the active theme name
      --slack         print (and copy) Slack's custom theme string for the theme
  -h, --help          show this help

Switching also syncs macOS light/dark mode, the Obsidian vaults' terminal-theme snippet and
Discord (Vencord/Vesktop/Equicord/BetterDiscord) theme files.
Slack: run "theme --slack [name]" and paste into Preferences > Themes > Custom theme.
Set THEME_NO_RELOAD=1 to skip reloads and syncs.
`

func main() { os.Exit(run(os.Args[1:])) }

func fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "theme: "+format+"\n", a...)
	return 1
}

const fontUsageText = `Usage: theme font [options] [family]

  theme font              pick a font family, style and size (live preview in Ghostty)
  theme font <family>     switch to <family> (case-insensitive fallback)

Options:
  -s, --style <style>     font style (e.g. Thin, Regular, Bold); default keeps the current one
      --size <n>          font size in points (8-36)
      --list              print font family names, one per line
  -c, --current           print the active font
  -h, --help              show this help

Switching writes ~/.config/ghostty/font and syncs the Obsidian vaults' fonts.
Set THEME_NO_RELOAD=1 to skip reloads and syncs.
`

func run(args []string) int {
	if len(args) > 0 && args[0] == "font" {
		return runFont(args[1:])
	}
	filter := filterAll
	mode := "pick"
	slack := false
	var nameParts []string
	for _, a := range args {
		switch a {
		case "-d", "--dark":
			filter = filterDark
		case "-l", "--light":
			filter = filterLight
		case "-r", "--random":
			mode = "random"
		case "--list":
			mode = "list"
		case "--slack":
			slack = true
		case "-c", "--current":
			mode = "current"
		case "-h", "--help":
			fmt.Print(usageText)
			return 0
		default:
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				fmt.Fprint(os.Stderr, usageText)
				return fail("unknown option: %s", a)
			}
			nameParts = append(nameParts, a)
		}
	}
	name := strings.Join(nameParts, " ")

	if mode == "current" {
		if cur := currentTheme(); cur != "" {
			fmt.Println(cur)
		}
		return 0
	}

	userDir, resDir := themeDirs()
	all := loadThemes(userDir, resDir)
	if len(all) == 0 {
		return fail("no themes found in %s or %s", userDir, resDir)
	}

	if slack {
		want := name
		if want == "" {
			want = currentTheme()
		}
		t := resolveTheme(all, want)
		if want == "" || t == nil {
			return fail("theme not found: %s (try: theme --list)", want)
		}
		s := renderSlackTheme(t)
		fmt.Println(s)
		if os.Getenv("THEME_NO_RELOAD") == "" {
			copyToClipboard(s)
		}
		return 0
	}

	switch mode {
	case "list":
		for _, t := range all {
			if filter.allows(t) {
				fmt.Println(t.Name)
			}
		}
		return 0
	case "random":
		var pool []*Theme
		for _, t := range all {
			if filter.allows(t) {
				pool = append(pool, t)
			}
		}
		if len(pool) == 0 {
			return fail("no themes found")
		}
		t := pool[rand.IntN(len(pool))]
		if err := apply(t, false); err != nil {
			return fail("%v", err)
		}
		fmt.Println(t.Name)
		return 0
	}

	if name != "" {
		t := resolveTheme(all, name)
		if t == nil {
			return fail("theme not found: %s (try: theme --list)", name)
		}
		if err := apply(t, false); err != nil {
			return fail("%v", err)
		}
		fmt.Println("Switched Ghostty theme to: " + t.Name)
		return 0
	}

	return pickLoop(all, filter, true)
}

// pickLoop runs the theme or font picker, bouncing between them on Ctrl+F / Ctrl+T.
func pickLoop(themes []*Theme, filter colorFilter, startWithTheme bool) int {
	showTheme := startWithTheme
	for {
		if showTheme {
			t, toFont, err := runTUI(themes, filter, currentTheme())
			if err != nil {
				return fail("%v", err)
			}
			if toFont {
				showTheme = false
				continue
			}
			if t == nil {
				return 0
			}
			if err := apply(t, true); err != nil {
				return fail("%v", err)
			}
			fmt.Println("Switched Ghostty theme to: " + t.Name)
			return 0
		}
		fc, toTheme, err := pickFont()
		if err != nil {
			return fail("%v", err)
		}
		if toTheme {
			if len(themes) == 0 {
				return fail("no themes found")
			}
			showTheme = true
			continue
		}
		if fc == nil {
			return 0
		}
		if err := applyFont(*fc); err != nil {
			return fail("%v", err)
		}
		fmt.Printf("Switched Ghostty font to: %s\n", describeFont(*fc))
		return 0
	}
}

func describeFont(fc FontConfig) string {
	style := fc.Style
	if style == "" {
		style = "default"
	}
	return fmt.Sprintf("%s (%s, %dpt)", fc.Family, style, fc.Size)
}

// pickFont runs the font TUI with live preview, restoring the original font file if the user
// cancels or switches to the theme picker.
func pickFont() (*FontConfig, bool, error) {
	all, err := loadFonts()
	if err != nil {
		return nil, false, fmt.Errorf("listing fonts: %w", err)
	}
	if len(all) == 0 {
		return nil, false, errors.New("no fonts found")
	}
	fontPath := filepath.Join(ghosttyConfigDir(), "font")
	orig, readErr := os.ReadFile(fontPath)
	existed := readErr == nil
	previewed := false
	onPreview := func(fc FontConfig) {
		if os.Getenv("THEME_NO_RELOAD") != "" {
			return
		}
		if writeFontFile(fc) == nil {
			previewed = true
			reloadGhostty()
		}
	}
	fc, toTheme, err := runFontTUI(all, currentFont(), onPreview)
	if fc == nil && previewed {
		if existed {
			writeFileAtomic(fontPath, orig)
		} else {
			os.Remove(fontPath)
		}
		reloadGhostty()
	}
	return fc, toTheme, err
}

func runFont(args []string) int {
	var style, family string
	size := 0
	mode := "pick"
	for i := 0; i < len(args); i++ {
		a := args[i]
		value := func() (string, bool) {
			if i+1 >= len(args) {
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "-s", "--style":
			v, ok := value()
			if !ok {
				return fail("%s needs a value", a)
			}
			style = v
		case "--size":
			v, ok := value()
			n, err := strconv.Atoi(v)
			if !ok || err != nil || n < minFontSize || n > maxFontSize {
				return fail("--size needs an integer between %d and %d", minFontSize, maxFontSize)
			}
			size = n
		case "--list":
			mode = "list"
		case "-c", "--current":
			mode = "current"
		case "-h", "--help":
			fmt.Print(fontUsageText)
			return 0
		default:
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				fmt.Fprint(os.Stderr, fontUsageText)
				return fail("unknown option: %s", a)
			}
			if family != "" {
				family += " "
			}
			family += a
		}
	}

	if mode == "current" {
		if fc := currentFont(); fc.Family != "" {
			fmt.Println(describeFont(fc))
		}
		return 0
	}

	if mode == "list" || family != "" || style != "" || size != 0 {
		all, err := loadFonts()
		if err != nil {
			return fail("listing fonts: %v", err)
		}
		if mode == "list" {
			for _, f := range all {
				fmt.Println(f.Name)
			}
			return 0
		}
		fc := currentFont()
		var f *FontFamily
		if family != "" {
			if f = resolveFont(all, family); f == nil {
				return fail("font not found: %s (try: theme font --list)", family)
			}
			fc.Family = f.Name
			fc.Style = pickStyle(f, fc.Style)
		} else if f = resolveFont(all, fc.Family); f == nil && style != "" {
			return fail("font not found: %s", fc.Family)
		}
		if style != "" {
			found := ""
			for _, s := range f.Styles {
				if strings.EqualFold(s, style) {
					found = s
				}
			}
			if found == "" {
				return fail("style %q not available for %s (available: %s)", style, f.Name, strings.Join(f.Styles, ", "))
			}
			fc.Style = found
		}
		if size != 0 {
			fc.Size = size
		}
		if err := applyFont(fc); err != nil {
			return fail("%v", err)
		}
		fmt.Println("Switched Ghostty font to: " + describeFont(fc))
		return 0
	}

	themes := func() []*Theme { u, r := themeDirs(); return loadThemes(u, r) }()
	return pickLoop(themes, filterAll, false)
}

// applyFont persists the font, reloads Ghostty and syncs the Obsidian vaults.
func applyFont(fc FontConfig) error {
	if err := writeFontFile(fc); err != nil {
		return err
	}
	if os.Getenv("THEME_NO_RELOAD") == "" {
		reloadGhostty()
		if err := syncObsidianFont(defaultObsidianJSONPath(), fc); err != nil {
			fmt.Fprintf(os.Stderr, "theme: warning: obsidian sync: %v\n", err)
		}
	}
	return nil
}

func resolveTheme(all []*Theme, want string) *Theme {
	for _, t := range all {
		if t.Name == want {
			return t
		}
	}
	for _, t := range all {
		if strings.EqualFold(t.Name, want) {
			return t
		}
	}
	return nil
}

// apply persists the theme, pushes its colors to the terminal and reloads Ghostty.
func apply(t *Theme, stdoutIsTTY bool) error {
	if err := writeThemeFile(t.Name); err != nil {
		return err
	}
	if stdoutIsTTY {
		EmitOSC(os.Stdout, t)
	} else if tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
		EmitOSC(tty, t)
		tty.Close()
	}
	if os.Getenv("THEME_NO_RELOAD") == "" {
		reloadGhostty()
		syncMacOSAppearance(t.IsLight)
		if err := syncObsidian(defaultObsidianJSONPath(), t); err != nil {
			fmt.Fprintf(os.Stderr, "theme: warning: obsidian sync: %v\n", err)
		}
		if err := syncDiscord(defaultDiscordThemeDirs(), t); err != nil {
			fmt.Fprintf(os.Stderr, "theme: warning: discord sync: %v\n", err)
		}
	}
	return nil
}

// writeThemeFile atomically writes `theme = <name>` to <ghostty config dir>/theme.
func writeThemeFile(name string) error {
	dir := ghosttyConfigDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, "theme"), []byte("theme = "+name+"\n"))
}

// currentTheme returns the last `theme = ...` line from the theme file, else the main config.
func currentTheme() string {
	dir := ghosttyConfigDir()
	for _, f := range []string{"theme", "config"} {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		found := ""
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if ok && strings.TrimSpace(k) == "theme" {
				found = strings.TrimSpace(v)
			}
		}
		if found != "" {
			return found
		}
	}
	return ""
}

// reloadGhostty asks a running Ghostty (macOS) to reload its config in every terminal, then
// nudges attached herdr clients with SIGWINCH so they re-read the palette.
// Set THEME_NO_RELOAD=1 to skip.
func reloadGhostty() {
	if runtime.GOOS != "darwin" || os.Getenv("THEME_NO_RELOAD") != "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "pgrep", "-xiq", "ghostty").Run() != nil {
		return
	}
	script := `tell application "Ghostty"
  repeat with t in terminals
    perform action "reload_config" on t
  end repeat
end tell`
	exec.CommandContext(ctx, "osascript", "-e", script).Run()

	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,tty=,comm=,args=").Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] == "??" || filepath.Base(f[2]) != "herdr" {
			continue
		}
		if (len(f) > 3 && f[3] == "server") || (len(f) > 4 && f[4] == "server") {
			continue
		}
		if pid, err := strconv.Atoi(f[0]); err == nil {
			syscall.Kill(pid, syscall.SIGWINCH)
		}
	}
}
