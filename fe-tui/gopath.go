package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+l asks for a path and goes there, the way it does in a browser or a
// desktop file dialog. tab completes names as a shell does. A path that leads
// nowhere keeps the window open, so a typo is corrected instead of retyped.

// startGoPath opens the window, empty: a path is nearly always typed or pasted
// whole, and one without a leading / counts from the directory shown above it.
func (m *model) startGoPath() {
	m.startPrompt(modeGoPath, "from "+abbrevHome(m.cur().dir), "/path, ~/path or a name here…", "")
}

// resolvePath turns what was typed into an absolute path. It also takes what a
// paste tends to bring along: quotes around the path, or a file:// link.
func resolvePath(s, dir, home string) string {
	s = strings.TrimSpace(s)
	if n := len(s); n > 1 && (s[0] == '\'' || s[0] == '"') && s[n-1] == s[0] {
		s = s[1 : n-1]
	}
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			s = u.Path
		}
	}
	s = expandHome(s, home)
	if !filepath.IsAbs(s) {
		s = filepath.Join(dir, s)
	}
	return filepath.Clean(s)
}

func (m model) updateGoPath(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = "" // the last complaint was about the text being changed now
	switch msg.String() {
	case "esc":
		m.closeGoPath()
		return m, nil
	case "enter":
		return m.applyGoPath()
	case "tab":
		m.completePath()
		return m, nil
	}
	var cmd tea.Cmd
	m.ti, cmd = m.ti.Update(msg)
	return m, cmd
}

func (m *model) closeGoPath() {
	m.mode = modeBrowse
	m.ti.Blur()
}

// applyGoPath goes to a directory, or to a file's directory with the cursor on
// the file. In a file dialog a file is the answer itself, and in a save dialog
// so is a new name in an existing directory.
func (m model) applyGoPath() (tea.Model, tea.Cmd) {
	typed := strings.TrimSpace(m.ti.Value())
	if typed == "" {
		m.closeGoPath()
		return m, nil
	}
	home, _ := os.UserHomeDir()
	target := resolvePath(typed, m.cur().dir, home)
	info, err := os.Stat(target)

	if err == nil && info.IsDir() {
		if _, err := os.ReadDir(target); err != nil {
			m.setStatus(lvlErr, "Cannot read: %v", err)
			return m, nil
		}
		m.closeGoPath()
		m.gotoDir(target)
		return m, nil
	}

	if m.choosing() && m.choose.saveName != "" {
		parent, perr := os.Stat(filepath.Dir(target))
		switch {
		case err == nil:
			m.closeGoPath()
			m.confirmSave(target)
			return m, nil
		case os.IsNotExist(err) && perr == nil && parent.IsDir() && !strings.HasSuffix(typed, "/"):
			m.closeGoPath()
			return m.finishChoice([]string{target})
		}
	}

	if err != nil {
		if os.IsNotExist(err) {
			m.setStatus(lvlErr, "No such file or folder: %s", abbrevHome(target))
		} else {
			m.setStatus(lvlErr, "Cannot go there: %v", err)
		}
		return m, nil
	}

	m.closeGoPath()
	if m.choosing() && !m.choose.dirs {
		return m.finishChoice([]string{target})
	}
	p := m.cur()
	name := filepath.Base(target)
	if strings.HasPrefix(name, ".") {
		p.showDots = true // or the cursor would have no row to land on
	}
	m.gotoDir(filepath.Dir(target))
	p.cursorTo(name)
	return m, nil
}

// completePath is tab: it completes the last name in the path as far as the
// matches agree, and lists them when there is still a choice to make.
func (m *model) completePath() {
	val := m.ti.Value()
	if val == "~" {
		m.setGoPath("~/")
		return
	}
	cut := strings.LastIndex(val, "/") + 1
	head, part := val[:cut], val[cut:]

	home, _ := os.UserHomeDir()
	dir := m.cur().dir
	if head != "" {
		dir = resolvePath(head, dir, home)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		m.setStatus(lvlErr, "No such folder: %s", abbrevHome(dir))
		return
	}
	// An exact-case match wins; otherwise "down" may still mean Downloads.
	names := matchNames(entries, dir, part, func(n string) bool { return strings.HasPrefix(n, part) })
	if len(names) == 0 {
		low := strings.ToLower(part)
		names = matchNames(entries, dir, part, func(n string) bool { return strings.HasPrefix(strings.ToLower(n), low) })
	}
	switch len(names) {
	case 0:
		m.setStatus(lvlWarn, "Nothing here starts with '%s'", part)
		return
	case 1:
		m.setGoPath(head + names[0])
		return
	}
	if common := commonPrefix(names); len(common) >= len(part) {
		m.setGoPath(head + common)
	}
	m.setStatus(lvlInfo, "%s", truncate(strings.Join(names, "  "), m.width))
}

func (m *model) setGoPath(s string) {
	m.ti.SetValue(s)
	m.ti.CursorEnd()
}

// matchNames lists the entries of dir that match, directories with a trailing
// slash. Dotfiles are offered only once a dot has been typed.
func matchNames(entries []os.DirEntry, dir, part string, match func(string) bool) []string {
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !match(n) || strings.HasPrefix(n, ".") && !strings.HasPrefix(part, ".") {
			continue
		}
		// Stat, not e.IsDir: a link to a directory is walked into like one.
		if info, err := os.Stat(filepath.Join(dir, n)); err == nil && info.IsDir() {
			n += "/"
		}
		out = append(out, n)
	}
	return out
}

// commonPrefix is the longest start all names share, in whole characters.
func commonPrefix(names []string) string {
	p := []rune(names[0])
	for _, n := range names[1:] {
		r := []rune(n)
		i := 0
		for i < len(p) && i < len(r) && p[i] == r[i] {
			i++
		}
		p = p[:i]
	}
	return string(p)
}
