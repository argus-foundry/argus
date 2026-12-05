package agent

import "sync/atomic"

// boardKindsProvider renders the "Board kinds" section of hera orientation
// prompts. The daemon installs it; it must return "" when the board is
// disabled or unavailable. agent cannot import internal/board, so the section
// arrives through this seam. Nothing is cached: the text is as fresh as the
// spawn, and hera_board_kinds is the live source.
var boardKindsProvider atomic.Pointer[func() string]

// SetBoardKindsProvider installs (or, with nil, clears) the section provider.
func SetBoardKindsProvider(f func() string) {
	if f == nil {
		boardKindsProvider.Store(nil)
		return
	}
	boardKindsProvider.Store(&f)
}

// boardKindsSuffix is the orientation addendum, or "" when there is no section.
func boardKindsSuffix() string {
	p := boardKindsProvider.Load()
	if p == nil {
		return ""
	}
	section := (*p)()
	if section == "" {
		return ""
	}
	return "\n\n" + section
}
