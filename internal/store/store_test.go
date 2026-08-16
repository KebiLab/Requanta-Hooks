package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/KebiLab/Requanta-Hooks/internal/domain"
)

func TestStorePersistsAndRetainsNewestEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	storage, err := Open(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := storage.CreateInbox("Payments")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second", "third"} {
		if err := storage.SaveEvent(domain.Event{ID: id, InboxID: inbox.ID, Method: "POST", ReceivedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}

	reopened, err := Open(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	events, err := reopened.ListEvents(inbox.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].ID != "third" || events[1].ID != "second" {
		t.Fatalf("unexpected retained events: %#v", events)
	}
	loaded, err := reopened.GetInboxByToken(inbox.Token)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.EventCount != 2 {
		t.Fatalf("expected event count 2, got %d", loaded.EventCount)
	}
}

func TestStoreRecordsReplayAndDeletesInbox(t *testing.T) {
	storage, err := Open(filepath.Join(t.TempDir(), "state.json"), 10)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := storage.CreateInbox("Deploys")
	if err != nil {
		t.Fatal(err)
	}
	event := domain.Event{ID: "evt", InboxID: inbox.ID, Method: "POST"}
	if err := storage.SaveEvent(event); err != nil {
		t.Fatal(err)
	}
	updated, err := storage.RecordReplay(inbox.ID, event.ID, domain.ReplayAttempt{ID: "replay", StatusCode: 204})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Replays) != 1 || updated.Replays[0].StatusCode != 204 {
		t.Fatalf("replay was not recorded: %#v", updated.Replays)
	}
	if err := storage.DeleteInbox(inbox.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.GetInbox(inbox.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}
