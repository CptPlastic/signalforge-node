package database

func (d *DB) migrate() error {
	_, err := d.db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id          TEXT PRIMARY KEY,
			email       TEXT    NOT NULL UNIQUE,
			role        TEXT    NOT NULL DEFAULT 'user',
			status      TEXT    NOT NULL DEFAULT 'active',
			created_at  BIGINT  NOT NULL,
			updated_at  BIGINT  NOT NULL
		);
		CREATE TABLE IF NOT EXISTS auth_magic_links (
			token       TEXT PRIMARY KEY,
			user_id     TEXT    NOT NULL,
			email       TEXT    NOT NULL,
			expires_at  BIGINT  NOT NULL,
			used_at     BIGINT  NOT NULL DEFAULT 0,
			created_at  BIGINT  NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		);
		CREATE TABLE IF NOT EXISTS auth_sessions (
			token       TEXT PRIMARY KEY,
			user_id     TEXT    NOT NULL,
			expires_at  BIGINT  NOT NULL,
			revoked_at  BIGINT  NOT NULL DEFAULT 0,
			created_at  BIGINT  NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		);
		CREATE TABLE IF NOT EXISTS audit_log (
			id           BIGSERIAL PRIMARY KEY,
			user_id      TEXT,
			action       TEXT    NOT NULL,
			target_type  TEXT    NOT NULL,
			target_id    TEXT    NOT NULL,
			metadata     JSONB   NOT NULL DEFAULT '{}'::jsonb,
			created_at   BIGINT  NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		);
		ALTER TABLE auth_magic_links ADD COLUMN IF NOT EXISTS code TEXT NOT NULL DEFAULT '';
		CREATE INDEX IF NOT EXISTS idx_auth_magic_links_email ON auth_magic_links(email);
		CREATE INDEX IF NOT EXISTS idx_auth_magic_links_email_code ON auth_magic_links(email, code);
		CREATE INDEX IF NOT EXISTS idx_auth_sessions_user_id ON auth_sessions(user_id);
		CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);
		CREATE INDEX IF NOT EXISTS idx_audit_log_user_created ON audit_log(user_id, created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_audit_log_action_created ON audit_log(action, created_at DESC);
		CREATE TABLE IF NOT EXISTS hub_identity (
			id                          TEXT PRIMARY KEY DEFAULT 'local',
			hub_id                      TEXT NOT NULL UNIQUE,
			name                        TEXT NOT NULL DEFAULT '',
			public_url                  TEXT NOT NULL DEFAULT '',
			region                      TEXT NOT NULL DEFAULT '',
			contact                     TEXT NOT NULL DEFAULT '',
			public_key                  TEXT NOT NULL DEFAULT '',
			federation_enabled          BOOLEAN NOT NULL DEFAULT FALSE,
			directory_validation_status TEXT NOT NULL DEFAULT 'unverified',
			created_at                  BIGINT NOT NULL,
			updated_at                  BIGINT NOT NULL
		);
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS trust_level TEXT NOT NULL DEFAULT 'community';
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS trust_issuer_hub_id TEXT NOT NULL DEFAULT '';
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS trust_certificate TEXT NOT NULL DEFAULT '';
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS trust_expires_at BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS trust_verified_at BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS private_key TEXT NOT NULL DEFAULT '';
		CREATE TABLE IF NOT EXISTS hub_invites (
			id                 TEXT PRIMARY KEY,
			token              TEXT NOT NULL UNIQUE,
			created_by_user_id TEXT,
			expires_at         BIGINT NOT NULL,
			used_at            BIGINT NOT NULL DEFAULT 0,
			revoked_at         BIGINT NOT NULL DEFAULT 0,
			created_at         BIGINT NOT NULL,
			FOREIGN KEY (created_by_user_id) REFERENCES users(id)
		);
		CREATE INDEX IF NOT EXISTS idx_hub_invites_expires_at ON hub_invites(expires_at);
		CREATE TABLE IF NOT EXISTS hub_peers (
			id           TEXT PRIMARY KEY,
			hub_id       TEXT NOT NULL UNIQUE,
			name         TEXT NOT NULL DEFAULT '',
			public_url   TEXT NOT NULL DEFAULT '',
			region       TEXT NOT NULL DEFAULT '',
			contact      TEXT NOT NULL DEFAULT '',
			status       TEXT NOT NULL DEFAULT 'connected',
			direction    TEXT NOT NULL DEFAULT 'outbound',
			accepted_at  BIGINT NOT NULL DEFAULT 0,
			last_seen_at BIGINT NOT NULL DEFAULT 0,
			created_at   BIGINT NOT NULL,
			updated_at   BIGINT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_hub_peers_status ON hub_peers(status);
		CREATE TABLE IF NOT EXISTS calls (
			id              BIGSERIAL PRIMARY KEY,
			user_id         TEXT,
			datetime        BIGINT NOT NULL,
			system          INTEGER NOT NULL DEFAULT 0,
			system_label    TEXT    NOT NULL DEFAULT '',
			talkgroup       INTEGER NOT NULL DEFAULT 0,
			talkgroup_label TEXT    NOT NULL DEFAULT '',
			talkgroup_group TEXT    NOT NULL DEFAULT '',
			talkgroup_tag   TEXT    NOT NULL DEFAULT '',
			frequency       INTEGER NOT NULL DEFAULT 0,
			duration        DOUBLE PRECISION NOT NULL DEFAULT 0,
			audio_name      TEXT    NOT NULL DEFAULT '',
			audio_type      TEXT    NOT NULL DEFAULT 'audio/mpeg',
			audio           BYTEA   NOT NULL,
			created_at      BIGINT NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		);
		CREATE TABLE IF NOT EXISTS talkgroup_settings (
			talkgroup   INTEGER PRIMARY KEY,
			favorite    BOOLEAN NOT NULL DEFAULT FALSE,
			muted       BOOLEAN NOT NULL DEFAULT FALSE,
			transcribe  BOOLEAN NOT NULL DEFAULT FALSE,
			updated_at  BIGINT NOT NULL
		);
		ALTER TABLE talkgroup_settings ADD COLUMN IF NOT EXISTS transcribe BOOLEAN NOT NULL DEFAULT FALSE;
		CREATE TABLE IF NOT EXISTS call_transcripts (
			call_id       BIGINT PRIMARY KEY,
			status        TEXT NOT NULL DEFAULT 'pending',
			transcript    TEXT NOT NULL DEFAULT '',
			provider      TEXT NOT NULL DEFAULT '',
			language      TEXT NOT NULL DEFAULT '',
			confidence    DOUBLE PRECISION NOT NULL DEFAULT 0,
			error         TEXT NOT NULL DEFAULT '',
			attempts      INTEGER NOT NULL DEFAULT 0,
			claimed_by    TEXT NOT NULL DEFAULT '',
			claimed_until BIGINT NOT NULL DEFAULT 0,
			created_at    BIGINT NOT NULL,
			updated_at    BIGINT NOT NULL,
			FOREIGN KEY (call_id) REFERENCES calls(id) ON DELETE CASCADE
		);
		CREATE INDEX IF NOT EXISTS idx_call_transcripts_status_claimed ON call_transcripts(status, claimed_until, call_id);
		CREATE TABLE IF NOT EXISTS federation_call_imports (
			peer_hub_id    TEXT   NOT NULL,
			remote_call_id BIGINT NOT NULL,
			local_call_id  BIGINT NOT NULL,
			created_at     BIGINT NOT NULL,
			PRIMARY KEY (peer_hub_id, remote_call_id),
			FOREIGN KEY (local_call_id) REFERENCES calls(id) ON DELETE CASCADE
		);
		CREATE INDEX IF NOT EXISTS idx_federation_call_imports_peer_remote ON federation_call_imports(peer_hub_id, remote_call_id DESC);
		CREATE INDEX IF NOT EXISTS idx_calls_datetime ON calls(datetime DESC);
		CREATE INDEX IF NOT EXISTS idx_calls_talkgroup ON calls(talkgroup);
		CREATE INDEX IF NOT EXISTS idx_calls_talkgroup_datetime ON calls (talkgroup, datetime DESC);
		CREATE INDEX IF NOT EXISTS idx_calls_talkgroup_group ON calls (talkgroup_group) WHERE talkgroup_group <> '';
		CREATE INDEX IF NOT EXISTS idx_calls_source_talkgroup ON calls (source_id, talkgroup);
		CREATE INDEX IF NOT EXISTS idx_calls_user_id ON calls (user_id);
		CREATE TABLE IF NOT EXISTS ingestion_sources (
			id                  TEXT PRIMARY KEY,
			user_id             TEXT,
			label               TEXT    NOT NULL,
			enabled             BOOLEAN NOT NULL DEFAULT TRUE,
			deleted_at          BIGINT NOT NULL DEFAULT 0,
			system_id           INTEGER NOT NULL,
			system_label        TEXT    NOT NULL,
			last_seen_unix      BIGINT NOT NULL DEFAULT 0,
			error_count         INTEGER NOT NULL DEFAULT 0,
			calls_received      INTEGER NOT NULL DEFAULT 0,
			updated_at          BIGINT NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		);
		CREATE TABLE IF NOT EXISTS ingestion_source_keys (
			id              TEXT PRIMARY KEY,
			source_id       TEXT    NOT NULL,
			user_id         TEXT,
			api_key         TEXT    NOT NULL UNIQUE,
			created_at      BIGINT NOT NULL,
			last_used_at    BIGINT NOT NULL DEFAULT 0,
			FOREIGN KEY (user_id) REFERENCES users(id),
			FOREIGN KEY (source_id) REFERENCES ingestion_sources(id)
		);
		CREATE INDEX IF NOT EXISTS idx_source_keys_api_key ON ingestion_source_keys(api_key);
		CREATE TABLE IF NOT EXISTS ingestion_source_user_shares (
			source_id  TEXT   NOT NULL,
			user_id    TEXT   NOT NULL,
			created_at BIGINT NOT NULL,
			PRIMARY KEY (source_id, user_id),
			FOREIGN KEY (source_id) REFERENCES ingestion_sources(id) ON DELETE CASCADE,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		);
		CREATE INDEX IF NOT EXISTS idx_source_user_shares_user_id ON ingestion_source_user_shares(user_id);
		CREATE TABLE IF NOT EXISTS radio_sets (
			id          TEXT PRIMARY KEY,
			user_id     TEXT NOT NULL,
			name        TEXT NOT NULL,
			talkgroups  JSONB NOT NULL DEFAULT '[]',
			created_at  BIGINT NOT NULL,
			updated_at  BIGINT NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		);
		CREATE INDEX IF NOT EXISTS idx_radio_sets_user_id ON radio_sets(user_id);
		ALTER TABLE radio_sets ADD COLUMN IF NOT EXISTS share_token TEXT UNIQUE;
		ALTER TABLE ingestion_sources ADD COLUMN IF NOT EXISTS user_id TEXT;
		ALTER TABLE ingestion_sources ADD COLUMN IF NOT EXISTS deleted_at BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE ingestion_sources ADD COLUMN IF NOT EXISTS is_shared BOOLEAN NOT NULL DEFAULT FALSE;
		ALTER TABLE calls ADD COLUMN IF NOT EXISTS user_id TEXT;
		ALTER TABLE calls ADD COLUMN IF NOT EXISTS source_id TEXT;
		ALTER TABLE ingestion_source_keys ADD COLUMN IF NOT EXISTS user_id TEXT;
		CREATE INDEX IF NOT EXISTS idx_calls_source_id ON calls(source_id);
		CREATE INDEX IF NOT EXISTS idx_ingestion_sources_is_shared ON ingestion_sources(is_shared);
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'calls_user_id_fkey') THEN
				ALTER TABLE calls ADD CONSTRAINT calls_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);
			END IF;
		END $$;
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'calls_source_id_fkey') THEN
				ALTER TABLE calls ADD CONSTRAINT calls_source_id_fkey FOREIGN KEY (source_id) REFERENCES ingestion_sources(id);
			END IF;
		END $$;
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ingestion_sources_user_id_fkey') THEN
				ALTER TABLE ingestion_sources ADD CONSTRAINT ingestion_sources_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);
			END IF;
		END $$;
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ingestion_source_keys_user_id_fkey') THEN
				ALTER TABLE ingestion_source_keys ADD CONSTRAINT ingestion_source_keys_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id);
			END IF;
		END $$;

		-- PTT Phase 1: per-hub push-to-talk inside a radio set.
		-- dispatcher_enabled lets a user broadcast a single PTT to many radio
		-- sets at once via the /ptt/broadcast endpoint (e.g. a dispatcher who
		-- coordinates multiple talkgroups).
		ALTER TABLE users      ADD COLUMN IF NOT EXISTS tx_enabled         BOOLEAN NOT NULL DEFAULT FALSE;
		ALTER TABLE users      ADD COLUMN IF NOT EXISTS dispatcher_enabled BOOLEAN NOT NULL DEFAULT FALSE;
		ALTER TABLE radio_sets ADD COLUMN IF NOT EXISTS ptt_talkgroup  INTEGER;
		ALTER TABLE calls      ADD COLUMN IF NOT EXISTS origin         TEXT    NOT NULL DEFAULT 'rf';
		ALTER TABLE calls      ADD COLUMN IF NOT EXISTS sender_user_id TEXT;
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'calls_sender_user_id_fkey') THEN
				ALTER TABLE calls ADD CONSTRAINT calls_sender_user_id_fkey FOREIGN KEY (sender_user_id) REFERENCES users(id);
			END IF;
		END $$;
		CREATE SEQUENCE IF NOT EXISTS ptt_talkgroup_seq START 9000001;
		-- Backfill: every existing radio set gets a unique PTT talkgroup so the
		-- POST /ptt endpoint can rely on the column always being set.
		UPDATE radio_sets SET ptt_talkgroup = nextval('ptt_talkgroup_seq') WHERE ptt_talkgroup IS NULL;
		CREATE TABLE IF NOT EXISTS ptt_uploads (
			client_id  TEXT   PRIMARY KEY,
			call_id    BIGINT NOT NULL REFERENCES calls(id) ON DELETE CASCADE,
			user_id    TEXT   NOT NULL REFERENCES users(id),
			created_at BIGINT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_ptt_uploads_user_created ON ptt_uploads(user_id, created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_calls_origin ON calls(origin);

		-- Off-grid password auth (optional bootstrap admin via env).
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash TEXT;
		-- Keep one account per email regardless of historical mixed-case storage.
		UPDATE users u
		SET email = LOWER(BTRIM(email))
		WHERE email <> LOWER(BTRIM(email))
		  AND NOT EXISTS (
			SELECT 1 FROM users other
			WHERE other.id <> u.id
			  AND LOWER(BTRIM(other.email)) = LOWER(BTRIM(u.email))
		  );
		DO $$ BEGIN
			IF NOT EXISTS (
				SELECT 1
				FROM users
				GROUP BY LOWER(BTRIM(email))
				HAVING COUNT(*) > 1
			) THEN
				CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_lower ON users (LOWER(BTRIM(email)));
			END IF;
		END $$;

		-- Radio sets can follow explicit talkgroup IDs or dynamic talkgroup_group names.
		ALTER TABLE radio_sets ADD COLUMN IF NOT EXISTS selection_mode TEXT NOT NULL DEFAULT 'talkgroups';
		ALTER TABLE radio_sets ADD COLUMN IF NOT EXISTS talkgroup_groups JSONB NOT NULL DEFAULT '[]';

		-- Incident management (opt-in per hub).
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_management_enabled BOOLEAN NOT NULL DEFAULT FALSE;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_handler_hub_id TEXT NOT NULL DEFAULT '';
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_auto_suggest BOOLEAN NOT NULL DEFAULT TRUE;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_auto_open BOOLEAN NOT NULL DEFAULT FALSE;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_watch_areas JSONB NOT NULL DEFAULT '["OK"]'::jsonb;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_watch_point_lat DOUBLE PRECISION NOT NULL DEFAULT 35.5067;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_watch_point_lon DOUBLE PRECISION NOT NULL DEFAULT -97.7625;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_watch_radius_km DOUBLE PRECISION NOT NULL DEFAULT 200;
		ALTER TABLE hub_identity ADD COLUMN IF NOT EXISTS incident_system_labels JSONB NOT NULL DEFAULT '[]'::jsonb;

		CREATE TABLE IF NOT EXISTS incident_templates (
			id                  TEXT PRIMARY KEY,
			name                TEXT NOT NULL,
			incident_type       TEXT NOT NULL DEFAULT 'custom',
			selection_mode      TEXT NOT NULL DEFAULT 'groups',
			talkgroups          JSONB NOT NULL DEFAULT '[]'::jsonb,
			talkgroup_groups    JSONB NOT NULL DEFAULT '[]'::jsonb,
			default_exposure    TEXT NOT NULL DEFAULT 'members',
			default_priority    TEXT NOT NULL DEFAULT 'normal',
			nws_event_patterns  JSONB NOT NULL DEFAULT '[]'::jsonb,
			created_at          BIGINT NOT NULL,
			updated_at          BIGINT NOT NULL
		);

		CREATE TABLE IF NOT EXISTS incidents (
			id                  TEXT PRIMARY KEY,
			title               TEXT NOT NULL,
			incident_type       TEXT NOT NULL DEFAULT 'custom',
			status              TEXT NOT NULL DEFAULT 'draft',
			priority            TEXT NOT NULL DEFAULT 'normal',
			exposure            TEXT NOT NULL DEFAULT 'members',
			radio_set_id        TEXT,
			template_id         TEXT,
			opened_by_user_id   TEXT,
			handler_incident_id TEXT NOT NULL DEFAULT '',
			notes               TEXT NOT NULL DEFAULT '',
			metadata            JSONB NOT NULL DEFAULT '{}'::jsonb,
			opened_at           BIGINT NOT NULL DEFAULT 0,
			closed_at           BIGINT NOT NULL DEFAULT 0,
			archived_at         BIGINT NOT NULL DEFAULT 0,
			created_at          BIGINT NOT NULL,
			updated_at          BIGINT NOT NULL,
			FOREIGN KEY (radio_set_id) REFERENCES radio_sets(id) ON DELETE SET NULL,
			FOREIGN KEY (opened_by_user_id) REFERENCES users(id) ON DELETE SET NULL
		);
		CREATE INDEX IF NOT EXISTS idx_incidents_status ON incidents(status, updated_at DESC);

		CREATE TABLE IF NOT EXISTS incident_signals (
			id           TEXT PRIMARY KEY,
			source       TEXT NOT NULL,
			external_id  TEXT NOT NULL,
			event_type   TEXT NOT NULL DEFAULT '',
			severity     TEXT NOT NULL DEFAULT 'normal',
			title        TEXT NOT NULL DEFAULT '',
			detail       TEXT NOT NULL DEFAULT '',
			template_id  TEXT NOT NULL DEFAULT '',
			incident_id  TEXT NOT NULL DEFAULT '',
			raw          JSONB NOT NULL DEFAULT '{}'::jsonb,
			received_at  BIGINT NOT NULL,
			UNIQUE(source, external_id)
		);
		CREATE INDEX IF NOT EXISTS idx_incident_signals_pending ON incident_signals(received_at DESC)
			WHERE incident_id = '' OR incident_id IS NULL;

		CREATE TABLE IF NOT EXISTS discord_bot_status (
			id               TEXT PRIMARY KEY DEFAULT 'local',
			bot_user_tag     TEXT NOT NULL DEFAULT '',
			guild_id         TEXT NOT NULL DEFAULT '',
			guild_name       TEXT NOT NULL DEFAULT '',
			command_count    INT NOT NULL DEFAULT 0,
			welcome_enabled  BOOLEAN NOT NULL DEFAULT FALSE,
			last_seen_at     BIGINT NOT NULL DEFAULT 0
		);

		CREATE TABLE IF NOT EXISTS incident_integrations (
			id           TEXT PRIMARY KEY,
			incident_id  TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
			kind         TEXT NOT NULL DEFAULT 'discord',
			status       TEXT NOT NULL DEFAULT 'pending',
			config       JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at   BIGINT NOT NULL,
			updated_at   BIGINT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_incident_integrations_incident ON incident_integrations(incident_id);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_incident_integrations_incident_kind ON incident_integrations(incident_id, kind);
		ALTER TABLE incident_integrations ADD COLUMN IF NOT EXISTS bot_instance_id TEXT NOT NULL DEFAULT '';
		CREATE INDEX IF NOT EXISTS idx_incident_integrations_bot_instance ON incident_integrations(bot_instance_id);

		-- Read-only Call Log API keys for alert watchers and external ingest.
		-- Secrets are stored as SHA-256 hashes; only the prefix is retained for display.
		CREATE TABLE IF NOT EXISTS call_log_api_keys (
			id            TEXT PRIMARY KEY,
			user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			label         TEXT NOT NULL DEFAULT '',
			key_prefix    TEXT NOT NULL,
			key_hash      TEXT NOT NULL UNIQUE,
			source_ids    JSONB NOT NULL DEFAULT '[]'::jsonb,
			radio_set_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
			created_at    BIGINT NOT NULL,
			last_used_at  BIGINT NOT NULL DEFAULT 0,
			revoked_at    BIGINT NOT NULL DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS idx_call_log_api_keys_user ON call_log_api_keys(user_id, created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_call_log_api_keys_hash ON call_log_api_keys(key_hash);
		CREATE INDEX IF NOT EXISTS idx_calls_id_datetime ON calls(id, datetime);

		-- Compact metadata catalog so radio-set / talkgroup / group listings do not
		-- DISTINCT-scan the calls table (which stores audio BYTEA and can be huge).
		CREATE TABLE IF NOT EXISTS call_talkgroup_index (
			talkgroup        INTEGER NOT NULL,
			talkgroup_group  TEXT    NOT NULL DEFAULT '',
			system_label     TEXT    NOT NULL DEFAULT '',
			source_id        TEXT    NOT NULL DEFAULT '',
			user_id          TEXT    NOT NULL DEFAULT '',
			talkgroup_label  TEXT    NOT NULL DEFAULT '',
			last_datetime    BIGINT  NOT NULL DEFAULT 0,
			last_call_id     BIGINT  NOT NULL DEFAULT 0,
			PRIMARY KEY (talkgroup, talkgroup_group, system_label, source_id, user_id)
		);
		CREATE INDEX IF NOT EXISTS idx_call_talkgroup_index_talkgroup
			ON call_talkgroup_index (talkgroup, last_datetime DESC, last_call_id DESC);
		CREATE INDEX IF NOT EXISTS idx_call_talkgroup_index_group
			ON call_talkgroup_index (talkgroup_group);
		CREATE INDEX IF NOT EXISTS idx_call_talkgroup_index_source
			ON call_talkgroup_index (source_id);
		CREATE TABLE IF NOT EXISTS schema_meta (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
	`)
	return err
}
