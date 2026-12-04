package browserproc

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// OwnershipRecord is written by the managed runtime only after launch. A record
// is evidence to corroborate, never authority to signal an arbitrary PID.
type OwnershipRecord struct {
	Version      int    `json:"version"`
	TaskID       string `json:"taskId"`
	Generation   string `json:"generation"`
	JobID        string `json:"jobId"`
	Ownership    string `json:"ownership"`
	OwnerPID     int    `json:"ownerPID"`
	BrowserPID   int    `json:"browserPID"`
	ProcessStart string `json:"processStart"`
	Executable   string `json:"executable"`
	Profile      string `json:"profile"`
	Engine       string `json:"engine"`
	Revision     string `json:"revision"`
	Headed       bool   `json:"headed"`
}

func readOwnershipRecord(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16384 {
		return nil, errors.New("invalid ownership record")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("ownership record changed")
	}
	b, err := io.ReadAll(io.LimitReader(f, 16385))
	if len(b) > 16384 {
		return nil, errors.New("oversized ownership record")
	}
	return b, err
}

// CaptureManaged snapshots only the named generation's independently verified
// browser roots and their captured helpers. Reparenting to PID1 after natural
// agent/adapter exit does not discard the generation's durable record.
func CaptureManaged(worktree, root, taskID, generation, ownershipDir string) []Process {
	return AttributeManaged(Capture(worktree, root), taskID, generation, ownershipDir)
}

// AttributeManaged narrows an existing snapshot to corroborated records. It
// does not discover any process that was absent from the original snapshot.
func AttributeManaged(procs []Process, taskID, generation, ownershipDir string) []Process {
	if taskID == "" || generation == "" || !filepath.IsAbs(ownershipDir) {
		return nil
	}
	info, err := os.Lstat(ownershipDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	ownershipDir = physical(ownershipDir)
	entries, err := os.ReadDir(ownershipDir)
	if err != nil {
		log("managed ownership unavailable", Process{}, nil)
		return nil
	}
	var found []Process
	seen := map[int]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(ownershipDir, entry.Name())
		b, err := readOwnershipRecord(path)
		var record OwnershipRecord
		if err != nil || json.Unmarshal(b, &record) != nil || record.Version != 1 || record.Ownership != "owned" || record.TaskID != taskID || record.Generation != generation || record.JobID == "" || record.OwnerPID <= 1 || record.BrowserPID <= 1 || record.ProcessStart == "" || !filepath.IsAbs(record.Executable) || !filepath.IsAbs(record.Profile) {
			log("skip invalid ownership record", Process{}, nil)
			continue
		}
		for _, p := range procs {
			if !p.Root || p.PID != record.BrowserPID || (p.PPID != 1 && p.PPID != record.OwnerPID) || physical(executable(p.Command)) != record.Executable || !hasProfile(p.Command, record.Profile) {
				continue
			}
			if strconv.FormatInt(p.Started, 10) != record.ProcessStart {
				log("skip changed managed process start", p, nil)
				continue
			}
			for _, candidate := range procs {
				if seen[candidate.PID] || (candidate.PID != p.PID && (candidate.Root || p.PGID != p.PID || candidate.PGID != p.PGID)) {
					continue
				}
				candidate.RecordPath, candidate.Record = path, string(b)
				found = append(found, candidate)
				seen[candidate.PID] = true
			}
		}
	}
	return found
}

func hasProfile(command, profile string) bool {
	needle := " --user-data-dir=" + profile
	i := strings.Index(command, needle)
	if i < 0 {
		return false
	}
	rest := command[i+len(needle):]
	return rest == "" || strings.HasPrefix(rest, " --")
}
