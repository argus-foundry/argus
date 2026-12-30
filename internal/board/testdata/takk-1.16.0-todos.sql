PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE principals (
	id TEXT PRIMARY KEY,
	role TEXT NOT NULL,
	project TEXT NOT NULL,
	session TEXT NOT NULL,
	grants INTEGER NOT NULL
, display_name TEXT NOT NULL DEFAULT '');
INSERT INTO principals VALUES('argus','administrator','','',0,'');
INSERT INTO principals VALUES('argus-human','human','','',9,'Aaron');
CREATE TABLE boards (
	id INTEGER PRIMARY KEY,
	namespace TEXT NOT NULL,
	mode TEXT NOT NULL,
	ownership_key TEXT NOT NULL,
	name TEXT NOT NULL,
	owner TEXT NOT NULL REFERENCES principals(id),
	kinds TEXT,
	event_head INTEGER NOT NULL DEFAULT 0,
	event_floor INTEGER NOT NULL DEFAULT 0, external_key TEXT, parent_board_id INTEGER REFERENCES boards(id), sort_order INTEGER NOT NULL DEFAULT 0, title TEXT, hidden INTEGER NOT NULL DEFAULT 0, event_prune_version INTEGER NOT NULL DEFAULT 0, archived_at TEXT,
	UNIQUE(namespace, mode, ownership_key)
);
INSERT INTO boards VALUES(1,'default','manual','','argus-role-1','argus','["decision","fyi","action","todo","argus/task"]',11,0,'argus:role:1',NULL,0,NULL,0,0,NULL);
CREATE TABLE tokens (
	id TEXT PRIMARY KEY,
	principal_id TEXT NOT NULL REFERENCES principals(id),
	digest BLOB NOT NULL UNIQUE,
	board_id INTEGER REFERENCES boards(id),
	expires_at INTEGER NOT NULL,
	revoked INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE members (
	board_id INTEGER NOT NULL REFERENCES boards(id),
	principal_id TEXT NOT NULL REFERENCES principals(id),
	allowed INTEGER NOT NULL,
	PRIMARY KEY(board_id, principal_id)
);
INSERT INTO members VALUES(1,'argus-human',1);
CREATE TABLE selections (
	namespace TEXT NOT NULL,
	principal_id TEXT NOT NULL REFERENCES principals(id),
	session TEXT NOT NULL,
	board_id INTEGER NOT NULL REFERENCES boards(id),
	PRIMARY KEY(namespace, principal_id, session)
);
CREATE TABLE kinds (
	namespace TEXT NOT NULL,
	key TEXT NOT NULL,
	version INTEGER NOT NULL,
	definition TEXT NOT NULL,
	PRIMARY KEY(namespace, key, version)
);
INSERT INTO kinds VALUES('default','argus/task',1,'{"key":"argus/task","version":1,"label":"Task","purpose":"Track Argus-owned work and its release evidence.","initial":"open","fields":[{"key":"state","type":"text","integration_only":true},{"key":"effective_state","type":"text","integration_only":true},{"key":"blocker","type":"json","integration_only":true},{"key":"work_link","type":"json","integration_only":true},{"key":"pr_url","type":"text","integration_only":true},{"key":"allow_no_ci","type":"boolean","integration_only":true},{"key":"evidence","type":"json","integration_only":true},{"key":"evidence_summary","type":"text","integration_only":true},{"key":"ready_to_release","type":"boolean","integration_only":true},{"key":"task_data","type":"json","integration_only":true},{"key":"task_observation","type":"json","integration_only":true}],"states":[{"key":"open"},{"key":"resolved","terminal":true}],"transitions":[{"key":"done","from":"open","to":"resolved","roles":["integration"],"feedback":"transition","silent_roles":["administrator","integration"]},{"key":"dropped","from":"open","to":"resolved","roles":["integration"],"feedback":"transition","require_feedback":true,"silent_roles":["administrator","integration"]}],"unread_on_edit":false,"quiet":true}');
CREATE TABLE items (
	id INTEGER PRIMARY KEY,
	board_id INTEGER NOT NULL REFERENCES boards(id),
	kind TEXT NOT NULL,
	kind_version INTEGER NOT NULL,
	revision INTEGER NOT NULL,
	payload TEXT NOT NULL,
	state TEXT GENERATED ALWAYS AS (json_extract(payload, '$.state')) VIRTUAL,
	terminal INTEGER GENERATED ALWAYS AS (json_extract(payload, '$.terminal')) VIRTUAL,
	deferred INTEGER GENERATED ALWAYS AS (json_type(payload, '$.deferred_at') IS NOT NULL) VIRTUAL,
	unread INTEGER GENERATED ALWAYS AS (json_extract(payload, '$.attention_unread')) VIRTUAL
, import_fingerprint BLOB, item_updated_at TEXT
	GENERATED ALWAYS AS (json_extract(payload, '$.updated_at')) VIRTUAL, terminal_second INTEGER GENERATED ALWAYS AS (
	unixepoch(substr(item_updated_at, 1, 19)) +
	(CASE substr(item_updated_at, -6, 1) WHEN '+' THEN -1 WHEN '-' THEN 1 ELSE 0 END) *
	(CAST(substr(item_updated_at, -5, 2) AS INTEGER) * 3600 +
	 CAST(substr(item_updated_at, -2, 2) AS INTEGER) * 60)
) VIRTUAL, terminal_nanosecond INTEGER GENERATED ALWAYS AS (
	CASE WHEN substr(item_updated_at, 20, 1) = '.' THEN
		CAST(substr(substr(item_updated_at, 21, length(item_updated_at) - 20 -
			CASE WHEN substr(item_updated_at, -1) = 'Z' THEN 1 ELSE 6 END
		) || '000000000', 1, 9) AS INTEGER)
	ELSE 0 END
) VIRTUAL, terminal_key TEXT GENERATED ALWAYS AS (
	printf('%012d%09d%019d', terminal_second + 70000000000, terminal_nanosecond, id)
) VIRTUAL);
INSERT INTO items VALUES(1,1,'todo',3,1,'{"id":1,"board_id":1,"kind":"todo","kind_version":3,"subject":"open","body":"body of open","fields":{"trigger":"","trigger_pending":false},"state":"open","terminal":false,"revision":1,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.34798Z","updated_at":"2026-12-26T22:47:04.34798Z","author":"argus","updated_by":"argus","author_principal":"argus","updated_by_principal":"argus","assignee":"argus"}',NULL);
INSERT INTO items VALUES(2,1,'todo',3,1,'{"id":2,"board_id":1,"kind":"todo","kind_version":3,"subject":"deferred","body":"body of deferred","fields":{"trigger":"","trigger_pending":false},"state":"open","terminal":false,"revision":1,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.349441Z","updated_at":"2026-12-26T22:47:04.349441Z","deferred_at":"2026-12-26T22:47:04.351872Z","author":"argus","updated_by":"argus","author_principal":"argus","updated_by_principal":"argus","assignee":"argus"}',NULL);
INSERT INTO items VALUES(3,1,'todo',3,1,'{"id":3,"board_id":1,"kind":"todo","kind_version":3,"subject":"commented","body":"body of commented","fields":{"trigger":"","trigger_pending":false},"state":"open","terminal":false,"revision":1,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.35387Z","updated_at":"2026-12-26T22:47:04.35387Z","author":"argus","updated_by":"argus","author_principal":"argus","updated_by_principal":"argus","assignee":"argus"}',NULL);
INSERT INTO items VALUES(4,1,'todo',3,2,'{"id":4,"board_id":1,"kind":"todo","kind_version":3,"subject":"started","body":"body of started","fields":{"trigger":"","trigger_pending":false},"state":"started","terminal":false,"revision":2,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.356636Z","updated_at":"2026-12-26T22:47:04.358349Z","started_at":"2026-12-26T22:47:04.358349Z","author":"argus","updated_by":"argus-human","author_principal":"argus","updated_by_principal":"argus-human","assignee":"argus"}',NULL);
INSERT INTO items VALUES(5,1,'todo',3,2,'{"id":5,"board_id":1,"kind":"todo","kind_version":3,"subject":"done","body":"body of done","fields":{"trigger":"","trigger_pending":false},"state":"resolved","terminal":true,"revision":2,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.360019Z","updated_at":"2026-12-26T22:47:04.362226Z","author":"argus","updated_by":"argus-human","author_principal":"argus","updated_by_principal":"argus-human","assignee":"argus","outcome":"done","resolved_by":"Aaron","resolved_by_role":"human"}',NULL);
INSERT INTO items VALUES(6,1,'todo',3,2,'{"id":6,"board_id":1,"kind":"todo","kind_version":3,"subject":"dropped","body":"body of dropped","fields":{"trigger":"","trigger_pending":false},"state":"resolved","terminal":true,"revision":2,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.363711Z","updated_at":"2026-12-26T22:47:04.365242Z","author":"argus","updated_by":"argus-human","author_principal":"argus","updated_by_principal":"argus-human","assignee":"argus","outcome":"dropped","resolved_by":"Aaron","resolved_by_role":"human"}',NULL);
CREATE TABLE receipts (
	board_id INTEGER NOT NULL REFERENCES boards(id),
	actor_id TEXT NOT NULL REFERENCES principals(id),
	action_id TEXT NOT NULL,
	recipient TEXT NOT NULL REFERENCES principals(id),
	fingerprint BLOB NOT NULL,
	payload TEXT NOT NULL,
	PRIMARY KEY(board_id, actor_id, action_id)
);
INSERT INTO receipts VALUES(1,'argus-human','seed-commented','argus',X'b33ab15d6d9958b4bcc88b5acd9b6ab041c4f1f1d85574d4fe22174f294cfb3b','{"action_id":"seed-commented","original_revision":1,"original_updated_at":"2026-12-26T22:47:04.35387Z","action":"comment","result":"commented","item":{"id":3,"board_id":1,"kind":"todo","kind_version":3,"subject":"commented","body":"body of commented","fields":{"trigger":"","trigger_pending":false},"state":"open","terminal":false,"revision":1,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.35387Z","updated_at":"2026-12-26T22:47:04.35387Z","author":"argus","updated_by":"argus","author_principal":"argus","updated_by_principal":"argus","assignee":"argus"},"note":"a question","principal_id":"argus-human","actor":"argus-human","relayed_by":"argus","at":"2026-12-26T22:47:04.355768Z"}');
INSERT INTO receipts VALUES(1,'argus-human','seed-started','argus',X'e82035e055f058fa22277043a3cf0b06f6e9c6f47cf4121828261ece8e0eae31','{"action_id":"seed-started","original_revision":1,"original_updated_at":"2026-12-26T22:47:04.356636Z","action":"start","result":"started","item":{"id":4,"board_id":1,"kind":"todo","kind_version":3,"subject":"started","body":"body of started","fields":{"trigger":"","trigger_pending":false},"state":"started","terminal":false,"revision":2,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.356636Z","updated_at":"2026-12-26T22:47:04.358349Z","started_at":"2026-12-26T22:47:04.358349Z","author":"argus","updated_by":"argus-human","author_principal":"argus","updated_by_principal":"argus-human","assignee":"argus"},"principal_id":"argus-human","actor":"argus-human","relayed_by":"argus","at":"2026-12-26T22:47:04.358349Z"}');
INSERT INTO receipts VALUES(1,'argus-human','seed-done','argus',X'e9800f7e24f767233aa41119b8a64debf54c9276f1d1be36bb3dca810e10700f','{"action_id":"seed-done","original_revision":1,"original_updated_at":"2026-12-26T22:47:04.360019Z","action":"done","result":"resolved","item":{"id":5,"board_id":1,"kind":"todo","kind_version":3,"subject":"done","body":"body of done","fields":{"trigger":"","trigger_pending":false},"state":"resolved","terminal":true,"revision":2,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.360019Z","updated_at":"2026-12-26T22:47:04.362226Z","author":"argus","updated_by":"argus-human","author_principal":"argus","updated_by_principal":"argus-human","assignee":"argus","outcome":"done","resolved_by":"Aaron","resolved_by_role":"human"},"principal_id":"argus-human","actor":"argus-human","relayed_by":"argus","at":"2026-12-26T22:47:04.362226Z"}');
INSERT INTO receipts VALUES(1,'argus-human','seed-dropped','argus',X'db6ef470ba5e52172c6b01d335c758b765f74aac46eb3a3b7200b0d2ab60875f','{"action_id":"seed-dropped","original_revision":1,"original_updated_at":"2026-12-26T22:47:04.363711Z","action":"dropped","result":"resolved","item":{"id":6,"board_id":1,"kind":"todo","kind_version":3,"subject":"dropped","body":"body of dropped","fields":{"trigger":"","trigger_pending":false},"state":"resolved","terminal":true,"revision":2,"read":false,"attention_unread":false,"created_at":"2026-12-26T22:47:04.363711Z","updated_at":"2026-12-26T22:47:04.365242Z","author":"argus","updated_by":"argus-human","author_principal":"argus","updated_by_principal":"argus-human","assignee":"argus","outcome":"dropped","resolved_by":"Aaron","resolved_by_role":"human"},"principal_id":"argus-human","actor":"argus-human","relayed_by":"argus","at":"2026-12-26T22:47:04.365242Z"}');
CREATE TABLE events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	board_id INTEGER NOT NULL REFERENCES boards(id),
	item_id INTEGER NOT NULL REFERENCES items(id),
	revision INTEGER NOT NULL,
	operation TEXT NOT NULL,
	at TEXT NOT NULL
, principal_id TEXT NOT NULL DEFAULT '', relayed_by TEXT NOT NULL DEFAULT '');
INSERT INTO events VALUES(1,1,1,1,'posted','2026-12-26T22:47:04.34798Z','argus','');
INSERT INTO events VALUES(2,1,2,1,'posted','2026-12-26T22:47:04.349441Z','argus','');
INSERT INTO events VALUES(3,1,2,1,'deferred','2026-12-26T22:47:04.351872Z','argus-human','argus');
INSERT INTO events VALUES(4,1,3,1,'posted','2026-12-26T22:47:04.35387Z','argus','');
INSERT INTO events VALUES(5,1,3,1,'comment','2026-12-26T22:47:04.355768Z','argus-human','argus');
INSERT INTO events VALUES(6,1,4,1,'posted','2026-12-26T22:47:04.356636Z','argus','');
INSERT INTO events VALUES(7,1,4,2,'start','2026-12-26T22:47:04.358349Z','argus-human','argus');
INSERT INTO events VALUES(8,1,5,1,'posted','2026-12-26T22:47:04.360019Z','argus','');
INSERT INTO events VALUES(9,1,5,2,'done','2026-12-26T22:47:04.362226Z','argus-human','argus');
INSERT INTO events VALUES(10,1,6,1,'posted','2026-12-26T22:47:04.363711Z','argus','');
INSERT INTO events VALUES(11,1,6,2,'dropped','2026-12-26T22:47:04.365242Z','argus-human','argus');
CREATE TABLE notices (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	board_id INTEGER NOT NULL REFERENCES boards(id)
);
INSERT INTO notices VALUES(1,1);
INSERT INTO notices VALUES(2,1);
INSERT INTO notices VALUES(3,1);
INSERT INTO notices VALUES(4,1);
CREATE TABLE notice_recipients (
	notice_id INTEGER NOT NULL REFERENCES notices(id),
	recipient TEXT NOT NULL REFERENCES principals(id),
	payload TEXT NOT NULL,
	acked INTEGER NOT NULL DEFAULT 0, wake_claim TEXT,
	PRIMARY KEY(notice_id, recipient)
);
INSERT INTO notice_recipients VALUES(1,'argus','{"id":1,"board_id":1,"summary":"Item 3 commented (still open) (comment): commented\na question\n","feedback":[{"action_id":"seed-commented","action":"comment","principal_id":"argus-human","actor":"Aaron","item_id":3,"result":"commented"}],"at":"2026-12-26T22:47:04.355768Z"}',0,NULL);
INSERT INTO notice_recipients VALUES(2,'argus','{"id":2,"board_id":1,"summary":"Item 4 started (start): started\n","feedback":[{"action_id":"seed-started","action":"start","principal_id":"argus-human","actor":"Aaron","item_id":4,"result":"started"}],"at":"2026-12-26T22:47:04.358349Z"}',0,NULL);
INSERT INTO notice_recipients VALUES(3,'argus','{"id":3,"board_id":1,"summary":"Item 5 resolved (done): done\n","feedback":[{"action_id":"seed-done","action":"done","principal_id":"argus-human","actor":"Aaron","item_id":5,"result":"resolved"}],"at":"2026-12-26T22:47:04.362226Z"}',0,NULL);
INSERT INTO notice_recipients VALUES(4,'argus','{"id":4,"board_id":1,"summary":"Item 6 resolved (dropped): dropped\n","feedback":[{"action_id":"seed-dropped","action":"dropped","principal_id":"argus-human","actor":"Aaron","item_id":6,"result":"resolved"}],"at":"2026-12-26T22:47:04.365242Z"}',0,NULL);
CREATE TABLE human_sessions (
	ticket_digest BLOB PRIMARY KEY,
	ticket_expires INTEGER NOT NULL,
	session_digest BLOB UNIQUE,
	session_expires INTEGER NOT NULL DEFAULT 0,
	issuer_token TEXT NOT NULL REFERENCES tokens(id),
	principal_id TEXT NOT NULL REFERENCES principals(id),
	board_ids TEXT NOT NULL,
	csrf TEXT
, ticket_origin TEXT, return_link TEXT, session_origin TEXT);
CREATE TABLE onboarding (
    board_id INTEGER PRIMARY KEY REFERENCES boards(id),
    step TEXT NOT NULL,
    item_id INTEGER NOT NULL REFERENCES items(id),
    domain_item_id INTEGER REFERENCES items(id)
, domain_todos TEXT, theme_baseline TEXT);
CREATE TABLE imported_receipts (
	board_id INTEGER NOT NULL REFERENCES boards(id),
	actor_id TEXT NOT NULL,
	action_id TEXT NOT NULL,
	recipient TEXT NOT NULL REFERENCES principals(id),
	fingerprint BLOB,
	payload TEXT NOT NULL,
	PRIMARY KEY(board_id,actor_id,action_id)
);
CREATE TABLE board_sequences (
	name TEXT PRIMARY KEY,
	value INTEGER NOT NULL
);
INSERT INTO board_sequences VALUES('item',6);
INSERT INTO board_sequences VALUES('event_prune',0);
CREATE TABLE retired_item_ids (id INTEGER PRIMARY KEY);
CREATE TABLE kind_settings (
	namespace TEXT NOT NULL,
	key TEXT NOT NULL,
	origin TEXT NOT NULL CHECK(origin IN ('builtin','settings','host')),
	disabled INTEGER NOT NULL DEFAULT 0,
	deleted INTEGER NOT NULL DEFAULT 0,
	guidance TEXT,
	-- A Settings kind with auto_default=1 is always in the default list. Kinds
	-- the setup path created are in it only while the kinds setting names them.
	auto_default INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY(namespace, key)
);
INSERT INTO kind_settings VALUES('default','argus/task','host',0,0,NULL,1);
CREATE TABLE board_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	board_id INTEGER NOT NULL REFERENCES boards(id),
	operation TEXT NOT NULL CHECK(operation IN ('archived','unarchived')),
	at TEXT NOT NULL,
	principal_id TEXT NOT NULL,
	reason TEXT NOT NULL
);
CREATE TABLE reply_attachments (
	board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
	item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	principal_id TEXT NOT NULL REFERENCES principals(id),
	id TEXT NOT NULL,
	revision INTEGER NOT NULL,
	session_digest BLOB,
	expires_at INTEGER NOT NULL,
	action_id TEXT,
	position INTEGER,
	media_type TEXT NOT NULL,
	data BLOB NOT NULL, agent_media_type TEXT, agent_data BLOB,
	PRIMARY KEY(board_id, principal_id, id),
	FOREIGN KEY(board_id, principal_id, action_id)
		REFERENCES receipts(board_id, actor_id, action_id) ON DELETE CASCADE
);
INSERT INTO sqlite_sequence VALUES('events',11);
INSERT INTO sqlite_sequence VALUES('notices',4);
CREATE TRIGGER items_record_allocated_id AFTER INSERT ON items BEGIN
	UPDATE board_sequences SET value=MAX(value,NEW.id) WHERE name='item';
END;
CREATE TRIGGER items_record_retired_id AFTER DELETE ON items BEGIN
	INSERT INTO retired_item_ids(id) VALUES(OLD.id);
END;
CREATE INDEX members_by_principal ON members(principal_id, board_id);
CREATE INDEX items_by_board ON items(board_id, id);
CREATE INDEX events_by_board ON events(board_id, id);
CREATE INDEX notices_by_board ON notices(board_id, id);
CREATE INDEX notices_by_recipient ON notice_recipients(recipient, notice_id) WHERE acked = 0;
CREATE UNIQUE INDEX boards_external_key ON boards(namespace,external_key) WHERE external_key IS NOT NULL;
CREATE INDEX items_recent_terminal
	ON items(board_id, terminal_key DESC) WHERE terminal=1;
CREATE INDEX items_recent_terminal_by_kind
	ON items(board_id, kind, terminal_key DESC) WHERE terminal=1;
CREATE INDEX board_events_by_board ON board_events(board_id, id);
CREATE INDEX reply_attachments_receipt ON reply_attachments(board_id, principal_id, action_id, position);
CREATE INDEX reply_attachments_item ON reply_attachments(board_id, item_id, revision);
CREATE INDEX reply_attachments_expiry ON reply_attachments(expires_at) WHERE action_id IS NULL;
COMMIT;
PRAGMA user_version=18;
