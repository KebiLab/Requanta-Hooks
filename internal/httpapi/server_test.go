package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KebiLab/Requanta-Hooks/internal/domain"
	"github.com/KebiLab/Requanta-Hooks/internal/events"
	"github.com/KebiLab/Requanta-Hooks/internal/store"
)

func TestInboxLifecycleAndCapture(t *testing.T) {
	handler, storage := testHandler(t, 1<<20)

	create := httptest.NewRequest(http.MethodPost, "http://requanta.test/api/inboxes", strings.NewReader(`{"name":"Payments"}`))
	create.Header.Set("Content-Type", "application/json")
	createdResponse := httptest.NewRecorder()
	handler.ServeHTTP(createdResponse, create)
	if createdResponse.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", createdResponse.Code, createdResponse.Body.String())
	}
	var created inboxView
	if err := json.NewDecoder(createdResponse.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.Name != "Payments" || !strings.HasPrefix(created.EndpointURL, "http://requanta.test/hooks/") {
		t.Fatalf("unexpected inbox: %#v", created)
	}

	capture := httptest.NewRequest(http.MethodPost, created.EndpointURL+"?source=test", strings.NewReader(`{"event":"paid"}`))
	capture.RemoteAddr = "192.0.2.10:1234"
	capture.Header.Set("Content-Type", "application/json")
	capture.Header.Set("X-Signature", "test-signature")
	capturedResponse := httptest.NewRecorder()
	handler.ServeHTTP(capturedResponse, capture)
	if capturedResponse.Code != http.StatusAccepted {
		t.Fatalf("capture status = %d, body = %s", capturedResponse.Code, capturedResponse.Body.String())
	}

	captured, err := storage.ListEvents(created.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 1 {
		t.Fatalf("expected one event, got %d", len(captured))
	}
	if captured[0].Body != `{"event":"paid"}` || captured[0].Query != "source=test" || captured[0].SourceIP != "192.0.2.10" {
		t.Fatalf("unexpected captured event: %#v", captured[0])
	}
	if http.Header(captured[0].Headers).Get("X-Signature") != "test-signature" {
		t.Fatalf("expected signature header, got %#v", captured[0].Headers)
	}
}

func TestReplayForwardsCapturedRequest(t *testing.T) {
	handler, storage := testHandler(t, 1<<20)
	inbox, err := storage.CreateInbox("Deploys")
	if err != nil {
		t.Fatal(err)
	}
	captured := domain.Event{
		ID:           "event-1",
		InboxID:      inbox.ID,
		Method:       http.MethodPut,
		Headers:      http.Header{"Content-Type": []string{"application/json"}, "Connection": []string{"keep-alive"}},
		Body:         `{"release":"v1"}`,
		BodyEncoding: "utf-8",
		ReceivedAt:   time.Now().UTC(),
	}
	if err := storage.SaveEvent(captured); err != nil {
		t.Fatal(err)
	}

	var receivedMethod, receivedBody, replayHeader string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedMethod = r.Method
		replayHeader = r.Header.Get("X-Requanta-Replay")
		body, _ := io.ReadAll(r.Body)
		receivedBody = string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	request := httptest.NewRequest(http.MethodPost,
		"http://requanta.test/api/inboxes/"+inbox.ID+"/events/"+captured.ID+"/replay",
		strings.NewReader(`{"target_url":"`+target.URL+`"}`),
	)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("replay status = %d, body = %s", response.Code, response.Body.String())
	}
	if receivedMethod != http.MethodPut || receivedBody != captured.Body || replayHeader != "true" {
		t.Fatalf("unexpected replay: method=%q body=%q header=%q", receivedMethod, receivedBody, replayHeader)
	}
	updated, err := storage.GetEvent(inbox.ID, captured.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Replays) != 1 || updated.Replays[0].StatusCode != http.StatusNoContent {
		t.Fatalf("replay result was not persisted: %#v", updated.Replays)
	}
}

func TestCaptureRejectsOversizedPayload(t *testing.T) {
	handler, storage := testHandler(t, 4)
	inbox, err := storage.CreateInbox("Small")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://requanta.test/hooks/"+inbox.Token, strings.NewReader("12345"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func testHandler(t *testing.T, maxBody int64) (http.Handler, *store.Store) {
	t.Helper()
	storage, err := store.Open(filepath.Join(t.TempDir(), "state.json"), 100)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(Options{
		Store:         storage,
		Broker:        events.NewBroker(),
		Logger:        logger,
		MaxBodyBytes:  maxBody,
		ReplayTimeout: time.Second,
		Version:       "test",
	}), storage
}
