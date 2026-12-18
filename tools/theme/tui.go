package main

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

type colorFilter int

const (
	filterAll colorFilter = iota
	filterDark
	filterLight
)

func (f colorFilter) String() string { return [...]string{"All", "Dark", "Light"}[f] }

func (f colorFilter) allows(t *Theme) bool {
	switch f {
	case filterDark:
		return !t.IsLight
	case filterLight:
		return t.IsLight
	}
	return true
}

// ---- keys ----

type keyKind int

const (
	kRune keyKind = iota
	kUp
	kDown
	kPgUp
	kPgDn
	kHome
	kEnd
	kTab
	kEnter
	kEsc
	kCancel
	kBackspace
	kClearLine
	kDelWord
	kRandom
	kLeft
	kRight
	kSwitchFont
	kSwitchTheme
)

type key struct {
	kind keyKind
	r    rune
}

// parseKeys decodes one stdin read, which may hold several keypresses. A lone ESC byte is a
// standalone Esc; escape sequences arrive whole in a single read.
func parseKeys(b []byte) []key {
	var ks []key
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == 0x1b:
			if i+1 >= len(b) {
				ks = append(ks, key{kind: kEsc})
				i++
				continue
			}
			switch b[i+1] {
			case '[':
				j := i + 2
				for j < len(b) && b[j] < 0x40 {
					j++
				}
				if j >= len(b) {
					return ks
				}
				params := string(b[i+2 : j])
				switch b[j] {
				case 'A':
					ks = append(ks, key{kind: kUp})
				case 'B':
					ks = append(ks, key{kind: kDown})
				case 'C':
					ks = append(ks, key{kind: kRight})
				case 'D':
					ks = append(ks, key{kind: kLeft})
				case 'H':
					ks = append(ks, key{kind: kHome})
				case 'F':
					ks = append(ks, key{kind: kEnd})
				case '~':
					switch strings.SplitN(params, ";", 2)[0] {
					case "5":
						ks = append(ks, key{kind: kPgUp})
					case "6":
						ks = append(ks, key{kind: kPgDn})
					case "1", "7":
						ks = append(ks, key{kind: kHome})
					case "4", "8":
						ks = append(ks, key{kind: kEnd})
					}
				}
				i = j + 1
			case 'O':
				if i+2 >= len(b) {
					return ks
				}
				switch b[i+2] {
				case 'A':
					ks = append(ks, key{kind: kUp})
				case 'B':
					ks = append(ks, key{kind: kDown})
				case 'C':
					ks = append(ks, key{kind: kRight})
				case 'D':
					ks = append(ks, key{kind: kLeft})
				case 'H':
					ks = append(ks, key{kind: kHome})
				case 'F':
					ks = append(ks, key{kind: kEnd})
				}
				i += 3
			default:
				i += 2 // Alt+key, ignored
			}
		case c == 0x03:
			ks = append(ks, key{kind: kCancel})
			i++
		case c == '\r' || c == '\n':
			ks = append(ks, key{kind: kEnter})
			i++
		case c == '\t':
			ks = append(ks, key{kind: kTab})
			i++
		case c == 0x7f || c == 0x08:
			ks = append(ks, key{kind: kBackspace})
			i++
		case c == 0x10:
			ks = append(ks, key{kind: kUp})
			i++
		case c == 0x0e:
			ks = append(ks, key{kind: kDown})
			i++
		case c == 0x12:
			ks = append(ks, key{kind: kRandom})
			i++
		case c == 0x06:
			ks = append(ks, key{kind: kSwitchFont})
			i++
		case c == 0x14:
			ks = append(ks, key{kind: kSwitchTheme})
			i++
		case c == 0x15:
			ks = append(ks, key{kind: kClearLine})
			i++
		case c == 0x17:
			ks = append(ks, key{kind: kDelWord})
			i++
		case c < 0x20:
			i++
		default:
			r, n := utf8.DecodeRune(b[i:])
			if r != utf8.RuneError {
				ks = append(ks, key{kind: kRune, r: r})
			}
			i += n
		}
	}
	return ks
}

// ---- picker state ----

type picker struct {
	all      []*Theme
	filtered []*Theme
	filter   colorFilter
	query    string
	sel, top int
	current  string
	cols     int
	rows     int
}

func (p *picker) selected() *Theme {
	if p.sel < 0 || p.sel >= len(p.filtered) {
		return nil
	}
	return p.filtered[p.sel]
}

// refilter rebuilds the list for the current query and filter, keeping the highlighted theme
// if it is still present.
func (p *picker) refilter() {
	keep := p.selected()
	type scored struct {
		t     *Theme
		score int
	}
	var list []scored
	for _, t := range p.all {
		if !p.filter.allows(t) {
			continue
		}
		if ok, s := fuzzyMatch(p.query, t.Name); ok {
			list = append(list, scored{t, s})
		}
	}
	if p.query != "" {
		sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	}
	p.filtered = p.filtered[:0]
	for _, s := range list {
		p.filtered = append(p.filtered, s.t)
	}
	p.sel = 0
	if keep != nil && p.query == "" {
		for i, t := range p.filtered {
			if t == keep {
				p.sel = i
				break
			}
		}
	}
	p.top = 0
}

func (p *picker) listHeight() int { return max(p.rows-3, 1) }

func (p *picker) move(to int) {
	if len(p.filtered) == 0 {
		return
	}
	p.sel = min(max(to, 0), len(p.filtered)-1)
}

func (p *picker) fixScroll() {
	h := p.listHeight()
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+h {
		p.top = p.sel - h + 1
	}
	p.top = max(min(p.top, len(p.filtered)-h), 0)
}

type action int

const (
	actNone action = iota
	actAccept
	actCancel
	actSwitch // leave this picker for the other one
)

func (p *picker) handle(k key) action {
	switch k.kind {
	case kRune:
		p.query += string(k.r)
		p.refilter()
	case kBackspace:
		if p.query != "" {
			_, n := utf8.DecodeLastRuneInString(p.query)
			p.query = p.query[:len(p.query)-n]
			p.refilter()
		}
	case kClearLine:
		if p.query != "" {
			p.query = ""
			p.refilter()
		}
	case kDelWord:
		q := strings.TrimRight(p.query, " ")
		if i := strings.LastIndexByte(q, ' '); i >= 0 {
			q = q[:i+1]
		} else {
			q = ""
		}
		if q != p.query {
			p.query = q
			p.refilter()
		}
	case kUp:
		p.move(p.sel - 1)
	case kDown:
		p.move(p.sel + 1)
	case kPgUp:
		p.move(p.sel - p.listHeight())
	case kPgDn:
		p.move(p.sel + p.listHeight())
	case kHome:
		p.move(0)
	case kEnd:
		p.move(len(p.filtered) - 1)
	case kTab:
		p.filter = (p.filter + 1) % 3
		p.refilter()
	case kRandom:
		if n := len(p.filtered); n > 0 {
			p.sel = rand.IntN(n)
		}
	case kEnter:
		if p.selected() != nil {
			return actAccept
		}
	case kSwitchFont:
		return actSwitch
	case kEsc, kCancel:
		return actCancel
	}
	return actNone
}

// ---- rendering ----

func fgSeq(c RGB) string { return fmt.Sprintf("\033[38;2;%d;%d;%dm", c.R, c.G, c.B) }
func bgSeq(c RGB) string { return fmt.Sprintf("\033[48;2;%d;%d;%dm", c.R, c.G, c.B) }

const reset = "\033[0m"

// lineBuf builds one terminal row of exactly max visible columns. Styled segments reset back
// to base, and the row is padded with base-styled spaces.
type lineBuf struct {
	sb     strings.Builder
	w, max int
	base   string
}

func newLine(max int, base string) *lineBuf {
	l := &lineBuf{max: max, base: base}
	l.sb.WriteString(base)
	return l
}

func (l *lineBuf) add(style, text string) {
	if l.w >= l.max || text == "" {
		return
	}
	r := []rune(text)
	if l.w+len(r) > l.max {
		r = r[:l.max-l.w]
	}
	if style != "" {
		l.sb.WriteString(style)
	}
	l.sb.WriteString(string(r))
	l.w += len(r)
	if style != "" {
		l.sb.WriteString(reset)
		l.sb.WriteString(l.base)
	}
}

func (l *lineBuf) String() string {
	if l.w < l.max {
		l.sb.WriteString(strings.Repeat(" ", l.max-l.w))
	}
	l.sb.WriteString(reset)
	return l.sb.String()
}

// markup adds text where "{k}" switches to color k (see palette letters below) and "{/}"
// switches back to the foreground.
func (l *lineBuf) markup(text string, colors map[byte]string) {
	style, start := "", 0
	for i := 0; i+2 < len(text); i++ {
		if text[i] != '{' || text[i+2] != '}' {
			continue
		}
		next, ok := colors[text[i+1]]
		if text[i+1] == '/' {
			next, ok = "", true
		}
		if !ok {
			continue
		}
		l.add(style, text[start:i])
		style, start = next, i+3
		i += 2
	}
	l.add(style, text[start:])
}

var codeLines = []string{
	"{c}// config loader: parse, validate, apply{/}",
	"{k}package{/} main",
	"",
	"{k}type{/} {t}Config{/} {k}struct{/} { Name {t}string{/}; Retries {t}int{/} }",
	"{k}const{/} {n}MaxRetries{/} = {n}5{/}",
	"",
	"{k}func{/} {f}load{/}(path {t}string{/}) (*{t}Config{/}, {t}error{/}) {",
	"    raw, err := os.{f}ReadFile{/}(path)",
	"!    attempts := {n}0{/}",
	"    {k}for{/} attempts < {n}MaxRetries{/} {",
	"        {k}if{/} cfg, ok := {f}parse{/}(raw); ok { {k}return{/} cfg, {d}nil{/} }",
	"        fmt.{f}Println{/}({s}\"retry\"{/}, attempts)",
	"        attempts++",
	"    }",
	"    {k}return{/} {d}nil{/}, errors.{f}New{/}({s}\"gave up\"{/})@",
	"}",
}

func renderPreview(t *Theme, w, h int) []string {
	base := bgSeq(t.Bg) + fgSeq(t.Fg)
	col := map[byte]string{
		'k': fgSeq(t.Palette[5]), 'f': fgSeq(t.Palette[4]), 's': fgSeq(t.Palette[2]),
		'n': fgSeq(t.Palette[3]), 'e': fgSeq(t.Palette[1]), 't': fgSeq(t.Palette[6]),
		'c': fgSeq(t.Palette[8]), 'a': fgSeq(t.Palette[12]), 'b': fgSeq(t.Palette[10]),
		'd': fgSeq(t.Palette[11]),
	}
	var lines []string
	add := func(l *lineBuf) { lines = append(lines, l.String()) }
	line := func() *lineBuf { l := newLine(w, base); l.add("", "  "); return l }
	swatch := func(l *lineBuf, c RGB, label string) {
		l.add(fgSeq(t.Fg), "▏")
		l.add(bgSeq(c), "   ")
		l.add(fgSeq(t.Fg), "▕")
		l.add("", " "+label+" "+c.Hex()+"   ")
	}

	l := line()
	l.add("\033[1m", t.Name)
	l.add("", "  ("+t.Source+")")
	add(l)
	l = line()
	swatch(l, t.Bg, "bg ")
	swatch(l, t.Fg, "fg ")
	add(l)
	l = line()
	swatch(l, t.Cursor, "cur")
	swatch(l, t.SelBg, "sel")
	add(l)
	for _, row := range []struct {
		label string
		from  int
	}{{"Normal ", 0}, {"Bright ", 8}} {
		l = line()
		l.add("", row.label)
		for i := row.from; i < row.from+8; i++ {
			l.add(bgSeq(t.Palette[i]), "   ")
			l.add("", " ")
		}
		add(l)
	}
	add(line())

	for _, src := range codeLines {
		lb := base
		sel, cur := strings.HasPrefix(src, "!"), strings.HasSuffix(src, "@")
		src = strings.TrimSuffix(strings.TrimPrefix(src, "!"), "@")
		if sel {
			lb = bgSeq(t.SelBg) + fgSeq(t.SelFg)
		}
		l = newLine(w, lb)
		l.add("", "  ")
		l.markup(src, col)
		if cur {
			l.add(bgSeq(t.Cursor)+fgSeq(t.Bg), " ")
		}
		add(l)
	}
	add(line())

	rule := newLine(w, base)
	rule.add("", "  ")
	rule.add(col['c'], strings.Repeat("─", max(w-4, 0)))
	add(rule)
	l = line()
	l.markup("{b}~/dotfiles{/} {a}main{/} {n}*2{/} > {f}git status{/}", col)
	add(l)
	l = line()
	l.add(col['s'], "+ added:   tools/theme/main.go")
	add(l)
	l = line()
	l.add(col['e'], "- removed: bin/theme")
	add(l)
	l = line()
	l.markup("{s}OK{/} tests  {n}WARN{/} 2 lint  {e}ERR{/} 1 build", col)
	add(l)

	for len(lines) < h {
		add(newLine(w, base))
	}
	return lines[:h]
}

func (p *picker) leftPane(w int) []string {
	cw := max(w-1, 1) // one column of gap before the preview
	out := make([]string, 0, p.rows)
	pad := func(l *lineBuf) string { return l.String() + " " }

	l := newLine(cw, "")
	count := fmt.Sprintf("%d/%d", len(p.filtered), len(p.all))
	head := "Theme [" + p.filter.String() + "]"
	l.add("\033[1m", head)
	l.add("", strings.Repeat(" ", max(cw-len(head)-len(count), 1)))
	l.add("\033[2m", count)
	out = append(out, pad(l))

	l = newLine(cw, "")
	l.add("\033[1m", "> ")
	l.add("", p.query)
	l.add("\033[7m", " ")
	out = append(out, pad(l))

	h := p.listHeight()
	for i := 0; i < h; i++ {
		idx := p.top + i
		if idx >= len(p.filtered) {
			out = append(out, pad(newLine(cw, "")))
			continue
		}
		t := p.filtered[idx]
		base := ""
		if idx == p.sel {
			base = "\033[7m"
		}
		l = newLine(cw, base)
		mark := " "
		if t.Name == p.current {
			mark = "*"
		}
		l.add("", mark+" "+t.Name)
		if t.Source == "user" {
			l.add("", " (user)")
		}
		out = append(out, pad(l))
	}

	l = newLine(cw, "")
	hint := "Tab: filter  ^R: rand  ^F: font  Enter: apply"
	if cw < len(hint) {
		hint = "Tab: filter  ^R: rand  ^F: font"
	}
	l.add("\033[2m", hint)
	out = append(out, pad(l))
	return out[:p.rows]
}

func (p *picker) frame() []byte {
	p.fixScroll()
	lw := min(max(p.cols*40/100, 28), p.cols)
	rw := p.cols - lw
	left := p.leftPane(lw)
	var right []string
	if t := p.selected(); t != nil && rw > 0 {
		right = renderPreview(t, rw, p.rows)
	}
	var buf bytes.Buffer
	buf.WriteString("\033[H")
	for i := 0; i < p.rows; i++ {
		if i > 0 {
			buf.WriteString("\r\n")
		}
		buf.WriteString(left[i])
		if right != nil {
			buf.WriteString(right[i])
		} else if rw > 0 {
			buf.WriteString(strings.Repeat(" ", rw))
		}
	}
	return buf.Bytes()
}

var (
	keyOnce sync.Once
	keyCh   chan []key
)

// stdinKeys returns the process-wide key channel. The reader goroutine is started once so a
// picker that exits never leaves a stale reader behind to swallow the next picker's keys.
func stdinKeys() chan []key {
	keyOnce.Do(func() {
		keyCh = make(chan []key, 64)
		go func() {
			buf := make([]byte, 32)
			for {
				n, err := os.Stdin.Read(buf)
				if err != nil || n == 0 {
					keyCh <- []key{{kind: kCancel}}
					return
				}
				if ks := parseKeys(buf[:n]); len(ks) > 0 {
					keyCh <- ks
				}
			}
		}()
	})
	return keyCh
}

// runTUI runs the picker. It returns the chosen theme, or nil if cancelled. If the user
// pressed Ctrl+F it restores any live preview and returns (nil, true, nil) so the caller can
// open the font picker. Only this loop writes to stdout, one buffered write per frame.
func runTUI(all []*Theme, filter colorFilter, current string) (chosen *Theme, switchToFont bool, err error) {
	fd := int(os.Stdin.Fd())
	cols, rows, err := GetSize(int(os.Stdout.Fd()))
	if err != nil || cols == 0 || rows == 0 {
		return nil, false, errors.New("the interactive picker needs a terminal")
	}
	state, err := MakeRaw(fd)
	if err != nil {
		return nil, false, errors.New("the interactive picker needs a terminal")
	}

	orig := resolveTheme(all, current)

	os.Stdout.WriteString("\033[?1049h\033[?25l")
	defer func() {
		os.Stdout.WriteString("\033[?25h\033[?1049l")
		Restore(fd, state)
	}()

	p := &picker{all: all, filter: filter, current: current, cols: cols, rows: rows}
	p.refilter()
	if orig != nil {
		for i, t := range p.filtered {
			if t == orig {
				p.sel = i
				break
			}
		}
	}

	keyCh := stdinKeys()
	winchCh := make(chan os.Signal, 1)
	signal.Notify(winchCh, syscall.SIGWINCH)
	termCh := make(chan os.Signal, 1)
	signal.Notify(termCh, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(winchCh)
	defer signal.Stop(termCh)

	const debounce = 90 * time.Millisecond
	timer := time.NewTimer(debounce)
	armed := true
	disarm := func() {
		if armed && !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		armed = false
	}
	rearm := func() { disarm(); timer.Reset(debounce); armed = true }
	disarm() // nothing to preview until the selection changes
	didLivePreview := false

	cancel := func() {
		if didLivePreview {
			EmitOSC(os.Stdout, orig)
		}
	}

	last := p.selected()
	for {
		os.Stdout.Write(p.frame())
		var act action
		select {
		case ks := <-keyCh:
			batch := ks
		drain:
			for {
				select {
				case more := <-keyCh:
					batch = append(batch, more...)
				default:
					break drain
				}
			}
			for _, k := range batch {
				if act = p.handle(k); act != actNone {
					break
				}
			}
		case <-winchCh:
			if c, r, err := GetSize(int(os.Stdout.Fd())); err == nil && c > 0 && r > 0 {
				p.cols, p.rows = c, r
			}
		case <-termCh:
			act = actCancel
		case <-timer.C:
			armed = false
			if t := p.selected(); t != nil {
				EmitOSC(os.Stdout, t)
				didLivePreview = true
			}
		}
		switch act {
		case actAccept:
			return p.selected(), false, nil
		case actCancel:
			cancel()
			return nil, false, nil
		case actSwitch:
			cancel()
			return nil, true, nil
		}
		if cur := p.selected(); cur != last {
			last = cur
			rearm()
		}
	}
}

// ---- font picker ----

const (
	minFontSize = 8
	maxFontSize = 36
)

type fontPicker struct {
	all       []FontFamily
	filtered  []*FontFamily
	query     string
	sel, top  int
	current   string
	style     string // active style for the selected family
	preferred string // style to carry across family changes
	size      int
	cols      int
	rows      int
}

func (p *fontPicker) selected() *FontFamily {
	if p.sel < 0 || p.sel >= len(p.filtered) {
		return nil
	}
	return p.filtered[p.sel]
}

func (p *fontPicker) config() FontConfig {
	f := p.selected()
	if f == nil {
		return FontConfig{}
	}
	return FontConfig{Family: f.Name, Style: p.style, Size: p.size}
}

func (p *fontPicker) refilter() {
	keep := p.selected()
	type scored struct {
		f     *FontFamily
		score int
	}
	var list []scored
	for i := range p.all {
		if ok, s := fuzzyMatch(p.query, p.all[i].Name); ok {
			list = append(list, scored{&p.all[i], s})
		}
	}
	if p.query != "" {
		sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	}
	p.filtered = p.filtered[:0]
	for _, s := range list {
		p.filtered = append(p.filtered, s.f)
	}
	p.sel = 0
	if keep != nil && p.query == "" {
		for i, f := range p.filtered {
			if f == keep {
				p.sel = i
				break
			}
		}
	}
	p.top = 0
	p.syncStyle(keep)
}

// syncStyle re-picks the active style when the selected family has changed.
func (p *fontPicker) syncStyle(prev *FontFamily) {
	if f := p.selected(); f != nil && f != prev {
		p.style = pickStyle(f, p.preferred)
	}
}

func (p *fontPicker) listHeight() int { return max(p.rows-3, 1) }

func (p *fontPicker) move(to int) {
	if len(p.filtered) == 0 {
		return
	}
	prev := p.selected()
	p.sel = min(max(to, 0), len(p.filtered)-1)
	p.syncStyle(prev)
}

func (p *fontPicker) fixScroll() {
	h := p.listHeight()
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+h {
		p.top = p.sel - h + 1
	}
	p.top = max(min(p.top, len(p.filtered)-h), 0)
}

func (p *fontPicker) handle(k key) action {
	switch k.kind {
	case kRune:
		p.query += string(k.r)
		p.refilter()
	case kBackspace:
		if p.query != "" {
			_, n := utf8.DecodeLastRuneInString(p.query)
			p.query = p.query[:len(p.query)-n]
			p.refilter()
		}
	case kClearLine:
		if p.query != "" {
			p.query = ""
			p.refilter()
		}
	case kDelWord:
		q := strings.TrimRight(p.query, " ")
		if i := strings.LastIndexByte(q, ' '); i >= 0 {
			q = q[:i+1]
		} else {
			q = ""
		}
		if q != p.query {
			p.query = q
			p.refilter()
		}
	case kUp:
		p.move(p.sel - 1)
	case kDown:
		p.move(p.sel + 1)
	case kPgUp:
		p.move(p.sel - p.listHeight())
	case kPgDn:
		p.move(p.sel + p.listHeight())
	case kHome:
		p.move(0)
	case kEnd:
		p.move(len(p.filtered) - 1)
	case kTab:
		if f := p.selected(); f != nil && len(f.Styles) > 0 {
			idx := 0
			for i, s := range f.Styles {
				if s == p.style {
					idx = i
				}
			}
			p.style = f.Styles[(idx+1)%len(f.Styles)]
			p.preferred = p.style
		}
	case kLeft:
		p.size = max(p.size-1, minFontSize)
	case kRight:
		p.size = min(p.size+1, maxFontSize)
	case kEnter:
		if p.selected() != nil {
			return actAccept
		}
	case kSwitchTheme:
		return actSwitch
	case kEsc, kCancel:
		return actCancel
	}
	return actNone
}

func (p *fontPicker) leftPane(w int) []string {
	cw := max(w-1, 1)
	out := make([]string, 0, p.rows)
	pad := func(l *lineBuf) string { return l.String() + " " }

	l := newLine(cw, "")
	count := fmt.Sprintf("%d/%d", len(p.filtered), len(p.all))
	l.add("\033[1m", "Font")
	l.add("", strings.Repeat(" ", max(cw-len("Font")-len(count), 1)))
	l.add("\033[2m", count)
	out = append(out, pad(l))

	l = newLine(cw, "")
	l.add("\033[1m", "> ")
	l.add("", p.query)
	l.add("\033[7m", " ")
	out = append(out, pad(l))

	h := p.listHeight()
	for i := 0; i < h; i++ {
		idx := p.top + i
		if idx >= len(p.filtered) {
			out = append(out, pad(newLine(cw, "")))
			continue
		}
		f := p.filtered[idx]
		base := ""
		if idx == p.sel {
			base = "\033[7m"
		}
		l = newLine(cw, base)
		mark := " "
		if f.Name == p.current {
			mark = "*"
		}
		l.add("", mark+" "+f.Name)
		out = append(out, pad(l))
	}

	l = newLine(cw, "")
	hint := "Tab: style  \u2190/\u2192: size  ^T: theme  Enter: apply"
	if cw < len([]rune(hint)) {
		hint = "Tab: style  \u2190/\u2192: size  ^T: theme"
	}
	l.add("\033[2m", hint)
	out = append(out, pad(l))
	return out[:p.rows]
}

// renderFontPreview renders the right pane: family, active style and size, available styles,
// and a typography specimen. Every row is exactly w visible columns; there are exactly h rows.
func renderFontPreview(f *FontFamily, style string, size int, w, h int) []string {
	var lines []string
	add := func(l *lineBuf) { lines = append(lines, l.String()) }
	line := func() *lineBuf { l := newLine(w, ""); l.add("", "  "); return l }
	if f != nil {
		l := line()
		l.add("\033[1m", f.Name)
		add(l)
		l = line()
		l.add("\033[2m", fmt.Sprintf("%s \u00b7 %dpt", style, size))
		add(l)
		l = line()
		l.add("\033[2m", "Styles: ")
		for _, s := range f.Styles {
			if s == style {
				l.add("\033[7m", " "+s+" ")
			} else {
				l.add("", " "+s+" ")
			}
		}
		add(l)
		add(line())
		for _, sp := range []struct{ sty, text string }{
			{"", "Regular      The quick brown fox jumps over the lazy dog"},
			{"\033[1m", "Bold         The quick brown fox jumps over the lazy dog"},
			{"\033[3m", "Italic       The quick brown fox jumps over the lazy dog"},
			{"\033[1;3m", "Bold Italic  The quick brown fox jumps over the lazy dog"},
		} {
			l = line()
			l.add(sp.sty, sp.text)
			add(l)
		}
		add(line())
		l = line()
		l.add("\033[2m", "Ambiguous")
		add(l)
		l = line()
		l.add("", "0O o1lI | !i {} [] () <>")
		add(l)
		add(line())
		l = line()
		l.add("\033[2m", "Ligatures")
		add(l)
		l = line()
		l.add("", "-> => != == === <= >= := :: |> && || ...")
		add(l)
		add(line())
		for _, c := range []string{
			"func load(path string) (*Config, error) {",
			"    raw, err := os.ReadFile(path)",
			"    if err != nil || len(raw) == 0 {",
			"        return nil, fmt.Errorf(\"load %q: %w\", path, err)",
			"    }",
			"    return parse(raw), nil // 0x1F != 31?",
			"}",
		} {
			l = line()
			l.add("", c)
			add(l)
		}
	}
	for len(lines) < h {
		add(newLine(w, ""))
	}
	return lines[:h]
}

func (p *fontPicker) frame() []byte {
	p.fixScroll()
	lw := min(max(p.cols*40/100, 28), p.cols)
	rw := p.cols - lw
	left := p.leftPane(lw)
	var right []string
	if rw > 0 {
		right = renderFontPreview(p.selected(), p.style, p.size, rw, p.rows)
	}
	var buf bytes.Buffer
	buf.WriteString("\033[H")
	for i := 0; i < p.rows; i++ {
		if i > 0 {
			buf.WriteString("\r\n")
		}
		buf.WriteString(left[i])
		if right != nil {
			buf.WriteString(right[i])
		}
	}
	return buf.Bytes()
}

// runFontTUI runs the font picker. It returns the chosen font, or nil if cancelled. Ctrl+T
// returns (nil, true, nil) so the caller can open the theme picker. onPreview is called
// (debounced) whenever the family, style or size changes; the caller restores the original
// font on cancel or switch.
func runFontTUI(all []FontFamily, cur FontConfig, onPreview func(FontConfig)) (chosen *FontConfig, switchToTheme bool, err error) {
	fd := int(os.Stdin.Fd())
	cols, rows, err := GetSize(int(os.Stdout.Fd()))
	if err != nil || cols == 0 || rows == 0 {
		return nil, false, errors.New("the interactive picker needs a terminal")
	}
	state, err := MakeRaw(fd)
	if err != nil {
		return nil, false, errors.New("the interactive picker needs a terminal")
	}
	os.Stdout.WriteString("\033[?1049h\033[?25l")
	defer func() {
		os.Stdout.WriteString("\033[?25h\033[?1049l")
		Restore(fd, state)
	}()

	size := min(max(cur.Size, minFontSize), maxFontSize)
	p := &fontPicker{all: all, current: cur.Family, preferred: cur.Style, size: size, cols: cols, rows: rows}
	p.refilter()
	if f := resolveFont(all, cur.Family); f != nil {
		for i, g := range p.filtered {
			if g.Name == f.Name {
				p.sel = i
				break
			}
		}
		p.style = pickStyle(f, cur.Style)
	}

	keyCh := stdinKeys()
	winchCh := make(chan os.Signal, 1)
	signal.Notify(winchCh, syscall.SIGWINCH)
	termCh := make(chan os.Signal, 1)
	signal.Notify(termCh, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(winchCh)
	defer signal.Stop(termCh)

	const debounce = 150 * time.Millisecond
	timer := time.NewTimer(debounce)
	armed := true
	disarm := func() {
		if armed && !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		armed = false
	}
	rearm := func() { disarm(); timer.Reset(debounce); armed = true }
	disarm()

	last := p.config()
	for {
		os.Stdout.Write(p.frame())
		var act action
		select {
		case ks := <-keyCh:
			batch := ks
		drain:
			for {
				select {
				case more := <-keyCh:
					batch = append(batch, more...)
				default:
					break drain
				}
			}
			for _, k := range batch {
				if act = p.handle(k); act != actNone {
					break
				}
			}
		case <-winchCh:
			if c, r, err := GetSize(int(os.Stdout.Fd())); err == nil && c > 0 && r > 0 {
				p.cols, p.rows = c, r
			}
		case <-termCh:
			act = actCancel
		case <-timer.C:
			armed = false
			if fc := p.config(); fc.Family != "" && onPreview != nil {
				onPreview(fc)
			}
		}
		switch act {
		case actAccept:
			fc := p.config()
			return &fc, false, nil
		case actCancel:
			return nil, false, nil
		case actSwitch:
			return nil, true, nil
		}
		if fc := p.config(); fc != last {
			last = fc
			rearm()
		}
	}
}
