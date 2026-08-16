package events

import (
	"sync"

	"github.com/KebiLab/Requanta-Hooks/internal/domain"
)

// Broker fans captured events out to live dashboard subscribers.
type Broker struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan domain.Event]struct{}
}

func NewBroker() *Broker {
	return &Broker{subscribers: make(map[string]map[chan domain.Event]struct{})}
}

// Subscribe registers a bounded subscriber and returns an idempotent cleanup function.
func (b *Broker) Subscribe(inboxID string) (<-chan domain.Event, func()) {
	channel := make(chan domain.Event, 8)
	b.mu.Lock()
	if b.subscribers[inboxID] == nil {
		b.subscribers[inboxID] = make(map[chan domain.Event]struct{})
	}
	b.subscribers[inboxID][channel] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	return channel, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subscribers[inboxID], channel)
			if len(b.subscribers[inboxID]) == 0 {
				delete(b.subscribers, inboxID)
			}
			close(channel)
			b.mu.Unlock()
		})
	}
}

// Publish delivers an event without allowing a slow browser to block ingestion.
func (b *Broker) Publish(event domain.Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for subscriber := range b.subscribers[event.InboxID] {
		select {
		case subscriber <- event:
		default:
		}
	}
}
