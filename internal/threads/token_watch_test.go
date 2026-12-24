package threads

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	configToken = "config-token"
	freshToken  = "fresh-token"
	day         = 24 * time.Hour
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func tokenBody(valid bool, expiresAt int64) string {
	return fmt.Sprintf(`{"data":{"is_valid":%v,"expires_at":%d}}`, valid, expiresAt)
}

func in(d time.Duration) int64 { return time.Now().Add(d + time.Minute).Unix() }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body))}
}

// captureLog also shortens the pause between token checks
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	oldDelay, oldWriter := tokenCheckRetryDelay, log.Writer()
	tokenCheckRetryDelay = time.Millisecond
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() {
		tokenCheckRetryDelay = oldDelay
		log.SetOutput(oldWriter)
	})
	return &buf
}

func TestCheckToken(t *testing.T) {
	const (
		refreshed    = `{"access_token":"` + freshToken + `","token_type":"bearer","expires_in":5184060}`
		refreshError = `{"error":{"code":190,"message":"Refresh is not allowed"}}`
	)
	tests := []struct {
		name          string
		netFails      int
		status        int
		body          string
		refreshStatus int // 0 means that the refresh request fails to connect
		refreshBody   string
		wantChecks    int
		wantRefreshes int
		wantAlert     bool
		wantToken     string
		wantLog       string
	}{
		{"recently refreshed", 0, 200, tokenBody(true, in(54*day)), 200, refreshed, 1, 0, false, configToken, "54 days remaining"},
		{"a week after refresh", 0, 200, tokenBody(true, in(52*day)), 200, refreshed, 1, 1, false, freshToken, "60 days remaining"},
		{"last days, refresh works", 0, 200, tokenBody(true, in(3*day)), 200, refreshed, 1, 1, false, freshToken, "60 days remaining"},
		{"refresh rejected, a lot of time left", 0, 200, tokenBody(true, in(30*day)), 400, refreshError, 1, 1, false, configToken, "Refresh is not allowed"},
		{"refresh cannot connect", 0, 200, tokenBody(true, in(30*day)), 0, "", 1, 1, false, configToken, "connection reset"},
		{"refresh answers without a token", 0, 200, tokenBody(true, in(30*day)), 200, `{}`, 1, 1, false, configToken, "unexpected response"},
		{"refresh rejected, eight days left", 0, 200, tokenBody(true, in(8*day)), 400, refreshError, 1, 1, false, configToken, "8 days remaining"},
		{"refresh rejected, six days left", 0, 200, tokenBody(true, in(6*day)), 400, refreshError, 1, 1, true, configToken, "6 days remaining"},
		{"no expiry date", 0, 200, tokenBody(true, 0), 200, refreshed, 1, 0, false, configToken, "no expiry date"},
		{"invalid", 0, 200, tokenBody(false, 0), 200, refreshed, 1, 0, true, configToken, "is invalid"},
		{"expired token is rejected", 0, 400, `{"error":{"code":190,"message":"Session has expired"}}`, 200, refreshed, maxTokenChecks, 0, true, configToken, "Session has expired"},
		{"network recovers", 1, 200, tokenBody(true, in(54*day)), 200, refreshed, 2, 0, false, configToken, "54 days remaining"},
		{"network stays down", maxTokenChecks, 200, "", 200, refreshed, maxTokenChecks, 0, true, configToken, "connection reset"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := captureLog(t)
			checks, refreshes := 0, 0
			c := NewClient("user", configToken)
			if err := c.UseTokenFile(filepath.Join(t.TempDir(), "data", "token.json")); err != nil {
				t.Fatal(err)
			}
			c.HTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/refresh_access_token" {
					refreshes++
					if q := r.URL.Query(); q.Get("grant_type") != "th_refresh_token" || q.Get("access_token") != configToken {
						t.Errorf("wrong refresh request: %s", r.URL)
					}
					if tt.refreshStatus == 0 {
						return nil, errors.New("connection reset")
					}
					return response(tt.refreshStatus, tt.refreshBody), nil
				}
				checks++
				if checks <= tt.netFails {
					return nil, errors.New("connection reset")
				}
				return response(tt.status, tt.body), nil
			})
			c.checkToken()

			logs := buf.String()
			if checks != tt.wantChecks || refreshes != tt.wantRefreshes {
				t.Errorf("checks=%d refreshes=%d, want %d and %d", checks, refreshes, tt.wantChecks, tt.wantRefreshes)
			}
			if got := c.accessToken(); got != tt.wantToken {
				t.Errorf("client uses %s, want %s", got, tt.wantToken)
			}
			if got := len(alertLines(logs)) > 0; got != tt.wantAlert {
				t.Errorf("alert=%v, want %v:\n%s", got, tt.wantAlert, logs)
			}
			if !strings.Contains(logs, tt.wantLog) {
				t.Errorf("log has no %q:\n%s", tt.wantLog, logs)
			}
			if strings.Contains(logs, configToken) || strings.Contains(logs, freshToken) {
				t.Errorf("an access token leaked into the log:\n%s", logs)
			}
		})
	}
}

func TestStoredToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "token.json")
	first := NewClient("user", configToken)
	if err := first.UseTokenFile(path); err != nil {
		t.Fatalf("a missing file is normal on the first start: %v", err)
	}
	if err := first.saveToken(freshToken); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("token file mode is %v, want 0600", info.Mode().Perm())
	}

	sameConfig := NewClient("user", configToken)
	if err := sameConfig.UseTokenFile(path); err != nil || sameConfig.accessToken() != freshToken {
		t.Errorf("after a deploy: token=%s err=%v, want the refreshed token", sameConfig.accessToken(), err)
	}

	newConfig := NewClient("user", "changed-by-hand")
	if err := newConfig.UseTokenFile(path); err != nil || newConfig.accessToken() != "changed-by-hand" {
		t.Errorf("after a manual change: token=%s err=%v, want the new configured token", newConfig.accessToken(), err)
	}

	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := NewClient("user", configToken)
	if err := broken.UseTokenFile(path); err == nil || broken.accessToken() != configToken {
		t.Errorf("broken file: token=%s err=%v, want an error and the configured token", broken.accessToken(), err)
	}
}

// A second refresh must still be tied to the configured token, not to the stored one
func TestStoredTokenSurvivesSecondRefresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	for _, token := range []string{freshToken, "fresher-token"} {
		c := NewClient("user", configToken)
		if err := c.UseTokenFile(path); err != nil {
			t.Fatal(err)
		}
		if err := c.saveToken(token); err != nil {
			t.Fatal(err)
		}
	}
	c := NewClient("user", configToken)
	if err := c.UseTokenFile(path); err != nil || c.accessToken() != "fresher-token" {
		t.Errorf("token=%s err=%v, want fresher-token", c.accessToken(), err)
	}
}

func TestUnsavedTokenRaisesAlert(t *testing.T) {
	buf := captureLog(t)
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := NewClient("user", configToken)
	c.tokenFile = filepath.Join(notDir, "token.json")
	c.HTTPClient.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(200, `{"access_token":"`+freshToken+`","expires_in":5184000}`), nil
	})

	if _, err := c.refreshToken(); err != nil {
		t.Fatal(err)
	}
	if c.accessToken() != freshToken || len(alertLines(buf.String())) != 1 {
		t.Errorf("want the new token in use and one alert, got token=%s log:\n%s", c.accessToken(), buf)
	}
}

func TestContainerStatusErrorHidesToken(t *testing.T) {
	c := NewClient("user", configToken)
	c.HTTPClient.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection reset")
	})

	err := c.waitForContainerReady("1")
	if err == nil || strings.Contains(err.Error(), configToken) || !strings.Contains(err.Error(), "connection reset") {
		t.Errorf("want the network error without the access token, got: %v", err)
	}
}
