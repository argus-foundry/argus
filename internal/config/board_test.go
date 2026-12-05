package config

import (
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestCoordinatorBoardSetting(t *testing.T) {
	base := DefaultConfig()
	testutil.Equal(t, base.UI.CoordinatorBoard, true)
	loader := NewFileLoader(writeFile(t, "[ui]\ncoordinator_board = false\n[keybindings.hera_board]\nreply = 'R'\n"))
	got := loader.Apply(base)
	testutil.NoError(t, loader.Err())
	testutil.Equal(t, got.UI.CoordinatorBoard, false)
	testutil.Equal(t, got.Keybindings.HeraBoard["reply"], "R")
	testutil.Equal(t, base.UI.CoordinatorBoard, true)
}

func TestBoardDefaultsAndOverrides(t *testing.T) {
	base := DefaultConfig()
	testutil.Equal(t, base.Board.Port, 7746)
	testutil.Equal(t, base.Board.Port, DefaultBoardPort)
	testutil.Equal(t, base.Board.Theme, "")
	loader := NewFileLoader(writeFile(t, "[board]\nport = 7745\ntheme = 'ink'\n"))
	got := loader.Apply(base)
	testutil.NoError(t, loader.Err())
	testutil.Equal(t, got.Board.Port, 7745)
	testutil.Equal(t, got.Board.Theme, "ink")
	testutil.Equal(t, got.Board.HumanName, "Aaron")
	testutil.Equal(t, base.Board.Theme, "")

	only := NewFileLoader(writeFile(t, "[board]\ntheme = 'system'\n")).Apply(base)
	testutil.Equal(t, only.Board.Port, 7746)
	testutil.Equal(t, only.Board.Theme, "system")
}

func TestValidateBoardPort(t *testing.T) {
	tests := []struct {
		name    string
		port    int
		wantErr string
	}{
		{"default", DefaultBoardPort, ""},
		{"lower bound", MinBoardPort, ""},
		{"upper bound", MaxBoardPort, ""},
		{"zero", 0, "between"},
		{"privileged", 1023, "between"},
		{"negative", -1, "between"},
		{"too high", MaxBoardPort + 1, "between"},
		{"REST port", 7743, "REST API"},
		{"MCP port", 7742, "MCP"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateBoardPort(tc.port, 7743, 7742)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestBoardEnabledDefaultsTrueAndParses(t *testing.T) {
	base := DefaultConfig()
	testutil.True(t, base.Board.BoardEnabled())
	testutil.True(t, BoardConfig{}.BoardEnabled()) // a bare literal means on

	off := NewFileLoader(writeFile(t, "[board]\nenabled = false\nurl = 'http://127.0.0.1:1'\n")).Apply(base)
	testutil.Equal(t, off.Board.BoardEnabled(), false)
	testutil.Equal(t, off.Board.URL, "http://127.0.0.1:1") // enabled=false wins over url elsewhere

	on := NewFileLoader(writeFile(t, "[board]\nenabled = true\n")).Apply(base)
	testutil.True(t, on.Board.BoardEnabled())
	testutil.True(t, NewFileLoader(writeFile(t, "[board]\nport = 7745\n")).Apply(base).Board.BoardEnabled())
}
