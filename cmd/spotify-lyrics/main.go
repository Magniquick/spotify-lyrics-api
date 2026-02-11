package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"spotify-lyrics-api/spotifylyrics"
)

type okResponse struct {
	Error    bool        `json:"error"`
	SyncType string      `json:"syncType"`
	Lines    interface{} `json:"lines"`
}

type errResponse struct {
	Error   bool   `json:"error"`
	Message string `json:"message"`
}

func main() {
	var (
		trackID = flag.String("trackid", "", "Spotify track ID")
		trackURL = flag.String("url", "", "Spotify track URL/URI")
		format  = flag.String("format", "id3", "Output format: id3, lrc, srt, raw")
		spdc    = flag.String("spdc", "", "SP_DC cookie value (optional; defaults to SP_DC env var)")
		timeout = flag.Duration("timeout", 30*time.Second, "Request timeout")
	)
	flag.Parse()

	if *spdc == "" {
		*spdc = os.Getenv("SP_DC")
	}
	c, err := spotifylyrics.New(*spdc)
	if err != nil {
		writeErr(err)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	var lr *spotifylyrics.LyricsResponse
	switch {
	case *trackID != "":
		lr, err = c.GetLyrics(ctx, *trackID)
	case *trackURL != "":
		lr, err = c.GetLyricsFromURL(ctx, *trackURL)
	default:
		writeErr(fmt.Errorf("trackid or url is required"))
		os.Exit(2)
	}
	if err != nil {
		writeErr(err)
		os.Exit(1)
	}

	lines := interface{}(lr.Lyrics.Lines)
	switch *format {
	case "id3", "":
		// default behavior matches upstream: return Spotify lines as-is.
	case "lrc":
		lines, err = spotifylyrics.LinesToLRC(lr.Lyrics.Lines)
	case "srt":
		lines, err = spotifylyrics.LinesToSRT(lr.Lyrics.Lines)
	case "raw":
		lines = spotifylyrics.LinesToRaw(lr.Lyrics.Lines)
	default:
		writeErr(fmt.Errorf("unknown format %q", *format))
		os.Exit(2)
	}
	if err != nil {
		writeErr(err)
		os.Exit(1)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(okResponse{
		Error:    false,
		SyncType: lr.Lyrics.SyncType,
		Lines:    lines,
	})
}

func writeErr(err error) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(errResponse{Error: true, Message: err.Error()})
}

