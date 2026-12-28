package database

import (
	"database/sql"
	"fmt"
	"strings"
)

const talkgroupIndexBackfillKey = "call_talkgroup_index_backfilled"

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

type talkgroupIndexKey struct {
	Talkgroup      int
	TalkgroupGroup string
	SystemLabel    string
	SourceID       string
	UserID         string
}

func coalesceID(value string) string {
	return strings.TrimSpace(value)
}

func upsertTalkgroupIndex(exec sqlExecer, call *Call) error {
	if call == nil {
		return nil
	}
	_, err := exec.Exec(`
		INSERT INTO call_talkgroup_index (
			talkgroup, talkgroup_group, system_label, source_id, user_id,
			talkgroup_label, last_datetime, last_call_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (talkgroup, talkgroup_group, system_label, source_id, user_id) DO UPDATE SET
			talkgroup_label = CASE
				WHEN EXCLUDED.last_datetime > call_talkgroup_index.last_datetime
					OR (EXCLUDED.last_datetime = call_talkgroup_index.last_datetime
						AND EXCLUDED.last_call_id >= call_talkgroup_index.last_call_id)
				THEN EXCLUDED.talkgroup_label
				ELSE call_talkgroup_index.talkgroup_label
			END,
			last_datetime = GREATEST(call_talkgroup_index.last_datetime, EXCLUDED.last_datetime),
			last_call_id = CASE
				WHEN EXCLUDED.last_datetime > call_talkgroup_index.last_datetime
					OR (EXCLUDED.last_datetime = call_talkgroup_index.last_datetime
						AND EXCLUDED.last_call_id >= call_talkgroup_index.last_call_id)
				THEN EXCLUDED.last_call_id
				ELSE call_talkgroup_index.last_call_id
			END
	`, call.Talkgroup, call.TalkgroupGroup, call.SystemLabel, coalesceID(call.SourceID), coalesceID(call.UserID),
		call.TalkgroupLabel, call.DateTime, call.ID)
	return err
}

func (d *DB) talkgroupIndexBackfilled() (bool, error) {
	var value string
	err := d.db.QueryRow(`SELECT value FROM schema_meta WHERE key = $1`, talkgroupIndexBackfillKey).Scan(&value)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return value == "1", nil
}

func (d *DB) markTalkgroupIndexBackfilled() error {
	_, err := d.db.Exec(`
		INSERT INTO schema_meta (key, value) VALUES ($1, '1')
		ON CONFLICT (key) DO UPDATE SET value = excluded.value
	`, talkgroupIndexBackfillKey)
	return err
}

func (d *DB) backfillTalkgroupIndexIfNeeded() error {
	done, err := d.talkgroupIndexBackfilled()
	if err != nil {
		return err
	}
	if done {
		return nil
	}
	if err := d.refreshTalkgroupIndexFromCalls(); err != nil {
		return err
	}
	return d.markTalkgroupIndexBackfilled()
}

// refreshTalkgroupIndexFromCalls rebuilds the metadata catalog from call rows
// without reading audio BYTEA. Used for the one-time backfill and rare bulk deletes.
func (d *DB) refreshTalkgroupIndexFromCalls() error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`TRUNCATE call_talkgroup_index`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO call_talkgroup_index (
			talkgroup, talkgroup_group, system_label, source_id, user_id,
			talkgroup_label, last_datetime, last_call_id
		)
		SELECT DISTINCT ON (
			c.talkgroup,
			c.talkgroup_group,
			c.system_label,
			COALESCE(c.source_id, ''),
			COALESCE(c.user_id, '')
		)
			c.talkgroup,
			c.talkgroup_group,
			c.system_label,
			COALESCE(c.source_id, ''),
			COALESCE(c.user_id, ''),
			c.talkgroup_label,
			c.datetime,
			c.id
		FROM calls c
		ORDER BY
			c.talkgroup,
			c.talkgroup_group,
			c.system_label,
			COALESCE(c.source_id, ''),
			COALESCE(c.user_id, ''),
			c.datetime DESC,
			c.id DESC
	`); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) talkgroupIndexKeysForCallIDs(ids []int64) ([]talkgroupIndexKey, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	rows, err := d.db.Query(`
		SELECT DISTINCT talkgroup, talkgroup_group, system_label, COALESCE(source_id, ''), COALESCE(user_id, '')
		FROM calls
		WHERE id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := make([]talkgroupIndexKey, 0)
	for rows.Next() {
		var key talkgroupIndexKey
		if err := rows.Scan(&key.Talkgroup, &key.TalkgroupGroup, &key.SystemLabel, &key.SourceID, &key.UserID); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (d *DB) refreshTalkgroupIndexKeys(keys []talkgroupIndexKey) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, key := range keys {
		var (
			label    string
			datetime int64
			callID   int64
		)
		err := tx.QueryRow(`
			SELECT talkgroup_label, datetime, id
			FROM calls
			WHERE talkgroup = $1
			  AND talkgroup_group = $2
			  AND system_label = $3
			  AND COALESCE(source_id, '') = $4
			  AND COALESCE(user_id, '') = $5
			ORDER BY datetime DESC, id DESC
			LIMIT 1
		`, key.Talkgroup, key.TalkgroupGroup, key.SystemLabel, key.SourceID, key.UserID).Scan(&label, &datetime, &callID)
		if err == sql.ErrNoRows {
			if _, delErr := tx.Exec(`
				DELETE FROM call_talkgroup_index
				WHERE talkgroup = $1 AND talkgroup_group = $2 AND system_label = $3
				  AND source_id = $4 AND user_id = $5
			`, key.Talkgroup, key.TalkgroupGroup, key.SystemLabel, key.SourceID, key.UserID); delErr != nil {
				return delErr
			}
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO call_talkgroup_index (
				talkgroup, talkgroup_group, system_label, source_id, user_id,
				talkgroup_label, last_datetime, last_call_id
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (talkgroup, talkgroup_group, system_label, source_id, user_id) DO UPDATE SET
				talkgroup_label = excluded.talkgroup_label,
				last_datetime = excluded.last_datetime,
				last_call_id = excluded.last_call_id
		`, key.Talkgroup, key.TalkgroupGroup, key.SystemLabel, key.SourceID, key.UserID, label, datetime, callID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func talkgroupIndexVisibilitySQL(includeAll bool, userID string, args *[]any) string {
	if includeAll {
		return ""
	}
	*args = append(*args, userID)
	n := len(*args)
	return fmt.Sprintf(`
		AND (
			NULLIF(i.user_id, '') = $%d
			OR s.user_id = $%d
			OR s.is_shared = TRUE
			OR EXISTS (
				SELECT 1 FROM ingestion_source_user_shares sh
				WHERE sh.source_id = NULLIF(i.source_id, '') AND sh.user_id = $%d
			)
		)`, n, n, n)
}

func scanTalkgroupIndexKeys(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
