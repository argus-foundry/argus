package gitpanel

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
	"github.com/argus-foundry/argus/internal/uxlog"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

type fileFilter struct {
	editing bool
	query   string
	terms   []string

	// files is the decoded Git status/branch inventory. untracked fills in
	// the contents of directory placeholders without touching tree expansion.
	files          []gitutil.ChangedFile
	untracked      []gitutil.ChangedFile
	untrackedReady bool
	untrackedError bool
	beforePath     string
	beforeCursor   int
}

func (fp *FilePanel) EditingFileFilter() bool { return fp.filter.editing }
func (fp *FilePanel) HasFileQuery() bool      { return len(fp.filter.terms) != 0 }
func (fp *FilePanel) filterLineVisible() bool { return fp.filter.editing || fp.HasFileQuery() }

func (fp *FilePanel) BeginFileFilter() {
	fp.filter.editing = true
	fp.ensureVisible()
	uxlog.Log("[workspace-filter] edit started")
}

func (fp *FilePanel) EndFileFilter() {
	if !fp.filter.editing {
		return
	}
	fp.filter.editing = false
	if !fp.HasFileQuery() {
		fp.filter.query = ""
	}
	fp.ensureVisible()
	uxlog.Log("[workspace-filter] edit ended matches=%d active=%v", len(fp.rows), fp.HasFileQuery())
}

func (fp *FilePanel) ClearFileFilter() {
	fp.setFileQuery("")
	fp.EndFileFilter()
	uxlog.Log("[workspace-filter] cleared")
}

// HandleFileFilterKey owns the editing keys, independent of pane shortcuts.
func (fp *FilePanel) HandleFileFilterKey(e *tcell.EventKey) {
	switch e.Key() {
	case tcell.KeyEnter:
		fp.EndFileFilter()
	case tcell.KeyEscape:
		fp.ClearFileFilter()
	case tcell.KeyUp:
		if fp.HasFileQuery() {
			fp.CursorUp()
		}
	case tcell.KeyDown:
		if fp.HasFileQuery() {
			fp.CursorDown()
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if e.Modifiers()&tcell.ModAlt != 0 {
			fp.deleteFilterWord()
		} else {
			_, n := utf8.DecodeLastRuneInString(fp.filter.query)
			fp.setFileQuery(fp.filter.query[:len(fp.filter.query)-n])
		}
	case tcell.KeyCtrlU:
		fp.setFileQuery("")
	case tcell.KeyCtrlW:
		fp.deleteFilterWord()
	case tcell.KeyRune:
		if e.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) == 0 && !unicode.IsControl(e.Rune()) {
			fp.setFileQuery(fp.filter.query + string(e.Rune()))
		}
	}
}

func (fp *FilePanel) deleteFilterWord() {
	runes := []rune(fp.filter.query)
	runes, _ = widget.DeleteWordLeft(runes, len(runes))
	fp.setFileQuery(string(runes))
}

// PasteHandler receives bracketed paste directly, not through InputCapture.
func (fp *FilePanel) PasteHandler() func(string, func(tview.Primitive)) {
	return fp.WrapPasteHandler(func(s string, _ func(tview.Primitive)) {
		if fp.filter.editing {
			fp.setFileQuery(fp.filter.query + strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) {
					return ' '
				}
				if unicode.IsControl(r) {
					return -1
				}
				return r
			}, s))
		}
	})
}

func (fp *FilePanel) setFileQuery(q string) {
	wasActive := fp.HasFileQuery()
	path := fp.cursorPath()
	fp.filter.query = q
	fp.filter.terms = strings.Fields(strings.ToLower(q))
	if fp.HasFileQuery() {
		if !wasActive {
			fp.filter.beforePath, fp.filter.beforeCursor = path, fp.cursor
		}
		fp.rebuildFilteredRows()
	} else if wasActive {
		fp.buildRows()
		fp.offset = 0
		fp.cursor = fp.filter.beforeCursor
		fp.selectPath(fp.filter.beforePath)
		fp.clampCursor()
		fp.ensureVisible()
	}
	if fp.OnFilterChange != nil {
		fp.OnFilterChange()
	}
}

func (fp *FilePanel) cursorPath() string {
	if fp.cursor >= 0 && fp.cursor < len(fp.rows) {
		return fp.rows[fp.cursor].Path
	}
	return ""
}

func (fp *FilePanel) selectPath(path string) {
	for i, row := range fp.rows {
		if row.Path == path {
			fp.cursor = i
			return
		}
	}
}

func (fp *FilePanel) rebuildFilteredRows() {
	path := fp.cursorPath()
	fp.buildRows()
	fp.cursor = 0
	fp.selectPath(path)
	fp.ensureVisible()
}

// NeedsUntrackedFiles is true only when a query needs to look inside collapsed
// Git directories. A later Git status refresh can refresh a cached result.
func (fp *FilePanel) NeedsUntrackedFiles(refresh bool) bool {
	return fp.HasFileQuery() && fp.hasGitDirectories() && (refresh || !fp.filter.untrackedReady)
}

func (fp *FilePanel) hasGitDirectories() bool {
	for _, f := range fp.filter.files {
		if f.IsDir {
			return true
		}
	}
	return false
}

func (fp *FilePanel) SetUntrackedFiles(files []gitutil.ChangedFile, err error) {
	if err == nil {
		fp.filter.untracked = files
	}
	fp.filter.untrackedReady = true
	fp.filter.untrackedError = err != nil
	if fp.HasFileQuery() {
		fp.rebuildFilteredRows()
	}
}

func (fp *FilePanel) buildFilteredRows() {
	dirs := make(map[string]bool)
	appendMatch := func(f gitutil.ChangedFile) {
		path := strings.ToLower(f.Path)
		for _, term := range fp.filter.terms {
			if !strings.Contains(path, term) {
				return
			}
		}
		fp.rows = append(fp.rows, fpRow{ChangedFile: f})
	}
	for _, f := range fp.filter.files {
		if f.IsDir {
			dirs[f.Path] = true
		} else {
			appendMatch(f)
		}
	}
	if len(dirs) != 0 {
		for _, f := range fp.filter.untracked {
			for i := strings.IndexByte(f.Path, '/'); i >= 0; {
				if dirs[f.Path[:i+1]] {
					appendMatch(f)
					break
				}
				next := strings.IndexByte(f.Path[i+1:], '/')
				if next < 0 {
					break
				}
				i += next + 1
			}
		}
	}
	sort.Slice(fp.rows, func(i, j int) bool { return fp.rows[i].Path < fp.rows[j].Path })
}

func (fp *FilePanel) filterNotice() string {
	if !fp.HasFileQuery() || len(fp.rows) > 0 {
		return ""
	}
	if fp.hasGitDirectories() && !fp.filter.untrackedReady {
		return "Looking for matches…"
	}
	if fp.hasGitDirectories() && fp.filter.untrackedError {
		return "Could not search all changes"
	}
	return "No matching changed files"
}

func boolRow(yes bool) int {
	if yes {
		return 1
	}
	return 0
}

func (fp *FilePanel) drawFilterLine(screen tcell.Screen, x, y, w int) {
	style, suffix := theme.StyleDimmed, ""
	if fp.filter.editing {
		style, suffix = theme.StyleFilter, "▏"
	}
	widget.DrawText(screen, x, y, w, "/ ", style)
	drawFilterText(screen, x+2, y, w-2, fp.filter.query+suffix, style)
}

// Render literal, cell-clipped paths and query text, including Unicode names.
func drawFilterText(screen tcell.Screen, x, y, width int, s string, style tcell.Style) {
	if width <= 0 {
		return
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, s)
	if n := uniseg.StringWidth(s); n > width {
		g := uniseg.NewGraphemes(s)
		for n >= width && g.Next() {
			n -= g.Width()
			_, end := g.Positions()
			if n < width {
				s = "…" + s[end:]
			}
		}
	}
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		cells := g.Width()
		if cells > width {
			break
		}
		if cells > 0 {
			screen.Put(x, y, g.Str(), style)
			x += cells
			width -= cells
		}
	}
}
