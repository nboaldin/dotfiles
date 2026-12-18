// Command theme switches the Ghostty theme.
//
// It writes `theme = <name>` to ~/.config/ghostty/theme, which the main Ghostty config pulls
// in with `config-file = ?theme`.
package main

import (
	"context"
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

Options:
  -d, --dark          only dark themes
  -l, --light         only light themes
  -r, --random        apply a random theme and print its name
      --list          print theme names, one per line
  -c, --current       print the active theme name
  -h, --help          show this help

Switching also syncs macOS light/dark mode and the Obsidian vaults' terminal-theme snippet.
Set THEME_NO_RELOAD=1 to skip reloads and syncs.
`

func main() { os.Exit(run(os.Args[1:])) }

func fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "theme: "+format+"\n", a...)
	return 1
}

func run(args []string) int {
	filter := filterAll
	mode := "pick"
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

	t, err := runTUI(all, filter, currentTheme())
	if err != nil {
		return fail("%v", err)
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
