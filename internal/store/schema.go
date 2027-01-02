package store

const schema = `
CREATE TABLE IF NOT EXISTS schema_version (
	version INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL COLLATE NOCASE UNIQUE,
	name TEXT NOT NULL,
	avatar TEXT NOT NULL DEFAULT '',
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL CHECK(role IN ('admin', 'user')),
	status TEXT NOT NULL CHECK(status IN ('pending', 'active', 'rejected', 'disabled')),
	created_at TEXT NOT NULL,
	approved_at TEXT,
	approved_by TEXT,
	last_login_at TEXT
);
CREATE INDEX IF NOT EXISTS users_status_created ON users(status, created_at);

CREATE TABLE IF NOT EXISTS user_sessions (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	token_hash TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	last_used_at TEXT,
	pin_last_activity_at TEXT,
	revoked_at TEXT
);
CREATE INDEX IF NOT EXISTS user_sessions_user ON user_sessions(user_id, revoked_at, expires_at);

CREATE TABLE IF NOT EXISTS fnos_identities (
	fnos_user_id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
	session_id TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_pin_settings (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	pin_hash TEXT NOT NULL,
	timeout_seconds INTEGER NOT NULL DEFAULT 300 CHECK(timeout_seconds IN (60, 300, 900, 1800)),
	auto_lock_enabled INTEGER NOT NULL DEFAULT 0 CHECK(auto_lock_enabled IN (0, 1)),
	failed_attempts INTEGER NOT NULL DEFAULT 0,
	locked_until TEXT,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_recovery_codes (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	code_hash TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS invitations (
	id TEXT PRIMARY KEY,
	code TEXT NOT NULL COLLATE NOCASE UNIQUE,
	label TEXT NOT NULL DEFAULT '',
	max_uses INTEGER NOT NULL DEFAULT 1,
	used_count INTEGER NOT NULL DEFAULT 0,
	expires_at TEXT,
	revoked_at TEXT,
	created_by TEXT NOT NULL REFERENCES users(id),
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS invitations_created ON invitations(created_at DESC);

CREATE TABLE IF NOT EXISTS accounts (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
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

CREATE TABLE IF NOT EXISTS thread_trash_state (
	thread_id TEXT PRIMARY KEY REFERENCES threads(id) ON DELETE CASCADE,
	original_folder_id TEXT NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	sync_to_server INTEGER NOT NULL DEFAULT 1,
	deleted_at TEXT NOT NULL
);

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
	body_html TEXT NOT NULL DEFAULT '',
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

CREATE TABLE IF NOT EXISTS calendar_subscriptions (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL,
	calendar_id TEXT NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	url TEXT NOT NULL,
	color TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
	last_synced_at TEXT NOT NULL DEFAULT '',
	sync_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS calendar_subscriptions_owner ON calendar_subscriptions(owner_user_id, created_at);
CREATE INDEX IF NOT EXISTS calendar_subscriptions_calendar ON calendar_subscriptions(calendar_id);

CREATE TABLE IF NOT EXISTS calendar_subscription_events (
	id TEXT PRIMARY KEY,
	subscription_id TEXT NOT NULL REFERENCES calendar_subscriptions(id) ON DELETE CASCADE,
	calendar_id TEXT NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	uid TEXT NOT NULL,
	occurrence_key TEXT NOT NULL,
	title TEXT NOT NULL,
	location TEXT NOT NULL DEFAULT '',
	starts_at TEXT NOT NULL,
	ends_at TEXT NOT NULL,
	all_day INTEGER NOT NULL DEFAULT 0,
	attendees TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	content_at TEXT NOT NULL,
	UNIQUE(subscription_id, occurrence_key)
);
CREATE INDEX IF NOT EXISTS calendar_subscription_events_subscription
	ON calendar_subscription_events(subscription_id, starts_at);
CREATE INDEX IF NOT EXISTS calendar_subscription_events_account
	ON calendar_subscription_events(account_id, content_at DESC);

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
	body_html TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	caller_scope TEXT NOT NULL,
	idempotency_key TEXT NOT NULL,
	request_hash TEXT NOT NULL,
	send_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	next_attempt_at TEXT,
	updated_at TEXT NOT NULL DEFAULT '',
	UNIQUE(caller_scope, idempotency_key)
);

CREATE TABLE IF NOT EXISTS mcp_grants (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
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
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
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
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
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
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY(owner_user_id, key)
);

CREATE TABLE IF NOT EXISTS ai_assistant_configs (
	owner_user_id TEXT PRIMARY KEY,
	config_cipher BLOB NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS translation_configs (
	owner_user_id TEXT PRIMARY KEY,
	config_cipher BLOB NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS translation_results (
	owner_user_id TEXT NOT NULL,
	cache_key TEXT NOT NULL,
	result_cipher BLOB NOT NULL,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY(owner_user_id, cache_key)
);
CREATE INDEX IF NOT EXISTS translation_results_expiry ON translation_results(expires_at);

CREATE TABLE IF NOT EXISTS external_sync_records (
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	resource_type TEXT NOT NULL,
	container_id TEXT NOT NULL DEFAULT '',
	remote_id TEXT NOT NULL,
	local_id TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY(account_id, resource_type, container_id, remote_id)
);
CREATE INDEX IF NOT EXISTS external_sync_records_local ON external_sync_records(account_id, resource_type, local_id);

CREATE TABLE IF NOT EXISTS notification_channels (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	config_cipher BLOB NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS notification_channels_owner ON notification_channels(owner_user_id, created_at);

CREATE TABLE IF NOT EXISTS notification_deliveries (
	id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
	event_type TEXT NOT NULL,
	subject TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	payload_cipher BLOB NOT NULL,
	next_attempt_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	sent_at TEXT
);
CREATE INDEX IF NOT EXISTS notification_deliveries_owner ON notification_deliveries(owner_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS notification_deliveries_due ON notification_deliveries(status, next_attempt_at);

CREATE TABLE IF NOT EXISTS approvals (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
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

CREATE TABLE IF NOT EXISTS account_connections (
	account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
	imap_host TEXT NOT NULL,
	imap_port INTEGER NOT NULL,
	imap_security TEXT NOT NULL,
	imap_username TEXT NOT NULL,
	pop3_host TEXT NOT NULL DEFAULT '',
	pop3_port INTEGER NOT NULL DEFAULT 0,
	pop3_security TEXT NOT NULL DEFAULT '',
	pop3_username TEXT NOT NULL DEFAULT '',
	smtp_host TEXT NOT NULL,
	smtp_port INTEGER NOT NULL,
	smtp_security TEXT NOT NULL,
	smtp_username TEXT NOT NULL,
	auth_type TEXT NOT NULL DEFAULT 'password',
	oauth_provider TEXT NOT NULL DEFAULT '',
	oauth_expires_at TEXT,
	proxy_type TEXT NOT NULL DEFAULT '',
	proxy_host TEXT NOT NULL DEFAULT '',
	proxy_port INTEGER NOT NULL DEFAULT 0,
	proxy_username TEXT NOT NULL DEFAULT '',
	credential_cipher BLOB NOT NULL DEFAULT X'',
	sync_interval_minutes INTEGER NOT NULL DEFAULT 0,
	sync_message_limit INTEGER NOT NULL DEFAULT 1000,
	delete_behavior TEXT NOT NULL DEFAULT 'ask',
	enabled INTEGER NOT NULL DEFAULT 1,
	sync_state TEXT NOT NULL DEFAULT 'idle',
	last_sync_at TEXT,
	last_sync_error TEXT NOT NULL DEFAULT '',
	next_sync_at TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS account_connections_sync_due ON account_connections(enabled, sync_state, next_sync_at);

CREATE TABLE IF NOT EXISTS pop3_messages (
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	uidl TEXT NOT NULL,
	uid INTEGER NOT NULL,
	message_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	PRIMARY KEY(account_id, uidl),
	UNIQUE(account_id, uid)
);

CREATE TABLE IF NOT EXISTS mailbox_folders (
	folder_id TEXT PRIMARY KEY REFERENCES folders(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	remote_name TEXT NOT NULL,
	delimiter TEXT NOT NULL DEFAULT '/',
	special_use TEXT NOT NULL DEFAULT '',
	uid_validity INTEGER NOT NULL DEFAULT 0,
	last_uid INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL,
	UNIQUE(account_id, remote_name)
);

CREATE TABLE IF NOT EXISTS message_identities (
	message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	internet_message_id TEXT NOT NULL,
	references_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	UNIQUE(account_id, internet_message_id)
);
CREATE INDEX IF NOT EXISTS message_identities_lookup ON message_identities(account_id, internet_message_id);

CREATE TABLE IF NOT EXISTS message_remote (
	message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	folder_id TEXT NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	uid_validity INTEGER NOT NULL,
	uid INTEGER NOT NULL,
	flags_json TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL,
	PRIMARY KEY(folder_id, uid_validity, uid)
);
CREATE INDEX IF NOT EXISTS message_remote_message ON message_remote(message_id);
CREATE INDEX IF NOT EXISTS message_remote_account ON message_remote(account_id);

CREATE TABLE IF NOT EXISTS mail_deletions (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	internet_message_id TEXT NOT NULL DEFAULT '',
	remote_refs TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL DEFAULT 'done',
	attempts INTEGER NOT NULL DEFAULT 0,
	next_attempt_at TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS mail_deletions_due ON mail_deletions(status, next_attempt_at);
CREATE INDEX IF NOT EXISTS mail_deletions_account ON mail_deletions(account_id, created_at);

CREATE TABLE IF NOT EXISTS mail_deletion_identities (
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	internet_message_id TEXT NOT NULL,
	PRIMARY KEY(account_id, internet_message_id)
);

CREATE TABLE IF NOT EXISTS mail_deletion_refs (
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	folder_id TEXT NOT NULL REFERENCES folders(id) ON DELETE CASCADE,
	uid_validity INTEGER NOT NULL,
	uid INTEGER NOT NULL,
	PRIMARY KEY(account_id, folder_id, uid_validity, uid)
);

CREATE TABLE IF NOT EXISTS mail_attachments (
	id TEXT PRIMARY KEY,
	message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	filename TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	content_id TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	content BLOB NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS mail_attachments_message ON mail_attachments(message_id);
CREATE INDEX IF NOT EXISTS mail_attachments_account ON mail_attachments(account_id);

CREATE TABLE IF NOT EXISTS outbox_attachments (
	id TEXT PRIMARY KEY,
	outbox_id TEXT NOT NULL REFERENCES outbox(id) ON DELETE CASCADE,
	filename TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	size INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	content BLOB NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS outbox_attachments_outbox ON outbox_attachments(outbox_id);

CREATE TABLE IF NOT EXISTS mail_operations (
	id TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	thread_id TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	payload_json TEXT NOT NULL DEFAULT '{}',
	status TEXT NOT NULL DEFAULT 'pending',
	attempts INTEGER NOT NULL DEFAULT 0,
	next_attempt_at TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS mail_operations_due ON mail_operations(status, next_attempt_at);

CREATE TABLE IF NOT EXISTS attachment_filter_rules (
	id TEXT PRIMARY KEY,
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
	name TEXT NOT NULL,
	filter_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS attachment_filter_rules_owner ON attachment_filter_rules(owner_user_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS attachment_filter_rules_owner_name ON attachment_filter_rules(owner_user_id, name COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS attachment_downloads (
	owner_user_id TEXT NOT NULL DEFAULT 'local-user',
	attachment_id TEXT NOT NULL,
	filename TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	size INTEGER NOT NULL,
	message_id TEXT NOT NULL,
	subject TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	sender_email TEXT NOT NULL DEFAULT '',
	account_id TEXT NOT NULL,
	account_name TEXT NOT NULL DEFAULT '',
	account_email TEXT NOT NULL DEFAULT '',
	folder_name TEXT NOT NULL DEFAULT '',
	received_at TEXT NOT NULL,
	downloaded_at TEXT NOT NULL,
	download_count INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY(owner_user_id, attachment_id)
);
CREATE INDEX IF NOT EXISTS attachment_downloads_owner_time ON attachment_downloads(owner_user_id, downloaded_at DESC);

CREATE TABLE IF NOT EXISTS backup_schedules (
	id INTEGER PRIMARY KEY CHECK(id = 1),
	enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0, 1)),
	frequency TEXT NOT NULL DEFAULT 'weekly',
	run_time TEXT NOT NULL DEFAULT '03:00',
	weekday INTEGER NOT NULL DEFAULT 0,
	day_of_month INTEGER NOT NULL DEFAULT 1,
	timezone TEXT NOT NULL DEFAULT 'UTC',
	scope_json TEXT NOT NULL DEFAULT '{}',
	incremental INTEGER NOT NULL DEFAULT 1 CHECK(incremental IN (0, 1)),
	passphrase_cipher BLOB NOT NULL DEFAULT X'',
	next_run_at TEXT NOT NULL DEFAULT '',
	last_run_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
`
