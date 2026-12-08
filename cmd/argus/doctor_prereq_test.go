package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/prereq"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestParseDoctorFlags(t *testing.T) {
	cases := []struct {
		args    []string
		want    doctorOpts
		wantErr bool
	}{
		{nil, doctorOpts{}, false},
		{[]string{"--prereqs"}, doctorOpts{prereqsOnly: true}, false},
		{[]string{"--json"}, doctorOpts{prereqsOnly: true, json: true}, false},
		{[]string{"--prereqs", "--json"}, doctorOpts{prereqsOnly: true, json: true}, false},
		{[]string{"--bogus"}, doctorOpts{}, true},
	}
	for _, tc := range cases {
		got, err := parseDoctorFlags(tc.args)
		testutil.Equal(t, err != nil, tc.wantErr)
		if !tc.wantErr {
			testutil.Equal(t, got, tc.want)
		}
	}
}

func failingProbes() prereq.Probes {
	return prereq.Probes{
		GOOS:            "linux",
		LookPath:        func(string) (string, error) { return "", errors.New("nf") },
		Run:             func(context.Context, string, ...string) (string, error) { return "", errors.New("x") },
		DaemonReachable: func(context.Context) error { return errors.New("down") },
	}
}

func TestRunPrereqs(t *testing.T) {
	t.Run("text reports failure", func(t *testing.T) {
		var buf bytes.Buffer
		failed, err := runPrereqs(context.Background(), &buf, failingProbes(), prereq.Selection{}, false)
		testutil.NoError(t, err)
		testutil.True(t, failed)
		testutil.Contains(t, buf.String(), "Prerequisites:")
		testutil.Contains(t, buf.String(), "fix:")
	})
	t.Run("json is an array with the four fields", func(t *testing.T) {
		var buf bytes.Buffer
		_, err := runPrereqs(context.Background(), &buf, failingProbes(), prereq.Selection{}, true)
		testutil.NoError(t, err)
		var got []map[string]string
		testutil.NoError(t, json.Unmarshal(buf.Bytes(), &got))
		testutil.True(t, len(got) > 0)
		for _, k := range []string{"id", "status", "detail", "fix"} {
			_, ok := got[0][k]
			testutil.True(t, ok)
		}
	})
}

func TestPrereqSelection_SortedAndClassified(t *testing.T) {
	cfg := config.Config{Defaults: config.Defaults{Backend: "claude"}, Backends: map[string]config.Backend{
		"codex":  {Command: "codex --foo"},
		"claude": {Command: "claude"},
	}}
	sel := prereqSelection(cfg)
	testutil.Equal(t, len(sel.Backends), 2)
	testutil.Equal(t, sel.Backends[0].Name, "claude")
	testutil.Equal(t, sel.Backends[1].Binaries[0], "codex")
	testutil.False(t, sel.Backends[0].Optional)
	testutil.True(t, sel.Backends[1].Optional)
}

func TestScrubbedEnv(t *testing.T) {
	env := scrubbedEnv([]string{"PATH=/bin", "CLAUDECODE=1", "HOME=/h"})
	testutil.DeepEqual(t, env, []string{"PATH=/bin", "HOME=/h"})
}

func TestRunProbeCmd(t *testing.T) {
	out, err := runProbeCmd(context.Background(), "echo", "hi")
	testutil.NoError(t, err)
	testutil.Equal(t, out, "hi\n")
	_, err = runProbeCmd(context.Background(), "false")
	testutil.Error(t, err)
}

func TestRealPrereqProbes_DaemonDownIsError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := realPrereqProbes()
	testutil.Error(t, p.DaemonReachable(context.Background()))
}
