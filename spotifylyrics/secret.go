package spotifylyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultSecretDictURL = "https://github.com/xyloflake/spot-secrets-go/blob/main/secrets/secretDict.json?raw=true"

type secretDict map[string][]int

type secretCache struct {
	ETag    string `json:"etag"`
	Body    []byte `json:"body"`
	SavedAt int64  `json:"savedAt"`
}

func readSecretCache(path string) (*secretCache, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sc secretCache
	if err := json.Unmarshal(b, &sc); err != nil {
		return nil, err
	}
	if len(sc.Body) == 0 {
		return nil, fmt.Errorf("secret cache body is empty")
	}
	return &sc, nil
}

func writeSecretCache(path string, etag string, body []byte) error {
	sc := secretCache{
		ETag:    etag,
		Body:    body,
		SavedAt: time.Now().Unix(),
	}
	b, err := json.Marshal(sc)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func fetchLatestSecret(ctx context.Context, hc *http.Client, url string, cachePath string) (secret string, version string, _ error) {
	if hc == nil {
		return "", "", fmt.Errorf("http client is nil")
	}

	var cached *secretCache
	if cachePath != "" {
		if sc, err := readSecretCache(cachePath); err == nil {
			cached = sc
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", err
	}
	if cached != nil && cached.ETag != "" {
		req.Header.Set("If-None-Match", cached.ETag)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	var body []byte
	switch {
	case resp.StatusCode == http.StatusNotModified:
		if cached == nil {
			return "", "", fmt.Errorf("secretDict 304 but no cache available")
		}
		body = cached.Body
	case resp.StatusCode >= 400:
		return "", "", &Error{Status: resp.StatusCode, Message: "failed to fetch secretDict.json"}
	default:
		body, err = io.ReadAll(resp.Body)
		if err != nil {
			return "", "", err
		}
		if cachePath != "" {
			// Best-effort cache write.
			_ = writeSecretCache(cachePath, resp.Header.Get("ETag"), body)
		}
	}

	var dict secretDict
	if err := json.Unmarshal(body, &dict); err != nil {
		return "", "", fmt.Errorf("invalid secretDict.json: %w", err)
	}
	if len(dict) == 0 {
		return "", "", fmt.Errorf("secretDict.json was empty")
	}

	latestV := -1
	latestK := ""
	for k := range dict {
		v, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		if v > latestV {
			latestV = v
			latestK = k
		}
	}
	if latestK == "" {
		return "", "", fmt.Errorf("no numeric version keys found in secretDict.json")
	}

	orig := dict[latestK]
	if len(orig) == 0 {
		return "", "", fmt.Errorf("secret for version %s was empty", latestK)
	}
	// Match upstream PHP logic:
	// - XOR-decode ints
	// - then implode() them with "" separator, which produces a decimal string
	//   (e.g., [65,66] => "6566"), not a byte string.
	var bld strings.Builder
	for i, ch := range orig {
		decoded := ch ^ ((i%33)+9)
		bld.WriteString(strconv.Itoa(decoded))
	}
	return bld.String(), latestK, nil
}
