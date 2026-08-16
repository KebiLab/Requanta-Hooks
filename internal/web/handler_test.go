package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesDashboardAndAssets(t *testing.T) {
	handler := Handler()

	for _, path := range []string{"/", "/assets/app.css", "/assets/app.js", "/assets/mark.svg"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", path, response.Code)
		}
		if response.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: unexpected cache header %q", path, response.Header().Get("Cache-Control"))
		}
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(response.Body.String(), "Requanta Hooks") {
		t.Fatal("dashboard markup was not served")
	}
}
