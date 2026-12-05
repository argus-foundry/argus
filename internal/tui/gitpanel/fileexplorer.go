package gitpanel

import (
	"fmt"
	"hash/fnv"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"

	"github.com/argus-foundry/argus/internal/gitutil"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/tui/theme"
	"github.com/argus-foundry/argus/internal/tui/widget"
)

const fpIndentWidth = 2 // characters per indent level in the file panel

// FilePanel is a file explorer panel for the tcell agent view.
// It displays changed files with status icons, directory expansion,
// and cursor navigation.
type FilePanel struct {
	*tview.Box
	files       []gitutil.ChangedFile
	rows        []fpRow
	expanded    map[string]bool
	dirChildren map[string][]gitutil.ChangedFile
	cursor      int
	offset      int
	focused     bool
	filter      fileFilter

	OnFilterChange func()

	// The virtual folder is rendered after the Git rows, but never enters the
	// Git tree, path lookup, or diff cursor. 0 selects Git, 1 the folder,
	// and 2+ an entry in the expanded manifest.
	artifacts     []*model.Artifact
	artifactsOpen bool
	artifactRow   int

	// OnClick is called when the user clicks on the file panel.
	// The app wires this to switch agentFocus so keyboard events route here.
	OnClick func()

	// OnLayoutChange fires after buildRows when the row composition changes
	// (directory expansion / collapse, file list update). The app wires
	// this to forceRedraw, which is now log-only (does NOT trigger Sync).
	// Stale tail characters from longer-row→shorter-row transitions are
	// handled by tview.Clear() running every frame plus DrawBorderedPanel's
	// FillArea coverage. See gotchas/ui-threading.md.
	OnLayoutChange func()

	// Last row signature; OnLayoutChange fires only when this changes.
	// Initialized to ^uint64(0) so the first build always fires (matching
	// TaskListView's pattern).
	lastRowsSig uint64
}

type fpRow struct {
	gitutil.ChangedFile
	indent      int
	displayName string // sub-dir display label (e.g. "components/"); needed because filepath.Base strips trailing slash
}

// NewFilePanel creates a file explorer panel.
func NewFilePanel() *FilePanel {
	return &FilePanel{
		Box:         tview.NewBox(),
		expanded:    make(map[string]bool),
		dirChildren: make(map[string][]gitutil.ChangedFile),
		lastRowsSig: ^uint64(0), // sentinel — first build always fires OnLayoutChange
	}
}

// SetFiles updates the file list and rebuilds rows. Returns a directory path
// that needs children fetched (when the cursor lands on an unexpanded dir).
func (fp *FilePanel) SetFiles(files []gitutil.ChangedFile) string {
	return fp.setFiles(files, files)
}

// SetGitSnapshot preserves the normal tree while using Git's decoded paths for filtering.
func (fp *FilePanel) SetGitSnapshot(files []gitutil.ChangedFile, changes []gitutil.FileChange) string {
	search := make([]gitutil.ChangedFile, 0, len(changes))
	for _, f := range changes {
		search = append(search, gitutil.ChangedFile{Path: f.Path, Status: f.Status, IsDir: f.Kind == gitutil.FileKindDirectory})
	}
	return fp.setFiles(files, search)
}

func (fp *FilePanel) setFiles(files, search []gitutil.ChangedFile) string {
	fp.files = files
	fp.filter.files = search
	// Prune stale expansion state
	dirs := make(map[string]bool)
	for _, f := range files {
		if f.IsDir {
			dirs[f.Path] = true
		}
	}
	for path := range fp.expanded {
		if !dirs[path] {
			delete(fp.expanded, path)
			delete(fp.dirChildren, path)
		}
	}
	if fp.HasFileQuery() {
		fp.rebuildFilteredRows()
		return ""
	}
	// A normal status refresh does not update the expanded search inventory.
	// Re-fetch it the next time a query needs it.
	fp.filter.untracked = nil
	fp.filter.untrackedReady = false
	fp.filter.untrackedError = false
	if fp.artifactRow != 0 {
		defer fp.ensureVisible()
	}
	fp.buildRows()
	fp.clampCursor()
	if len(fp.rows) == 0 && len(fp.artifacts) > 0 && fp.artifactRow == 0 {
		fp.artifactRow = 1
		fp.ensureVisible()
	}
	// Auto-expand directory at cursor and skip to first file — consistent with
	// CursorUp/CursorDown behavior so new folders don't require manual entry.
	// Only run when cursor is on a directory row to avoid collapsing expanded
	// dirs during background git refreshes (autoExpand collapses all non-cursor dirs).
	var fetch string
	if len(fp.rows) > 0 && fp.cursor < len(fp.rows) && fp.rows[fp.cursor].IsDir {
		fetch = fp.autoExpand()
		fp.skipToFile(1)
	}
	return fetch
}

// SetDirChildren caches directory children and rebuilds.
func (fp *FilePanel) SetDirChildren(dir string, children []gitutil.ChangedFile) {
	// Remember cursor path so row insertion doesn't displace it.
	var cursorPath string
	if fp.cursor >= 0 && fp.cursor < len(fp.rows) {
		cursorPath = fp.rows[fp.cursor].Path
	}
	fp.dirChildren[dir] = children
	if fp.HasFileQuery() {
		return
	}
	fp.buildRows()
	// Restore cursor to the same file by path (row indices shift on child insertion).
	for i, r := range fp.rows {
		if r.Path == cursorPath {
			fp.cursor = i
			break
		}
	}
	fp.clampCursor()
	// Skip past the directory row to the first child file.
	fp.skipToFile(1)
	fp.ensureVisible()
}

// Clear resets the file panel to its empty state. Call when switching tasks
// so stale files from the previous task are not displayed while the async
// git status fetch runs.
func (fp *FilePanel) Clear() {
	fp.files = nil
	fp.rows = nil
	fp.filter = fileFilter{}
	fp.expanded = make(map[string]bool)
	fp.dirChildren = make(map[string][]gitutil.ChangedFile)
	fp.cursor = 0
	fp.offset = 0
	fp.artifacts = nil
	fp.artifactsOpen = false
	fp.artifactRow = 0
}

// SetArtifacts replaces the task manifest, keeping the selected filename even
// if new registrations reorder the list.
func (fp *FilePanel) SetArtifacts(entries []*model.Artifact) {
	selected := fp.SelectedArtifact()
	fp.artifacts = entries
	if len(entries) == 0 {
		fp.artifactsOpen = false
	} else if fp.artifactRow == 0 && len(fp.rows) > 0 {
		return
	}
	fp.artifactRow = 0
	if len(entries) > 0 {
		fp.artifactRow = 1
		if selected != nil {
			for i, art := range entries {
				if art.Filename == selected.Filename {
					fp.artifactRow = i + 2
					break
				}
			}
		}
	}
	fp.ensureVisible()
}

// OnArtifactRow reports whether the folder or an artifact is selected.
func (fp *FilePanel) OnArtifactRow() bool {
	return fp.artifactRow != 0
}

// ToggleArtifactFolder toggles the folder only when its row is selected.
func (fp *FilePanel) ToggleArtifactFolder() bool {
	if fp.artifactRow != 1 {
		return false
	}
	fp.artifactRow = 1
	fp.artifactsOpen = !fp.artifactsOpen
	fp.ensureVisible()
	return true
}

// SelectedArtifact returns the selected manifest entry, not a worktree path.
func (fp *FilePanel) SelectedArtifact() *model.Artifact {
	if fp.artifactRow < 2 {
		return nil
	}
	return fp.artifacts[fp.artifactRow-2]
}

func (fp *FilePanel) artifactRows() int {
	if fp.artifactsOpen {
		return 1 + len(fp.artifacts)
	}
	if len(fp.artifacts) > 0 {
		return 1
	}
	return 0
}

// SetFocused updates the focus state.
func (fp *FilePanel) SetFocused(f bool) {
	fp.focused = f
	if !f {
		fp.EndFileFilter()
	}
}

// Focused returns whether the file panel is focused.
func (fp *FilePanel) Focused() bool {
	return fp.focused
}

// SelectedFile returns the file at the cursor, or nil.
func (fp *FilePanel) SelectedFile() *gitutil.ChangedFile {
	if fp.OnArtifactRow() || fp.cursor < 0 || fp.cursor >= len(fp.rows) {
		return nil
	}
	return &fp.rows[fp.cursor].ChangedFile
}

// FileCount returns the number of top-level files.
func (fp *FilePanel) FileCount() int {
	return len(fp.files)
}

// CursorUp moves the Workspace selection up. Returns a Git directory needing fetch.
func (fp *FilePanel) CursorUp() string {
	if fp.artifactRow > 1 {
		fp.artifactRow--
		fp.ensureVisible()
		return ""
	}
	if fp.artifactRow == 1 {
		if len(fp.rows) == 0 {
			return ""
		}
		fp.cursor = len(fp.rows)
	}
	return fp.DiffCursorUp()
}

// DiffCursorUp moves up, skipping directories and excluding the virtual folder.
func (fp *FilePanel) DiffCursorUp() string {
	fp.artifactRow = 0
	// Track whether we're currently inside a folder (on a child row). If so,
	// pressing up from the first child should EXIT the folder, not re-enter it.
	wasChild := fp.cursor >= 0 && fp.cursor < len(fp.rows) && fp.rows[fp.cursor].indent > 0
	if fp.cursor > 0 {
		fp.cursor--
		if fp.cursor < fp.offset {
			fp.offset = fp.cursor
		}
	}
	fetch := fp.autoExpand()
	// When entering a folder from below (wasChild=false), land on the last child.
	// When leaving a folder from within (wasChild=true), skip upward past the dir.
	enteredFolder := !wasChild && fp.skipToLastChild()
	if !enteredFolder && !fp.awaitingFetch(fetch) {
		fp.skipToFile(-1)
	}
	fp.ensureVisible()
	return fetch
}

// CursorDown moves the Workspace selection down. Returns a Git directory needing fetch.
func (fp *FilePanel) CursorDown() string {
	if fp.artifactRow > 0 {
		fp.artifactRow = min(fp.artifactRow+1, fp.artifactRows())
		fp.ensureVisible()
		return ""
	}
	if fp.artifactRows() == 0 {
		return fp.DiffCursorDown()
	}
	if len(fp.rows) == 0 {
		fp.artifactRow = 1
		fp.ensureVisible()
		return ""
	}
	// An empty trailing Git directory can leave the cursor on the same file.
	// Let navigation reach the virtual folder even in that case.
	before := fp.rows[fp.cursor].Path
	fetch := fp.DiffCursorDown()
	if fetch == "" && fp.rows[fp.cursor].Path == before {
		fp.artifactRow = 1
		fp.ensureVisible()
	}
	return fetch
}

// DiffCursorDown moves down, skipping directories and excluding the virtual folder.
func (fp *FilePanel) DiffCursorDown() string {
	fp.artifactRow = 0
	if fp.cursor < len(fp.rows)-1 {
		fp.cursor++
	}
	fetch := fp.autoExpand()
	if !fp.awaitingFetch(fetch) {
		fp.skipToFile(1)
	}
	fp.ensureVisible()
	return fetch
}

// skipToLastChild moves the cursor to the last non-directory row within the
// current expanded directory's subtree (scanning all nested indent levels).
// Returns true if the cursor was repositioned. Returns false if the directory
// has no file children (e.g., only contains sub-directories with no files).
func (fp *FilePanel) skipToLastChild() bool {
	if fp.cursor < 0 || fp.cursor >= len(fp.rows) || !fp.rows[fp.cursor].IsDir {
		return false
	}
	if !fp.expanded[fp.rows[fp.cursor].Path] {
		return false
	}
	last := -1
	for i := fp.cursor + 1; i < len(fp.rows); i++ {
		if fp.rows[i].indent == 0 {
			break
		}
		if !fp.rows[i].IsDir {
			last = i
		}
	}
	if last < 0 {
		return false
	}
	fp.cursor = last
	return true
}

// skipToFile advances the cursor past directory rows in the given direction.
// If no file rows exist, the cursor stays on the current row (directory).
// awaitingFetch reports whether the cursor is on a directory row whose children
// are being fetched asynchronously. When true, callers should NOT skipToFile —
// the cursor stays on the dir until SetDirChildren arrives.
func (fp *FilePanel) awaitingFetch(fetch string) bool {
	return fetch != "" && fp.cursor >= 0 && fp.cursor < len(fp.rows) && fp.rows[fp.cursor].IsDir
}

func (fp *FilePanel) skipToFile(dir int) {
	start := fp.cursor
	for fp.cursor >= 0 && fp.cursor < len(fp.rows) {
		if !fp.rows[fp.cursor].IsDir {
			return
		}
		fp.cursor += dir
	}
	// Went past bounds — scan the opposite direction to find the nearest file
	// (e.g., navigating down past the last file, look upward instead).
	fp.cursor = max(0, min(fp.cursor, len(fp.rows)-1))
	for fp.cursor >= 0 && fp.cursor < len(fp.rows) {
		if !fp.rows[fp.cursor].IsDir {
			return
		}
		fp.cursor -= dir
	}
	// No file rows at all — stay put.
	fp.cursor = start
}

// ensureVisible adjusts offset so cursor is within the viewport.
func (fp *FilePanel) ensureVisible() {
	_, _, _, h := fp.GetInnerRect()
	visible := max(h-3, 1)
	if fp.filterLineVisible() {
		visible = max(h-3-boolRow(fp.filterNotice() != ""), 1)
	}
	index := fp.CursorIndex()
	if index < fp.offset {
		fp.offset = index
	} else if index >= fp.offset+visible {
		fp.offset = index - visible + 1
	}
}

// CursorIndex returns the current visual row index.
func (fp *FilePanel) CursorIndex() int {
	if fp.artifactRow > 0 {
		return len(fp.rows) + fp.artifactRow - 1
	}
	return fp.cursor
}

func (fp *FilePanel) buildRows() {
	fp.rows = nil
	if fp.HasFileQuery() {
		fp.buildFilteredRows()
	} else {
		for _, f := range fp.files {
			fp.rows = append(fp.rows, fpRow{ChangedFile: f, indent: 0})
			if f.IsDir && fp.expanded[f.Path] {
				if children, ok := fp.dirChildren[f.Path]; ok {
					fp.rows = buildChildTree(fp.rows, children, f.Path, 1)
				}
			}
		}
	}

	// Notify the app's log-only layout hook when the composition changes.
	sig := fp.rowsSignature()
	if sig != fp.lastRowsSig {
		fp.lastRowsSig = sig
		if fp.OnLayoutChange != nil {
			fp.OnLayoutChange()
		}
	}
}

// rowsSignature returns a 64-bit FNV-1a hash of the rendered row composition.
// Hashes path + indent + status per row. Status is included so an in-place
// status change (e.g. modified→deleted at the same path) flips the signature
// and fires OnLayoutChange — the status icon is a single cell, but a stricter
// signature costs nothing and keeps the rule "any visible row change fires"
// honest. Used to suppress OnLayoutChange when a no-op rebuild produced
// identical rows.
func (fp *FilePanel) rowsSignature() uint64 {
	h := fnv.New64a()
	for _, r := range fp.rows {
		_, _ = io.WriteString(h, r.Path)
		_, _ = h.Write([]byte{0})
		_, _ = io.WriteString(h, r.Status)
		// Indent is a small int (directory nesting depth, <10 in practice);
		// mask to byte to satisfy gosec G115. Collisions at indent>=256 are
		// fine — signature is a heuristic, only false negatives risk missed
		// Sync, and a 256-deep nesting would already break visual layout.
		_, _ = h.Write([]byte{0, byte(r.indent & 0xff)})
	}
	return h.Sum64()
}

// buildChildTree groups flat file paths into a nested tree of fpRow entries.
// parentDir is the prefix to strip (e.g. "src/"), baseIndent is the indent
// level for direct children. Sub-directories are sorted before files at each level.
func buildChildTree(rows []fpRow, children []gitutil.ChangedFile, parentDir string, baseIndent int) []fpRow {
	type node struct {
		files    []gitutil.ChangedFile
		subdirs  map[string]*node
		dirOrder []string
	}

	root := &node{subdirs: make(map[string]*node)}
	for _, child := range children {
		rel := strings.TrimPrefix(child.Path, parentDir)
		parts := strings.Split(rel, "/")
		cur := root
		for i, part := range parts {
			if i == len(parts)-1 {
				cur.files = append(cur.files, child)
			} else {
				if _, ok := cur.subdirs[part]; !ok {
					cur.subdirs[part] = &node{subdirs: make(map[string]*node)}
					cur.dirOrder = append(cur.dirOrder, part)
				}
				cur = cur.subdirs[part]
			}
		}
	}

	var emit func(n *node, prefix string, indent int)
	emit = func(n *node, prefix string, indent int) {
		sort.Strings(n.dirOrder)
		for _, dirName := range n.dirOrder {
			sub := n.subdirs[dirName]
			dirPath := prefix + dirName + "/"
			rows = append(rows, fpRow{
				ChangedFile: gitutil.ChangedFile{
					Path:  dirPath,
					IsDir: true,
				},
				indent:      indent,
				displayName: dirName + "/",
			})
			emit(sub, dirPath, indent+1)
		}
		sort.Slice(n.files, func(i, j int) bool {
			return n.files[i].Path < n.files[j].Path
		})
		for _, f := range n.files {
			rows = append(rows, fpRow{ChangedFile: f, indent: indent})
		}
	}

	emit(root, parentDir, baseIndent)
	return rows
}

func (fp *FilePanel) clampCursor() {
	if fp.cursor >= len(fp.rows) {
		fp.cursor = max(0, len(fp.rows)-1)
	}
}

func (fp *FilePanel) autoExpand() string {
	if fp.HasFileQuery() || fp.cursor < 0 || fp.cursor >= len(fp.rows) {
		return ""
	}
	row := fp.rows[fp.cursor]
	cursorPath := row.Path

	// Only top-level directories (indent 0) are expandable. Synthetic sub-dir
	// rows (indent > 0, IsDir) are display-only groupings — they find their
	// top-level parent via the else-if branch below.
	var targetDir string
	if row.IsDir && row.indent == 0 {
		targetDir = row.Path
	} else if row.indent > 0 {
		for i := fp.cursor - 1; i >= 0; i-- {
			if fp.rows[i].IsDir && fp.rows[i].indent == 0 {
				targetDir = fp.rows[i].Path
				break
			}
		}
	}

	for dir := range fp.expanded {
		if dir != targetDir {
			fp.expanded[dir] = false
		}
	}

	var needsFetch string
	if targetDir != "" && !fp.expanded[targetDir] {
		fp.expanded[targetDir] = true
		if _, ok := fp.dirChildren[targetDir]; !ok {
			needsFetch = targetDir
		}
	}

	fp.buildRows()
	for i, r := range fp.rows {
		if r.Path == cursorPath {
			fp.cursor = i
			break
		}
	}
	fp.clampCursor()
	return needsFetch
}

// Draw renders the file explorer panel.
func (fp *FilePanel) Draw(screen tcell.Screen) {
	fp.Box.DrawForSubclass(screen, fp)
	x, y, width, height := fp.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}

	// Draw border
	borderStyle := theme.StyleBorder
	if fp.focused {
		borderStyle = theme.StyleFocusedBorder
	}
	title := " Workspace "
	if len(fp.files) > 0 {
		title = fmt.Sprintf(" Workspace (%d) ", len(fp.files))
	}
	inner := widget.DrawBorderedPanel(screen, x, y, width, height, title, borderStyle)
	x, y, width, height = inner.X, inner.Y, inner.W, inner.H
	if width <= 0 || height <= 0 {
		return
	}

	if fp.filterLineVisible() {
		fp.drawFilterLine(screen, x, y+height-1, width)
		height--
	}
	if notice := fp.filterNotice(); notice != "" {
		if height > 0 {
			widget.DrawText(screen, x, y, width, notice, theme.StyleDimmed)
			y++
			height--
		}
	}
	if height <= 0 {
		return
	}
	fp.ensureVisible()
	totalRows := len(fp.rows) + fp.artifactRows()
	if totalRows == 0 && !fp.HasFileQuery() {
		widget.DrawText(screen, x, y, width, "No changes", theme.StyleDimmed)
		return
	}

	visible := height
	for i := 0; i < visible; i++ {
		idx := fp.offset + i
		if idx >= totalRows {
			break
		}
		isCursor := fp.focused && idx == fp.CursorIndex() && (idx < len(fp.rows) || fp.OnArtifactRow())
		if idx >= len(fp.rows) {
			fp.drawArtifactRow(screen, x, y+i, width, idx-len(fp.rows), isCursor)
			continue
		}
		row := fp.rows[idx]

		nameStyle := theme.StyleNormal
		if isCursor {
			nameStyle = theme.StyleSelected
		}

		col := x + 1
		if isCursor {
			screen.SetContent(col, y+i, '▸', nil, theme.StyleSelected)
		}
		col += 2

		// Status icon
		icon, iconStyle := fp.statusIcon(row.Status)
		screen.SetContent(col, y+i, icon, nil, iconStyle)
		col += 2

		// Indent for children
		if row.indent > 0 {
			col += fpIndentWidth * row.indent
		}

		// Name
		name := row.Path
		if row.indent > 0 {
			if row.displayName != "" {
				name = row.displayName
			} else {
				name = filepath.Base(row.Path)
			}
		}
		if row.IsDir {
			if row.indent == 0 {
				// Top-level dir: interactive expand/collapse arrow
				arrow := '▶'
				if fp.expanded[row.Path] {
					arrow = '▼'
				}
				screen.SetContent(col, y+i, arrow, nil, nameStyle)
				col += 2
			}
			name = strings.TrimSuffix(name, "/") + "/"
		}

		maxNameW := x + width - col - 1
		if fp.HasFileQuery() {
			drawFilterText(screen, col, y+i, maxNameW, name, nameStyle)
			continue
		}
		if len(name) > maxNameW && maxNameW > 3 {
			name = "…" + name[len(name)-maxNameW+1:]
		}
		widget.DrawText(screen, col, y+i, maxNameW, name, nameStyle)
	}
}

func (fp *FilePanel) drawArtifactRow(screen tcell.Screen, x, y, width, row int, selected bool) {
	if selected {
		widget.DrawText(screen, x+1, y, width-1, "▸", theme.StyleSelected)
	}
	if row == 0 {
		marker := "▸ ✦ Artifacts"
		if fp.artifactsOpen {
			marker = "▾ ✦ Artifacts"
		}
		widget.DrawText(screen, x+3, y, width-3, marker, theme.StyleTitle)
		return
	}
	style := theme.StyleNormal
	if selected {
		style = theme.StyleSelected
	}
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, fp.artifacts[row-1].Name)
	// Clip in terminal cells, not bytes or runes, so a wide grapheme
	// cannot paint over the Workspace border.
	col, right := x+7, x+width
	g := uniseg.NewGraphemes(name)
	for g.Next() {
		cells := g.Width()
		if col+cells > right {
			break
		}
		if cells > 0 {
			screen.Put(col, y, g.Str(), style)
			col += cells
		}
	}
}

// MouseHandler handles mouse events — clicks focus the panel and position the cursor.
func (fp *FilePanel) MouseHandler() func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
	return fp.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive)) (consumed bool, capture tview.Primitive) {
		if !fp.InRect(event.Position()) {
			return false, nil
		}
		if action == tview.MouseLeftDown || action == tview.MouseLeftClick {
			setFocus(fp)
			consumed = true

			// Notify the app to switch agentFocus.
			if fp.OnClick != nil {
				fp.OnClick()
			}

			// Position cursor on the clicked row (content starts 1 cell inside border).
			_, ey, _, eh := fp.GetInnerRect()
			_, my := event.Position()
			first := ey + 1 + boolRow(fp.filterNotice() != "")
			if my < first || my >= ey+eh-1-boolRow(fp.filterLineVisible()) {
				return true, nil
			}
			clickedRow := fp.offset + my - first
			if clickedRow >= 0 && clickedRow < len(fp.rows) {
				fp.cursor = clickedRow
				fp.artifactRow = 0
			} else if clickedRow >= len(fp.rows) && clickedRow < len(fp.rows)+fp.artifactRows() {
				fp.artifactRow = clickedRow - len(fp.rows) + 1
			}
		}

		if action == tview.MouseScrollUp {
			fp.CursorUp()
			consumed = true
		}
		if action == tview.MouseScrollDown {
			fp.CursorDown()
			consumed = true
		}

		return
	})
}

func (fp *FilePanel) statusIcon(status string) (rune, tcell.Style) {
	switch status {
	case "M", "MM":
		return 'M', tcell.StyleDefault.Foreground(theme.ColorInReview)
	case "A":
		return 'A', tcell.StyleDefault.Foreground(theme.ColorComplete)
	case "D":
		return 'D', tcell.StyleDefault.Foreground(theme.ColorError)
	case "??":
		return '?', tcell.StyleDefault.Foreground(theme.ColorComplete)
	case "R":
		return 'R', tcell.StyleDefault.Foreground(theme.ColorInReview)
	default:
		return '·', theme.StyleDimmed
	}
}
