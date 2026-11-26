package collector

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"adsb-hub/internal/event"
	_ "modernc.org/sqlite"
)

func openQueue(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var epoch [8]byte
	if _, err := rand.Read(epoch[:]); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA journal_mode = WAL;
		PRAGMA synchronous = FULL;
		CREATE TABLE IF NOT EXISTS queue (id INTEGER PRIMARY KEY, payload TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS event_sequence (id INTEGER PRIMARY KEY CHECK (id = 1), epoch TEXT NOT NULL, last INTEGER NOT NULL);
		INSERT OR IGNORE INTO event_sequence VALUES (1, ?, 0);`, fmt.Sprintf("%x", epoch)); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func enqueue(ctx context.Context, db *sql.DB, batch []event.Event, limit int) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM queue`).Scan(&count); err != nil {
		return 0, err
	}
	added := min(len(batch), max(0, limit-count))
	if added == 0 {
		return 0, nil
	}
	var epoch string
	var previous int64
	if err := tx.QueryRowContext(ctx, `SELECT epoch, last FROM event_sequence WHERE id = 1`).Scan(&epoch, &previous); err != nil {
		return 0, err
	}
	if previous < 0 || previous > 999999999999999999-int64(added) {
		return 0, fmt.Errorf("event sequence exhausted or invalid")
	}
	for _, record := range batch[:added] {
		previous++
		if record.ID == "" {
			record.ID = fmt.Sprintf("s:%s:%018d", epoch, previous)
		}
		payload, err := json.Marshal(record)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO queue(payload) VALUES (?)`, string(payload)); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event_sequence SET last = ? WHERE id = 1`, previous); err != nil {
		return 0, err
	}
	return added, tx.Commit()
}

func oldest(ctx context.Context, db *sql.DB) ([]json.RawMessage, int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, payload FROM queue ORDER BY id LIMIT ?`, event.UploadBatchSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var batch []json.RawMessage
	var lastID int64
	for rows.Next() {
		var payload string
		if err := rows.Scan(&lastID, &payload); err != nil {
			return nil, 0, err
		}
		batch = append(batch, json.RawMessage(payload))
	}
	return batch, lastID, rows.Err()
}
