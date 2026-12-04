package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"path/filepath"
	"testing"

	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestStartCommandUsage(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"help", []string{"--help"}, 0, "Usage: argus start"},
		{"missing prompt", nil, 2, "one non-blank prompt"},
		{"blank prompt", []string{" \n"}, 2, "one non-blank prompt"},
		{"empty project", []string{"-p=", "prompt"}, 2, "project name must not be blank"},
		{"missing project value", []string{"-p"}, 2, "flag needs an argument"},
		{"unknown flag", []string{"--remote", "http://localhost", "prompt"}, 2, "flag provided but not defined"},
		{"extra argument", []string{"prompt", "extra"}, 2, "one non-blank prompt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			testutil.Equal(t, startCommand(tc.args, &out, &errOut), tc.code)
			if tc.code == 0 {
				testutil.Contains(t, out.String(), tc.want)
				testutil.Equal(t, errOut.String(), "")
			} else {
				testutil.Contains(t, errOut.String(), tc.want)
				testutil.Equal(t, out.String(), "")
			}
		})
	}
}

func TestStartCommandMissingDaemon(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out, errOut bytes.Buffer
	testutil.Equal(t, startCommand([]string{"-p", "dotfiles", "prompt"}, &out, &errOut), 1)
	testutil.Equal(t, out.String(), "")
	testutil.Contains(t, errOut.String(), "argus daemon start")
}

type startPingRPC struct{}

func (startPingRPC) Ping(_ *daemon.Empty, pong *daemon.Empty) error {
	*pong = daemon.Empty{}
	return nil
}

type startTestRPC struct {
	startPingRPC
	requests chan daemon.LaunchTaskReq
	failure  string
}

func (s *startTestRPC) LaunchTask(req *daemon.LaunchTaskReq, resp *daemon.LaunchTaskResp) error {
	s.requests <- *req
	if s.failure != "" {
		return errors.New(s.failure)
	}
	*resp = daemon.LaunchTaskResp{ID: "task-123", Project: "dotfiles"}
	return nil
}

func TestStartCommandRPC(t *testing.T) {
	const prompt = "  add kitlangton/tap/scrawl cask to Brewfile\nthen check it  "
	for _, tc := range []struct {
		name, project, failure, wantErr string
		args                            []string
		oldDaemon                       bool
	}{
		{name: "infer", args: []string{prompt}},
		{name: "short project flag", args: []string{"-p", "dotfiles", prompt}, project: "dotfiles"},
		{name: "long project flag", args: []string{"--project=dotfiles", prompt}, project: "dotfiles"},
		{name: "rejected", args: []string{prompt}, failure: "use -p <project>", wantErr: "use -p <project>"},
		{name: "old daemon", args: []string{prompt}, oldDaemon: true, wantErr: "argus daemon restart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &startTestRPC{requests: make(chan daemon.LaunchTaskReq, 4), failure: tc.failure}
			if tc.oldDaemon {
				serveStartRPC(t, svc.startPingRPC)
			} else {
				serveStartRPC(t, svc)
			}
			cwd, err := os.Getwd()
			testutil.NoError(t, err)
			var out, errOut bytes.Buffer
			code := startCommand(tc.args, &out, &errOut)
			if tc.wantErr == "" {
				testutil.Equal(t, code, 0)
				testutil.Equal(t, out.String(), "Started task task-123 in project \"dotfiles\"\n")
				testutil.Equal(t, errOut.String(), "")
			} else {
				testutil.Equal(t, code, 1)
				testutil.Contains(t, errOut.String(), tc.wantErr)
				testutil.Equal(t, out.String(), "")
			}
			if !tc.oldDaemon {
				testutil.Equal(t, len(svc.requests), 1)
				if tc.project != "" {
					cwd = ""
				}
				want := daemon.LaunchTaskReq{Prompt: prompt, Project: tc.project, Cwd: cwd}
				testutil.Equal(t, <-svc.requests, want)
			}
		})
	}
}

func serveStartRPC(t *testing.T, service any) {
	t.Helper()
	// Keep the socket path under macOS's 104-byte limit.
	home, err := os.MkdirTemp("", "as")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	sock := daemon.DefaultSocketPath()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(sock), 0o700))
	ln, err := net.Listen("unix", sock)
	testutil.NoError(t, err)
	srv := rpc.NewServer()
	testutil.NoError(t, srv.RegisterName("Daemon", service))
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var prefix [1]byte
		if _, err := io.ReadFull(conn, prefix[:]); err == nil && prefix[0] == 'R' {
			srv.ServeCodec(jsonrpc.NewServerCodec(conn))
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
}
