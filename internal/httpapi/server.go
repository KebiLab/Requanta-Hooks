package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KebiLab/Requanta-Hooks/internal/domain"
	"github.com/KebiLab/Requanta-Hooks/internal/events"
	"github.com/KebiLab/Requanta-Hooks/internal/identity"
	"github.com/KebiLab/Requanta-Hooks/internal/store"
)

const (
	maxJSONBody          = int64(16 << 10)
	maxResponsePreview   = int64(32 << 10)
	defaultEventListSize = 100
)

type Options struct {
	Store         *store.Store
	Broker        *events.Broker
	Logger        *slog.Logger
	BaseURL       string
	MaxBodyBytes  int64
	ReplayTimeout time.Duration
	Version       string
	Frontend      http.Handler
}

type Server struct {
	store         *store.Store
	broker        *events.Broker
	logger        *slog.Logger
	baseURL       string
	maxBodyBytes  int64
	replayTimeout time.Duration
	version       string
	client        *http.Client
}

func New(options Options) http.Handler {
	server := &Server{
		store:         options.Store,
		broker:        options.Broker,
		logger:        options.Logger,
		baseURL:       strings.TrimRight(options.BaseURL, "/"),
		maxBodyBytes:  options.MaxBodyBytes,
		replayTimeout: options.ReplayTimeout,
		version:       options.Version,
		client: &http.Client{
			Timeout: options.ReplayTimeout,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("stopped after 5 redirects")
				}
				return nil
			},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", server.health)
	mux.HandleFunc("GET /api/inboxes", server.listInboxes)
	mux.HandleFunc("POST /api/inboxes", server.createInbox)
	mux.HandleFunc("GET /api/inboxes/{inboxID}", server.getInbox)
	mux.HandleFunc("DELETE /api/inboxes/{inboxID}", server.deleteInbox)
	mux.HandleFunc("GET /api/inboxes/{inboxID}/events", server.listEvents)
	mux.HandleFunc("GET /api/inboxes/{inboxID}/events/{eventID}", server.getEvent)
	mux.HandleFunc("POST /api/inboxes/{inboxID}/events/{eventID}/replay", server.replayEvent)
	mux.HandleFunc("GET /api/inboxes/{inboxID}/stream", server.streamEvents)
	mux.HandleFunc("/hooks/{token}", server.capture)
	if options.Frontend != nil {
		mux.Handle("GET /{$}", options.Frontend)
		mux.Handle("GET /assets/", options.Frontend)
	} else {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("Requanta Hooks is running.\n"))
		})
	}

	return server.middleware(mux)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
}

func (s *Server) createInbox(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	inbox, err := s.store.CreateInbox(input.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_inbox", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.inboxResponse(r, inbox))
}

func (s *Server) listInboxes(w http.ResponseWriter, r *http.Request) {
	inboxes := s.store.ListInboxes()
	response := make([]inboxView, 0, len(inboxes))
	for _, inbox := range inboxes {
		response = append(response, s.inboxResponse(r, inbox))
	}
	writeJSON(w, http.StatusOK, map[string]any{"inboxes": response})
}

func (s *Server) getInbox(w http.ResponseWriter, r *http.Request) {
	inbox, err := s.store.GetInbox(r.PathValue("inboxID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.inboxResponse(r, inbox))
}

func (s *Server) deleteInbox(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteInbox(r.PathValue("inboxID")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	limit := defaultEventListSize
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 500 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = parsed
	}
	captured, err := s.store.ListEvents(r.PathValue("inboxID"), limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": captured})
}

func (s *Server) getEvent(w http.ResponseWriter, r *http.Request) {
	captured, err := s.store.GetEvent(r.PathValue("inboxID"), r.PathValue("eventID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, captured)
}

func (s *Server) capture(w http.ResponseWriter, r *http.Request) {
	inbox, err := s.store.GetInboxByToken(r.PathValue("token"))
	if err != nil {
		writeStoreError(w, err)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", fmt.Sprintf("request body exceeds %d bytes", s.maxBodyBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_body", "could not read request body")
		return
	}

	eventID, err := identity.New(10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_generation_failed", "could not create event id")
		return
	}
	bodyValue, bodyEncoding := encodeBody(body)
	captured := domain.Event{
		ID:           eventID,
		InboxID:      inbox.ID,
		Method:       r.Method,
		Path:         r.URL.Path,
		Query:        r.URL.RawQuery,
		Headers:      r.Header.Clone(),
		Body:         bodyValue,
		BodyEncoding: bodyEncoding,
		Size:         int64(len(body)),
		SourceIP:     sourceIP(r.RemoteAddr),
		ReceivedAt:   time.Now().UTC(),
	}
	if err := s.store.SaveEvent(captured); err != nil {
		s.logger.Error("failed to persist captured event", "error", err, "inbox_id", inbox.ID)
		writeError(w, http.StatusInternalServerError, "persistence_failed", "could not persist captured request")
		return
	}
	s.broker.Publish(captured)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "captured", "event_id": captured.ID})
}

func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	inboxID := r.PathValue("inboxID")
	if _, err := s.store.GetInbox(inboxID); err != nil {
		writeStoreError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unsupported", "streaming is not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	_, _ = fmt.Fprintf(w, "event: ready\ndata: {\"inbox_id\":%q}\n\n", inboxID)
	flusher.Flush()

	subscriber, unsubscribe := s.broker.Subscribe(inboxID)
	defer unsubscribe()
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case captured := <-subscriber:
			data, err := json.Marshal(captured)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: webhook\ndata: %s\n\n", data)
			flusher.Flush()
		case <-keepAlive.C:
			_, _ = io.WriteString(w, ": keep-alive\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) replayEvent(w http.ResponseWriter, r *http.Request) {
	var input struct {
		TargetURL string `json:"target_url"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	target, err := validateTargetURL(input.TargetURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_target", err.Error())
		return
	}
	captured, err := s.store.GetEvent(r.PathValue("inboxID"), r.PathValue("eventID"))
	if err != nil {
		writeStoreError(w, err)
		return
	}

	attempt := s.replay(r.Context(), captured, target)
	updated, persistErr := s.store.RecordReplay(captured.InboxID, captured.ID, attempt)
	if persistErr != nil {
		s.logger.Error("failed to record replay", "error", persistErr, "event_id", captured.ID)
		writeError(w, http.StatusInternalServerError, "persistence_failed", "replay completed but its result could not be saved")
		return
	}
	if attempt.Error != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"attempt": attempt, "event": updated})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempt": attempt, "event": updated})
}

func (s *Server) replay(parent context.Context, captured domain.Event, target *url.URL) domain.ReplayAttempt {
	id, _ := identity.New(8)
	attempt := domain.ReplayAttempt{ID: id, TargetURL: target.String(), CreatedAt: time.Now().UTC()}
	body, err := decodeBody(captured.Body, captured.BodyEncoding)
	if err != nil {
		attempt.Error = "stored payload could not be decoded"
		return attempt
	}
	ctx, cancel := context.WithTimeout(parent, s.replayTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, captured.Method, target.String(), bytes.NewReader(body))
	if err != nil {
		attempt.Error = err.Error()
		return attempt
	}
	copyReplayHeaders(request.Header, captured.Headers)
	request.Header.Set("X-Requanta-Replay", "true")

	started := time.Now()
	response, err := s.client.Do(request)
	attempt.DurationMS = time.Since(started).Milliseconds()
	if err != nil {
		attempt.Error = err.Error()
		return attempt
	}
	defer response.Body.Close()
	attempt.StatusCode = response.StatusCode
	preview, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponsePreview))
	if readErr != nil {
		attempt.Error = "could not read target response"
		return attempt
	}
	attempt.ResponsePreview = string(preview)
	return attempt
}

type inboxView struct {
	domain.Inbox
	EndpointURL string `json:"endpoint_url"`
}

func (s *Server) inboxResponse(r *http.Request, inbox domain.Inbox) inboxView {
	return inboxView{Inbox: inbox, EndpointURL: s.publicBaseURL(r) + "/hooks/" + inbox.Token}
}

func (s *Server) publicBaseURL(r *http.Request) string {
	if s.baseURL != "" {
		return s.baseURL
	}
	scheme := "http"
	if forwarded := firstHeaderValue(r.Header.Get("X-Forwarded-Proto")); forwarded == "http" || forwarded == "https" {
		scheme = forwarded
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if forwarded := firstHeaderValue(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
		host = forwarded
	}
	return scheme + "://" + host
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		requestID, _ := identity.New(6)
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		recorder := &responseRecorder{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("panic recovered", "panic", recovered, "request_id", requestID)
				if !recorder.wroteHeader {
					writeError(recorder, http.StatusInternalServerError, "internal_error", "unexpected server error")
				}
			}
			s.logger.Info("request completed",
				"request_id", requestID,
				"method", r.Method,
				"path", r.URL.Path,
				"status", recorder.status,
				"bytes", recorder.bytes,
				"duration_ms", time.Since(started).Milliseconds(),
			)
		}()

		next.ServeHTTP(recorder, r)
	})
}

type responseRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (r *responseRecorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.status = status
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(data []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	written, err := r.ResponseWriter.Write(data)
	r.bytes += written
	return written, err
}

func (r *responseRecorder) Flush() {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func encodeBody(body []byte) (string, string) {
	if utf8.Valid(body) {
		return string(body), "utf-8"
	}
	return base64.StdEncoding.EncodeToString(body), "base64"
}

func decodeBody(body, encoding string) ([]byte, error) {
	if encoding == "base64" {
		return base64.StdEncoding.DecodeString(body)
	}
	return []byte(body), nil
}

func validateTargetURL(value string) (*url.URL, error) {
	target, err := url.ParseRequestURI(strings.TrimSpace(value))
	if err != nil || target.Host == "" {
		return nil, errors.New("target_url must be an absolute HTTP or HTTPS URL")
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, errors.New("target_url must use http or https")
	}
	if target.User != nil {
		return nil, errors.New("target_url must not contain credentials")
	}
	return target, nil
}

func copyReplayHeaders(destination http.Header, source map[string][]string) {
	for key, values := range source {
		if isHopByHopHeader(key) || strings.EqualFold(key, "Host") || strings.EqualFold(key, "Content-Length") {
			continue
		}
		for _, value := range values {
			destination.Add(key, value)
		}
	}
}

func isHopByHopHeader(key string) bool {
	switch http.CanonicalHeaderKey(key) {
	case "Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade":
		return true
	default:
		return false
	}
}

func sourceIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return remoteAddr
}

func firstHeaderValue(value string) string {
	first, _, _ := strings.Cut(value, ",")
	return strings.TrimSpace(first)
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "resource was not found")
		return
	}
	writeError(w, http.StatusInternalServerError, "storage_error", "storage operation failed")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
