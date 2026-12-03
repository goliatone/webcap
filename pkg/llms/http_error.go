package llms

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const providerHTTPBodyLimit = 2048

var providerDiagnosticID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

type ProviderHTTPError struct {
	Provider      string
	StatusCode    int
	Status        string
	StatusClass   string
	ContentType   string
	RetryAfter    string
	RequestID     string
	BodyExcerpt   string
	BodyTruncated bool
	ErrorType     string
	ErrorCode     string
	ErrorMessage  string
	RateLimit     map[string]string
}

func NewProviderHTTPError(provider string, resp *http.Response, body []byte) *ProviderHTTPError {
	return newProviderHTTPError(provider, resp, body)
}

func newProviderHTTPError(provider string, resp *http.Response, body []byte, credentials ...string) *ProviderHTTPError {
	statusCode := 0
	status := ""
	headers := http.Header{}
	if resp != nil {
		statusCode = resp.StatusCode
		status = resp.Status
		headers = resp.Header
		if resp.Request != nil {
			credentials = append(credentials, endpointCredentials(resp.Request.URL)...)
		}
	}
	err := &ProviderHTTPError{
		Provider:      NormalizeProviderName(provider),
		StatusCode:    statusCode,
		Status:        strings.TrimSpace(status),
		StatusClass:   httpStatusClass(statusCode),
		ContentType:   strings.TrimSpace(headers.Get("Content-Type")),
		RetryAfter:    firstHeader(headers, "Retry-After"),
		RequestID:     firstHeader(headers, "x-request-id", "request-id", "openai-request-id", "anthropic-request-id"),
		RateLimit:     safeRateLimitHeaders(headers),
		BodyExcerpt:   limitString(strings.TrimSpace(string(body)), providerHTTPBodyLimit),
		BodyTruncated: len(body) > providerHTTPBodyLimit,
	}
	err.parseBody(body)
	for _, credential := range credentials {
		err.excludeCredential(credential)
	}
	return err
}

func (e *ProviderHTTPError) Error() string {
	if e == nil {
		return ""
	}
	provider := strings.TrimSpace(e.Provider)
	if provider == "" {
		provider = "provider"
	}
	message := fmt.Sprintf("%s returned HTTP %d", provider, e.StatusCode)
	if providerDiagnosticID.MatchString(e.ErrorCode) {
		message += " (" + e.ErrorCode + ")"
	} else if providerDiagnosticID.MatchString(e.ErrorType) {
		message += " (" + e.ErrorType + ")"
	}
	if validRetryAfter(e.RetryAfter) {
		message += "; retry_after=" + e.RetryAfter
	}
	return message
}

// Metadata returns structured diagnostics suitable for user-facing output.
// BodyExcerpt and ErrorMessage are raw provider text for explicit inspection.
func (e *ProviderHTTPError) Metadata() map[string]string {
	if e == nil {
		return map[string]string{}
	}
	out := map[string]string{
		"provider":       e.Provider,
		"status_code":    strconv.Itoa(e.StatusCode),
		"status_class":   e.StatusClass,
		"body_truncated": strconv.FormatBool(e.BodyTruncated),
	}
	if validRetryAfter(e.RetryAfter) {
		out["retry_after"] = e.RetryAfter
	}
	for key, value := range map[string]string{"request_id": e.RequestID, "error_type": e.ErrorType, "error_code": e.ErrorCode} {
		if providerDiagnosticID.MatchString(value) {
			out[key] = value
		}
	}
	for key, value := range e.RateLimit {
		if validRateLimitKey(key) && validRateLimitValue(value) {
			out[key] = value
		}
	}
	return out
}

func (e *ProviderHTTPError) excludeCredential(credential string) {
	if credential == "" {
		return
	}
	for _, value := range []*string{&e.RetryAfter, &e.RequestID, &e.ErrorType, &e.ErrorCode} {
		if strings.Contains(*value, credential) {
			*value = ""
		}
	}
	normalizedCredential := strings.ReplaceAll(strings.ToLower(credential), "-", "_")
	for key, value := range e.RateLimit {
		if strings.Contains(key, normalizedCredential) || strings.Contains(value, credential) {
			delete(e.RateLimit, key)
		}
	}
}

func validRetryAfter(value string) bool {
	if _, err := strconv.ParseUint(value, 10, 64); err == nil {
		return true
	}
	_, err := http.ParseTime(value)
	return err == nil
}

func validRateLimitKey(key string) bool {
	return providerDiagnosticID.MatchString(key) &&
		(strings.HasPrefix(key, "x_ratelimit_") || strings.HasPrefix(key, "anthropic_ratelimit_"))
}

func validRateLimitValue(value string) bool {
	if _, err := strconv.ParseUint(value, 10, 64); err == nil {
		return true
	}
	if _, err := time.ParseDuration(value); err == nil {
		return true
	}
	_, err := time.Parse(time.RFC3339, value)
	return err == nil
}

func (e *ProviderHTTPError) parseBody(body []byte) {
	var parsed map[string]any
	if len(body) == 0 || json.Unmarshal(body, &parsed) != nil {
		return
	}
	if raw, ok := parsed["error"].(map[string]any); ok {
		e.ErrorType = firstJSONText(raw, "type", "error_type")
		e.ErrorCode = firstJSONText(raw, "code", "error_code")
		e.ErrorMessage = firstJSONText(raw, "message")
		return
	}
	e.ErrorType = firstJSONText(parsed, "type", "error_type")
	e.ErrorCode = firstJSONText(parsed, "code", "error_code")
	e.ErrorMessage = firstJSONText(parsed, "message", "error")
}

func firstJSONText(values map[string]any, keys ...string) string {
	for _, key := range keys {
		switch value := values[key].(type) {
		case string:
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		case float64:
			return strconv.FormatFloat(value, 'f', -1, 64)
		}
	}
	return ""
}

func httpStatusClass(statusCode int) string {
	if statusCode <= 0 {
		return ""
	}
	return strconv.Itoa(statusCode/100) + "xx"
}

func firstHeader(headers http.Header, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(headers.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

func safeRateLimitHeaders(headers http.Header) map[string]string {
	out := map[string]string{}
	for key, values := range headers {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if !strings.HasPrefix(normalized, "x-ratelimit-") && !strings.HasPrefix(normalized, "anthropic-ratelimit-") {
			continue
		}
		if len(values) == 0 {
			continue
		}
		value := strings.TrimSpace(values[0])
		if value == "" {
			continue
		}
		out[strings.ReplaceAll(normalized, "-", "_")] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
