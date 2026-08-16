package events

import (
	"testing"
	"time"

	"github.com/KebiLab/Requanta-Hooks/internal/domain"
)

func TestBrokerPublishesToMatchingInbox(t *testing.T) {
	broker := NewBroker()
	subscriber, unsubscribe := broker.Subscribe("inbox-a")
	defer unsubscribe()

	broker.Publish(domain.Event{ID: "ignored", InboxID: "inbox-b"})
	broker.Publish(domain.Event{ID: "received", InboxID: "inbox-a"})

	select {
	case event := <-subscriber:
		if event.ID != "received" {
			t.Fatalf("unexpected event %q", event.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
}
