package store

const schema = `
CREATE TABLE IF NOT EXISTS schema_version (
	version INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	name TEXT NOT NULL,
	email TEXT NOT NULL,
	status TEXT NOT NULL,
	accent TEXT NOT NULL DEFAULT '#2864dc',
	capabilities TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS folders (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	role TEXT NOT NULL,
	unread_count INTEGER NOT NULL DEFAULT 0,
	total_count INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS folders_account ON folders(account_id, role);

CREATE TABLE IF NOT EXISTS threads (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	folder_id TEXT NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	subject TEXT NOT NULL,
	participants TEXT NOT NULL DEFAULT '[]',
	preview TEXT NOT NULL DEFAULT '',
	is_read INTEGER NOT NULL DEFAULT 0,
	is_flagged INTEGER NOT NULL DEFAULT 0,
	has_attachments INTEGER NOT NULL DEFAULT 0,
	message_count INTEGER NOT NULL DEFAULT 0,
	unread_count INTEGER NOT NULL DEFAULT 0,
	content_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS threads_account_content ON threads(account_id, content_at DESC);
CREATE INDEX IF NOT EXISTS threads_folder_content ON threads(folder_id, content_at DESC);

CREATE TABLE IF NOT EXISTS messages (
	id TEXT PRIMARY KEY,
	thread_id TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	folder_id TEXT NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	from_json TEXT NOT NULL,
	to_json TEXT NOT NULL,
	cc_json TEXT NOT NULL DEFAULT '[]',
	subject TEXT NOT NULL,
	preview TEXT NOT NULL DEFAULT '',
	body TEXT NOT NULL DEFAULT '',
	received_at TEXT NOT NULL,
	content_at TEXT NOT NULL,
	is_read INTEGER NOT NULL DEFAULT 0,
	is_flagged INTEGER NOT NULL DEFAULT 0,
	is_draft INTEGER NOT NULL DEFAULT 0,
	attachments TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS messages_thread ON messages(thread_id, received_at);
CREATE INDEX IF NOT EXISTS messages_account_content ON messages(account_id, content_at DESC);

CREATE TABLE IF NOT EXISTS calendars (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	color TEXT NOT NULL,
	is_primary INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS events (
	id TEXT PRIMARY KEY,
	calendar_id TEXT NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	location TEXT NOT NULL DEFAULT '',
	starts_at TEXT NOT NULL,
	ends_at TEXT NOT NULL,
	all_day INTEGER NOT NULL DEFAULT 0,
	attendees TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	content_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS events_calendar_start ON events(calendar_id, starts_at);
CREATE INDEX IF NOT EXISTS events_account_content ON events(account_id, content_at DESC);

CREATE TABLE IF NOT EXISTS address_books (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS contacts (
	id TEXT PRIMARY KEY,
	address_book_id TEXT NOT NULL REFERENCES address_books(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	email TEXT NOT NULL,
	phone TEXT NOT NULL DEFAULT '',
	company TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	content_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS contacts_account_content ON contacts(account_id, content_at DESC);

CREATE TABLE IF NOT EXISTS task_lists (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
	id TEXT PRIMARY KEY,
	task_list_id TEXT NOT NULL REFERENCES task_lists(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	is_completed INTEGER NOT NULL DEFAULT 0,
	due_at TEXT,
	content_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tasks_account_due ON tasks(account_id, due_at);

CREATE TABLE IF NOT EXISTS outbox (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	thread_id TEXT NOT NULL DEFAULT '',
	to_json TEXT NOT NULL,
	cc_json TEXT NOT NULL DEFAULT '[]',
	bcc_json TEXT NOT NULL DEFAULT '[]',
	subject TEXT NOT NULL,
	body TEXT NOT NULL,
	status TEXT NOT NULL,
	caller_scope TEXT NOT NULL,
	idempotency_key TEXT NOT NULL,
	request_hash TEXT NOT NULL,
	send_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	UNIQUE(caller_scope, idempotency_key)
);

CREATE TABLE IF NOT EXISTS mcp_grants (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	client TEXT NOT NULL,
	tier TEXT NOT NULL,
	account_ids TEXT NOT NULL DEFAULT '[]',
	token_hash TEXT NOT NULL UNIQUE,
	token_prefix TEXT NOT NULL,
	status TEXT NOT NULL,
	warning_ack_at TEXT,
	backup_choice TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_used_at TEXT
);

CREATE TABLE IF NOT EXISTS api_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	prefix TEXT NOT NULL,
	scopes TEXT NOT NULL DEFAULT '[]',
	account_ids TEXT NOT NULL DEFAULT '[]',
	token_hash TEXT NOT NULL UNIQUE,
	status TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_used_at TEXT
);

CREATE TABLE IF NOT EXISTS audit_events (
	id TEXT PRIMARY KEY,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	target_type TEXT NOT NULL,
	target_id TEXT NOT NULL,
	outcome TEXT NOT NULL,
	request_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS audit_created ON audit_events(created_at DESC);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS approvals (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	request_key TEXT NOT NULL UNIQUE,
	title TEXT NOT NULL,
	description TEXT NOT NULL,
	requester TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	status TEXT NOT NULL,
	requested_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	decided_at TEXT
);
CREATE INDEX IF NOT EXISTS approvals_status_requested ON approvals(status, requested_at DESC);
`
