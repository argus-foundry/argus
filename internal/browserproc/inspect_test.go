package browserproc

import (
	"context"
	"errors"
	"syscall"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

func TestInspectOwnedNarrowIdentity(t *testing.T) {
	request := InspectRequest{TaskID: "task", Generation: "gen", JobID: "job", OwnerPID: 19, Executable: "/cache/chrome-headless-shell", Executables: []string{"/cache/chrome-headless-shell", "/cache/chrome"}, Worktree: testWT}
	root := ownedCandidate{pid: 20, parent: 19, started: 12345, executable: request.Executable, cwd: testWT, args: []string{request.Executable, "--remote-debugging-pipe", "--user-data-dir=/tmp/playwright_chromiumdev_profile-unique"}}
	for _, tc := range []string{"valid", "empty", "ambiguous", "wrong owner", "wrong executable", "outside cwd", "personal profile", "missing pipe", "helper", "unknown start", "check empty", "check existing", "check other mode"} {
		t.Run(tc, func(t *testing.T) {
			r := request
			p := root
			p.args = append([]string(nil), root.args...)
			list := []ownedCandidate{p}
			switch tc {
			case "empty", "check empty":
				list = nil
			case "ambiguous":
				list = append(list, p)
			case "wrong owner":
				list[0].parent = 100
			case "wrong executable":
				list[0].executable = "/personal/chrome"
			case "outside cwd":
				list[0].cwd = "/personal"
			case "personal profile":
				list[0].args[2] = "--user-data-dir=/personal/profile"
			case "missing pipe":
				list[0].args[1] = "--other"
			case "helper":
				list[0].args = append(list[0].args, "--type=renderer")
			case "unknown start":
				list[0].started = 0
			case "check other mode":
				list[0].executable = "/cache/chrome"
			}
			if tc == "check empty" || tc == "check existing" || tc == "check other mode" {
				r.CheckEmpty = true
			}
			got, err := selectOwned(r, list)
			switch tc {
			case "valid":
				testutil.NoError(t, err)
				testutil.Equal(t, got.BrowserPID, 20)
				testutil.Equal(t, got.ProcessStart, "12345")
				testutil.Equal(t, got.Generation, "gen")
			case "check empty":
				testutil.NoError(t, err)
			default:
				testutil.Equal(t, err != nil, true)
			}
		})
	}
	_, err := selectOwned(InspectRequest{}, nil)
	testutil.Equal(t, errors.Is(err, ErrOwnedInspection), true)
}

type fakeOwnedProcess struct {
	parent         int32
	exe, cwd, fail string
	args           []string
	started        int64
	status         string
}

func (p fakeOwnedProcess) StatusWithContext(context.Context) ([]string, error) {
	if p.status == "unavailable" {
		return nil, syscall.EPERM
	}
	return []string{p.status}, nil
}

func TestInspectionFailureStageIsAllowlisted(t *testing.T) {
	for _, tc := range []struct {
		status, want string
	}{
		{"running", "executable"},
		{"zombie", "executable_zombie"},
		{"unavailable", "executable"},
		{"sensitive upstream text", "executable"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			err := inspectionFailure(context.Background(), "executable", fakeOwnedProcess{status: tc.status})
			testutil.ErrorIs(t, err, ErrOwnedInspection)
			testutil.Equal(t, InspectionFailureStage(err), tc.want)
			testutil.Equal(t, err.Error(), ErrOwnedInspection.Error())
		})
	}
	testutil.Equal(t, InspectionFailureStage(errors.New("sensitive upstream text")), "unavailable")
}

func (p fakeOwnedProcess) PpidWithContext(context.Context) (int32, error) {
	if p.fail == "parent" {
		return 0, syscall.EPERM
	}
	return p.parent, nil
}
func (p fakeOwnedProcess) ExeWithContext(context.Context) (string, error) {
	if p.fail == "generic exe" {
		return "", errors.New("proc_pidpath returned 0")
	}
	if p.fail == "exe" {
		return "", syscall.EPERM
	}
	if p.fail == "vanished exe" {
		return "", syscall.ESRCH
	}
	return p.exe, nil
}
func (p fakeOwnedProcess) CmdlineSliceWithContext(context.Context) ([]string, error) {
	if p.fail == "args" {
		return nil, syscall.EPERM
	}
	return p.args, nil
}
func (p fakeOwnedProcess) CwdWithContext(context.Context) (string, error) {
	if p.fail == "generic cwd" {
		return "", errors.New("proc_pidinfo error")
	}
	if p.fail == "cwd" {
		return "", syscall.EPERM
	}
	return p.cwd, nil
}

func TestInspectOwnedCorroboratesGenericDarwinDisappearance(t *testing.T) {
	for _, field := range []string{"generic exe", "generic cwd"} {
		for _, state := range []string{"gone", "reused", "live unreadable", "existence unavailable", "identity unavailable"} {
			t.Run(field+"/"+state, func(t *testing.T) {
				r, record, _, _ := closeFixture(t)
				old := fakeOwnedProcess{parent: 19, exe: r.Executable, cwd: r.Worktree, started: 12344, args: []string{r.Executable, "--remote-debugging-pipe", "--user-data-dir=" + record.Profile}, fail: field}
				current := old
				current.fail = ""
				current.started = 12345
				oldReads := 0
				ops := ownedInspectionOps{
					pids: func(context.Context) ([]int32, error) { return []int32{18, 20}, nil },
					get: func(_ context.Context, pid int32) (ownedProcess, error) {
						if pid == 20 {
							return current, nil
						}
						oldReads++
						if oldReads > 1 && state == "identity unavailable" {
							return nil, syscall.EPERM
						}
						fresh := old
						if oldReads > 1 && state == "reused" {
							fresh.started++
						}
						return fresh, nil
					},
					exists: func(_ context.Context, pid int32) (bool, error) {
						testutil.Equal(t, pid, int32(18))
						if state == "existence unavailable" {
							return false, syscall.EPERM
						}
						return state != "gone", nil
					},
				}
				got, err := inspectOwned(context.Background(), r, ops)
				if state == "gone" || state == "reused" {
					testutil.NoError(t, err)
					testutil.Equal(t, got.BrowserPID, 20)
				} else {
					testutil.ErrorIs(t, err, ErrOwnedInspection)
				}
			})
		}
	}
}
func (p fakeOwnedProcess) CreateTimeWithContext(context.Context) (int64, error) {
	if p.fail == "started" {
		return 0, syscall.EPERM
	}
	return p.started, nil
}

func TestInspectOwnedCandidateFailuresStayLocal(t *testing.T) {
	for _, tc := range []string{"valid", "vanished unrelated", "unreadable unrelated", "other parent", "other exe", "vanished exe", "exe", "args", "cwd", "started", "pids", "canceled", "empty canceled", "invalid"} {
		t.Run(tc, func(t *testing.T) {
			r, record, _, _ := closeFixture(t)
			testutil.Equal(t, r.OwnerPID, 19)
			root := fakeOwnedProcess{parent: 19, exe: r.Executable, cwd: r.Worktree, started: 12345, args: []string{r.Executable, "--remote-debugging-pipe", "--user-data-dir=" + record.Profile}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ops := ownedInspectionOps{
				pids: func(context.Context) ([]int32, error) {
					if tc == "pids" {
						return nil, syscall.EPERM
					}
					if tc == "canceled" || tc == "empty canceled" {
						cancel()
					}
					if tc == "empty canceled" {
						return nil, nil
					}
					return []int32{100, 20}, nil
				},
				get: func(_ context.Context, pid int32) (ownedProcess, error) {
					if pid == 100 {
						switch tc {
						case "vanished unrelated":
							return nil, syscall.ESRCH
						case "unreadable unrelated":
							return fakeOwnedProcess{fail: "parent"}, nil
						case "other exe":
							return fakeOwnedProcess{parent: 19, exe: "/personal/chrome"}, nil
						default:
							return fakeOwnedProcess{parent: 99}, nil
						}
					}
					p := root
					if tc == "exe" || tc == "args" || tc == "cwd" || tc == "started" || tc == "vanished exe" {
						p.fail = tc
					}
					return p, nil
				},
			}
			if tc == "invalid" {
				r.OwnerPID = 0
			}
			got, err := inspectOwned(ctx, r, ops)
			switch tc {
			case "valid", "vanished unrelated", "unreadable unrelated", "other parent", "other exe":
				testutil.NoError(t, err)
				testutil.Equal(t, got.BrowserPID, 20)
				testutil.Equal(t, got.ProcessStart, "12345")
			default:
				testutil.ErrorIs(t, err, ErrOwnedInspection)
			}
		})
	}
}

func TestInspectDirectReadsAndRejectsUnavailableFields(t *testing.T) {
	for _, tc := range []string{"valid", "lookup", "parent", "args", "cwd", "started", "group"} {
		t.Run(tc, func(t *testing.T) {
			p := fakeOwnedProcess{parent: 19, cwd: testWT, started: 12345, args: []string{"/cache/chrome-headless-shell", "--remote-debugging-pipe"}, fail: tc}
			lookup := func(context.Context, int32) (ownedProcess, error) {
				if tc == "lookup" {
					return nil, syscall.ESRCH
				}
				return p, nil
			}
			group := func(int) (int, error) {
				if tc == "group" {
					return 0, syscall.EPERM
				}
				return 20, nil
			}
			got, err := inspectDirectWith(context.Background(), 20, lookup, group)
			if tc == "valid" {
				testutil.NoError(t, err)
				testutil.Equal(t, got.Started, int64(12345))
				testutil.Equal(t, got.PID, 20)
				testutil.Equal(t, got.PPID, 19)
				testutil.Equal(t, got.PGID, 20)
				testutil.Equal(t, got.CWD, testWT)
				testutil.Equal(t, got.Command, "/cache/chrome-headless-shell --remote-debugging-pipe")
			} else {
				testutil.Equal(t, err != nil, true)
			}
		})
	}
}
