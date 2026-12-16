package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type mode int

const (
	modeBrowse mode = iota
	modeFilter
	modeRename
	modeCreate
	modeOpenWith
	modeArchive
	modeConfirm
	modePicker
	modeDrives
	modePalette
	modeProps
	modeSaveAs // the chooser's save-as name; see chooser.go
	modeGoPath // a path to go to; see gopath.go
)

type confirmKind int

const (
	confirmDelete confirmKind = iota
	confirmPaste
	confirmSave
)

type pickerKind int

const (
	pickFind pickerKind = iota
	pickBookmarks
	pickOpenWith
	pickCopy
	pickZoxide
)

const (
	lvlInfo = iota
	lvlWarn
	lvlErr
)

// row is one displayed line (a directory entry or the synthetic ".." parent).
type row struct {
	label    string
	name     string
	isDir    bool
	isLink   bool
	isParent bool // ".." and the isHere row: not an entry, so never acted on
	isHere   bool // a file dialog's first row, which answers with this directory
	size     int64
	modTime  time.Time
}

// editFinishedMsg is returned after an external editor (nvim) exits.
type editFinishedMsg struct{ err error }

// copyTickMsg redraws the status line while a background copy runs. Like the
// refresh poll it carries nothing: what the numbers are is a question for the
// moment it lands, read from the shared copyProgress.
type copyTickMsg struct{}

// copyResultMsg reports the outcome of a finished background copy/move back to
// the update loop. err is nil on success; the run is also over when it is the
// user's own cancel.
type copyResultMsg struct {
	err error
}

// pane holds the browse state for one directory view: its listing, cursor,
// scroll offset, sort/visibility flags, and its own render box (width/height).
// The app shows two panes side by side, commander-style, unless it is down
// to one (see model.single).
type pane struct {
	dir     string
	allRows []row
	rows    []row
	cursor  int
	top     int
	width   int
	height  int

	// stamp is the directory's mtime as of the last read. The refresh poll
	// compares against it to decide the pane has gone stale; see watch.go.
	stamp time.Time

	sortMode sortMode
	showDirs bool
	showDots bool

	// here labels the row above ".." that answers a file dialog with the
	// directory being shown; "" means there is none. See chooser.go.
	here string

	// Multi-selection. marked holds the names of entries picked with space (or
	// committed from a visual range); visual/anchor describe a live vim-style
	// linewise selection that follows the cursor until it is committed or
	// cancelled. Both are per-directory and reset when the pane moves.
	marked map[string]bool
	visual bool
	anchor int
}

type model struct {
	panes  [2]pane
	active int // 0 = left, 1 = right

	// single hides the inactive pane and gives the active one the whole
	// width. The hidden pane keeps its state, so w brings it back as it was.
	single bool

	// Set when fe runs as a file dialog (--choose); see chooser.go.
	choose *chooser

	width  int
	height int

	mode mode
	ti   textinput.Model

	// What the open prompt window is acting on ("renaming 'notes.md'"), shown
	// above its input. Set whenever a prompt starts.
	promptSubject string

	// The entry the cursor sat on when the filter opened, so a filter that
	// matched nothing can put it back. Empty means the ".." row, which is
	// always first and so needs no name.
	filterOrigin string

	confirmKind  confirmKind
	confirmPaths []string
	confirmMsg   string

	// The open properties window, nil when there is none. It owns the
	// background walk that adds a directory up, so closing it stops the walk.
	props *props

	clip     *clipEntry
	status   string
	statusLv int
	showHelp bool
	helpTop  int // first visible row of the help window, when it scrolls

	// ticks counts the refresh polls, so that every fullEvery-th one can
	// re-read the panes whether or not they look changed. See watch.go.
	ticks int

	// The chord waiting for its second key ("g"), empty when none is. whichKey
	// says its window is up; chordGen dates the window ticks, so one left over
	// from a chord that has already been answered can be told apart from the
	// tick belonging to the chord pending now.
	pending  string
	whichKey bool
	chordGen int

	// The goto chord's destinations. startDir is where fe was launched,
	// which the left pane opens on and `g .` returns to.
	startDir string
	gotos    []gotoTarget

	pickerKind   pickerKind
	pickerTitle  string
	pickerAll    []string
	pickerRows   []int
	pickerCursor int
	pickerTop    int

	// The command palette (:). paletteRows holds the indices into commandSet
	// that match what has been typed.
	paletteRows   []int
	paletteCursor int
	paletteTop    int

	openWith        []app
	openWithTargets []string

	copyItems []copyChoice

	// External-drives window (M). driveBusy is non-empty while a mount,
	// unmount or eject is running, which also locks out its keys.
	drives      []drive
	driveCursor int
	driveBusy   string
	driveNote   string
	driveNoteLv int

	// Set after an unmount or eject failed with "target is busy": the drive
	// to retry, whether the retry should eject, and the processes holding it.
	// While this is set the window offers a forced (lazy) unmount.
	driveStuck   *drive
	driveStuckOp string // "unmount" or "eject" — what to retry with force
	driveHolders []holder

	// A background copy/move is running when copyBusy is set. copyVerb is what
	// the status line calls it ("copy"/"move"); copyAfter folds the finished
	// run back into the model, taking the model as an argument rather than
	// capturing it, since the value that exists when the run starts is stale
	// by the time it ends.
	copyBusy  *copyProgress
	copyVerb  string
	copyAfter func(model, copyOutcome) model
}

// copyRequest is one copy/move batch: what to copy or move, where to, and
// whether it moves. transfer and paste each build one to hand to the
// background runner.
type copyRequest struct {
	paths  []string
	dstDir string
	move   bool
}

// copyOutcome is what the completion of a background copy knows about how the
// run went: the error (nil on success), the entry it failed on, and how many
// top-level entries were fully processed.
type copyOutcome struct {
	err  error
	name string
	done int
}

// copyProgress is a background copy/move in progress, shared between the
// goroutine doing the copying and the status line reading it. Everything
// behind the mutex is written by the copy and read by the render, so both
// sides take it.
type copyProgress struct {
	mu         sync.Mutex
	current    string // current entry being copied
	totalFiles int    // top-level entries in the batch
	doneFiles  int    // top-level entries fully processed
	bytesDone  int64
	totalBytes int64
	done       bool
	cancel     chan struct{}
	err        error
}

// copyState is a copy of a run's numbers, taken under the lock so the status
// line works from one consistent moment (same shape as props' scanState).
type copyState struct {
	current    string
	totalFiles int
	doneFiles  int
	bytesDone  int64
	totalBytes int64
	done       bool
}

// errCopyCancelled marks a run stopped by the user, as opposed to one that
// failed for a reason worth reporting.
var errCopyCancelled = errors.New("copy cancelled")

// state takes a consistent snapshot of the run.
func (cp *copyProgress) state() copyState {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return copyState{
		current:    cp.current,
		totalFiles: cp.totalFiles,
		doneFiles:  cp.doneFiles,
		bytesDone:  cp.bytesDone,
		totalBytes: cp.totalBytes,
		done:       cp.done,
	}
}

func (cp *copyProgress) setCurrent(name string) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.current = name
}

func (cp *copyProgress) addBytes(n int64) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.bytesDone += n
}

func (cp *copyProgress) addDone() {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.doneFiles++
}

// finish marks the run over and records how it ended, so the update loop stops
// ticking once the result message lands.
func (cp *copyProgress) finish(err error) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.err = err
	cp.done = true
}

// stop asks the running copy to stop. It is safe to call more than once,
// since closing an already-closed channel panics.
func (cp *copyProgress) stop() {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	select {
	case <-cp.cancel:
	default:
		close(cp.cancel)
	}
}

// cancelled reports whether the copy has been asked to stop.
func (cp *copyProgress) cancelled() bool {
	select {
	case <-cp.cancel:
		return true
	default:
		return false
	}
}

func newModel(dir string) model {
	ti := textinput.New()
	ti.Prompt = "/ "
	m := model{ti: ti, startDir: dir, gotos: gotoTargets()}
	for i := range m.panes {
		m.panes[i] = pane{
			dir:      dir,
			showDirs: true,
			showDots: false,
			sortMode: sortName,
		}
		m.panes[i].reload("")
	}
	return m
}

// cur returns the active pane; other returns the inactive one.
func (m *model) cur() *pane   { return &m.panes[m.active] }
func (m *model) other() *pane { return &m.panes[1-m.active] }

// filterQuery is the live filter text, but only while in filter mode; otherwise
// the empty string (no filtering). The filter always targets the active pane.
func (m *model) filterQuery() string {
	if m.mode == modeFilter {
		return m.ti.Value()
	}
	return ""
}

func (m *model) setStatus(lv int, format string, a ...any) {
	m.status = fmt.Sprintf(format, a...)
	m.statusLv = lv
}

// reload re-reads the active pane's directory (surfacing read errors as status).
func (m *model) reload() {
	if err := m.cur().reload(m.filterQuery()); err != nil {
		m.setStatus(lvlErr, "Cannot read: %v", err)
	}
}

// applyView recomputes the active pane's visible rows for the current filter.
func (m *model) applyView() {
	m.cur().applyView(m.filterQuery())
}

// enterDir descends the active pane into path.
func (m *model) enterDir(path string) {
	if err := m.cur().enterDir(path, m.filterQuery()); err != nil {
		m.setStatus(lvlErr, "Cannot read: %v", err)
	}
}

// goParent moves the active pane up to its parent directory.
func (m *model) goParent() {
	if err := m.cur().goParent(m.filterQuery()); err != nil {
		m.setStatus(lvlErr, "Cannot read: %v", err)
	}
}

// reload re-reads the pane's directory and rebuilds its row list, applying the
// given filter query ("" = no filter). Returns any read error.
func (p *pane) reload(filter string) error {
	// Stamped before the read, not after: an entry created while listDir is
	// running leaves a directory newer than the stamp, so the next poll picks
	// it up. Stamping afterwards would swallow that write instead.
	p.stamp = dirStamp(p.dir)
	entries, err := listDir(p.dir, p.sortMode, p.showDirs, p.showDots)
	if err != nil {
		entries = nil
	}
	p.allRows = make([]row, 0, len(entries)+2)
	if p.here != "" {
		p.allRows = append(p.allRows, row{label: p.here, isParent: true, isHere: true})
	}
	p.allRows = append(p.allRows, row{label: "..", isParent: true})
	for _, e := range entries {
		label := e.name
		if e.isDir {
			label += "/"
		}
		p.allRows = append(p.allRows, row{
			label:   label,
			name:    e.name,
			isDir:   e.isDir,
			isLink:  e.isLink,
			size:    e.size,
			modTime: e.modTime,
		})
	}
	p.applyView(filter)
	return err
}

// applyView recomputes p.rows from p.allRows, keeping only entries that match
// the filter query (empty query = show everything), then clamps cursor/scroll.
func (p *pane) applyView(filter string) {
	if filter != "" {
		var kept []row
		for _, r := range p.allRows {
			if r.isParent {
				continue
			}
			if fuzzyMatch(filter, r.name) {
				kept = append(kept, r)
			}
		}
		p.rows = kept
	} else {
		p.rows = p.allRows
	}
	p.clamp()
}

func (p *pane) clamp() {
	if p.cursor >= len(p.rows) {
		p.cursor = len(p.rows) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	p.clampScroll()
}

func (p *pane) clampScroll() {
	h := p.listHeight()
	if p.cursor < p.top {
		p.top = p.cursor
	}
	if p.cursor >= p.top+h {
		p.top = p.cursor - h + 1
	}
	if p.top < 0 {
		p.top = 0
	}
}

func (p *pane) listHeight() int {
	h := p.height - 2 // header + footer
	if h < 1 {
		h = 1
	}
	return h
}

func (p *pane) cursorTo(name string) {
	for i, r := range p.rows {
		if r.name == name {
			p.cursor = i
			p.clampScroll()
			return
		}
	}
}

func (p *pane) enterDir(path, filter string) error {
	p.dir = path
	p.cursor = 0
	p.top = 0
	p.clearSelection() // marks name entries of the old directory
	return p.reload(filter)
}

// visualRange returns the inclusive row range covered by a live visual
// selection, ordered low→high. ok is false when visual mode is off.
func (p pane) visualRange() (lo, hi int, ok bool) {
	if !p.visual {
		return 0, 0, false
	}
	lo, hi = p.anchor, p.cursor
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= len(p.rows) {
		hi = len(p.rows) - 1
	}
	return lo, hi, lo <= hi
}

// isSelected reports whether row i is part of the current selection — either
// explicitly marked or inside the live visual range. ".." is never selectable.
func (p pane) isSelected(i int) bool {
	if i < 0 || i >= len(p.rows) || p.rows[i].isParent {
		return false
	}
	if lo, hi, ok := p.visualRange(); ok && i >= lo && i <= hi {
		return true
	}
	return p.marked[p.rows[i].name]
}

// selectedPaths returns the absolute paths of every selected row, in display
// order, or nil when nothing is selected. Only visible rows count, so a mark
// hidden by the current filter is left alone rather than acted on unseen.
func (p pane) selectedPaths() []string {
	var out []string
	for i := range p.rows {
		if p.isSelected(i) {
			out = append(out, filepath.Join(p.dir, p.rows[i].name))
		}
	}
	return out
}

// targets is what an action should operate on: the whole selection when there
// is one, otherwise just the row under the cursor. Every bulk-capable command
// goes through this, so single-item use is unchanged when nothing is selected.
func (p pane) targets() []string {
	if sel := p.selectedPaths(); len(sel) > 0 {
		return sel
	}
	if t, ok := p.selectedTarget(); ok {
		return []string{t}
	}
	return nil
}

// toggleMark flips the mark on the row under the cursor (never "..").
func (p *pane) toggleMark() {
	r, ok := p.current()
	if !ok || r.isParent {
		return
	}
	if p.marked == nil {
		p.marked = make(map[string]bool)
	}
	if p.marked[r.name] {
		delete(p.marked, r.name)
	} else {
		p.marked[r.name] = true
	}
}

// commitVisual folds the live visual range into the marked set, then leaves
// visual mode.
func (p *pane) commitVisual() {
	lo, hi, ok := p.visualRange()
	p.visual = false
	if !ok {
		return
	}
	if p.marked == nil {
		p.marked = make(map[string]bool)
	}
	for i := lo; i <= hi; i++ {
		if !p.rows[i].isParent {
			p.marked[p.rows[i].name] = true
		}
	}
}

// clearSelection drops every mark and leaves visual mode.
func (p *pane) clearSelection() {
	p.marked = nil
	p.visual = false
}

func (p *pane) goParent(filter string) error {
	parent := filepath.Dir(p.dir)
	if parent == p.dir {
		return nil
	}
	child := filepath.Base(p.dir)
	err := p.enterDir(parent, filter)
	p.cursorTo(child)
	return err
}

func (p *pane) current() (row, bool) {
	if p.cursor < 0 || p.cursor >= len(p.rows) {
		return row{}, false
	}
	return p.rows[p.cursor], true
}

func (p *pane) move(delta int) {
	p.cursor += delta
	p.clamp()
}

// selectedTarget returns the absolute path of the highlighted entry (never the
// ".." parent row).
func (p pane) selectedTarget() (string, bool) {
	r, ok := p.current()
	if !ok || r.isParent {
		return "", false
	}
	return filepath.Join(p.dir, r.name), true
}

func (m model) Init() tea.Cmd { return refreshTick() }

// layout recomputes each pane's render box from the terminal size and the
// the terminal size, then re-clamps both panes' scroll offsets.
func (m *model) layout() {
	leftOuter := m.width / 2
	rightOuter := m.width - leftOuter
	// Each pane is drawn inside a 1-cell border, so its content width is the
	// box width minus the two border columns.
	m.panes[0].width = leftOuter - 2
	m.panes[1].width = rightOuter - 2
	if m.onePane() {
		m.cur().width = m.width - 2
	}
	if m.panes[0].width < 1 {
		m.panes[0].width = 1
	}
	if m.panes[1].width < 1 {
		m.panes[1].width = 1
	}
	// Two border rows plus the shared footer line are taken off the height.
	m.panes[0].height = m.height - 2
	m.panes[1].height = m.height - 2
	m.panes[0].clampScroll()
	m.panes[1].clampScroll()
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ti.Width = msg.Width - 4
		m.layout()
		return m, nil

	case editFinishedMsg:
		if msg.err != nil {
			m.setStatus(lvlErr, "editor: %v", msg.err)
		}
		m.reload()
		return m, nil

	case justDocExitMsg:
		if msg.err != nil {
			if reason := justDocReason(msg.stderr); reason != "" {
				m.setStatus(lvlErr, "just-doc %s: %s", msg.name, reason)
			} else {
				m.setStatus(lvlErr, "just-doc %s: %v", msg.name, msg.err)
			}
		}
		return m, nil

	case driveResultMsg:
		return m.applyDriveResult(msg)

	case propsTickMsg:
		// Keep ticking only while a walk is still running: the redraw this tick
		// already caused is what shows the numbers climbing.
		if m.mode != modeProps || m.props == nil || m.props.scan == nil {
			return m, nil
		}
		if m.props.scan.state().done {
			return m, nil
		}
		return m, propsTick()

	case copyTickMsg:
		// Keep ticking only while a copy is still running: the redraw this
		// tick already caused is what shows the numbers climbing.
		if m.copyBusy == nil {
			return m, nil
		}
		st := m.copyBusy.state()
		if st.done {
			return m, nil
		}
		m.setStatus(lvlInfo, "%s", copyProgressLine(m.copyVerb, st))
		return m, copyTick()

	case copyResultMsg:
		// The run is over either way: stop showing progress and let the
		// completion fold the outcome into the panes and clipboard.
		if m.copyBusy == nil {
			return m, nil
		}
		st := m.copyBusy.state()
		after := m.copyAfter
		m.copyBusy = nil
		m.copyVerb = ""
		m.copyAfter = nil
		if after != nil {
			m = after(m, copyOutcome{err: msg.err, name: st.current, done: st.doneFiles})
		}
		return m, nil

	case whichKeyMsg:
		// Only the chord that scheduled this tick may open a window with it.
		if msg.gen == m.chordGen && m.pending != "" {
			m.whichKey = true
		}
		return m, nil

	case refreshTickMsg:
		m.ticks++
		// Only the browse view refreshes itself. Every other mode is holding
		// on to something that names rows — a confirm's list of paths, a
		// prompt's subject, a picker's matches — and a listing that moved
		// underneath it would answer for files that are no longer the ones on
		// the screen.
		if m.mode == modeBrowse {
			m.autoRefresh(m.ticks%fullEvery == 0)
		}
		return m, refreshTick()

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			if m.copyBusy != nil {
				// Quitting mid-copy would leave a partial file behind, so
				// ctrl+c cancels the copy instead.
				m.copyBusy.stop()
				return m, nil
			}
			if !m.choosing() {
				m.saveSession()
			}
			return m, tea.Quit
		}
		if m.copyBusy != nil && m.mode == modeBrowse && msg.String() == "esc" {
			m.copyBusy.stop()
			return m, nil
		}
		switch m.mode {
		case modeBrowse:
			return m.updateBrowse(msg)
		case modeFilter:
			return m.updateFilter(msg)
		case modeRename, modeCreate, modeOpenWith, modeArchive, modeSaveAs:
			return m.updatePrompt(msg)
		case modeGoPath:
			return m.updateGoPath(msg)
		case modeConfirm:
			return m.updateConfirm(msg)
		case modePicker:
			return m.updatePicker(msg)
		case modeDrives:
			return m.updateDrives(msg)
		case modePalette:
			return m.updatePalette(msg)
		case modeProps:
			return m.updateProps(msg)
		}
	}
	return m, nil
}

func (m model) updateBrowse(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// The help window is modal: it scrolls with the usual motions and swallows
	// everything else.
	if m.showHelp {
		switch key {
		case "?", "esc", "q":
			m.showHelp = false
		case "j", "down":
			m.helpTop++
		case "k", "up":
			m.helpTop--
		case "ctrl+d", "pgdown":
			m.helpTop += 5
		case "ctrl+u", "pgup":
			m.helpTop -= 5
		case "g", "home":
			m.helpTop = 0
		case "G", "end":
			m.helpTop = m.helpTopMax()
		}
		if max := m.helpTopMax(); m.helpTop > max {
			m.helpTop = max
		}
		if m.helpTop < 0 {
			m.helpTop = 0
		}
		return m, nil
	}

	m.status = "" // any command clears a stale status line

	// A pending chord claims the next key whatever it is, so `gd` goes to
	// Downloads and never deletes anything.
	if m.pending != "" {
		c, ok := m.pendingChord()
		m.endChord()
		if !ok {
			return m, nil
		}
		return c.run(m, key)
	}

	// Chord prefixes act only by what follows them, so they come before the
	// commands that act on their own.
	if c, ok := chordFor(key); ok {
		return m, m.startChord(c.key)
	}

	if c, ok := commandFor(key); ok {
		if c.available(m) {
			return c.run(m)
		}
		// Most unavailable commands stay silent — pressing p with nothing
		// yanked is a no-op you already understand. One that is off because
		// the machine is missing a tool says so, since no amount of trying
		// again would explain it.
		if c.unavailable != "" {
			m.setStatus(lvlWarn, "%s", c.unavailable)
		}
	}
	return m, nil
}

// transfer copies (move=false) or moves (move=true) the active pane's targets —
// the whole selection, or the row under the cursor — into the other pane's
// directory. A failure stops the run and reports the entry that failed. Big
// batches run in the background with a progress read-out; everything else keeps
// the old blocking loop.
func (m *model) transfer(move bool) tea.Cmd {
	srcs := m.cur().targets()
	if len(srcs) == 0 {
		return nil
	}
	dstDir := m.other().dir
	if dstDir == m.cur().dir {
		m.setStatus(lvlWarn, "Both panes show the same directory")
		return nil
	}
	verb := "copy"
	if move {
		verb = "move"
	}
	if m.copyBusy != nil {
		m.setStatus(lvlWarn, "%s already running", verb)
		return nil
	}
	if _, bytes, big := copyNeedsProgress(srcs); big {
		m.setStatus(lvlInfo, "%s %s → %s …", verbTitle(verb), describePaths(srcs), abbrevHome(dstDir))
		last := filepath.Base(srcs[len(srcs)-1])
		req := copyRequest{paths: srcs, dstDir: dstDir, move: move}
		return m.startCopy(req, verb, bytes, func(mm model, oc copyOutcome) model {
			if oc.err != nil {
				if errors.Is(oc.err, errCopyCancelled) {
					mm.setStatus(lvlWarn, "%s cancelled", verb)
				} else {
					mm.setStatus(lvlErr, "%s %s: %v", verb, oc.name, oc.err)
				}
				// A failed or cancelled run keeps the selection so it can be
				// retried or trimmed; the partial result shows up when the
				// panes re-read.
				mm.cur().reload(mm.filterQuery())
				mm.other().reload("")
				return mm
			}
			mm.cur().clearSelection()
			mm.cur().reload(mm.filterQuery())
			mm.other().reload("")
			mm.other().cursorTo(last)
			done := "Copied"
			if move {
				done = "Moved"
			}
			mm.setStatus(lvlInfo, "%s %s → %s", done, describePaths(srcs), abbrevHome(dstDir))
			return mm
		})
	}
	var last string
	failed := false
	for _, src := range srcs {
		name := filepath.Base(src)
		dst := filepath.Join(dstDir, name)
		var err error
		if move {
			err = movePath(src, dst)
		} else {
			err = copyPath(src, dst)
		}
		if err != nil {
			m.setStatus(lvlErr, "%s %s: %v", verb, name, err)
			failed = true
			break
		}
		last = name
	}
	// Refresh both panes; put the other pane's cursor on the last new entry.
	// A failed run keeps the selection so it can be retried or trimmed.
	if !failed {
		m.cur().clearSelection()
	}
	m.cur().reload(m.filterQuery())
	m.other().reload("")
	m.other().cursorTo(last)
	if !failed {
		done := "Copied"
		if move {
			done = "Moved"
		}
		m.setStatus(lvlInfo, "%s %s → %s", done, describePaths(srcs), abbrevHome(dstDir))
	}
	return nil
}

func (m model) openSelected() (tea.Model, tea.Cmd) {
	p := m.cur()
	r, ok := p.current()
	if !ok {
		return m, nil
	}
	if r.isParent {
		m.goParent()
		return m, nil
	}
	target := filepath.Join(p.dir, r.name)
	info, err := os.Stat(target)
	if err == nil && info.IsDir() {
		m.enterDir(target)
		return m, nil
	}
	if err := openDetached("xdg-open", target); err != nil {
		m.setStatus(lvlErr, "xdg-open: %v", err)
	}
	return m, nil
}

// startPrompt opens a prompt window. subject says what is being acted on and
// is shown above the input; the mode's own name is the window's title, so the
// input just carries a sigil — and a two-cell one, because the window sizes
// the input around it.
func (m *model) startPrompt(md mode, subject, placeholder, value string) {
	m.mode = md
	m.promptSubject = subject
	m.ti.Prompt = "› "
	m.ti.SetValue(value)
	m.ti.CursorEnd()
	m.ti.Placeholder = placeholder
	m.ti.Focus()
}

// paste drops the clipboard into the active pane's directory, asking once up
// front if any of the entries would overwrite something already there.
func (m *model) paste() tea.Cmd {
	if m.clip == nil || len(m.clip.paths) == 0 {
		m.setStatus(lvlErr, "Nothing to paste")
		return nil
	}
	if m.copyBusy != nil {
		m.setStatus(lvlWarn, "copy already running")
		return nil
	}
	var clashes []string
	for _, src := range m.clip.paths {
		name := filepath.Base(src)
		if _, err := os.Lstat(filepath.Join(m.cur().dir, name)); err == nil {
			clashes = append(clashes, name)
		}
	}
	if len(clashes) > 0 {
		m.confirmKind = confirmPaste
		m.confirmMsg = fmt.Sprintf("Overwrite '%s'?", clashes[0])
		if len(clashes) > 1 {
			m.confirmMsg = fmt.Sprintf("Overwrite %d existing entries?", len(clashes))
		}
		m.mode = modeConfirm
		return nil
	}
	return m.doPaste()
}

func (m *model) doPaste() tea.Cmd {
	if m.clip == nil {
		return nil
	}
	paths, cut := m.clip.paths, m.clip.cut
	verb := "copy"
	if cut {
		verb = "move"
	}
	if m.copyBusy != nil {
		m.setStatus(lvlWarn, "%s already running", verb)
		return nil
	}
	if _, bytes, big := copyNeedsProgress(paths); big {
		orig := m.clip // in case the user yanks something new mid-run
		m.setStatus(lvlInfo, "%s %s …", verbTitle(verb), describePaths(paths))
		last := filepath.Base(paths[len(paths)-1])
		req := copyRequest{paths: paths, dstDir: m.cur().dir, move: cut}
		return m.startCopy(req, verb, bytes, func(mm model, oc copyOutcome) model {
			if oc.err != nil {
				if errors.Is(oc.err, errCopyCancelled) {
					mm.setStatus(lvlWarn, "paste cancelled")
				} else {
					mm.setStatus(lvlErr, "paste %s: %v", oc.name, oc.err)
				}
				if cut && mm.clip == orig {
					// Drop what actually moved; anything left still exists at
					// its source.
					mm.clip.paths = paths[oc.done:]
					if len(mm.clip.paths) == 0 {
						mm.clip = nil
					}
				}
				mm.reload()
				return mm
			}
			if cut && mm.clip == orig {
				mm.clip = nil
			}
			mm.reload()
			mm.cur().cursorTo(last)
			done := "Copied"
			if cut {
				done = "Moved"
			}
			mm.setStatus(lvlInfo, "%s: %s", done, describePaths(paths))
			return mm
		})
	}
	var last string
	done := 0
	for _, src := range paths {
		name := filepath.Base(src)
		dst := filepath.Join(m.cur().dir, name)
		var err error
		if cut {
			err = movePath(src, dst)
		} else {
			err = copyPath(src, dst)
		}
		if err != nil {
			m.setStatus(lvlErr, "paste %s: %v", name, err)
			break
		}
		done++
		last = name
	}
	if cut {
		// Drop what actually moved; anything left still exists at its source.
		m.clip.paths = paths[done:]
		if len(m.clip.paths) == 0 {
			m.clip = nil
		}
	}
	m.reload()
	m.cur().cursorTo(last)
	if done == len(paths) {
		verb := "Copied"
		if cut {
			verb = "Moved"
		}
		m.setStatus(lvlInfo, "%s: %s", verb, describePaths(paths))
	}
	return nil
}

// A copy large enough to stall the UI runs in the background, mirroring how
// the drives window keeps working through a mount: the goroutine doing the
// work reports into a shared copyProgress, a tick redraws the status line from
// it every ~120ms, and one copyResultMsg lands when the run is over.

// copyTickInterval is how often the status line redraws while a copy runs.
// Fast enough that the progress visibly climbs, slow enough that a directory
// of small files isn't spending its time on redraws (same as the props walk).
const copyTickInterval = 120 * time.Millisecond

func copyTick() tea.Cmd {
	return tea.Tick(copyTickInterval, func(time.Time) tea.Msg { return copyTickMsg{} })
}

const (
	// bigCopyThreshold: at or above this many bytes, a batch copies in the
	// background — a synchronous copy of one file this big freezes the UI for
	// the whole of it.
	bigCopyThreshold = 8 << 20 // 8 MiB
	// manyCopyFiles: at or above this many files, a batch copies in the
	// background even when the total is small, since each file still costs a
	// stat, an open and a close.
	manyCopyFiles = 128
)

// tally counts what a copy of paths would move: the number of files and the
// total bytes. A directory counts everything under it; a symlink counts once,
// at the size of what it points at, since copying one copies the target.
func tally(paths []string) (files int, bytes int64) {
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			files++
			if ti, err := os.Stat(p); err == nil {
				bytes += ti.Size()
			}
			continue
		}
		if !info.IsDir() {
			files++
			bytes += info.Size()
			continue
		}
		filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			fi, ierr := d.Info()
			if ierr != nil {
				return nil
			}
			files++
			bytes += fi.Size()
			return nil
		})
	}
	return files, bytes
}

// copyNeedsProgress reports whether a batch is worth running in the
// background rather than in the blocking loop: several entries, or a large
// enough copy that the UI would otherwise freeze. The tallied bytes (used for
// the size decision) come back too, so the caller can hand them straight to
// the background run — the walk happens once.
func copyNeedsProgress(paths []string) (files int, bytes int64, big bool) {
	files, bytes = tally(paths)
	big = len(paths) > 1 || files >= manyCopyFiles || bytes >= bigCopyThreshold
	return files, bytes, big
}

// copyWithProgressCmd starts req copying in the background: a goroutine does
// the work, a tick refreshes the status line with progress, and a final
// copyResultMsg reports how it ended. The tick re-arms itself in the update
// loop while the run is still going, so only the first one is scheduled here.
func copyWithProgressCmd(cp *copyProgress, req copyRequest) tea.Cmd {
	done := make(chan error, 1)
	go func() {
		done <- cp.run(req.paths, req.dstDir, req.move)
	}()
	return tea.Batch(
		copyTick(),
		func() tea.Msg {
			return copyResultMsg{err: <-done}
		},
	)
}

// startCopy records a running copy on the model and returns the command that
// drives it. verb is "copy" or "move", what the status line calls it;
// totalBytes is the run's full byte count, already tallied by the caller.
// When the run ends, after folds the outcome into the model — it must take
// the model as an argument, never capture it, because the value that exists
// here is stale by the time the run finishes.
func (m *model) startCopy(req copyRequest, verb string, totalBytes int64, after func(model, copyOutcome) model) tea.Cmd {
	cp := &copyProgress{
		totalFiles: len(req.paths),
		totalBytes: totalBytes,
		cancel:     make(chan struct{}),
	}
	m.copyBusy = cp
	m.copyVerb = verb
	m.copyAfter = after
	return copyWithProgressCmd(cp, req)
}

// run does the copying, one top-level entry at a time, honouring cancellation
// between entries (and inside files) and counting bytes as they land.
func (cp *copyProgress) run(paths []string, dstDir string, move bool) (err error) {
	defer func() { cp.finish(err) }()
	for _, src := range paths {
		if cp.cancelled() {
			return errCopyCancelled
		}
		name := filepath.Base(src)
		dst := filepath.Join(dstDir, name)
		cp.setCurrent(name)
		if move {
			err = cp.moveOne(src, dst)
		} else {
			err = cp.copyOne(src, dst)
		}
		if err != nil {
			return err
		}
		cp.addDone()
	}
	return nil
}

func (cp *copyProgress) copyOne(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return cp.copyDir(src, dst, info)
	}
	return cp.copyFile(src, dst, info)
}

// copyFile copies one file in 256 KiB chunks, reporting bytes as they land
// and stopping when the user cancels.
func (cp *copyProgress) copyFile(src, dst string, info os.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	buf := make([]byte, 256*1024)
	for {
		if cp.cancelled() {
			out.Close()
			return errCopyCancelled
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			cp.addBytes(int64(n))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return rerr
		}
	}
	return out.Close()
}

// copyDir copies a directory tree, one file at a time.
func (cp *copyProgress) copyDir(src, dst string, info os.FileInfo) error {
	if cp.cancelled() {
		return errCopyCancelled
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if cp.cancelled() {
			return errCopyCancelled
		}
		if err := cp.copyOne(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// moveOne moves src to dst — a rename when they share a filesystem, otherwise
// a progress-reporting copy followed by removing the source.
func (cp *copyProgress) moveOne(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := cp.copyOne(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// verbTitle capitalises a verb for a status line ("copy" → "Copying").
func verbTitle(verb string) string {
	if verb == "move" {
		return "Moving"
	}
	return "Copying"
}

// copyProgressLine renders the running-copy status line: what is being copied
// and how far along, in bytes when the total is known and in files either way.
func copyProgressLine(verb string, st copyState) string {
	var b strings.Builder
	b.WriteString(verbTitle(verb))
	if st.current != "" {
		b.WriteString(" " + st.current)
	}
	if st.totalBytes > 0 {
		pct := 100 * st.bytesDone / st.totalBytes
		fmt.Fprintf(&b, " — %s / %s (%d%%)", humanSize(st.bytesDone), humanSize(st.totalBytes), pct)
	}
	if st.totalFiles > 1 || st.doneFiles > 0 {
		fmt.Fprintf(&b, " · %d/%d", st.doneFiles, st.totalFiles)
	}
	return b.String()
}

// zip archives the active pane's targets. A single entry keeps the old
// behaviour (foo → foo.zip, or unzip a .zip); several entries go into one
// archive, so it asks for a name first.
func (m *model) zip() {
	targets := m.cur().targets()
	switch {
	case len(targets) == 0:
		return
	case len(targets) == 1:
		msg, err := runZip(targets[0])
		if err != nil {
			m.setStatus(lvlErr, "zip: %v", err)
			return
		}
		m.cur().clearSelection()
		m.reload()
		m.setStatus(lvlInfo, "%s", msg)
	default:
		m.startPrompt(modeArchive, "zipping "+describeQuoted(targets),
			"archive name…", filepath.Base(m.cur().dir)+".zip")
	}
}

// applyArchive zips the current selection into one archive named by the prompt.
func (m *model) applyArchive(archive string) {
	targets := m.cur().targets()
	if archive == "" || len(targets) == 0 {
		return
	}
	if !strings.HasSuffix(archive, ".zip") {
		archive += ".zip"
	}
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = filepath.Base(t)
	}
	if err := zipInto(m.cur().dir, archive, names); err != nil {
		m.setStatus(lvlErr, "zip: %v", err)
		return
	}
	m.cur().clearSelection()
	m.reload()
	m.cur().cursorTo(archive)
	m.setStatus(lvlInfo, "Zipped %d entries → %s", len(names), archive)
}

func (m model) updateFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		// Esc puts the lens away rather than cancelling it: whatever the
		// filter left under the cursor is still under the cursor once the
		// full list is back. With nothing matched there is nothing to keep,
		// so the row the filter opened on gets it instead.
		land := m.filterOrigin
		if r, ok := m.cur().current(); ok && !r.isParent {
			land = r.name
		}
		m.mode = modeBrowse
		m.ti.SetValue("")
		m.ti.Blur()
		m.applyView()
		m.cur().cursorTo(land)
		return m, nil
	case "enter":
		// Enter acts on the match — a directory is entered, a file opened.
		// Opening a file leaves the pane where it was but unfiltered, and the
		// cursor is an index into the list that just grew back, so the entry
		// has to be found again by name. Anything that moved the pane to
		// another directory placed its own cursor and is left alone.
		dir, name := m.cur().dir, ""
		if r, ok := m.cur().current(); ok && !r.isParent {
			name = r.name
		}
		m.mode = modeBrowse
		m.ti.SetValue("")
		m.ti.Blur()
		open := model.openSelected
		if m.choosing() {
			open = model.chooseSelected
		}
		md, cmd := open(m)
		mm := md.(model)
		mm.applyView()
		if mm.cur().dir == dir {
			mm.cur().cursorTo(name)
		}
		return mm, cmd
	case "up", "ctrl+k", "ctrl+p":
		m.cur().move(-1)
		return m, nil
	case "down", "ctrl+j", "ctrl+n":
		m.cur().move(1)
		return m, nil
	}
	var cmd tea.Cmd
	m.ti, cmd = m.ti.Update(msg)
	m.cur().cursor, m.cur().top = 0, 0
	m.applyView()
	return m, cmd
}

func (m model) updatePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.ti.Blur()
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.ti.Value())
		md := m.mode
		m.mode = modeBrowse
		m.ti.Blur()
		switch md {
		case modeRename:
			m.applyRename(val)
		case modeCreate:
			m.applyCreate(val)
		case modeArchive:
			m.applyArchive(val)
		case modeSaveAs:
			return m.applySaveAs(val)
		default:
			m.applyOpenWith(val)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.ti, cmd = m.ti.Update(msg)
	return m, cmd
}

func (m *model) applyRename(newName string) {
	target, ok := m.cur().selectedTarget()
	if !ok {
		return
	}
	old := filepath.Base(target)
	if newName == "" || newName == old {
		return
	}
	dst := filepath.Join(m.cur().dir, newName)
	if err := os.Rename(target, dst); err != nil {
		m.setStatus(lvlErr, "rename: %v", err)
		return
	}
	m.reload()
	m.cur().cursorTo(newName)
	m.setStatus(lvlInfo, "Renamed to %s", newName)
}

// applyCreate makes a new entry in the active pane's directory. A trailing "/"
// asks for a directory, anything else for an empty file; either way the leading
// path components are created too, so "drafts/v2/notes.md" works in one go.
// The cursor lands on whatever the name's first component is, so the new entry
// is visible even when it was made a few levels down.
func (m *model) applyCreate(name string) {
	if name == "" {
		return
	}
	isDir := strings.HasSuffix(name, "/")
	clean := filepath.Clean(strings.TrimSuffix(name, "/"))
	// Keep creation inside the directory on screen: no absolute paths, and no
	// climbing out with "..".
	if filepath.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") {
		m.setStatus(lvlErr, "new: name must stay inside this directory")
		return
	}
	dst := filepath.Join(m.cur().dir, clean)
	if _, err := os.Lstat(dst); err == nil {
		m.setStatus(lvlErr, "new: %s already exists", clean)
		return
	}

	what := "file"
	if isDir {
		what = "folder"
		if err := os.MkdirAll(dst, 0o755); err != nil {
			m.setStatus(lvlErr, "new: %v", err)
			return
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			m.setStatus(lvlErr, "new: %v", err)
			return
		}
		// O_EXCL so a racing creation is reported rather than truncated away.
		f, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			m.setStatus(lvlErr, "new: %v", err)
			return
		}
		f.Close()
	}

	m.reload()
	first, _, _ := strings.Cut(clean, string(filepath.Separator))
	m.cur().cursorTo(first)
	m.setStatus(lvlInfo, "Created %s %s", what, clean)
}

func (m *model) applyOpenWith(cmdline string) {
	targets := m.cur().targets()
	if len(targets) == 0 || cmdline == "" {
		return
	}
	fields := strings.Fields(cmdline)
	args := append(fields[1:], targets...)
	if err := openDetached(fields[0], args...); err != nil {
		m.setStatus(lvlErr, "%v", err)
	}
}

func (m model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y", "enter":
		m.mode = modeBrowse
		var cmd tea.Cmd
		switch m.confirmKind {
		case confirmDelete:
			done := 0
			for _, path := range m.confirmPaths {
				if err := os.RemoveAll(path); err != nil {
					m.setStatus(lvlErr, "delete %s: %v", filepath.Base(path), err)
					break
				}
				done++
			}
			// Whatever was deleted drops out of the listing on reload, so a
			// partial run leaves exactly the survivors selected.
			if done == len(m.confirmPaths) {
				m.cur().clearSelection()
			}
			m.reload()
			if done == len(m.confirmPaths) {
				m.setStatus(lvlWarn, "Deleted: %s", describePaths(m.confirmPaths))
			}
		case confirmPaste:
			cmd = m.doPaste()
		case confirmSave:
			return m.finishChoice(m.confirmPaths)
		}
		return m, cmd
	case "n", "N", "esc":
		m.mode = modeBrowse
		return m, nil
	}
	return m, nil
}

// describePaths names a batch for a status line: the entry's own name when
// there is one, "N entries" otherwise.
func describePaths(paths []string) string {
	if len(paths) == 1 {
		return filepath.Base(paths[0])
	}
	return fmt.Sprintf("%d entries", len(paths))
}

// describeQuoted is describePaths for prompts, where a lone name reads better
// in quotes ("Delete 'notes.md'?" vs "Delete 3 entries?").
func describeQuoted(paths []string) string {
	if len(paths) == 1 {
		return "'" + filepath.Base(paths[0]) + "'"
	}
	return fmt.Sprintf("%d entries", len(paths))
}

// fuzzyMatch reports whether pattern's characters appear in s in order
// (case-insensitive subsequence match), like a lightweight fzf.
func fuzzyMatch(pattern, s string) bool {
	pattern = strings.ToLower(pattern)
	s = strings.ToLower(s)
	pi := 0
	for si := 0; si < len(s) && pi < len(pattern); si++ {
		if s[si] == pattern[pi] {
			pi++
		}
	}
	return pi == len(pattern)
}

// version is stamped at build time with -ldflags "-X main.version=v0.1.0";
// a plain `go build` leaves it as "dev".
var version = "dev"

const usage = `usage: fe [-1] [directory]
       fe --choose OUT [--multiple] [--directory] [--save NAME] [directory]

Browses the current directory, or the one given. Press ? inside fe for the
key bindings, or : for the command palette. -1 (--single) starts with one
pane instead of two; w toggles the second one.

--choose runs fe as a file dialog: the chosen paths are written to OUT, one
per line, and quitting without choosing leaves OUT empty. --multiple allows
several, --directory chooses a folder, and --save NAME asks where to save NAME.`

func main() {
	start := "."
	single := false
	var ch *chooser
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		// Both flags that take a value need one.
		value := func() string {
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "fe: %s needs a value\n", args[i])
				os.Exit(2)
			}
			i++
			return args[i]
		}
		switch a := args[i]; a {
		case "-v", "--version":
			fmt.Println("fe", version)
			return
		case "-h", "--help":
			fmt.Println(usage)
			return
		case "-1", "--single":
			single = true
		case "--choose":
			if ch == nil {
				ch = &chooser{}
			}
			ch.out = value()
		case "--multiple", "--directory", "--save":
			if ch == nil {
				ch = &chooser{}
			}
			switch a {
			case "--multiple":
				ch.multiple = true
			case "--directory":
				ch.dirs = true
			default:
				ch.saveName = value()
			}
		default:
			start = a
		}
	}
	if ch != nil && ch.out == "" {
		fmt.Fprintln(os.Stderr, "fe: --multiple, --directory and --save need --choose OUT")
		os.Exit(2)
	}
	abs, err := filepath.Abs(start)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fe:", err)
		os.Exit(1)
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		fmt.Fprintln(os.Stderr, "fe: not a directory:", abs)
		os.Exit(1)
	}

	// The left pane opens where fe was invoked; the right one picks up where
	// it was left last time, falling back to the same directory.
	m := newModel(abs)
	if ch != nil {
		m.startChooser(ch)
	}
	m.single = single
	if last := loadRightPane(); ch == nil && last != "" && last != abs {
		if err := m.panes[1].enterDir(last, ""); err != nil {
			m.panes[1].enterDir(abs, "")
		}
	}

	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "fe:", err)
		os.Exit(1)
	}
}
