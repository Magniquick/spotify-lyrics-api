package spotifylyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultTokenURL      = "https://open.spotify.com/api/token"
	defaultLyricsBaseURL = "https://spclient.wg.spotify.com/color-lyrics/v2/track/"
	defaultServerTimeURL = "https://open.spotify.com/api/server-time"
)

var (
	trackIDRegex = regexp.MustCompile(`(?i)(?:https?://open\.spotify\.com/)?(?:track/|track:)([A-Za-z0-9]+)`)
)

type Client struct {
	spdc string

	hc *http.Client

	tokenURL      string
	lyricsBaseURL string
	serverTimeURL string
	secretDictURL string
	secretCachePath string

	cachePath string
	userAgent string
}

type Option func(*Client)

func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.hc = hc }
}

func WithCachePath(path string) Option {
	return func(c *Client) { c.cachePath = path }
}

func WithSecretCachePath(path string) Option {
	return func(c *Client) { c.secretCachePath = path }
}

func WithUserAgent(ua string) Option {
	return func(c *Client) { c.userAgent = ua }
}

// New creates a Spotify lyrics client. The sp_dc value is required; pass it in
// from the SP_DC environment variable or other source.
func New(spdc string, opts ...Option) (*Client, error) {
	spdc = strings.TrimSpace(spdc)
	if spdc == "" {
		return nil, &Error{Message: "SP_DC is required"}
	}
	c := &Client{
		spdc:          spdc,
		hc:            &http.Client{Timeout: 30 * time.Second},
		tokenURL:      defaultTokenURL,
		lyricsBaseURL: defaultLyricsBaseURL,
		serverTimeURL: defaultServerTimeURL,
		secretDictURL: defaultSecretDictURL,
		secretCachePath: filepath.Join(os.TempDir(), "spot_secretDict_cache.json"),
		cachePath:     filepath.Join(os.TempDir(), "spotify_token.json"),
		userAgent:     "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36",
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.hc == nil {
		return nil, &Error{Message: "http client is nil"}
	}
	return c, nil
}

// TrackIDFromURL extracts a track ID from a Spotify URL or URI.
func TrackIDFromURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("empty url")
	}

	// Try a real URL parse first.
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		u, err := url.Parse(s)
		if err == nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) >= 2 && strings.EqualFold(parts[0], "track") && parts[1] != "" {
				return parts[1], nil
			}
		}
	}

	// Support spotify:track:{id} and other simple forms.
	if m := trackIDRegex.FindStringSubmatch(s); len(m) == 2 {
		return m[1], nil
	}

	return "", fmt.Errorf("could not extract track id")
}

func (c *Client) getServerTimeSeconds(ctx context.Context) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.serverTimeURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, &Error{Status: resp.StatusCode, Message: "failed to fetch server time"}
	}
	var st serverTimeResponse
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return 0, fmt.Errorf("invalid server time response: %w", err)
	}
	if st.ServerTime <= 0 {
		return 0, fmt.Errorf("invalid server time value")
	}
	return st.ServerTime, nil
}

func (c *Client) getTokenParams(ctx context.Context) (url.Values, error) {
	serverTime, err := c.getServerTimeSeconds(ctx)
	if err != nil {
		return nil, err
	}
	secret, version, err := fetchLatestSecret(ctx, c.hc, c.secretDictURL, c.secretCachePath)
	if err != nil {
		return nil, err
	}
	totp, err := generateTOTP(serverTime, secret)
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("reason", "transport")
	params.Set("productType", "web-player")
	params.Set("totp", totp)
	params.Set("totpVer", version)
	params.Set("ts", fmt.Sprintf("%d", time.Now().Unix()))
	return params, nil
}

func (c *Client) fetchToken(ctx context.Context) (*TokenResponse, error) {
	params, err := c.getTokenParams(ctx)
	if err != nil {
		return nil, err
	}
	u := c.tokenURL + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Cookie", "sp_dc="+c.spdc)

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, &Error{Status: resp.StatusCode, Message: "token request failed"}
	}

	var tr TokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, fmt.Errorf("invalid token response: %w", err)
	}
	if tr.AccessToken == "" || tr.IsAnonymous {
		return nil, &Error{Message: "SP_DC appears to be invalid"}
	}
	if tr.AccessTokenExpirationTimestampMs == 0 {
		return nil, &Error{Message: "token response missing expiration timestamp"}
	}

	// Cache the raw JSON so future schema additions don't break us.
	if err := os.WriteFile(c.cachePath, body, 0o600); err != nil {
		return nil, fmt.Errorf("failed to write token cache: %w", err)
	}
	return &tr, nil
}

func (c *Client) readCachedToken() (*TokenResponse, error) {
	b, err := os.ReadFile(c.cachePath)
	if err != nil {
		return nil, err
	}
	var tr TokenResponse
	if err := json.Unmarshal(b, &tr); err != nil {
		return nil, err
	}
	if tr.AccessToken == "" || tr.AccessTokenExpirationTimestampMs == 0 {
		return nil, errors.New("cache missing required token fields")
	}
	return &tr, nil
}

// EnsureToken makes sure a non-expired token exists (uses the cache file).
func (c *Client) EnsureToken(ctx context.Context) (*TokenResponse, error) {
	tr, err := c.readCachedToken()
	if err == nil {
		nowMs := time.Now().UnixMilli()
		if tr.AccessTokenExpirationTimestampMs > nowMs {
			return tr, nil
		}
	}
	// Cache is missing/invalid/expired; fetch a new one.
	return c.fetchToken(ctx)
}

// GetLyrics fetches the lyrics for a track ID.
func (c *Client) GetLyrics(ctx context.Context, trackID string) (*LyricsResponse, error) {
	trackID = strings.TrimSpace(trackID)
	if trackID == "" {
		return nil, &Error{Message: "track id is required"}
	}
	tr, err := c.EnsureToken(ctx)
	if err != nil {
		return nil, err
	}

	u := c.lyricsBaseURL + trackID + "?format=json&market=from_token"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("App-platform", "WebPlayer")
	req.Header.Set("authorization", "Bearer "+tr.AccessToken)

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	switch resp.StatusCode {
	case 200:
		// ok
	case 404:
		return nil, &Error{Status: 404, Message: "lyrics for this track were not found on spotify"}
	case 429:
		return nil, &Error{Status: 429, Message: "rate limited by spotify; try again later"}
	default:
		if resp.StatusCode >= 400 {
			return nil, &Error{Status: resp.StatusCode, Message: "spotify api error"}
		}
	}

	var lr LyricsResponse
	if err := json.Unmarshal(body, &lr); err != nil {
		return nil, fmt.Errorf("invalid lyrics response: %w", err)
	}
	if lr.Lyrics.Lines == nil {
		return nil, &Error{Message: "spotify returned an invalid lyrics response"}
	}
	return &lr, nil
}

// GetLyricsFromURL extracts the track id from a Spotify URL/URI and fetches lyrics.
func (c *Client) GetLyricsFromURL(ctx context.Context, trackURL string) (*LyricsResponse, error) {
	id, err := TrackIDFromURL(trackURL)
	if err != nil {
		return nil, err
	}
	return c.GetLyrics(ctx, id)
}
