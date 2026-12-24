package threads

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

const (
	tokenCheckInterval = 24 * time.Hour
	tokenExpiryWarning = 7 * 24 * time.Hour
	maxTokenChecks     = 3

	// A refreshed token lives for 60 days, so this refreshes it about once a week
	tokenRefreshBelow = 53 * 24 * time.Hour
	tokenRefreshURL   = "https://graph.threads.net/refresh_access_token"
)

// tokenCheckRetryDelay is a variable so that tests do not have to wait
var tokenCheckRetryDelay = time.Minute

// WatchToken checks the access token now and then once a day, and refreshes it
// about once a week. It never returns.
func (c *Client) WatchToken() {
	for {
		c.checkToken()
		time.Sleep(tokenCheckInterval)
	}
}

// checkToken logs the state of the access token. Log alerts react to the word
// "error", so it is used only when somebody has to replace the token.
func (c *Client) checkToken() {
	var info *TokenInfo
	for attempt := 1; ; attempt++ {
		var err error
		if info, err = c.ValidateToken(); err == nil {
			break
		}
		if attempt == maxTokenChecks {
			log.Printf("Error: could not validate Threads access token: %v", err)
			return
		}
		log.Printf("Could not validate Threads access token: %v. Retrying in %s (attempt %d/%d)...",
			err, tokenCheckRetryDelay, attempt, maxTokenChecks)
		time.Sleep(tokenCheckRetryDelay)
	}

	if !info.IsValid {
		log.Println("Error: Threads access token is invalid, posts will not be published. Replace THREADS_ACCESS_TOKEN")
		return
	}
	// debug_token returns 0 for a token without an expiry date
	if info.ExpiresAt == 0 {
		log.Println("Threads access token is valid (no expiry date)")
		return
	}

	expiresAt := time.Unix(info.ExpiresAt, 0)
	if time.Until(expiresAt) < tokenRefreshBelow {
		newExpiry, err := c.refreshToken()
		if err != nil {
			// Not an alert yet: there are weeks of daily attempts ahead,
			// and the check below warns when they run out
			log.Printf("Could not refresh Threads access token: %v. Retrying in %s...", err, tokenCheckInterval)
		} else {
			log.Println("Threads access token refreshed")
			expiresAt = newExpiry
		}
	}

	left := time.Until(expiresAt)
	date, days := expiresAt.Format("2006-01-02"), int(left.Hours()/24)
	if left <= tokenExpiryWarning {
		log.Printf("Error: Threads access token expires on %s, %d days remaining. Replace THREADS_ACCESS_TOKEN, or posts will stop", date, days)
		return
	}
	log.Printf("Threads access token is valid (expires: %s, %d days remaining)", date, days)
}

// refreshToken exchanges the current token for one that is valid for another 60
// days, starts using it and stores it for the next start
func (c *Client) refreshToken() (time.Time, error) {
	params := url.Values{}
	params.Set("grant_type", "th_refresh_token")
	params.Set("access_token", c.accessToken())

	resp, err := c.HTTPClient.Get(tokenRefreshURL + "?" + params.Encode())
	if err != nil {
		return time.Time{}, withoutURL(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, c.parseError(body, resp.Status)
	}

	// The body holds the new token, so it must not get into an error
	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if json.Unmarshal(body, &result) != nil || result.AccessToken == "" || result.ExpiresIn <= 0 {
		return time.Time{}, errors.New("unexpected response to the refresh request")
	}

	c.setAccessToken(result.AccessToken)
	if err := c.saveToken(result.AccessToken); err != nil {
		log.Printf("Error: refreshed Threads access token is not saved and will be lost on restart: %v", err)
	}
	return time.Now().Add(time.Duration(result.ExpiresIn) * time.Second), nil
}

// withoutURL drops the request URL from an HTTP client error: the URL contains
// the access token, and the error ends up in logs, alerts and API responses
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}
