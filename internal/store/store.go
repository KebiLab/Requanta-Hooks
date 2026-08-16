package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KebiLab/Requanta-Hooks/internal/domain"
	"github.com/KebiLab/Requanta-Hooks/internal/identity"
)

var ErrNotFound = errors.New("not found")

const stateVersion = 1

type persistedState struct {
	Version int                       `json:"version"`
	Inboxes map[string]domain.Inbox   `json:"inboxes"`
	Events  map[string][]domain.Event `json:"events"`
}

// Store persists application state to one JSON file. Mutations are serialized,
// and writes use a temporary file plus rename so readers never see partial JSON.
type Store struct {
	mu        sync.RWMutex
	path      string
	maxEvents int
	state     persistedState
}

// Open loads an existing store or creates an empty one in memory.
func Open(path string, maxEvents int) (*Store, error) {
	if maxEvents <= 0 {
		return nil, errors.New("max events must be positive")
	}

	result := &Store{
		path:      path,
		maxEvents: maxEvents,
		state: persistedState{
			Version: stateVersion,
			Inboxes: make(map[string]domain.Inbox),
			Events:  make(map[string][]domain.Event),
		},
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read store: %w", err)
	}
	if len(data) == 0 {
		return result, nil
	}
	if err := json.Unmarshal(data, &result.state); err != nil {
		return nil, fmt.Errorf("decode store: %w", err)
	}
	if result.state.Version != stateVersion {
		return nil, fmt.Errorf("unsupported store version %d", result.state.Version)
	}
	if result.state.Inboxes == nil {
		result.state.Inboxes = make(map[string]domain.Inbox)
	}
	if result.state.Events == nil {
		result.state.Events = make(map[string][]domain.Event)
	}
	return result, nil
}

// CreateInbox creates a named webhook endpoint.
func (s *Store) CreateInbox(name string) (domain.Inbox, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Untitled inbox"
	}
	if len(name) > 80 {
		return domain.Inbox{}, errors.New("inbox name must be 80 characters or fewer")
	}

	id, err := identity.New(8)
	if err != nil {
		return domain.Inbox{}, fmt.Errorf("generate inbox id: %w", err)
	}
	token, err := identity.New(16)
	if err != nil {
		return domain.Inbox{}, fmt.Errorf("generate inbox token: %w", err)
	}
	inbox := domain.Inbox{ID: id, Token: token, Name: name, CreatedAt: time.Now().UTC()}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Inboxes[inbox.ID] = inbox
	if err := s.persistLocked(); err != nil {
		delete(s.state.Inboxes, inbox.ID)
		return domain.Inbox{}, err
	}
	return inbox, nil
}

// ListInboxes returns newest inboxes first.
func (s *Store) ListInboxes() []domain.Inbox {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]domain.Inbox, 0, len(s.state.Inboxes))
	for _, inbox := range s.state.Inboxes {
		inbox.EventCount = len(s.state.Events[inbox.ID])
		result = append(result, inbox)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result
}

// GetInbox finds an inbox by its internal ID.
func (s *Store) GetInbox(id string) (domain.Inbox, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	inbox, ok := s.state.Inboxes[id]
	if !ok {
		return domain.Inbox{}, ErrNotFound
	}
	inbox.EventCount = len(s.state.Events[id])
	return inbox, nil
}

// GetInboxByToken finds an inbox by its public receiving token.
func (s *Store) GetInboxByToken(token string) (domain.Inbox, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, inbox := range s.state.Inboxes {
		if inbox.Token == token {
			inbox.EventCount = len(s.state.Events[inbox.ID])
			return inbox, nil
		}
	}
	return domain.Inbox{}, ErrNotFound
}

// DeleteInbox removes an inbox and its captured events.
func (s *Store) DeleteInbox(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	inbox, ok := s.state.Inboxes[id]
	if !ok {
		return ErrNotFound
	}
	events := s.state.Events[id]
	delete(s.state.Inboxes, id)
	delete(s.state.Events, id)
	if err := s.persistLocked(); err != nil {
		s.state.Inboxes[id] = inbox
		s.state.Events[id] = events
		return err
	}
	return nil
}

// SaveEvent appends an event and enforces the per-inbox retention limit.
func (s *Store) SaveEvent(event domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.state.Inboxes[event.InboxID]; !ok {
		return ErrNotFound
	}
	previous := s.state.Events[event.InboxID]
	updated := append(append([]domain.Event(nil), previous...), cloneEvent(event))
	if overflow := len(updated) - s.maxEvents; overflow > 0 {
		updated = append([]domain.Event(nil), updated[overflow:]...)
	}
	s.state.Events[event.InboxID] = updated
	if err := s.persistLocked(); err != nil {
		s.state.Events[event.InboxID] = previous
		return err
	}
	return nil
}

// ListEvents returns newest events first. A non-positive limit returns all retained events.
func (s *Store) ListEvents(inboxID string, limit int) ([]domain.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.Inboxes[inboxID]; !ok {
		return nil, ErrNotFound
	}
	events := s.state.Events[inboxID]
	if limit <= 0 || limit > len(events) {
		limit = len(events)
	}
	result := make([]domain.Event, 0, limit)
	for i := len(events) - 1; i >= len(events)-limit; i-- {
		result = append(result, cloneEvent(events[i]))
	}
	return result, nil
}

// GetEvent returns one captured event scoped to its inbox.
func (s *Store) GetEvent(inboxID, eventID string) (domain.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.Inboxes[inboxID]; !ok {
		return domain.Event{}, ErrNotFound
	}
	for _, event := range s.state.Events[inboxID] {
		if event.ID == eventID {
			return cloneEvent(event), nil
		}
	}
	return domain.Event{}, ErrNotFound
}

// RecordReplay appends a replay result to an event.
func (s *Store) RecordReplay(inboxID, eventID string, replay domain.ReplayAttempt) (domain.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events, ok := s.state.Events[inboxID]
	if !ok {
		return domain.Event{}, ErrNotFound
	}
	for index := range events {
		if events[index].ID != eventID {
			continue
		}
		previous := cloneEvent(events[index])
		events[index].Replays = append(events[index].Replays, replay)
		s.state.Events[inboxID] = events
		if err := s.persistLocked(); err != nil {
			events[index] = previous
			s.state.Events[inboxID] = events
			return domain.Event{}, err
		}
		return cloneEvent(events[index]), nil
	}
	return domain.Event{}, ErrNotFound
}

func (s *Store) persistLocked() error {
	directory := filepath.Dir(s.path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode store: %w", err)
	}

	temporary, err := os.CreateTemp(directory, ".requanta-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary store: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)

	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write temporary store: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("sync temporary store: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary store: %w", err)
	}
	if err := os.Rename(temporaryPath, s.path); err != nil {
		return fmt.Errorf("replace store: %w", err)
	}
	return nil
}

func cloneEvent(event domain.Event) domain.Event {
	event.Headers = cloneHeaders(event.Headers)
	event.Replays = append([]domain.ReplayAttempt(nil), event.Replays...)
	return event
}

func cloneHeaders(headers map[string][]string) map[string][]string {
	result := make(map[string][]string, len(headers))
	for key, values := range headers {
		result[key] = append([]string(nil), values...)
	}
	return result
}
