package decidelaunch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/argus-foundry/argus/internal/itermapi"
	"github.com/argus-foundry/argus/internal/testenv"
)

// TestMain also disarms the iTerm2 seams so no test can read the host's
// ITERM_SESSION_ID, stat the real plugin, or dial the real iTerm2. Tests
// that exercise the iTerm2 path install their own fakes via setupITerm.
func TestMain(m *testing.M) {
	lookupEnv = func(string) (string, bool) { return "", false }
	statPath = func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	dialITerm = func(context.Context) (itermapi.Client, error) {
		return nil, errors.New("test: real iTerm2 dial disabled")
	}
	os.Exit(testenv.Main(m))
}

func TestEnvScrubbed(t *testing.T) { testenv.AssertScrubbed(t) }
