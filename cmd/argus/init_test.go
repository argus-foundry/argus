package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/onboarding"
	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestParseInitFlags(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		want    initOpts
		wantErr bool
	}{
		{nil, initOpts{}, false},
		{[]string{"--check"}, initOpts{check: true}, false},
		{[]string{"--yes"}, initOpts{}, true}, // later slice
		{[]string{"--step", "x"}, initOpts{}, true},
	} {
		got, err := parseInitFlags(tc.args)
		testutil.Equal(t, err != nil, tc.wantErr)
		if !tc.wantErr {
			testutil.Equal(t, got, tc.want)
		}
	}
}

// okProbes passes every required check on a "darwin" host.
func okProbes() prereq.Probes {
	return prereq.Probes{
		GOOS:     "darwin",
		LookPath: func(n string) (string, error) { return "/usr/bin/" + n, nil },
		Run: func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "git" {
				return "git version 2.45.0", nil
			}
			return "ok", nil
		},
		DaemonReachable: func(context.Context) error { return nil },
	}
}

func TestInitCheck_ExitCodes(t *testing.T) {
	t.Run("required failure exits 1 and prints the fix", func(t *testing.T) {
		var out, errb bytes.Buffer
		testutil.Equal(t, initCheck(&out, &errb, failingProbes(), prereq.Selection{}), 1)
		testutil.Contains(t, out.String(), "Prerequisites:")
		testutil.Contains(t, out.String(), "fix:")
		testutil.Equal(t, errb.Len(), 0)
	})
	t.Run("all required passing exits 0", func(t *testing.T) {
		var out, errb bytes.Buffer
		testutil.Equal(t, initCheck(&out, &errb, okProbes(), prereq.Selection{}), 0)
		testutil.Contains(t, out.String(), "git.version")
	})
	t.Run("output failure exits 2", func(t *testing.T) {
		var errb bytes.Buffer
		testutil.Equal(t, initCheck(errWriter{}, &errb, okProbes(), prereq.Selection{}), 2)
		testutil.Contains(t, errb.String(), "init:")
	})
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// A wizard that is quit (or never reaches Finish) must not even create the
// database; Finish writes exactly the completed-version key.
func TestLazyStore_OpensDatabaseOnlyOnFirstWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := &lazyStore{}
	s.Close() // never written: nothing to close
	_, err := os.Stat(db.DefaultPath())
	testutil.True(t, os.IsNotExist(err))

	testutil.NoError(t, s.SetConfigValue(onboarding.CompletedVersionKey, onboarding.Version))
	s.Close()

	d, err := db.Open(db.DefaultPath())
	testutil.NoError(t, err)
	defer func() { _ = d.Close() }()
	v, err := d.GetConfigValue(onboarding.CompletedVersionKey)
	testutil.NoError(t, err)
	testutil.Equal(t, v, onboarding.Version)
	testutil.True(t, filepath.IsAbs(db.DefaultPath()))
}

func TestRoutePackageLogs(t *testing.T) {
	prevSlog, prevLog, prevW := slog.Default(), log.Writer(), log.Flags()
	defer func() { slog.SetDefault(prevSlog); log.SetOutput(prevLog); log.SetFlags(prevW) }()

	var buf bytes.Buffer
	routePackageLogs(&buf)
	slog.Info("argus config: applied config.toml overrides", "path", "/x")
	log.Print("stdlib line")
	testutil.Contains(t, buf.String(), "applied config.toml overrides")
	testutil.Contains(t, buf.String(), "stdlib line")

	// Discarding leaves nothing for the terminal.
	routePackageLogs(io.Discard)
	slog.Info("dropped")
	testutil.Equal(t, strings.Count(buf.String(), "dropped"), 0)
}
