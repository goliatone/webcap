package llms

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProviderHTTPRedirectsStayOnOrigin(t *testing.T) {
	const key = "synthetic-anthropic-key"
	var offOriginRequests atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		offOriginRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer other.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/external":
			http.Redirect(w, req, other.URL, http.StatusTemporaryRedirect)
		case "/internal":
			http.Redirect(w, req, "/result", http.StatusTemporaryRedirect)
		case "/result":
			if req.Method != http.MethodPost || req.Header.Get("X-Api-Key") != key {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, "result")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer origin.Close()
	var callbacks atomic.Int32
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		callbacks.Add(1)
		return nil
	}}
	headers := map[string]string{"X-Api-Key": key}
	payload, _, err := postJSON(t.Context(), client, ProviderAnthropic, origin.URL+"/internal", "", headers, []byte("{}"))
	if err != nil || string(payload) != "result" || callbacks.Load() != 1 {
		t.Fatalf("same-origin redirect lost the request or client policy: %q, %v", payload, err)
	}
	_, _, err = postJSON(t.Context(), client, ProviderAnthropic, origin.URL+"/external?token="+key, "", headers, []byte("{}"))
	if !errors.Is(err, errProviderRedirectOrigin) || strings.Contains(err.Error(), key) ||
		offOriginRequests.Load() != 0 || callbacks.Load() != 1 {
		t.Fatal("expected the cross-origin redirect to stop before sending a request")
	}
}

func TestProviderHTTPErrorRetainsTruncationAfterTrim(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, strings.Repeat(" ", providerHTTPBodyLimit+16)+"diagnostic")
	}))
	defer server.Close()

	_, _, err := postJSON(t.Context(), server.Client(), ProviderOpenAI, server.URL, "fixture-key", nil, []byte("{}"))
	httpErr, ok := errors.AsType[*ProviderHTTPError](err)
	if !ok || !httpErr.BodyTruncated || httpErr.Metadata()["body_truncated"] != "true" || httpErr.BodyExcerpt != "" {
		t.Fatalf("expected an empty excerpt marked truncated, got %v", err)
	}
}
