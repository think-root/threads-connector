package threads

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const mediaNotFoundBody = `{"error":{"code":24,"error_subcode":4279009,"error_user_msg":"The media with ID 1 cannot be found.","error_user_title":"Media not found","fbtrace_id":"trace1","is_transient":false,"message":"The requested resource does not exist","type":"OAuthException"}}`

// The same rule the log alerts on the server use: a line with one of these words
// raises an alert unless it says that the request is being retried.
var (
	alertWords = regexp.MustCompile(`(?i)\b(error|failed|fatal|panic)\b`)
	alertSkip  = regexp.MustCompile(`(?i)retrying in `)
)

func alertLines(logs string) []string {
	var lines []string
	for _, line := range strings.Split(logs, "\n") {
		if alertWords.MatchString(line) && !alertSkip.MatchString(line) {
			lines = append(lines, line)
		}
	}
	return lines
}

// runPost answers the first failures requests with failBody and the rest with 200
func runPost(t *testing.T, failures, failStatus int, failBody string) (status, calls int, body, logs string) {
	t.Helper()

	oldDelay := retryBaseDelay
	retryBaseDelay = time.Millisecond
	var buf bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() {
		retryBaseDelay = oldDelay
		log.SetOutput(oldWriter)
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls <= failures {
			w.WriteHeader(failStatus)
			io.WriteString(w, failBody)
			return
		}
		io.WriteString(w, `{"id":"42"}`)
	}))
	defer srv.Close()

	status, respBody, err := NewClient("user", "token").postFormWithRetry(srv.URL, url.Values{}, "[Threads API] Publish Response")
	if err != nil {
		t.Fatalf("postFormWithRetry: %v", err)
	}
	return status, calls, string(respBody), buf.String()
}

func TestRetriedFailureDoesNotRaiseAlert(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   []string
	}{
		{"media not found", http.StatusBadRequest, mediaNotFoundBody,
			[]string{"code=24", "subcode=4279009", "fbtrace_id=trace1", "The media with ID 1 cannot be found."}},
		{"multi-line non-JSON 5xx", http.StatusBadGateway, "<h1>Error</h1>\nfailed upstream",
			[]string{"status=502", "failed upstream"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, calls, body, logs := runPost(t, 1, tt.status, tt.body)

			if status != http.StatusOK || calls != 2 || body != `{"id":"42"}` {
				t.Fatalf("status=%d calls=%d body=%s, want success on the second call", status, calls, body)
			}
			if lines := alertLines(logs); len(lines) != 0 {
				t.Errorf("a recovered failure would raise an alert: %q", lines)
			}
			for _, want := range tt.want {
				if !strings.Contains(logs, want) {
					t.Errorf("log lost %q:\n%s", want, logs)
				}
			}
		})
	}
}

func TestFinalFailureIsLoggedInFull(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantCalls int
	}{
		{"retries exhausted", mediaNotFoundBody, maxAPIRetries},
		{"not retryable", `{"error":{"code":190,"message":"Invalid token","fbtrace_id":"trace1"}}`, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, calls, body, logs := runPost(t, maxAPIRetries, http.StatusBadRequest, tt.body)

			if status != http.StatusBadRequest || calls != tt.wantCalls || body != tt.body {
				t.Fatalf("status=%d calls=%d body=%s, want 400 after %d calls", status, calls, body, tt.wantCalls)
			}
			lines := alertLines(logs)
			if len(lines) != 1 || !strings.Contains(lines[0], `"fbtrace_id":"trace1"`) {
				t.Errorf("want one alert line with the full body, got %q", lines)
			}
		})
	}
}
