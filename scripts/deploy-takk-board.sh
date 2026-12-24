#!/bin/bash
# deploy-takk-board.sh — deploy the "board on Takk" Argus build with a backup,
# a full action log, and a matching rollback.
#
#   scripts/deploy-takk-board.sh deploy   [--dry-run] [--yes]
#   scripts/deploy-takk-board.sh rollback [--from DIR] [--restore-db|--keep-db] [--dry-run] [--yes]
#   scripts/deploy-takk-board.sh status
#   scripts/deploy-takk-board.sh backup   [--dry-run]            (iris [deploy] pre hook)
#   scripts/deploy-takk-board.sh verify   [--from DIR] [--dry-run]  (iris [deploy] post hook)
#
# Typical run (from a normal terminal, not inside an Argus session):
#   1. scripts/deploy-takk-board.sh status            # look before you leap
#   2. scripts/deploy-takk-board.sh deploy --dry-run  # rehearsal, changes nothing
#   3. scripts/deploy-takk-board.sh deploy            # the real deploy
#   4. scripts/deploy-takk-board.sh rollback          # ONLY if step 3 went wrong
#
# deploy:
#   1. Preflight (tools, repo, launchd job, disk space).
#   2. Backup into ~/.argus/backups/takk-deploy-<timestamp>/:
#        - the installed argus binary (exactly what runs today)
#        - a consistent copy of data.sql (sqlite .backup, safe while running)
#        - ~/.argus/takk if it already exists, plus a consistent copy of its
#          board.sqlite and that database's schema version
#        - manifest.env describing all of the above (rollback reads this)
#   3. Build origin/master in a throwaway git worktree and install it with
#      scripts/install-signed.sh (atomic swap; the old binary stays until the
#      new one is signed).
#   4. Restart the daemon through launchd (launchctl kickstart -k) and wait
#      for a new PID.
#   5. Verify: "[board] migration verified" in daemon.log, a done row in
#      board_migration, Takk listening on the board port, then `argus doctor`.
#   Preflight also checks the board port (7746 by default) is free; if another
#   service holds it, it offers to add a free '[board] port' to config.toml.
#   If verification fails it offers to roll back immediately.
#
# rollback:
#   Snapshots the CURRENT state first (so rollback itself can be undone),
#   reinstalls the backed-up binary, optionally restores the data.sql backup
#   (moving ~/.argus/takk aside), and restarts the daemon.
#     --keep-db     keep today's data.sql. The Takk board is left in place,
#                   unless the new build upgraded its schema: the old build
#                   cannot open it, so the backed-up board is restored and
#                   the upgraded one is renamed aside (board changes since
#                   the backup are only in that copy).
#     --restore-db  put back the pre-deploy data.sql. Loses EVERY change made
#                   since the backup (tasks, messages, board), so prefer it
#                   only if the new build damaged the database.
#
# Every action is appended to <backup dir>/deploy.log (rollback writes
# rollback-<timestamp>.log in the same dir). Agent sessions keep running
# throughout: they live in the session-supervisor, which this script never
# restarts.
#
# iris hooks: `backup`, `verify` and `rollback --yes` work standalone and
# non-interactively so `iris` can run them around its own build + restart (see
# .iris.toml [deploy]). When IRIS_DEPLOY_DIR is set they use it as the backup
# directory (backup writes it, verify and rollback read it); otherwise backup
# creates ~/.argus/backups/takk-deploy-<timestamp>/ and verify/rollback take
# --from DIR or the newest backup. `--yes` also makes rollback keep today's
# database unless --restore-db is given. Iris owns build + restart, so these
# never build; rollback always restarts the daemon so the restored binary runs.
#
# Env overrides (mostly for testing): ARGUS_DIR (~/.argus), ARGUS_REPO
# (~/Development/Personal/argus), ARGUS_LAUNCHD_LABEL (com.drn.argus.daemon),
# ARGUS_TAKK_PORT ([board] port in config.toml, else 7746), ARGUS_VERIFY_TIMEOUT (seconds, 180),
# IRIS_DEPLOY_DIR / IRIS_DEPLOY_SHA (set by iris hooks).

set -u
set -o pipefail

ARGUS_DIR="${ARGUS_DIR:-$HOME/.argus}"
REPO="${ARGUS_REPO:-$HOME/Development/Personal/argus}"
LABEL="${ARGUS_LAUNCHD_LABEL:-com.drn.argus.daemon}"
CONFIG="$ARGUS_DIR/config.toml"
TAKK_PORT="${ARGUS_TAKK_PORT:-}"
VERIFY_TIMEOUT="${ARGUS_VERIFY_TIMEOUT:-180}"
# Longer than a new daemon waits for daemon.lock, plus its startup.
LOCK_SETTLE="${ARGUS_LOCK_SETTLE:-5}"
BACKUP_ROOT="$ARGUS_DIR/backups"
DB="$ARGUS_DIR/data.sql"
TAKK_DIR="$ARGUS_DIR/takk"
PIDFILE="$ARGUS_DIR/daemon.pid"
DAEMON_LOG="$ARGUS_DIR/daemon.log"
DOMAIN="gui/$(id -u)"
PLIST="${ARGUS_LAUNCHD_PLIST:-$HOME/Library/LaunchAgents/$LABEL.plist}"
STOPPED=0         # set while rollback has the launchd job unloaded

DRY_RUN=0
ASSUME_YES=0
DB_MODE=""        # rollback: restore | keep | "" (ask)
FROM_DIR=""
LOG=""            # set once the backup dir exists

# ---------- output + logging ----------

ts() { date '+%Y-%m-%d %H:%M:%S'; }

log() {
	local line
	line="[$(ts)] $*"
	printf '%s\n' "$line"
	if [ -n "$LOG" ]; then printf '%s\n' "$line" >>"$LOG"; fi
}

step() { log ""; log "==> $*"; }
warn() { log "WARNING: $*"; }
die() {
	log "ERROR: $*"
	if [ "$STOPPED" -eq 1 ]; then
		log "Rollback did not finish and left the daemon stopped. Fix the problem above and run the rollback again."
	fi
	if [ -n "$LOG" ]; then log "Log: $LOG"; fi
	exit 1
}

# run CMD... — log the command, run it (output also captured to the log),
# unless --dry-run. Returns the command's exit status.
run() {
	log "+ $*"
	if [ "$DRY_RUN" -eq 1 ]; then
		log "  (dry run: skipped)"
		return 0
	fi
	if [ -n "$LOG" ]; then
		"$@" 2>&1 | tee -a "$LOG"
	else
		"$@"
	fi
}

confirm() {
	if [ "$ASSUME_YES" -eq 1 ]; then
		log "$1 [auto-yes]"
		return 0
	fi
	local reply
	printf '%s [y/N] ' "$1"
	read -r reply </dev/tty || reply=""
	if [ -n "$LOG" ]; then printf '[%s] %s -> %s\n' "$(ts)" "$1" "${reply:-N}" >>"$LOG"; fi
	case "$reply" in y | Y | yes | YES) return 0 ;; *) return 1 ;; esac
}

# ---------- helpers ----------

need() { command -v "$1" >/dev/null 2>&1 || die "missing required tool: $1"; }

install_dest() {
	local bin
	bin=$(go env GOBIN)
	[ -n "$bin" ] || bin="$(go env GOPATH)/bin"
	printf '%s/argus\n' "$bin"
}

sha() { shasum -a 256 "$1" | awk '{print $1}'; }

daemon_pid() {
	[ -f "$PIDFILE" ] || return 1
	local pid
	pid=$(tr -dc '0-9' <"$PIDFILE")
	[ -n "$pid" ] && kill -0 "$pid" 2>/dev/null && printf '%s\n' "$pid"
}

launchd_loaded() { launchctl print "$DOMAIN/$LABEL" >/dev/null 2>&1; }

# Wait until daemon.pid names a live process different from $1.
wait_new_pid() {
	local old=$1 i pid
	for i in $(seq 1 60); do
		pid=$(daemon_pid || true)
		if [ -n "$pid" ] && [ "$pid" != "$old" ]; then
			printf '%s\n' "$pid"
			return 0
		fi
		sleep 1
	done
	return 1
}

# Wait until no daemon process is alive.
wait_daemon_gone() {
	local i
	for i in $(seq 1 30); do
		daemon_pid >/dev/null || return 0
		sleep 1
	done
	return 1
}

# Interactive TUIs open data.sql directly; list any that are running.
running_tuis() {
	ps -axo pid=,command= | awk '
		{ pid=$1; $1=""; cmd=substr($0,2) }
		cmd ~ /(^|\/)argus( --remote.*)?$/ { print pid "  " cmd }'
}

db_snapshot() { # SRC DEST — consistent copy of a live WAL database
	run sqlite3 -cmd '.timeout 5000' "$1" ".backup '$2'" || return 1
	[ "$DRY_RUN" -eq 1 ] && return 0
	chmod 600 "$2" || return 1
	local ok
	# .backup copies the source's WAL flag; a WAL file can't be opened
	# read-only without its -shm, so make the copy a self-contained
	# rollback-journal database first (also simpler to restore).
	ok=$(sqlite3 "$2" 'PRAGMA journal_mode=DELETE;' 2>&1 | head -1)
	[ "$ok" = "delete" ] || { log "journal_mode on $2: $ok"; return 1; }
	rm -f "$2-shm" "$2-wal"
	ok=$(sqlite3 -readonly "$2" 'PRAGMA integrity_check;' 2>&1 | head -1)
	[ "$ok" = "ok" ] || { log "integrity_check on $2: $ok"; return 1; }
	log "  snapshot ok: $2 ($(du -h "$2" | awk '{print $1}'))"
}

migration_rows() {
	sqlite3 -readonly "$DB" "SELECT name FROM sqlite_master WHERE type='table' AND name='board_migration';" 2>/dev/null | grep -q board_migration || return 1
	sqlite3 -readonly -separator ' | ' "$DB" "SELECT target, done, CASE WHEN error='' THEN '(no error)' ELSE error END, counts FROM board_migration;" 2>/dev/null
}

migration_done() {
	sqlite3 -readonly "$DB" "SELECT COUNT(*) FROM board_migration WHERE done=1 AND error='';" 2>/dev/null | grep -qv '^0$'
}

# Port the embedded Takk will bind: [board] port in config.toml, else 7746.
configured_board_port() {
	local p=""
	[ -f "$CONFIG" ] && p=$(awk '
		/^\[/ { inb = ($0 ~ /^\[board\][[:space:]]*$/) ; next }
		inb && /^[[:space:]]*port[[:space:]]*=/ { gsub(/[^0-9]/, "", $0); print; exit }' "$CONFIG")
	printf '%s\n' "${p:-7746}"
}

port_owner() { lsof -nP -iTCP:"$1" -sTCP:LISTEN 2>/dev/null | awk 'NR==2{print $1" (pid "$2")"}'; }

takk_listening() { nc -z 127.0.0.1 "$TAKK_PORT" >/dev/null 2>&1; }

# Schema version of a Takk database. A build cannot open a newer one.
takk_schema() { [ -f "$1" ] && sqlite3 -cmd '.timeout 5000' "$1" 'PRAGMA user_version;' 2>/dev/null; }

# carry_takk_ids CURRENT RESTORED — data.sql remembers the Takk notice ids it
# has delivered. A restored board must not hand them out again, or the agent
# never hears the answers that reuse them.
carry_takk_ids() {
	run sqlite3 -bail "$2" "ATTACH '$1' AS up;
		BEGIN;
		UPDATE sqlite_sequence SET seq=MAX(seq,COALESCE((SELECT u.seq FROM up.sqlite_sequence u WHERE u.name=sqlite_sequence.name),0));
		INSERT INTO sqlite_sequence(name,seq) SELECT name,seq FROM up.sqlite_sequence WHERE name NOT IN (SELECT name FROM main.sqlite_sequence);
		UPDATE board_sequences SET value=MAX(value,COALESCE((SELECT u.value FROM up.board_sequences u WHERE u.name=board_sequences.name),0)) WHERE name='item';
		COMMIT;"
}

# restore_takk DIR STAMP — put back the Takk data in DIR (the consistent
# database snapshot wins over any database in the tarball). The old data is
# assembled and checked beside the live directory, then swapped in, so a
# failure leaves the live board where it was.
restore_takk() {
	local stage="$TAKK_DIR.restoring-$2" aside="$TAKK_DIR.rolledback-$2" board
	if [ "${BACKUP_TAKK_EXISTED:-0}" != "1" ]; then
		if [ -e "$TAKK_DIR" ]; then run mv "$TAKK_DIR" "$aside" || die "could not move $TAKK_DIR aside"; fi
		return 0
	fi
	[ -f "$1/takk.tgz" ] || die "backup is missing $1/takk.tgz; the board was not touched"
	run mkdir -p "$stage" || die "cannot create $stage"
	run tar -C "$stage" -xzf "$1/takk.tgz" || die "takk restore failed; the board was not touched"
	board="$stage/takk/board.sqlite"
	if [ -f "$1/board.sqlite" ]; then
		# A journal left beside the snapshot would be replayed into it.
		run rm -f "$board-wal" "$board-shm" "$board-journal"
		run cp -p "$1/board.sqlite" "$board" || die "takk database copy failed; the board was not touched"
	fi
	# Older backups hold the database only inside the tarball.
	if [ -f "$board" ]; then
		if [ -f "$TAKK_DIR/board.sqlite" ]; then
			carry_takk_ids "$TAKK_DIR/board.sqlite" "$board" ||
				die "could not carry Takk id counters into the restored board; the board was not touched"
		fi
		if [ "$DRY_RUN" -eq 0 ]; then
			[ "$(sqlite3 "$board" 'PRAGMA integrity_check;' 2>&1 | head -1)" = "ok" ] ||
				die "restored board failed its integrity check; the board was not touched"
		fi
	fi
	[ "$DRY_RUN" -eq 1 ] || [ -z "$(board_holders)" ] || die "the board database was opened during the restore; the board was not touched"
	if [ -e "$TAKK_DIR" ]; then run mv "$TAKK_DIR" "$aside" || die "could not move $TAKK_DIR aside"; fi
	if ! run mv "$stage/takk" "$TAKK_DIR"; then
		[ -e "$aside" ] && run mv "$aside" "$TAKK_DIR"
		die "could not move the restored board into place"
	fi
	run rmdir "$stage"
}

# Processes that have the board database open.
board_holders() { [ -f "$TAKK_DIR/board.sqlite" ] && lsof -t -- "$TAKK_DIR/board.sqlite" 2>/dev/null; }

stop_daemon() {
	# Unload the job first: a crash-looping daemon is between restarts when
	# `daemon stop` runs, and KeepAlive would bring it back mid-restore.
	if [ -f "$PLIST" ] && launchd_loaded; then
		run launchctl bootout "$DOMAIN/$LABEL" || warn "launchctl bootout reported an error"
	fi
	[ "$DRY_RUN" -eq 1 ] || STOPPED=1
	run "$BACKUP_DEST" daemon stop || warn "daemon stop reported an error"
	[ "$DRY_RUN" -eq 1 ] && return 0
	wait_daemon_gone || die "daemon is still running; nothing was restored."
	lock_daemon
	local i
	for i in $(seq 1 10); do
		[ -z "$(board_holders)" ] && return 0
		sleep 1
	done
	die "the board database is still open by pid(s): $(board_holders | tr '\n' ' ')"
}

# An open TUI forks a new daemon when pings fail, which launchd knows nothing
# about. Holding the daemon's own singleton lock makes that daemon exit.
lock_daemon() {
	exec 8>>"$ARGUS_DIR/daemon.lock" || die "cannot open $ARGUS_DIR/daemon.lock"
	local i
	for i in $(seq 1 15); do
		perl -MFcntl=:flock -e 'open(my $f, ">&=", 8) or die; flock($f, LOCK_EX | LOCK_NB) or exit 1' && return 0
		sleep 1
	done
	die "another daemon holds $ARGUS_DIR/daemon.lock; quit open Argus TUIs"
}

unlock_daemon() { exec 8>&-; }

start_daemon() {
	# A daemon started without the board creates an empty one, silently.
	if [ "$DRY_RUN" -eq 0 ] && [ -n "${BACKUP_TAKK_SCHEMA:-}" ] && [ ! -f "$TAKK_DIR/board.sqlite" ]; then
		die "$TAKK_DIR/board.sqlite is missing; not starting the daemon"
	fi
	# A TUI may have launched the new binary just before it was replaced; keep
	# the lock until that daemon has given up.
	[ "$DRY_RUN" -eq 1 ] || sleep "$LOCK_SETTLE"
	unlock_daemon
	if [ -f "$PLIST" ] && ! launchd_loaded; then
		local i
		for i in $(seq 1 10); do
			run launchctl bootstrap "$DOMAIN" "$PLIST" && break
			sleep 1
		done
	fi
	run launchctl kickstart -k "$DOMAIN/$LABEL" || die "launchctl kickstart failed"
	STOPPED=0
}

# ---------- deploy ----------

cmd_deploy() {
	need git; need go; need sqlite3; need shasum; need launchctl; need nc

	local stamp dir dest real_dest old_sha old_pid sha_master wt log_offset
	stamp=$(date '+%Y%m%d-%H%M%S')
	dir="$BACKUP_ROOT/takk-deploy-$stamp"
	if [ "$DRY_RUN" -eq 1 ]; then
		dir="${TMPDIR:-/tmp}/takk-deploy-dryrun-$stamp"
	fi
	mkdir -p "$dir" || die "cannot create $dir"
	LOG="$dir/deploy.log"
	log "Takk board deploy started (dry run: $DRY_RUN). Backup dir: $dir"

	step "1/5 Preflight"
	[ -d "$REPO/.git" ] || [ -f "$REPO/.git" ] || die "argus repo not found at $REPO (set ARGUS_REPO)"
	[ -f "$DB" ] || die "database not found: $DB"
	launchd_loaded || die "launchd job $LABEL is not loaded; is the daemon installed? (argus daemon install)"
	dest=$(install_dest)
	[ -e "$dest" ] || die "installed binary not found at $dest"
	real_dest=$dest
	old_sha=$(sha "$real_dest")
	old_pid=$(daemon_pid || true)
	log "binary:      $dest (sha256 $old_sha)"
	log "on PATH:     $(command -v argus || echo none)"
	log "daemon pid:  ${old_pid:-not running}"
	log "database:    $DB ($(du -h "$DB" | awk '{print $1}'))"
	log "takk dir:    $([ -e "$TAKK_DIR" ] && echo "$TAKK_DIR (exists)" || echo 'absent (expected before first deploy)')"
	local update_deploy=0
	if migration_done; then
		update_deploy=1
		log "board:       already on the Takk build (migration done); this deploy is an update"
	fi
	log "+ git -C $REPO fetch --quiet origin master"
	git -C "$REPO" fetch --quiet origin master 2>&1 | tee -a "$LOG" || die "git fetch failed"
	sha_master=$(git -C "$REPO" rev-parse origin/master) || die "cannot resolve origin/master"
	log "deploying:   origin/master $sha_master — $(git -C "$REPO" log -1 --format=%s "$sha_master")"
	if ! git -C "$REPO" merge-base --is-ancestor c03e270c7 "$sha_master" 2>/dev/null; then
		die "origin/master does not contain the Takk cutover commit c03e270c7"
	fi
	TAKK_PORT=${TAKK_PORT:-$(configured_board_port)}
	local config_changed=0 owner
	local port_pid=""
	port_pid=$(lsof -nP -t -iTCP:"$TAKK_PORT" -sTCP:LISTEN 2>/dev/null | head -1)
	if [ -n "$port_pid" ] && [ "$port_pid" = "${old_pid:-}" ]; then
		# The running Argus daemon holds its own board port; the restart
		# below stops it before the new daemon binds the same port.
		log "board port:  $TAKK_PORT is held by the running Argus daemon (pid $port_pid); it is handed over on restart"
	elif takk_listening; then
		owner=$(port_owner "$TAKK_PORT")
		warn "port $TAKK_PORT (the embedded Takk board port) is already taken by: ${owner:-unknown process}"
		warn "the new daemon could not start the board there, and the migration would fail."
		if grep -q '^\[board\]' "$CONFIG" 2>/dev/null; then
			die "config.toml already has a [board] section; set a free 'port =' in it by hand and re-run"
		fi
		local p free=""
		for p in $(seq 7747 7799); do
			if ! nc -z 127.0.0.1 "$p" >/dev/null 2>&1; then free=$p; break; fi
		done
		[ -n "$free" ] || die "no free port in 7747-7799; set [board] port in $CONFIG by hand"
		confirm "Add '[board] port = $free' to $CONFIG (backed up first)?" || die "aborted by user"
		run cp -p "$CONFIG" "$dir/config.toml" || die "config backup failed"
		if [ "$DRY_RUN" -eq 0 ]; then
			printf '\n[board]\n# embedded Takk board; the default port is used by %s\nport = %s\n' "${owner:-another service}" "$free" >>"$CONFIG"
		fi
		log "+ append '[board] port = $free' to $CONFIG"
		[ "$DRY_RUN" -eq 1 ] && log "  (dry run: skipped)"
		TAKK_PORT=$free
		config_changed=1
	else
		log "board port:  $TAKK_PORT is free"
	fi
	local avail_kb
	avail_kb=$(df -k "$ARGUS_DIR" | awk 'NR==2{print $4}')
	[ "${avail_kb:-0}" -gt 2097152 ] || die "less than 2GB free on the disk holding $ARGUS_DIR"
	confirm "Back up, build origin/master and restart the Argus daemon?" || die "aborted by user"

	step "2/5 Backup"
	do_backup "$dir" "$config_changed" "$sha_master" "$update_deploy" || die "backup failed"

	step "3/5 Build and install origin/master"
	wt="${TMPDIR:-/tmp}/argus-takk-deploy-$stamp"
	run git -C "$REPO" worktree add --quiet --detach "$wt" "$sha_master" || die "could not create build worktree"
	if [ "$DRY_RUN" -eq 1 ]; then
		log "+ (cd $wt && scripts/install-signed.sh)"
		log "  (dry run: skipped)"
	else
		log "+ (cd $wt && scripts/install-signed.sh)"
		if ! (cd "$wt" && scripts/install-signed.sh) 2>&1 | tee -a "$LOG"; then
			run git -C "$REPO" worktree remove --force "$wt"
			die "build/install failed; the old binary is untouched. Nothing else changed."
		fi
	fi
	run git -C "$REPO" worktree remove --force "$wt"
	if [ "$DRY_RUN" -eq 0 ]; then
		local new_sha
		new_sha=$(sha "$real_dest")
		[ "$new_sha" != "$old_sha" ] || die "installed binary is unchanged (sha $new_sha); install did not take effect"
		log "new binary sha256 $new_sha"
	fi

	step "4/5 Restart daemon via launchd"
	log_offset=0
	[ -f "$DAEMON_LOG" ] && log_offset=$(wc -c <"$DAEMON_LOG" | tr -d ' ')
	run launchctl kickstart -k "$DOMAIN/$LABEL" || die "launchctl kickstart failed. Roll back with: $0 rollback --from $dir"
	if [ "$DRY_RUN" -eq 0 ]; then
		local new_pid
		new_pid=$(wait_new_pid "${old_pid:-none}") || {
			warn "daemon did not come back with a new PID within 60s"
			offer_rollback "$dir"
			exit 1
		}
		log "daemon running, pid $new_pid (was ${old_pid:-none})"
	fi

	step "5/5 Verify"
	if [ "$DRY_RUN" -eq 1 ]; then
		if [ "$update_deploy" -eq 1 ]; then
			log "(dry run: would wait for '[board] embedded Takk listening', check board_migration, port $TAKK_PORT, argus doctor)"
		else
			log "(dry run: would wait for '[board] migration verified', check board_migration, port $TAKK_PORT, argus doctor)"
		fi
		log "Dry run finished. Nothing was changed. Log: $LOG"
		return 0
	fi
	if verify "$log_offset" "$update_deploy"; then
		log ""
		log "DEPLOY OK."
		log "  - Quit and relaunch any open Argus TUI windows so they pick up the new build."
		log "  - Backup + log: $dir"
		log "  - To undo:      $0 rollback --from $dir"
	else
		offer_rollback "$dir"
		exit 1
	fi
}

# do_backup DIR CONFIG_CHANGED DEPLOYED_SHA UPDATE_DEPLOY — snapshot the
# installed binary, data.sql and ~/.argus/takk into DIR and write manifest.env
# (rollback and verify read it). Shared by `deploy` and the `backup` hook.
do_backup() {
	local dir=$1 config_changed=$2 deployed=$3 update=$4 dest bin_sha takk_existed=0 takk_version="" offset=0 pid
	dest=$(install_dest)
	[ -e "$dest" ] || { log "installed binary not found at $dest"; return 1; }
	# The backup holds data.sql and the board's token: owner-only.
	chmod 700 "$dir" || { log "cannot restrict permissions on $dir"; return 1; }
	bin_sha=$(sha "$dest")
	pid=$(daemon_pid || true)
	[ -f "$DAEMON_LOG" ] && offset=$(wc -c <"$DAEMON_LOG" | tr -d ' ')
	run cp -p "$dest" "$dir/argus.bin" || { log "binary backup failed"; return 1; }
	if [ -e "$TAKK_DIR" ]; then
		takk_existed=1
		if [ -f "$TAKK_DIR/board.sqlite" ]; then
			# The daemon is writing: the database is copied by sqlite, not tar.
			run tar -C "$ARGUS_DIR" --exclude 'takk/board.sqlite' --exclude 'takk/board.sqlite-*' -czf "$dir/takk.tgz" takk || { log "takk backup failed"; return 1; }
			db_snapshot "$TAKK_DIR/board.sqlite" "$dir/board.sqlite" || { log "takk database backup failed"; return 1; }
			if [ "$DRY_RUN" -eq 0 ]; then
				takk_version=$(takk_schema "$dir/board.sqlite")
				[ -n "$takk_version" ] || { log "cannot read the schema version of the takk backup"; return 1; }
			fi
		else
			run tar -C "$ARGUS_DIR" -czf "$dir/takk.tgz" takk || { log "takk backup failed"; return 1; }
		fi
	fi
	# After the board: a notice delivered in between is then in data.sql too.
	db_snapshot "$DB" "$dir/data.sql" || { log "database backup failed"; return 1; }
	if [ "$DRY_RUN" -eq 0 ]; then
		cat >"$dir/manifest.env" <<-EOF
			# written by deploy-takk-board.sh at $(ts)
			BACKUP_DEST='$dest'
			BACKUP_BIN_SHA='$bin_sha'
			BACKUP_DB_TAKEN='$(ts)'
			BACKUP_TAKK_EXISTED='$takk_existed'
			BACKUP_TAKK_SCHEMA='$takk_version'
			DEPLOYED_SHA='$deployed'
			CONFIG_CHANGED='$config_changed'
			BOARD_PORT='$TAKK_PORT'
			UPDATE_DEPLOY='$update'
			DAEMON_LOG_OFFSET='$offset'
			DAEMON_PID_BEFORE='${pid:-}'
		EOF
		log "manifest written: $dir/manifest.env"
	fi
}

# ---------- backup (iris pre hook) ----------

cmd_backup() {
	need sqlite3; need shasum; need go; need tar
	local dir stamp update=0
	stamp=$(date '+%Y%m%d-%H%M%S')
	if [ -n "${IRIS_DEPLOY_DIR:-}" ]; then
		dir=$IRIS_DEPLOY_DIR
	elif [ "$DRY_RUN" -eq 1 ]; then
		dir="${TMPDIR:-/tmp}/takk-deploy-dryrun-$stamp"
	else
		dir="$BACKUP_ROOT/takk-deploy-$stamp"
	fi
	# The backup holds data.sql and the board's token: owner-only.
	umask 077
	mkdir -p "$dir" || die "cannot create $dir"
	chmod 700 "$dir" || die "cannot restrict permissions on $dir"
	LOG="$dir/deploy.log"
	log "Takk board backup started (dry run: $DRY_RUN). Backup dir: $dir"
	[ -f "$DB" ] || die "database not found: $DB"
	TAKK_PORT=${TAKK_PORT:-$(configured_board_port)}
	migration_done && update=1
	do_backup "$dir" 0 "${IRIS_DEPLOY_SHA:-unknown}" "$update" || die "backup failed; nothing was changed"
	log "BACKUP OK: $dir"
}

# ---------- verify (iris post hook) ----------

cmd_verify() {
	need sqlite3; need nc
	local dir=${FROM_DIR:-${IRIS_DEPLOY_DIR:-}} offset=0 update=1 size stamp
	if [ -z "$dir" ]; then
		dir=$(ls -1d "$BACKUP_ROOT"/takk-deploy-* 2>/dev/null | sort | tail -1)
	fi
	stamp=$(date '+%Y%m%d-%H%M%S')
	if [ -n "$dir" ] && [ -d "$dir" ]; then LOG="$dir/verify-$stamp.log"; fi
	if [ -n "$dir" ] && [ -f "$dir/manifest.env" ]; then
		# shellcheck disable=SC1091
		. "$dir/manifest.env"
		offset=${DAEMON_LOG_OFFSET:-0}
		update=${UPDATE_DEPLOY:-1}
		TAKK_PORT=${TAKK_PORT:-${BOARD_PORT:-}}
	else
		log "no manifest.env in '${dir:-}': checking the whole daemon.log"
	fi
	TAKK_PORT=${TAKK_PORT:-$(configured_board_port)}
	size=$(wc -c <"$DAEMON_LOG" 2>/dev/null | tr -d ' ')
	[ "${size:-0}" -ge "$offset" ] || offset=0 # log was truncated or rotated
	log "Takk board verify (dry run: $DRY_RUN), board port $TAKK_PORT"
	if [ "$DRY_RUN" -eq 1 ]; then
		log "(dry run: would wait for the board listener line in daemon.log, check board_migration, port $TAKK_PORT, argus doctor)"
		return 0
	fi
	if verify "$offset" "$update"; then log "VERIFY OK."; else die "verification FAILED"; fi
}

# verify LOG_OFFSET — returns 0 when the migration + service checks pass.
verify() {
	local offset=$1 update=${2:-0} deadline seen=0 failed=0 want
	deadline=$(( $(date +%s) + VERIFY_TIMEOUT ))
	# First deploy: wait for the one-time migration. Update deploy (already
	# migrated): wait for the new daemon's board listener instead.
	want='\[board\] migration verified'
	[ "$update" -eq 1 ] && want='\[board\] embedded Takk listening'
	log "waiting up to ${VERIFY_TIMEOUT}s for the board to come up..."
	while [ "$(date +%s)" -lt "$deadline" ]; do
		if tail -c +"$((offset + 1))" "$DAEMON_LOG" 2>/dev/null | grep -q "$want"; then
			seen=1
			break
		fi
		if [ "$update" -eq 0 ] && migration_done; then break; fi
		sleep 3
	done
	log "daemon.log lines about the board since restart:"
	tail -c +"$((offset + 1))" "$DAEMON_LOG" 2>/dev/null | grep -i '\[board\]' | tail -20 | while IFS= read -r l; do log "  $l"; done

	if [ "$seen" -eq 1 ]; then log "check: '$want' in daemon.log ... ok"
	elif [ "$update" -eq 1 ]; then warn "check: '$want' not seen in daemon.log"; failed=1
	else warn "check: '$want' not seen in daemon.log"; fi

	local rows
	rows=$(migration_rows || true)
	log "board_migration rows:"
	if [ -n "$rows" ]; then printf '%s\n' "$rows" | while IFS= read -r l; do log "  $l"; done; else log "  (none)"; fi
	if migration_done; then log "check: board_migration done with no error ... ok"
	else warn "check: board_migration has no successful row"; failed=1; fi

	if takk_listening; then log "check: Takk listening on 127.0.0.1:$TAKK_PORT ... ok"
	else warn "check: nothing listening on 127.0.0.1:$TAKK_PORT"; failed=1; fi

	if daemon_pid >/dev/null; then log "check: daemon still alive ... ok"
	else warn "check: daemon is not running"; failed=1; fi

	log "argus doctor:"
	argus doctor 2>&1 | tee -a "$LOG" | sed 's/^/  /'
	log "(if doctor reports a stale session-supervisor, that is advisory: restarting it restarts every agent session, so do it when convenient with 'argus session-supervisor stop')"

	[ "$failed" -eq 0 ]
}

offer_rollback() {
	local dir=$1
	warn "Deploy verification FAILED. Backup + log: $dir"
	if confirm "Roll back now (old binary, keep today's database)?"; then
		DB_MODE=keep
		FROM_DIR=$dir
		cmd_rollback
	else
		log "Not rolling back. To undo later: $0 rollback --from $dir"
	fi
}

# ---------- rollback ----------

cmd_rollback() {
	need sqlite3; need shasum; need launchctl; need lsof; need perl
	local dir=${FROM_DIR:-${IRIS_DEPLOY_DIR:-}}
	if [ -z "$dir" ]; then
		dir=$(ls -1d "$BACKUP_ROOT"/takk-deploy-* 2>/dev/null | sort | tail -1)
		[ -n "$dir" ] || die "no backups found under $BACKUP_ROOT (use --from DIR)"
	fi
	[ -f "$dir/manifest.env" ] || die "$dir has no manifest.env; not a deploy backup"
	# shellcheck disable=SC1091
	. "$dir/manifest.env"
	local stamp
	stamp=$(date '+%Y%m%d-%H%M%S')
	LOG="$dir/rollback-$stamp.log"
	log "Takk board ROLLBACK from $dir (dry run: $DRY_RUN)"
	log "backup taken:  $BACKUP_DB_TAKEN"
	log "binary target: $BACKUP_DEST (sha256 $BACKUP_BIN_SHA)"
	[ -f "$dir/argus.bin" ] || die "backup binary missing: $dir/argus.bin"
	[ "$(sha "$dir/argus.bin")" = "$BACKUP_BIN_SHA" ] || die "backup binary checksum mismatch"

	if [ -z "$DB_MODE" ] && [ "$ASSUME_YES" -eq 1 ]; then
		# Non-interactive: never auto-answer "restore the database" (it loses
		# every change since the backup); keeping today's data is the safe default.
		DB_MODE=keep
	fi
	if [ -z "$DB_MODE" ]; then
		log ""
		log "Database choice:"
		log "  keep    — keep today's data.sql. Only board items created after the cutover are lost."
		log "  restore — put back the data.sql from $BACKUP_DB_TAKEN. EVERY change since then is lost."
		if confirm "Restore the pre-deploy database too? (No = keep today's database)"; then
			DB_MODE=restore
		else
			DB_MODE=keep
		fi
	fi
	log "database mode: $DB_MODE"
	confirm "Proceed with rollback?" || die "aborted by user"

	if [ "${CONFIG_CHANGED:-0}" = "1" ]; then
		log "note: deploy added '[board] port = ${BOARD_PORT:-?}' to $CONFIG; it is harmless to the old build and is left in place (original saved at $dir/config.toml)."
	fi

	local old_pid tuis
	old_pid=$(daemon_pid || true)
	if [ "$DB_MODE" = "restore" ]; then
		tuis=$(running_tuis)
		if [ -n "$tuis" ]; then
			warn "these Argus TUIs have the database open; quit them first:"
			printf '%s\n' "$tuis" | while IFS= read -r l; do log "  $l"; done
			confirm "Have you quit them?" || die "aborted; nothing was changed. Re-run with --keep-db or after quitting TUIs."
		fi
	fi

	step "1/5 Stop the daemon"
	stop_daemon

	step "2/5 Snapshot current state (so this rollback can be undone)"
	local snap="$dir/pre-rollback-$stamp"
	run mkdir -p "$snap"
	run chmod 700 "$snap" || die "cannot restrict permissions on $snap"
	run cp -p "$BACKUP_DEST" "$snap/argus.bin" || die "could not snapshot current binary"
	if ! db_snapshot "$DB" "$snap/data.sql"; then
		# A damaged database is a reason to roll back, not to stop.
		warn "data.sql failed its snapshot check; keeping a raw copy of it instead"
		local f
		for f in "$DB" "$DB-wal" "$DB-shm"; do
			[ ! -e "$f" ] || run cp -p "$f" "$snap/" || die "could not copy $f"
		done
	fi
	# Nothing has the board open now, so tar copies it consistently.
	if [ -e "$TAKK_DIR" ]; then run tar -C "$ARGUS_DIR" -czf "$snap/takk.tgz" takk || die "could not snapshot takk"; fi

	step "3/5 Reinstall backed-up binary"
	local tmp="$BACKUP_DEST.rollback.$$"
	run cp -p "$dir/argus.bin" "$tmp" || die "copy failed"
	run mv -f "$tmp" "$BACKUP_DEST" || { rm -f "$tmp"; die "could not move binary into place"; }
	if [ "$DRY_RUN" -eq 0 ]; then
		[ "$(sha "$BACKUP_DEST")" = "$BACKUP_BIN_SHA" ] || die "installed binary checksum mismatch after rollback"
		log "binary restored (sha256 $BACKUP_BIN_SHA)"
	fi

	if [ -z "${BACKUP_TAKK_SCHEMA:-}" ] && [ "${BACKUP_TAKK_EXISTED:-0}" = "1" ] && tar -tzf "$dir/takk.tgz" takk/board.sqlite >/dev/null 2>&1; then
		local old
		old=$(mktemp -d) || die "cannot create a temporary directory"
		tar -C "$old" -xzf "$dir/takk.tgz" takk || die "cannot read the backed-up board"
		BACKUP_TAKK_SCHEMA=$(takk_schema "$old/takk/board.sqlite")
		rm -rf "$old"
		[ -n "$BACKUP_TAKK_SCHEMA" ] || die "cannot read the schema version of the backed-up board"
	fi

	local takk_now="" takk_upgraded=0
	if [ -f "$TAKK_DIR/board.sqlite" ]; then
		takk_now=$(takk_schema "$TAKK_DIR/board.sqlite")
		[ -n "$takk_now" ] || die "cannot read the schema version of $TAKK_DIR/board.sqlite"
	elif [ -n "${BACKUP_TAKK_SCHEMA:-}" ]; then
		die "$TAKK_DIR/board.sqlite is missing. Move the newest takk.rolledback-* back to $TAKK_DIR and re-run."
	fi
	if [ -n "${BACKUP_TAKK_SCHEMA:-}" ] && [ "${takk_now:-0}" -gt "$BACKUP_TAKK_SCHEMA" ]; then
		takk_upgraded=1
	fi
	if [ "$DB_MODE" = "restore" ]; then
		step "4/5 Restore database"
		# Through SQLite, not cp: the session-supervisor keeps the file open.
		if ! run sqlite3 -cmd '.timeout 5000' "$DB" ".restore '$dir/data.sql'"; then
			# Too damaged to restore into: replace the file. The raw copy is in $snap.
			run rm -f "$DB" "$DB-wal" "$DB-shm" "$DB-journal"
			run cp -p "$dir/data.sql" "$DB" || die "database copy failed! Current-state copy is in $snap"
			warn "data.sql was replaced; restart the session-supervisor ('argus session-supervisor stop'), which still has the old file open."
		fi
		restore_takk "$dir" "$stamp"
	elif [ "$takk_upgraded" -eq 1 ]; then
		step "4/5 Keep data.sql, restore the Takk board"
		warn "the Takk database was upgraded (schema $BACKUP_TAKK_SCHEMA -> $takk_now) and the old build cannot open it."
		warn "restoring the board from $BACKUP_DB_TAKEN. Board changes since then are NOT in it; they stay in $TAKK_DIR.rolledback-$stamp."
		restore_takk "$dir" "$stamp"
	else
		step "4/5 Database kept as-is"
		log "Takk data in $TAKK_DIR is left in place."
	fi

	step "5/5 Start daemon"
	start_daemon

	if [ "$DRY_RUN" -eq 0 ]; then
		local new_pid
		new_pid=$(wait_new_pid "${old_pid:-none}") || die "daemon did not come back within 60s; check $ARGUS_DIR/launchd.log"
		log "daemon running, pid $new_pid"
		if [ -n "${BACKUP_TAKK_SCHEMA:-}" ]; then
			takk_now=$(takk_schema "$TAKK_DIR/board.sqlite")
			[ "${takk_now:-0}" -le "$BACKUP_TAKK_SCHEMA" ] ||
				die "the board was upgraded again (schema $takk_now): quit every Argus TUI and re-run the rollback"
		fi
		argus doctor 2>&1 | tee -a "$LOG" | sed 's/^/  /'
	fi
	log ""
	log "ROLLBACK $( [ "$DRY_RUN" -eq 1 ] && echo 'DRY RUN ' )DONE. Relaunch any open Argus TUI windows."
	log "  - Pre-rollback snapshot: $snap"
	log "  - Log: $LOG"
}

# ---------- status ----------

cmd_status() {
	local dest
	TAKK_PORT=${TAKK_PORT:-$(configured_board_port)}
	dest=$(install_dest 2>/dev/null || echo '?')
	echo "binary:      $dest"
	[ -e "$dest" ] && echo "sha256:      $(sha "$dest")"
	echo "daemon pid:  $(daemon_pid || echo 'not running')"
	echo "launchd:     $(launchd_loaded && echo "$LABEL loaded" || echo "$LABEL NOT loaded")"
	echo "board port:  $TAKK_PORT — $(takk_listening && echo "in use by $(port_owner "$TAKK_PORT")" || echo free)"
	echo "takk dir:    $([ -e "$TAKK_DIR" ] && echo present || echo absent)"
	echo "board_migration:"
	migration_rows | sed 's/^/  /' || echo "  (no table yet)"
	echo "backups:"
	if ls -d "$BACKUP_ROOT"/takk-deploy-* >/dev/null 2>&1; then
		ls -1d "$BACKUP_ROOT"/takk-deploy-* | sed 's/^/  /'
	else
		echo "  (none)"
	fi
}

# ---------- main ----------

usage() { sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'; exit "${1:-0}"; }

cmd="${1:-}"
[ -n "$cmd" ] || usage 1
shift
while [ $# -gt 0 ]; do
	case "$1" in
	--dry-run) DRY_RUN=1 ;;
	--yes | -y) ASSUME_YES=1 ;;
	--restore-db) DB_MODE=restore ;;
	--keep-db) DB_MODE=keep ;;
	--from) shift; FROM_DIR="${1:-}" ;;
	-h | --help) usage 0 ;;
	*) echo "unknown option: $1" >&2; usage 1 ;;
	esac
	shift
done

case "$cmd" in
deploy) cmd_deploy ;;
rollback) cmd_rollback ;;
status) cmd_status ;;
backup) cmd_backup ;;
verify) cmd_verify ;;
-h | --help | help) usage 0 ;;
*) echo "unknown command: $cmd" >&2; usage 1 ;;
esac
