package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

var (
	keyCtrlL = tea.KeyMsg{Type: tea.KeyCtrlL}
	keyTab   = tea.KeyMsg{Type: tea.KeyTab}
)

// sendKeys drives keys through the top-level Update, across modes.
func sendKeys(t *testing.T, m model, keys ...tea.KeyMsg) (model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		var tm tea.Model
		tm, cmd = m.Update(k)
		m = tm.(model)
	}
	return m, cmd
}

func pasted(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}
}

// goTree adds folders and files to the model's directory.
func goTree(t *testing.T, dir string) {
	t.Helper()
	for _, d := range []string{"Projects/alpha", "Projects/alpine", "Projects/with space", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"Projects/notes.md", "Projects/.dotfile"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolvePath(t *testing.T) {
	for in, want := range map[string]string{
		"/data/x/":                "/data/x",
		"sub/a":                   "/cwd/sub/a",
		"..":                      "/",
		"~":                       "/home/me",
		"~/Downloads":             "/home/me/Downloads",
		"  '/a b/c'  ":            "/a b/c",
		"file:///a%20b/%C4%8D.md": "/a b/č.md",
	} {
		if got := resolvePath(in, "/cwd", "/home/me"); got != want {
			t.Errorf("resolvePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGoPathToFolderAndFile(t *testing.T) {
	m, dir := promptModel(t)
	goTree(t, dir)
	proj := filepath.Join(dir, "Projects")

	m, _ = sendKeys(t, m, keyCtrlL)
	if m.mode != modeGoPath || !strings.Contains(strip(m.View()), "go to path") {
		t.Fatalf("ctrl+l did not open the window (mode %v)", m.mode)
	}
	m, _ = sendKeys(t, m, pasted(proj), keyEnter)
	if m.mode != modeBrowse || m.cur().dir != proj {
		t.Fatalf("dir = %s, mode %v", m.cur().dir, m.mode)
	}
	// Relative, and a file: the cursor lands on it, dotfiles included.
	for _, f := range []string{"notes.md", ".dotfile"} {
		m, _ = sendKeys(t, m, keyCtrlL, pasted(f), keyEnter)
		if r, ok := m.cur().current(); !ok || r.name != f || m.cur().dir != proj {
			t.Errorf("cursor on %q in %s, want %s", r.name, m.cur().dir, f)
		}
	}
}

func TestGoPathTypoKeepsTheWindow(t *testing.T) {
	m, dir := promptModel(t)
	m, _ = sendKeys(t, m, keyCtrlL, pasted("/no/such/place"), keyEnter)
	if m.mode != modeGoPath || m.ti.Value() != "/no/such/place" {
		t.Fatalf("mode %v value %q, want the text kept", m.mode, m.ti.Value())
	}
	if !strings.Contains(strip(m.View()), "No such file or folder") {
		t.Error("nothing on screen says what is wrong")
	}
	m, _ = sendKeys(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeBrowse || m.cur().dir != dir || m.status != "" {
		t.Errorf("esc: mode %v dir %s status %q", m.mode, m.cur().dir, m.status)
	}
}

func TestGoPathCompletes(t *testing.T) {
	m, dir := promptModel(t)
	goTree(t, dir)
	for _, c := range []struct{ in, want, status string }{
		{"Pro", "Projects/", ""},
		{"pro", "Projects/", ""},
		{"Projects/al", "Projects/alp", "alpha/  alpine/"},
		{"Projects/alph", "Projects/alpha/", ""},
		{"Projects/w", "Projects/with space/", ""},
		{"Projects/n", "Projects/notes.md", ""},
		{".h", ".hidden/", ""},
		{"~", "~/", ""},
		{"zzz", "zzz", "starts with"},
		{dir + "/Pro", dir + "/Projects/", ""},
	} {
		mm, _ := sendKeys(t, m, keyCtrlL, pasted(c.in), keyTab)
		if got := mm.ti.Value(); got != c.want {
			t.Errorf("tab on %q = %q, want %q", c.in, got, c.want)
		}
		if !strings.Contains(mm.status, c.status) || c.status == "" && mm.status != "" {
			t.Errorf("tab on %q: status %q, want %q", c.in, mm.status, c.status)
		}
	}
}

func TestGoPathAnswersDialogs(t *testing.T) {
	m, dir := chooserModel(t, chooser{})
	m, cmd := sendKeys(t, m, keyCtrlL, pasted(filepath.Join(dir, "b.txt")), keyEnter)
	if cmd == nil || answer(t, m) != filepath.Join(dir, "b.txt")+"\n" {
		t.Errorf("open: answer %q", answer(t, m))
	}

	// Save: a folder is gone to, a new name is the answer, an old one asks.
	m, dir = chooserModel(t, chooser{saveName: "x.pdf"})
	goTree(t, dir)
	m, _ = sendKeys(t, m, keyCtrlL, pasted("Projects/"), keyEnter)
	if m.cur().dir != filepath.Join(dir, "Projects") || answer(t, m) != "" {
		t.Fatalf("save: dir %s answer %q", m.cur().dir, answer(t, m))
	}
	asked, _ := sendKeys(t, m, keyCtrlL, pasted("notes.md"), keyEnter)
	if asked.mode != modeConfirm || answer(t, asked) != "" {
		t.Errorf("save over a file should ask, mode %v", asked.mode)
	}
	bad, _ := sendKeys(t, m, keyCtrlL, pasted("nowhere/y.pdf"), keyEnter)
	if bad.mode != modeGoPath || answer(t, bad) != "" {
		t.Errorf("save into a missing folder: mode %v", bad.mode)
	}
	m, _ = sendKeys(t, m, keyCtrlL, pasted("y.pdf"), keyEnter)
	if got, want := answer(t, m), filepath.Join(dir, "Projects", "y.pdf")+"\n"; got != want {
		t.Errorf("save: answer %q, want %q", got, want)
	}

	// Folder: a file cannot answer it.
	m, dir = chooserModel(t, chooser{dirs: true})
	m, _ = sendKeys(t, m, keyCtrlL, pasted("b.txt"), keyEnter)
	if answer(t, m) != "" || m.cur().dir != dir {
		t.Errorf("folder dialog: answer %q", answer(t, m))
	}
}
