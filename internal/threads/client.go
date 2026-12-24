package threads

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	baseURL                = "https://graph.threads.net/v1.0"
	maxCharLimit           = 500
	containerReadyTimeout  = 30 * time.Second
	containerCheckInterval = 2 * time.Second
	maxAPIRetries          = 5
	maxLoggedReasonLen     = 300
)

// retryBaseDelay is a variable so that tests do not have to wait
var retryBaseDelay = 2 * time.Second

type Client struct {
	UserID     string
	HTTPClient *http.Client

	// The token is replaced by WatchToken while requests are being served
	tokenMu     sync.RWMutex
	token       string
	tokenSource string
	tokenFile   string
}

func NewClient(userID, accessToken string) *Client {
	return &Client{
		UserID:      userID,
		HTTPClient:  &http.Client{Timeout: 60 * time.Second},
		token:       accessToken,
		tokenSource: tokenHash(accessToken),
	}
}

func (c *Client) accessToken() string {
	c.tokenMu.RLock()
	defer c.tokenMu.RUnlock()
	return c.token
}

func (c *Client) setAccessToken(token string) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	c.token = token
}

func (c *Client) CreatePost(text string, imageURL string, externalURL string) (string, error) {
	chunks := splitText(text, maxCharLimit)

	// Note: externalURL will be posted as separate reply at the end

	if len(chunks) == 0 && imageURL == "" && externalURL == "" {
		return "", fmt.Errorf("no content to post")
	}

	var rootPostID string
	var previousPostID string

	for i, chunk := range chunks {
		// Use image only for the first chunk
		currentImageURL := ""
		if i == 0 {
			currentImageURL = imageURL
		}

		// If it's not the first post, it is a reply to the previous one
		replyToID := previousPostID

		creationID, err := c.createMediaContainer(chunk, currentImageURL, replyToID, "")
		if err != nil {
			return "", fmt.Errorf("failed to create media container for chunk %d: %w", i, err)
		}

		// Wait for container to be ready before publishing
		if err := c.waitForContainerReady(creationID); err != nil {
			return "", fmt.Errorf("container %d not ready: %w", i, err)
		}

		publishedID, err := c.publishMediaContainer(creationID)
		if err != nil {
			return "", fmt.Errorf("failed to publish chunk %d: %w", i, err)
		}

		if i == 0 {
			rootPostID = publishedID
		}
		previousPostID = publishedID

		// Delay between posts to ensure order and avoid rate limits
		time.Sleep(1 * time.Second)
	}

	// Handle case where text was empty but imageURL provided
	if len(chunks) == 0 && imageURL != "" {
		creationID, err := c.createMediaContainer("", imageURL, "", "")
		if err != nil {
			return "", fmt.Errorf("failed to create media container for image: %w", err)
		}
		if err := c.waitForContainerReady(creationID); err != nil {
			return "", fmt.Errorf("image container not ready: %w", err)
		}
		publishedID, err := c.publishMediaContainer(creationID)
		if err != nil {
			return "", fmt.Errorf("failed to publish image: %w", err)
		}
		rootPostID = publishedID
		previousPostID = publishedID
	}

	// 3. Post external URL as separate reply for user interaction
	if externalURL != "" && previousPostID != "" {
		// Wait longer to let the parent post propagate in Threads system
		log.Printf("Waiting 5 seconds before creating URL reply...")
		time.Sleep(5 * time.Second)

		replyToID := previousPostID
		creationID, err := c.createMediaContainer(externalURL, "", replyToID, "")
		if err != nil {
			return "", fmt.Errorf("failed to create media container for URL reply: %w", err)
		}

		if err := c.waitForContainerReady(creationID); err != nil {
			return "", fmt.Errorf("URL container not ready: %w", err)
		}

		publishedID, err := c.publishMediaContainer(creationID)
		if err != nil {
			return "", fmt.Errorf("failed to publish URL reply: %w", err)
		}

		log.Printf("URL reply published: %s", publishedID)
	} else if externalURL != "" {
		// No parent post, URL is the root post
		creationID, err := c.createMediaContainer(externalURL, "", "", "")
		if err != nil {
			return "", fmt.Errorf("failed to create media container for URL: %w", err)
		}

		if err := c.waitForContainerReady(creationID); err != nil {
			return "", fmt.Errorf("URL container not ready: %w", err)
		}

		publishedID, err := c.publishMediaContainer(creationID)
		if err != nil {
			return "", fmt.Errorf("failed to publish URL: %w", err)
		}
		rootPostID = publishedID
	}

	return rootPostID, nil
}

// waitForContainerReady polls the container status until it's FINISHED or times out
func (c *Client) waitForContainerReady(containerID string) error {
	endpoint := fmt.Sprintf("%s/%s?fields=status,error_message&access_token=%s",
		baseURL, containerID, url.QueryEscape(c.accessToken()))

	deadline := time.Now().Add(containerReadyTimeout)

	for time.Now().Before(deadline) {
		resp, err := c.HTTPClient.Get(endpoint)
		if err != nil {
			return fmt.Errorf("failed to check container status: %w", withoutURL(err))
		}

		bodyBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("failed to read status response: %w", err)
		}

		var status struct {
			ID           string `json:"id"`
			Status       string `json:"status"`
			ErrorMessage string `json:"error_message"`
		}

		if err := json.Unmarshal(bodyBytes, &status); err != nil {
			return fmt.Errorf("failed to parse status response: %w", err)
		}

		log.Printf("[Threads API] Container %s status: %s", containerID, status.Status)

		switch status.Status {
		case "FINISHED":
			return nil
		case "PUBLISHED":
			return nil // Already published, that's fine
		case "ERROR":
			return fmt.Errorf("container processing failed: %s", status.ErrorMessage)
		case "EXPIRED":
			return fmt.Errorf("container expired before publishing")
		case "IN_PROGRESS":
			time.Sleep(containerCheckInterval)
		default:
			// Unknown status, wait a bit and retry
			time.Sleep(containerCheckInterval)
		}
	}

	return fmt.Errorf("timeout waiting for container to be ready")
}

func (c *Client) createMediaContainer(text, imageURL, replyToID, linkAttachment string) (string, error) {
	endpoint := fmt.Sprintf("%s/%s/threads", baseURL, c.UserID)

	params := url.Values{}
	params.Set("access_token", c.accessToken())

	mediaType := "TEXT"
	if imageURL != "" {
		mediaType = "IMAGE"
		params.Set("image_url", imageURL)
	}
	params.Set("media_type", mediaType)

	if text != "" {
		params.Set("text", text)
	}

	if replyToID != "" {
		params.Set("reply_to_id", replyToID)
	}

	// Add link_attachment for URL preview card (only for TEXT posts)
	if linkAttachment != "" && mediaType == "TEXT" {
		params.Set("link_attachment", linkAttachment)
	}

	log.Printf("Creating media container. Type: %s, HasText: %v, HasImage: %v, HasLinkAttachment: %v",
		mediaType, text != "", imageURL != "", linkAttachment != "")

	statusCode, bodyBytes, err := c.postFormWithRetry(endpoint, params, "[Threads API] Create Container Response")
	if err != nil {
		return "", err
	}

	if statusCode != http.StatusOK {
		return "", c.parseError(bodyBytes, http.StatusText(statusCode))
	}

	var result map[string]string
	if err := json.Unmarshal(bodyBytes, &result); err != nil {
		return "", err
	}

	return result["id"], nil
}

func (c *Client) publishMediaContainer(creationID string) (string, error) {
	endpoint := fmt.Sprintf("%s/%s/threads_publish", baseURL, c.UserID)

	params := url.Values{}
	params.Set("creation_id", creationID)
	params.Set("access_token", c.accessToken())

	log.Printf("Publishing media container: %s", creationID)

	statusCode, bodyBytes, err := c.postFormWithRetry(endpoint, params, "[Threads API] Publish Response")
	if err != nil {
		return "", err
	}

	if statusCode != http.StatusOK {
		return "", c.parseError(bodyBytes, http.StatusText(statusCode))
	}

	var result map[string]string
	if err := json.Unmarshal(bodyBytes, &result); err != nil {
		return "", err
	}

	return result["id"], nil
}

// logDecodedResponse logs API response with decoded Unicode for readable non-ASCII characters
func (c *Client) logDecodedResponse(prefix, status string, body []byte) {
	// Try to parse and re-marshal with indentation for readable JSON
	var parsed interface{}
	if err := json.Unmarshal(body, &parsed); err == nil {
		// Re-marshal without HTML escaping to get readable Unicode
		encoder := json.NewEncoder(log.Writer())
		encoder.SetEscapeHTML(false)
		log.Printf("%s: Status=%s Body=", prefix, status)
		encoder.Encode(parsed)
	} else {
		// Fallback to raw string
		log.Printf("%s: Status=%s Body=%s", prefix, status, string(body))
	}
}

func (c *Client) parseError(body []byte, status string) error {
	var errResp APIErrorResponse

	if err := json.Unmarshal(body, &errResp); err != nil {
		// Fallback to raw body if parsing fails
		return fmt.Errorf("API error: %s - %s", status, string(body))
	}

	if errResp.Error.Message != "" {
		errMsg := fmt.Sprintf("API error: %s - %s", status, errResp.Error.Message)
		if errResp.Error.ErrorUserTitle != "" {
			errMsg += fmt.Sprintf(" (%s: %s)", errResp.Error.ErrorUserTitle, errResp.Error.ErrorUserMsg)
		}
		return fmt.Errorf("%s", errMsg)
	}

	return fmt.Errorf("API error: %s - %s", status, string(body))
}

type APIErrorResponse struct {
	Error struct {
		Message        string `json:"message"`
		Type           string `json:"type"`
		Code           int    `json:"code"`
		ErrorSubcode   int    `json:"error_subcode"`
		ErrorUserTitle string `json:"error_user_title"`
		ErrorUserMsg   string `json:"error_user_msg"`
		FBTraceID      string `json:"fbtrace_id"`
		IsTransient    bool   `json:"is_transient"`
	} `json:"error"`
}

func isRetryableAPIError(statusCode int, errResp APIErrorResponse) bool {
	if statusCode >= 500 {
		return true
	}
	if errResp.Error.IsTransient {
		return true
	}
	switch errResp.Error.Code {
	case 1, 2, 4, 17, 24, 32:
		return true
	}
	return false
}

// retryReason returns the most specific description of a failed attempt,
// falling back to the start of the raw body when it is not a Threads API error
func retryReason(errResp APIErrorResponse, body []byte) string {
	if errResp.Error.ErrorUserMsg != "" {
		return errResp.Error.ErrorUserMsg
	}
	if errResp.Error.Message != "" {
		return errResp.Error.Message
	}
	if len(body) > maxLoggedReasonLen {
		body = body[:maxLoggedReasonLen]
	}
	return string(body)
}

func (c *Client) postFormWithRetry(endpoint string, params url.Values, logLabel string) (int, []byte, error) {
	var statusCode int
	var bodyBytes []byte
	for attempt := 1; attempt <= maxAPIRetries; attempt++ {
		resp, err := c.HTTPClient.PostForm(endpoint, params)
		if err != nil {
			return 0, nil, err
		}
		bodyBytes, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return 0, nil, fmt.Errorf("failed to read response body: %v", err)
		}
		statusCode = resp.StatusCode
		if statusCode == http.StatusOK {
			c.logDecodedResponse(logLabel, resp.Status, bodyBytes)
			return statusCode, bodyBytes, nil
		}
		var errResp APIErrorResponse
		_ = json.Unmarshal(bodyBytes, &errResp)
		if attempt < maxAPIRetries && isRetryableAPIError(statusCode, errResp) {
			delay := retryBaseDelay * time.Duration(1<<uint(attempt-1))
			// One line, without the full body: log alerts skip "Retrying in" lines,
			// so an attempt that is about to be repeated does not raise an alert
			log.Printf("%s: status=%d, code=%d, subcode=%d, is_transient=%v, fbtrace_id=%s, reason=%q. Retrying in %s (attempt %d/%d)...",
				logLabel, statusCode, errResp.Error.Code, errResp.Error.ErrorSubcode, errResp.Error.IsTransient,
				errResp.Error.FBTraceID, retryReason(errResp, bodyBytes), delay, attempt, maxAPIRetries)
			time.Sleep(delay)
			continue
		}
		c.logDecodedResponse(logLabel, resp.Status, bodyBytes)
		break
	}
	return statusCode, bodyBytes, nil
}

// TokenInfo contains information about the access token validity
type TokenInfo struct {
	IsValid           bool     `json:"is_valid"`
	ExpiresAt         int64    `json:"expires_at"`
	DataAccessExpires int64    `json:"data_access_expires_at"`
	Scopes            []string `json:"scopes"`
	UserID            string   `json:"user_id"`
	Application       string   `json:"application"`
}

type debugTokenResponse struct {
	Data TokenInfo `json:"data"`
}

// ValidateToken checks if the access token is valid by calling the debug_token endpoint
func (c *Client) ValidateToken() (*TokenInfo, error) {
	endpoint := fmt.Sprintf("%s/debug_token", baseURL)

	params := url.Values{}
	token := c.accessToken()
	params.Set("access_token", token)
	params.Set("input_token", token)

	fullURL := fmt.Sprintf("%s?%s", endpoint, params.Encode())

	resp, err := c.HTTPClient.Get(fullURL)
	if err != nil {
		return nil, fmt.Errorf("failed to validate token: %w", withoutURL(err))
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, c.parseError(bodyBytes, resp.Status)
	}

	var result debugTokenResponse
	if err := json.Unmarshal(bodyBytes, &result); err != nil {
		return nil, fmt.Errorf("failed to parse token info: %w", err)
	}

	return &result.Data, nil
}

// textLength counts the way Threads does: a character is 1, an emoji is the number of
// its UTF-8 bytes. Everything that is not plain text counts as an emoji, so the result
// can be higher than the real one, but not lower.
func textLength(text string) int {
	n := 0
	for _, r := range text {
		n += runeLength(r)
	}
	return n
}

func runeLength(r rune) int {
	switch {
	case r == '‼' || r == '⁉' || r == '〰' || r == 'ℹ': // emojis that Unicode calls punctuation and a letter
		return utf8.RuneLen(r)
	case unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.Z, unicode.Sc) || unicode.IsSpace(r):
		return 1
	case r < '←' && unicode.Is(unicode.Sm, r): // + = < >, but not arrows, some of them are emojis
		return 1
	}
	return utf8.RuneLen(r)
}

// splitText splits a string into chunks of max length, respecting word boundaries.
// A word that does not fit into a chunk is cut.
func splitText(text string, limit int) []string {
	if text == "" {
		return []string{}
	}
	if textLength(text) <= limit {
		return []string{text}
	}

	var chunks []string
	current, currentLength := "", 0
	flush := func() {
		if current != "" {
			chunks = append(chunks, current)
		}
		current, currentLength = "", 0
	}

	for _, word := range strings.Fields(text) {
		wordLength := textLength(word)
		if current != "" && currentLength+1+wordLength <= limit {
			current += " " + word
			currentLength += 1 + wordLength
			continue
		}
		flush()
		if wordLength <= limit {
			current, currentLength = word, wordLength
			continue
		}
		for _, r := range word {
			if currentLength+runeLength(r) > limit {
				flush()
			}
			current += string(r)
			currentLength += runeLength(r)
		}
	}
	flush()
	return chunks
}
