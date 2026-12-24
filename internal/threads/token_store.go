package threads

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// storedToken is the refreshed access token kept between restarts. Source is the
// hash of the configured token it was refreshed from: a deploy brings the same
// configured token back and must not replace the refreshed one, while a token
// changed by hand must win.
type storedToken struct {
	Token  string `json:"token"`
	Source string `json:"source"`
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// UseTokenFile makes the client keep the refreshed token in path and switches to
// the token already stored there, if it comes from the configured one.
func (c *Client) UseTokenFile(path string) error {
	c.tokenFile = path

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read the stored token: %w", err)
	}
	var stored storedToken
	if err := json.Unmarshal(data, &stored); err != nil {
		return fmt.Errorf("failed to parse the stored token: %w", err)
	}
	if stored.Token != "" && stored.Source == c.tokenSource {
		c.setAccessToken(stored.Token)
	}
	return nil
}

// saveToken writes through a temporary file, so that a crash cannot leave half a token
func (c *Client) saveToken(token string) error {
	if c.tokenFile == "" {
		return errors.New("no token file configured")
	}
	data, err := json.Marshal(storedToken{Token: token, Source: c.tokenSource})
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.tokenFile)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// CreateTemp makes the file readable by its owner only
	tmp, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), c.tokenFile)
}
