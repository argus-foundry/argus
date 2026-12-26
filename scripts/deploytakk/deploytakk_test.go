// Package deploytakk tests scripts/deploy-takk-board.sh (the iris [deploy]
// hooks: backup, verify, rollback, plus dry-run deploy) in a sandbox. Every
// path lives under t.TempDir(); launchctl, argus and go are fakes on PATH, so
// the real ~/.argus and the live daemon are never touched.
package deploytakk

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/argus-foundry/argus/internal/testutil"
)

// fakeLaunchctl: `print` succeeds; `kickstart` "restarts" the daemon by
// starting a new sleeper as the pid in daemon.pid and logging the board line.
const fakeLaunchctl = `#!/bin/sh
echo "launchctl $*" >> "$FAKE_LOG"
case "$1" in
print) [ ! -f "$ARGUS_DIR/unloaded" ] ;;
bootout) : > "$ARGUS_DIR/unloaded" ;;
bootstrap) rm -f "$ARGUS_DIR/unloaded" ;;
kickstart)
  sleep 120 >/dev/null 2>&1 </dev/null &
  echo $! > "$ARGUS_DIR/daemon.pid"
  echo "[board] embedded Takk listening on 127.0.0.1:$ARGUS_TAKK_PORT" >> "$ARGUS_DIR/daemon.log"
  ;;
esac
`

const fakeArgus = `#!/bin/sh
echo "argus $*" >> "$FAKE_LOG"
exit 0
`

type fixture struct {
	t         *testing.T
	home      string
	argusDir  string
	bin       string
	flog      string
	port      int
	deployDir string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("deploy-takk-board.sh is macOS-only")
	}
	for _, tool := range []string{"sqlite3", "nc", "shasum", "tar", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	home := t.TempDir()
	f := &fixture{t: t, home: home, argusDir: filepath.Join(home, ".argus"),
		flog: filepath.Join(home, "fake.log"), deployDir: filepath.Join(home, "iris-deploy")}
	fb := filepath.Join(home, "fakebin")
	gobin := filepath.Join(home, "gobin")
	for _, d := range []string{fb, gobin, f.argusDir, filepath.Join(f.argusDir, "takk"), f.deployDir} {
		testutil.NoError(t, os.MkdirAll(d, 0o755))
	}
	w := func(p, s string) { testutil.NoError(t, os.WriteFile(p, []byte(s), 0o755)) }
	w(filepath.Join(fb, "launchctl"), fakeLaunchctl)
	w(filepath.Join(fb, "argus"), fakeArgus)
	f.bin = filepath.Join(gobin, "argus")
	w(f.bin, "#!/bin/sh\necho OLD\n")
	testutil.NoError(t, os.WriteFile(filepath.Join(f.argusDir, "takk", "board.db"), []byte("takk"), 0o644))

	db := filepath.Join(f.argusDir, "data.sql")
	sql := "CREATE TABLE tasks(id INTEGER); INSERT INTO tasks VALUES(1);" +
		"CREATE TABLE board_migration(target TEXT, done INTEGER, error TEXT, counts TEXT);" +
		"INSERT INTO board_migration VALUES('x',1,'','{}');"
	out, err := exec.Command("sqlite3", db, sql).CombinedOutput()
	testutil.NoError(t, err)
	t.Logf("sqlite3: %s", out)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	f.port = ln.Addr().(*net.TCPAddr).Port
	t.Cleanup(f.killDaemon)
	return f
}

// startDaemon runs a stand-in "daemon" process and records it in daemon.pid.
func (f *fixture) startDaemon() {
	f.t.Helper()
	cmd := exec.Command("sleep", "120")
	testutil.NoError(f.t, cmd.Start())
	f.t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	testutil.NoError(f.t, os.WriteFile(filepath.Join(f.argusDir, "daemon.pid"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644))
}

func (f *fixture) killDaemon() {
	b, err := os.ReadFile(filepath.Join(f.argusDir, "daemon.pid"))
	if err != nil {
		return
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 1 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// run executes the script and returns combined output + error.
func (f *fixture) run(extraEnv []string, args ...string) (string, error) {
	f.t.Helper()
	script, err := filepath.Abs("../deploy-takk-board.sh")
	testutil.NoError(f.t, err)
	cmd := exec.Command("/bin/bash", append([]string{script}, args...)...)
	cmd.Dir = f.home
	cmd.Env = append([]string{
		"PATH=" + filepath.Join(f.home, "fakebin") + ":/usr/bin:/bin:/usr/sbin:/sbin:" + filepath.Dir(mustLook(f.t, "go")),
		"HOME=" + f.home,
		"TMPDIR=" + f.home,
		"ARGUS_DIR=" + f.argusDir,
		"ARGUS_REPO=" + filepath.Join(f.home, "norepo"),
		"ARGUS_TAKK_PORT=" + strconv.Itoa(f.port),
		"ARGUS_VERIFY_TIMEOUT=6",
		"ARGUS_LOCK_SETTLE=0",
		"GOBIN=" + filepath.Dir(f.bin),
		"GOFLAGS=",
		"FAKE_LOG=" + f.flog,
	}, extraEnv...)
	out, err := cmd.CombinedOutput()
	f.t.Logf("script output:\n%s", out)
	return string(out), err
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	testutil.NoError(t, err)
	return p
}

func (f *fixture) iris() []string {
	return []string{"IRIS_DEPLOY_DIR=" + f.deployDir, "IRIS_DEPLOY_ID=d1", "IRIS_DEPLOY_SHA=abc123"}
}

func (f *fixture) fakeLog() string {
	b, _ := os.ReadFile(f.flog)
	return string(b)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestBackup_WritesIntoIrisDeployDir(t *testing.T) {
	f := newFixture(t)
	out, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	testutil.Contains(t, out, "BACKUP OK")
	for _, name := range []string{"argus.bin", "data.sql", "takk.tgz", "manifest.env"} {
		if !exists(filepath.Join(f.deployDir, name)) {
			t.Errorf("missing %s in $IRIS_DEPLOY_DIR", name)
		}
	}
	for _, p := range []string{f.deployDir, filepath.Join(f.deployDir, "data.sql")} {
		st, err := os.Stat(p)
		testutil.NoError(t, err)
		testutil.Equal(t, st.Mode().Perm()&0o077, os.FileMode(0))
	}
	m, _ := os.ReadFile(filepath.Join(f.deployDir, "manifest.env"))
	testutil.Contains(t, string(m), "DEPLOYED_SHA='abc123'")
	testutil.Contains(t, string(m), "UPDATE_DEPLOY='1'")
	if _, err := os.Stat(filepath.Join(f.argusDir, "backups")); err == nil {
		t.Error("backup must use IRIS_DEPLOY_DIR, not ~/.argus/backups, when it is set")
	}
}

func TestBackup_WithoutIrisDirUsesBackupRoot(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(nil, "backup")
	testutil.NoError(t, err)
	m, _ := filepath.Glob(filepath.Join(f.argusDir, "backups", "takk-deploy-*", "manifest.env"))
	testutil.Equal(t, len(m), 1)
}

func TestBackup_DryRunChangesNothing(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(f.iris(), "backup", "--dry-run")
	testutil.NoError(t, err)
	if exists(filepath.Join(f.deployDir, "manifest.env")) || exists(filepath.Join(f.deployDir, "data.sql")) {
		t.Error("dry run wrote backup files")
	}
}

func TestBackup_FailsWithoutDatabase(t *testing.T) {
	f := newFixture(t)
	testutil.NoError(t, os.Remove(filepath.Join(f.argusDir, "data.sql")))
	out, err := f.run(f.iris(), "backup", "--yes")
	if err == nil {
		t.Fatal("backup must exit non-zero without a database")
	}
	testutil.Contains(t, out, "database not found")
}

func TestVerify_PassesWhenBoardIsUp(t *testing.T) {
	f := newFixture(t)
	f.startDaemon()
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	// Simulate iris's restart: a new listener line lands after the backup.
	lf, err := os.OpenFile(filepath.Join(f.argusDir, "daemon.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	testutil.NoError(t, err)
	_, _ = lf.WriteString("[board] embedded Takk listening on 127.0.0.1:" + strconv.Itoa(f.port) + "\n")
	_ = lf.Close()
	out, err := f.run(f.iris(), "verify")
	testutil.NoError(t, err)
	testutil.Contains(t, out, "VERIFY OK")
	testutil.Contains(t, f.fakeLog(), "argus doctor")
}

func TestVerify_FailsWhenBoardNeverListens(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	// No listener line is written, so the wait times out (6s).
	out, err := f.run(f.iris(), "verify")
	if err == nil {
		t.Fatal("verify must exit non-zero when the board listener line never appears")
	}
	testutil.Contains(t, out, "not seen in daemon.log")
}

func TestVerify_IgnoresListenerLineFromBeforeTheBackup(t *testing.T) {
	f := newFixture(t)
	old := "[board] embedded Takk listening on 127.0.0.1:1\n"
	testutil.NoError(t, os.WriteFile(filepath.Join(f.argusDir, "daemon.log"), []byte(old), 0o644))
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	_, err = f.run(f.iris(), "verify")
	if err == nil {
		t.Fatal("a pre-backup listener line must not satisfy verify")
	}
}

func TestVerify_DryRun(t *testing.T) {
	f := newFixture(t)
	out, err := f.run(f.iris(), "verify", "--dry-run")
	testutil.NoError(t, err)
	testutil.Contains(t, out, "dry run")
}

func TestRollback_RestoresBinaryKeepsDBAndRestartsDaemon(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	// Simulate iris's build replacing the binary and the DB moving on.
	testutil.NoError(t, os.WriteFile(f.bin, []byte("#!/bin/sh\necho NEW\n"), 0o755))
	out, err := exec.Command("sqlite3", filepath.Join(f.argusDir, "data.sql"), "INSERT INTO tasks VALUES(2);").CombinedOutput()
	testutil.NoError(t, err)
	t.Logf("sqlite3: %s", out)

	rout, err := f.run(f.iris(), "rollback", "--yes")
	testutil.NoError(t, err)
	testutil.Contains(t, rout, "database mode: keep")
	b, _ := os.ReadFile(f.bin)
	testutil.Contains(t, string(b), "OLD")
	cnt, err := exec.Command("sqlite3", filepath.Join(f.argusDir, "data.sql"), "SELECT COUNT(*) FROM tasks;").Output()
	testutil.NoError(t, err)
	testutil.Equal(t, strings.TrimSpace(string(cnt)), "2")
	testutil.Contains(t, f.fakeLog(), "launchctl kickstart -k")
}

// An unloaded job cannot be respawned by launchd while files are swapped.
func TestRollback_UnloadsTheJobAroundTheRestore(t *testing.T) {
	f := newFixture(t)
	plist := filepath.Join(f.home, "daemon.plist")
	testutil.NoError(t, os.WriteFile(plist, []byte("x"), 0o644))
	env := append(f.iris(), "ARGUS_LAUNCHD_PLIST="+plist)
	_, err := f.run(env, "backup", "--yes")
	testutil.NoError(t, err)
	_, err = f.run(env, "rollback", "--yes")
	testutil.NoError(t, err)
	log := f.fakeLog()
	out, in := strings.Index(log, "launchctl bootout"), strings.Index(log, "launchctl bootstrap")
	stop := strings.Index(log, "argus daemon stop")
	testutil.True(t, out >= 0 && in > out)
	testutil.True(t, stop < 0 || (stop > out && stop < in))
}

func TestRollback_RestoreDBFlagRestoresSnapshot(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	out, err := exec.Command("sqlite3", filepath.Join(f.argusDir, "data.sql"), "INSERT INTO tasks VALUES(2);").CombinedOutput()
	testutil.NoError(t, err)
	t.Logf("sqlite3: %s", out)
	// `daemon stop` is the fake argus binary at f.bin's restored copy; give it a
	// harmless OLD script that exits 0.
	_, err = f.run(f.iris(), "rollback", "--yes", "--restore-db")
	testutil.NoError(t, err)
	cnt, err := exec.Command("sqlite3", filepath.Join(f.argusDir, "data.sql"), "SELECT COUNT(*) FROM tasks;").Output()
	testutil.NoError(t, err)
	testutil.Equal(t, strings.TrimSpace(string(cnt)), "1")
}

func TestRollback_DryRunTouchesNothing(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(f.bin, []byte("#!/bin/sh\necho NEW\n"), 0o755))
	_, err = f.run(f.iris(), "rollback", "--yes", "--dry-run")
	testutil.NoError(t, err)
	b, _ := os.ReadFile(f.bin)
	testutil.Contains(t, string(b), "NEW")
	if strings.Contains(f.fakeLog(), "kickstart") {
		t.Error("dry-run rollback restarted the daemon")
	}
}

func TestRollback_FailsWithoutManifest(t *testing.T) {
	f := newFixture(t)
	out, err := f.run(f.iris(), "rollback", "--yes")
	if err == nil {
		t.Fatal("rollback must fail when the deploy dir has no manifest")
	}
	testutil.Contains(t, out, "manifest.env")
}

func TestUnknownCommandExitsNonZero(t *testing.T) {
	f := newFixture(t)
	_, err := f.run(nil, "bogus")
	if err == nil {
		t.Fatal("unknown command must exit non-zero")
	}
}

func (f *fixture) takkSQL(path, sql string) string {
	f.t.Helper()
	out, err := exec.Command("sqlite3", path, sql).CombinedOutput()
	testutil.NoError(f.t, err)
	return strings.TrimSpace(string(out))
}

func TestRollback_TakkSchema(t *testing.T) {
	for _, tc := range []struct {
		name, upgrade, flag, rows string
		aside                     bool
	}{
		{"an upgraded board is restored", "PRAGMA user_version=9;", "--keep-db", "1", true},
		{"restore-db restores it too", "PRAGMA user_version=9;", "--restore-db", "1", true},
		{"an unchanged schema keeps the board", "", "--keep-db", "2", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			board := filepath.Join(f.argusDir, "takk", "board.sqlite")
			f.takkSQL(board, "PRAGMA user_version=8; CREATE TABLE items(id INTEGER); INSERT INTO items VALUES(1);"+
				"CREATE TABLE notices(id INTEGER PRIMARY KEY AUTOINCREMENT, v INTEGER); INSERT INTO notices(v) VALUES(1);"+
				"CREATE TABLE board_sequences(name TEXT PRIMARY KEY, value INTEGER); INSERT INTO board_sequences VALUES('item',1);")
			_, err := f.run(f.iris(), "backup", "--yes")
			testutil.NoError(t, err)
			testutil.Equal(t, f.takkSQL(filepath.Join(f.deployDir, "board.sqlite"), "SELECT COUNT(*) FROM items;"), "1")
			testutil.Equal(t, mode(t, f.deployDir), 0o700)
			testutil.Equal(t, mode(t, filepath.Join(f.deployDir, "board.sqlite")), 0o600)
			f.takkSQL(board, "INSERT INTO items VALUES(2); INSERT INTO notices(v) VALUES(2); UPDATE board_sequences SET value=2; "+tc.upgrade)

			out, err := f.run(f.iris(), "rollback", "--yes", tc.flag)
			testutil.NoError(t, err)
			testutil.Equal(t, f.takkSQL(board, "SELECT COUNT(*) FROM items;"), tc.rows)
			testutil.Equal(t, f.takkSQL(board, "PRAGMA user_version;"), "8")
			aside, err := filepath.Glob(filepath.Join(f.argusDir, "takk.rolledback-*"))
			testutil.NoError(t, err)
			testutil.Equal(t, len(aside) == 1, tc.aside)
			if tc.aside {
				testutil.Equal(t, f.takkSQL(filepath.Join(aside[0], "board.sqlite"), "SELECT COUNT(*) FROM items;"), "2")
				testutil.Contains(t, out, "daemon stop")
			}
			// Ids already handed out are never reissued.
			testutil.Equal(t, f.takkSQL(board, "INSERT INTO notices(v) VALUES(3); SELECT MAX(id) FROM notices;"), "3")
			testutil.Equal(t, f.takkSQL(board, "SELECT value FROM board_sequences WHERE name='item';"), "2")
			snaps, err := filepath.Glob(filepath.Join(f.deployDir, "pre-rollback-*"))
			testutil.NoError(t, err)
			testutil.Equal(t, len(snaps), 1)
			testutil.Equal(t, mode(t, snaps[0]), 0o700)
			t.Log(out)
		})
	}
}

// upgradedBoard backs up a schema-8 board, then upgrades it as a new build would.
func upgradedBoard(t *testing.T) (f *fixture, board string) {
	t.Helper()
	f = newFixture(t)
	board = filepath.Join(f.argusDir, "takk", "board.sqlite")
	f.takkSQL(board, "PRAGMA user_version=8; CREATE TABLE items(id INTEGER); INSERT INTO items VALUES(1);"+
		"CREATE TABLE notices(id INTEGER PRIMARY KEY AUTOINCREMENT, v INTEGER); CREATE TABLE board_sequences(name TEXT, value INTEGER);")
	// A journal caught mid-commit must not reach the backup.
	testutil.NoError(t, os.WriteFile(board+"-journal", nil, 0o600))
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)
	f.takkSQL(board, "INSERT INTO items VALUES(2); PRAGMA user_version=9;")
	return f, board
}

// A rollback that cannot finish leaves the live board where it was and the
// daemon down, and running it again must not report success over no board.
func TestRollback_FailedRestoreKeepsTheBoard(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(t *testing.T, f *fixture, board string)
		want   string
	}{
		{"corrupt tarball", func(t *testing.T, f *fixture, _ string) {
			testutil.NoError(t, os.WriteFile(filepath.Join(f.deployDir, "takk.tgz"), []byte("junk"), 0o600))
		}, "takk restore failed"},
		{"ids cannot be carried", func(_ *testing.T, f *fixture, board string) {
			f.takkSQL(board, "DROP TABLE board_sequences;")
		}, "could not carry"},
		{"missing tarball", func(t *testing.T, f *fixture, _ string) {
			testutil.NoError(t, os.Remove(filepath.Join(f.deployDir, "takk.tgz")))
		}, "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, board := upgradedBoard(t)
			tc.damage(t, f, board)
			for range 2 {
				out, err := f.run(f.iris(), "rollback", "--yes")
				testutil.True(t, err != nil)
				testutil.Contains(t, out, tc.want)
				testutil.Contains(t, out, "left the daemon stopped")
				testutil.Equal(t, f.takkSQL(board, "SELECT COUNT(*) FROM items;"), "2")
			}
			testutil.True(t, !strings.Contains(f.fakeLog(), "kickstart"))
		})
	}
}

func TestRollback_RefusesAMissingBoard(t *testing.T) {
	f, board := upgradedBoard(t)
	testutil.NoError(t, os.Remove(board))
	out, err := f.run(f.iris(), "rollback", "--yes")
	testutil.True(t, err != nil)
	testutil.Contains(t, out, "is missing")
	testutil.True(t, !strings.Contains(f.fakeLog(), "kickstart"))
}

func TestRollback_RestoredBoardHasNoStrayJournal(t *testing.T) {
	f, board := upgradedBoard(t)
	_, err := f.run(f.iris(), "rollback", "--yes")
	testutil.NoError(t, err)
	testutil.True(t, !exists(board+"-journal"))
	testutil.Equal(t, f.takkSQL(board, "SELECT COUNT(*) FROM items;"), "1")
	stray, err := filepath.Glob(filepath.Join(f.argusDir, "takk.restoring-*"))
	testutil.NoError(t, err)
	testutil.Equal(t, len(stray), 0)
}

// A daemon an open TUI forks must not get in while files are swapped.
func TestRollback_DaemonLockKeepsOtherDaemonsOut(t *testing.T) {
	t.Run("held by another daemon", func(t *testing.T) {
		f, board := upgradedBoard(t)
		lock, err := os.OpenFile(filepath.Join(f.argusDir, "daemon.lock"), os.O_CREATE|os.O_RDWR, 0o600)
		testutil.NoError(t, err)
		defer lock.Close()
		testutil.NoError(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)) //nolint:gosec // G115: a file descriptor fits an int
		out, err := f.run(f.iris(), "rollback", "--yes")
		testutil.True(t, err != nil)
		testutil.Contains(t, out, "another daemon holds")
		testutil.Equal(t, f.takkSQL(board, "SELECT COUNT(*) FROM items;"), "2")
	})
	t.Run("held by rollback until the restart", func(t *testing.T) {
		f, _ := upgradedBoard(t)
		// Both fakes try to take the lock at the moment they run.
		probe := `perl -MFcntl=:flock -e 'open(my $f, ">>", "$ENV{ARGUS_DIR}/daemon.lock"); exit(flock($f, LOCK_EX|LOCK_NB) ? 0 : 1)' && s=free || s=held`
		fb := filepath.Join(f.home, "fakebin")
		testutil.NoError(t, os.WriteFile(filepath.Join(fb, "tar"),
			[]byte("#!/bin/sh\n"+probe+"\necho \"tar $s $*\" >> \"$FAKE_LOG\"\nexec /usr/bin/tar \"$@\"\n"), 0o755))
		testutil.NoError(t, os.WriteFile(filepath.Join(fb, "launchctl"),
			[]byte(strings.Replace(fakeLaunchctl, "kickstart)", "kickstart)\n  "+probe+"; echo \"kickstart $s\" >> \"$FAKE_LOG\"", 1)), 0o755))
		_, err := f.run(f.iris(), "rollback", "--yes")
		testutil.NoError(t, err)
		testutil.Contains(t, f.fakeLog(), "tar held -C")
		testutil.Contains(t, f.fakeLog(), "kickstart free")
	})
}

// The session-supervisor keeps data.sql open across a database restore.
func TestRollback_RestoreDBWithTheDatabaseOpen(t *testing.T) {
	f := newFixture(t)
	db := filepath.Join(f.argusDir, "data.sql")
	f.takkSQL(db, "PRAGMA journal_mode=WAL;")
	_, err := f.run(f.iris(), "backup", "--yes")
	testutil.NoError(t, err)

	holder := exec.Command("sqlite3", db)
	stdin, err := holder.StdinPipe()
	testutil.NoError(t, err)
	stdout, err := holder.StdoutPipe()
	testutil.NoError(t, err)
	testutil.NoError(t, holder.Start())
	t.Cleanup(func() { _ = stdin.Close(); _ = holder.Wait() })
	ask := func(sql string) string {
		_, err := io.WriteString(stdin, sql+"\n")
		testutil.NoError(t, err)
		buf := make([]byte, 64)
		n, err := stdout.Read(buf)
		testutil.NoError(t, err)
		return strings.TrimSpace(string(buf[:n]))
	}
	testutil.Equal(t, ask("INSERT INTO tasks VALUES(2); SELECT COUNT(*) FROM tasks;"), "2")

	_, err = f.run(f.iris(), "rollback", "--yes", "--restore-db")
	testutil.NoError(t, err)
	testutil.Equal(t, ask("SELECT COUNT(*) FROM tasks;"), "1")
	testutil.Equal(t, f.takkSQL(db, "SELECT COUNT(*) FROM tasks;"), "1")
}

// A damaged data.sql is what --restore-db is for.
func TestRollback_DamagedDatabase(t *testing.T) {
	for _, flag := range []string{"--keep-db", "--restore-db"} {
		t.Run(flag, func(t *testing.T) {
			f := newFixture(t)
			db := filepath.Join(f.argusDir, "data.sql")
			_, err := f.run(f.iris(), "backup", "--yes")
			testutil.NoError(t, err)
			testutil.NoError(t, os.WriteFile(db, []byte(strings.Repeat("junk", 2048)), 0o600))
			out, err := f.run(f.iris(), "rollback", "--yes", flag)
			testutil.NoError(t, err)
			testutil.Contains(t, out, "raw copy")
			testutil.Contains(t, f.fakeLog(), "launchctl kickstart")
			if flag == "--restore-db" {
				testutil.Equal(t, f.takkSQL(db, "SELECT COUNT(*) FROM tasks;"), "1")
			}
		})
	}
}

// A backup made before the manifest recorded the board schema.
func TestRollback_OlderManifestStillRestoresAnUpgradedBoard(t *testing.T) {
	f, board := upgradedBoard(t)
	manifest := filepath.Join(f.deployDir, "manifest.env")
	m, err := os.ReadFile(manifest)
	testutil.NoError(t, err)
	testutil.Contains(t, string(m), "BACKUP_TAKK_SCHEMA='8'")
	testutil.NoError(t, os.WriteFile(manifest, []byte(strings.Replace(string(m), "BACKUP_TAKK_SCHEMA='8'\n", "", 1)), 0o600))
	// The older script tarred the database and took no separate copy.
	testutil.NoError(t, os.Rename(filepath.Join(f.deployDir, "board.sqlite"), filepath.Join(f.home, "old.sqlite")))
	stage := filepath.Join(f.home, "old", "takk")
	testutil.NoError(t, os.MkdirAll(stage, 0o700))
	testutil.NoError(t, os.Rename(filepath.Join(f.home, "old.sqlite"), filepath.Join(stage, "board.sqlite")))
	out, err := exec.Command("tar", "-C", filepath.Dir(stage), "-czf", filepath.Join(f.deployDir, "takk.tgz"), "takk").CombinedOutput()
	testutil.NoError(t, err)
	t.Logf("tar: %s", out)

	f.takkSQL(board, "INSERT INTO notices(v) VALUES(1); INSERT INTO notices(v) VALUES(2);")
	_, err = f.run(f.iris(), "rollback", "--yes")
	testutil.NoError(t, err)
	testutil.Equal(t, f.takkSQL(board, "PRAGMA user_version;"), "8")
	testutil.Equal(t, f.takkSQL(board, "INSERT INTO notices(v) VALUES(3); SELECT MAX(id) FROM notices;"), "3")
}

func mode(t *testing.T, path string) int {
	t.Helper()
	info, err := os.Stat(path)
	testutil.NoError(t, err)
	return int(info.Mode().Perm())
}
