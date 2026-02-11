# spotify-lyrics-api (Go port)

Local client/library for fetching lyrics from Spotify's WebPlayer endpoints (powered by Musixmatch).

Warning: this approach is probably against Spotify TOS. Use at your own risk.

## Requirements

- `SP_DC` cookie value from a logged-in Spotify Web session.

## CLI (local use)

```bash
SP_DC='your_sp_dc_cookie' go run ./cmd/spotify-lyrics -trackid 5f8eCNwTlr0RJopE9vQ6mB
SP_DC='your_sp_dc_cookie' go run ./cmd/spotify-lyrics -url 'https://open.spotify.com/track/5f8eCNwTlr0RJopE9vQ6mB' -format lrc
```

Output formats: `id3` (default, Spotify JSON lines), `lrc`, `srt`, `raw`.

## Library

```go
c, _ := spotifylyrics.New(os.Getenv("SP_DC"))
lr, _ := c.GetLyrics(ctx, "5f8eCNwTlr0RJopE9vQ6mB")
```

