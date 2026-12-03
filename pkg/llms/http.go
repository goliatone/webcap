package llms

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

var errProviderRedirectOrigin = errors.New("provider redirect changed origin")

// HTTPTransportError reports the operation without disclosing request details.
type HTTPTransportError struct {
	message string
	cause   error
}

func (e *HTTPTransportError) Error() string { return e.message }
func (e *HTTPTransportError) Unwrap() error { return e.cause }

func postJSON(ctx context.Context, client *http.Client, provider, endpoint, apiKey string, headers map[string]string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, &HTTPTransportError{"could not build provider HTTP request", err}
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := providerHTTPClient(HTTPClient(client)).Do(req)
	if err != nil {
		message := "provider HTTP request failed"
		if errors.Is(err, errProviderRedirectOrigin) {
			message = "provider HTTP redirect changed origin"
		}
		return nil, 0, &HTTPTransportError{message, err}
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		payload, readErr := io.ReadAll(io.LimitReader(resp.Body, providerHTTPBodyLimit+1))
		if readErr != nil {
			return nil, resp.StatusCode, &HTTPTransportError{"could not read provider HTTP response", readErr}
		}
		credentials := append(endpointCredentials(req.URL), apiKey, req.Header.Get("X-API-Key"))
		return nil, resp.StatusCode, newProviderHTTPError(provider, resp, payload, credentials...)
	}
	payload, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, resp.StatusCode, &HTTPTransportError{"could not read provider HTTP response", readErr}
	}
	return payload, resp.StatusCode, nil
}

func endpointCredentials(endpoint *url.URL) []string {
	if endpoint == nil {
		return nil
	}
	var credentials []string
	if user := endpoint.User; user != nil {
		password, _ := user.Password()
		credentials = append(credentials, user.Username(), password)
	}
	// Proxies can authenticate with arbitrary query parameter names. Inspect
	// pairs individually so a nonstandard separator cannot hide other values.
	for pair := range strings.SplitSeq(endpoint.RawQuery, "&") {
		_, raw, hasValue := strings.Cut(pair, "=")
		if !hasValue || raw == "" {
			continue
		}
		credentials = append(credentials, raw)
		if decoded, err := url.QueryUnescape(raw); err == nil && decoded != raw {
			credentials = append(credentials, decoded)
		}
	}
	return credentials
}

func providerHTTPClient(client *http.Client) *http.Client {
	guarded := *client
	guarded.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		origin := via[0].URL
		if !sameProviderOrigin(origin, req.URL) {
			return errProviderRedirectOrigin
		}
		if client.CheckRedirect != nil {
			if err := client.CheckRedirect(req, via); err != nil {
				return err
			}
			if !sameProviderOrigin(origin, req.URL) {
				return errProviderRedirectOrigin
			}
		} else if len(via) >= 10 {
			return errors.New("stopped after 10 provider redirects")
		}
		return nil
	}
	return &guarded
}

func sameProviderOrigin(a, b *url.URL) bool {
	return b != nil && strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) && providerURLPort(a) == providerURLPort(b)
}

func providerURLPort(endpoint *url.URL) string {
	if port := endpoint.Port(); port != "" {
		return port
	}
	switch endpoint.Scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}
