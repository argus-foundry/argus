package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/board/migrate/migrationtest"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/board"
	"github.com/argus-foundry/argus/internal/board/takkconn"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/mcp"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
	"github.com/argus-foundry/takk/client"
)

func TestDaemonTakkBoardConfiguredSurfaces(t *testing.T) {
	for _, tc := range []struct {
		name string
		api  bool
	}{{"REST enabled", true}, {"REST disabled", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dataDir := t.TempDir()
			database, err := db.Open(filepath.Join(dataDir, "data.sql"))
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, database.Close()) })
			mcpListener, err := net.Listen("tcp4", "127.0.0.1:0")
			testutil.NoError(t, err)
			apiListener, err := net.Listen("tcp4", "127.0.0.1:0")
			testutil.NoError(t, err)
			mcpPort := mcpListener.Addr().(*net.TCPAddr).Port
			apiPort := apiListener.Addr().(*net.TCPAddr).Port
			testutil.NoError(t, mcpListener.Close())
			testutil.NoError(t, apiListener.Close())
			conf := fmt.Sprintf(`[board]
backend = "takk"
port = 0
[kb]
enabled = true
http_port = %d
metis_vault_path = ""
[api]
enabled = %t
http_port = %d
[resident]
enabled = false
`, mcpPort, tc.api, apiPort)
			testutil.NoError(t, os.WriteFile(filepath.Join(dataDir, config.FileName), []byte(conf), 0o600))
			testutil.Equal(t, database.Config().Board.Port, 0)
			testutil.NoError(t, database.ConfigFileErr())

			parent, err := database.CreateHeraOrchestrator("parent", "")
			testutil.NoError(t, err)
			coordTask := &model.Task{Name: "Parent coordinator", Status: model.StatusInReview, Worktree: t.TempDir()}
			testutil.NoError(t, database.Add(coordTask))
			coord, _, err := database.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
				OrchestratorID: parent.ID, Kind: db.HeraKindCoordinator, Name: "coord", ArgusProject: "test",
			}, coordTask.ID, coordTask.Worktree)
			testutil.NoError(t, err)
			legacy, err := migrationtest.Post(database, coord.ID, "fyi", "Legacy snapshot", "")
			testutil.NoError(t, err)
			before := legacyBoardDigest(t, database)

			d := New(database)
			d.EnableBoardService()
			d.usageBudgetProbe = func(_ context.Context) error { return nil }
			d.codexProbe = func(_ context.Context) error { return nil }
			// Keep the socket below macOS's 104-byte pathname limit.
			sockDir, err := os.MkdirTemp("", "argus-board-")
			testutil.NoError(t, err)
			t.Cleanup(func() { testutil.NoError(t, os.RemoveAll(sockDir)) })
			sock := filepath.Join(sockDir, "d.sock")
			serveTestServer(t, d, sock)
			waitForSocket(t, sock)
			rpcClient := dialRPC(t, sock)
			var pong PongResp
			testutil.NoError(t, rpcClient.Call("Daemon.Ping", &Empty{}, &pong))
			d.mu.Lock()
			mcpPort, apiPort = d.mcpPort, d.apiPort
			d.mu.Unlock()
			testutil.True(t, mcpPort > 0)
			conn, err := takkconn.Open(database.Config().Board)
			testutil.NoError(t, err)

			const subject = "Rollout decision"
			posted := mountedBoardPost(t, mcpPort, coordTask.Worktree, "decision", subject)
			testutil.True(t, posted.ID > legacy.ID)
			raw, err := conn.GetItem(t.Context(), posted.ID)
			testutil.NoError(t, err)
			testutil.Equal(t, raw.Subject, subject)
			if tc.api {
				testutil.True(t, apiPort > 0)
				items := mountedBoardRead(t, apiPort, coord.ID)
				testutil.Equal(t, len(items), 2)
				testutil.Equal(t, items[1].ID, posted.ID)
				testutil.Equal(t, items[1].Subject, subject)
				checkMountedBoardReap(t, d, mcpPort, parent.ID, coord.ID)
				residentReq, residentRole := mountedResidentRequest(t, database)
				var reply ResidentPermissionResp
				testutil.NoError(t, rpcClient.Call("Daemon.ResidentPermission", &residentReq, &reply))
				if reply.Error != "" {
					t.Fatalf("could not queue resident permission: %s", reply.Error)
				}
				testutil.False(t, reply.Allow)
				approvals := mountedBoardRead(t, apiPort, residentRole)
				testutil.Equal(t, len(approvals), 1)
				testutil.Equal(t, approvals[0].ID, reply.BoardID)
				testutil.True(t, approvals[0].ResidentApproval)
				// The human approval entry point is the local command, which
				// records the result before the daemon applies the Takk job.
				testutil.NoError(t, board.RecordResidentApprovalDecision(database, reply.BoardID, approvals[0].UpdatedAt, residentReq.Call.Launch, true, time.Now()))
				approvalID := reply.BoardID
				testutil.NoError(t, rpcClient.Call("Daemon.ResidentPermission", &residentReq, &reply))
				testutil.True(t, reply.Allow)
				testutil.NoError(t, rpcClient.Call("Daemon.ResidentPermission", &residentReq, &reply))
				testutil.False(t, reply.Allow)
				awaitBoardTick(t, "Takk approval closure", func() bool {
					closed, err := conn.GetItem(t.Context(), approvalID)
					testutil.NoError(t, err)
					return err == nil && closed.Terminal
				})
			} else {
				testutil.Equal(t, apiPort, 0)
				response, err := conn.RespondAsHuman(t.Context(), raw.BoardID, "argus-human", []client.Response{{
					ItemID: raw.ID, ExpectedRevision: raw.Revision, ActionID: "without-api", Action: "answer", Choice: "other", Note: "Proceed without REST",
				}})
				testutil.NoError(t, err)
				testutil.Equal(t, response.Results[0].Outcome, "resolved")
				awaitBoardTick(t, "Takk feedback queued for pane delivery", func() bool {
					mail, err := database.HeraInbox(coord.ID)
					testutil.NoError(t, err)
					if len(mail) != 1 || mail[0].DeliveryMode != db.HeraDeliveryIdleSubmit {
						return false
					}
					testutil.Contains(t, mail[0].Body, "Proceed without REST")
					return true
				})
			}
			testutil.Equal(t, legacyBoardDigest(t, database), before)
		})
	}
}

func legacyBoardDigest(t *testing.T, database *db.DB) string {
	t.Helper()
	snapshot, err := database.ReadLegacyBoards(t.Context())
	testutil.NoError(t, err)
	digest, err := snapshot.Digest()
	testutil.NoError(t, err)
	return digest
}

func mountedBoardPost(t *testing.T, port int, cwd, kind, subject string) db.HeraBoardItem {
	t.Helper()
	args := fmt.Sprintf(`{"cwd":%q,"kind":%q,"subject":%q}`, cwd, kind, subject)
	if kind == "task" {
		args = strings.TrimSuffix(args, "}") + `,"task":{"state":"pending"}}`
	}
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"hera_board_post","arguments":%s}}`, args)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/mcp", port), strings.NewReader(body))
	testutil.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	testutil.NoError(t, err)
	defer res.Body.Close()
	testutil.Equal(t, res.StatusCode, http.StatusOK)
	var out struct{ Result mcp.ToolCallResult }
	testutil.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	if len(out.Result.Content) != 1 || out.Result.IsError {
		t.Fatalf("board post failed: %+v", out.Result)
	}
	var item db.HeraBoardItem
	testutil.NoError(t, json.Unmarshal([]byte(out.Result.Content[0].Text), &item))
	return item
}

func mountedBoardRead(t *testing.T, port int, role int64) []db.HeraBoardItem {
	t.Helper()
	token, err := os.ReadFile(filepath.Join(db.DataDir(), "api-token"))
	testutil.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/hera/roles/%d/board", port, role), nil)
	testutil.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	testutil.NoError(t, err)
	defer res.Body.Close()
	testutil.Equal(t, res.StatusCode, http.StatusOK)
	var out struct{ Items []db.HeraBoardItem }
	testutil.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return out.Items
}

func checkMountedBoardReap(t *testing.T, d *Daemon, mcpPort int, parentID, coordID int64) {
	t.Helper()
	child, err := d.db.CreateHeraOrchestrator("child", "")
	testutil.NoError(t, err)
	childTask := &model.Task{Name: "Child coordinator", Status: model.StatusInReview, Worktree: t.TempDir()}
	testutil.NoError(t, d.db.Add(childTask))
	_, _, err = d.db.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
		OrchestratorID: child.ID, Kind: db.HeraKindCoordinator, Name: "coord", ArgusProject: "test",
	}, childTask.ID, childTask.Worktree)
	testutil.NoError(t, err)
	mountedBoardPost(t, mcpPort, childTask.Worktree, "task", "Unfinished child work")
	for _, name := range []string{"blocked-worker", "ready-worker"} {
		task := &model.Task{Name: name, Status: model.StatusComplete}
		testutil.NoError(t, d.db.Add(task))
		role, _, err := d.db.CreateHeraRoleWithBinding(db.CreateHeraRoleInput{
			OrchestratorID: parentID, Kind: db.HeraKindWorker, Name: name, ArgusProject: "test",
		}, task.ID, t.TempDir())
		testutil.NoError(t, err)
		if name == "blocked-worker" {
			testutil.NoError(t, d.db.CreateHeraOrchLink(parentID, child.ID, role.ID))
		}
	}
	d.heraReapNudger.Sweep()
	mail, err := d.db.HeraInbox(coordID)
	testutil.NoError(t, err)
	if len(mail) != 1 {
		t.Fatalf("got %d reap nudges, want 1", len(mail))
	}
	testutil.Contains(t, mail[0].Body, "ready-worker")
	testutil.False(t, strings.Contains(mail[0].Body, "blocked-worker"))
}

func mountedResidentRequest(t *testing.T, database *db.DB) (ResidentPermissionReq, int64) {
	t.Helper()
	resident, _, err := database.EnsureResidentTask(t.TempDir())
	testutil.NoError(t, err)
	orch, err := database.EnsureResidentOrchestrator(resident.ID)
	testutil.NoError(t, err)
	bindings, err := database.ListHeraLiveBindingsByTask(resident.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, len(bindings), 1)
	testutil.Equal(t, bindings[0].OrchestratorID, orch.ID)
	const token = "test-private-token"
	launch := agent.ResidentApprovalLaunch{
		Token: token, Generation: agent.HashResidentMCPToken(token), TaskID: resident.ID,
		Session: "test-session", Cwd: resident.Worktree,
	}
	raw, err := json.Marshal(launch)
	testutil.NoError(t, err)
	testutil.NoError(t, os.MkdirAll(filepath.Dir(agent.ResidentApprovalLaunchPath()), 0o700))
	testutil.NoError(t, os.WriteFile(agent.ResidentApprovalLaunchPath(), raw, 0o600))
	return ResidentPermissionReq{Token: token, Call: db.ApprovalCall{
		TaskID: launch.TaskID, Launch: launch.Generation, Session: launch.Session, Cwd: launch.Cwd,
		Tool: "mcp__test__write", Input: json.RawMessage(`{"body":"exact"}`),
		Server: json.RawMessage(`{"name":"test"}`),
	}}, bindings[0].RoleID
}

func awaitBoardTick(t *testing.T, description string, reached func() bool) {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if reached() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", description)
		case <-ticker.C:
		}
	}
}
