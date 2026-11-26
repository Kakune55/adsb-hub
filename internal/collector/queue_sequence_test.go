package collector

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"adsb-hub/internal/event"
)

func TestQueueSequencePersistsAfterDrainAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	var firstEpoch string
	open := func() {
		t.Helper()
		db, err := openQueue(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var before int
		if err := db.QueryRow(`SELECT last FROM event_sequence`).Scan(&before); err != nil {
			t.Fatal(err)
		}
		if before == 0 {
			if _, err := db.Exec(`INSERT INTO queue(payload) VALUES ('{"event_id":"legacy"}')`); err != nil {
				t.Fatal(err)
			}
		}
		want := 2
		if before == 0 {
			want = 1
		}
		if n, err := enqueue(ctx, db, []event.Event{{}, {}}, 2); err != nil || n != want {
			t.Fatalf("enqueue = %d, %v (previous %d)", n, err, before)
		}
		rows, last, err := oldest(ctx, db)
		if err != nil || len(rows) != 2 {
			t.Fatalf("oldest = %d, %v", len(rows), err)
		}
		var first, second event.Event
		if json.Unmarshal(rows[0], &first) != nil || json.Unmarshal(rows[1], &second) != nil {
			t.Fatal("invalid payload")
		}
		if before == 0 {
			if first.ID != "legacy" || !strings.HasSuffix(second.ID, ":000000000000000001") {
				t.Fatalf("unexpected IDs %q %q", first.ID, second.ID)
			}
			firstEpoch = strings.TrimSuffix(second.ID, ":000000000000000001")
		} else if before != 1 || first.ID != firstEpoch+":000000000000000002" || second.ID != firstEpoch+":000000000000000003" {
			t.Fatalf("unexpected IDs after restart %q %q", first.ID, second.ID)
		}
		if _, err := db.Exec(`DELETE FROM queue WHERE id <= ?`, last); err != nil {
			t.Fatal(err)
		}
	}
	open()
	open()
}
