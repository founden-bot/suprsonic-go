# YouTube downloads in Go, also on servers

The calls of [kkdai/youtube](https://github.com/kkdai/youtube), giving one MP4 with picture and sound, also on servers.

[![Go Reference](https://pkg.go.dev/badge/suprsonic.ai/go/youtube.svg)](https://pkg.go.dev/suprsonic.ai/go/youtube)

Go code that got YouTube videos for years now stops with one of these:

```
unexpected status code: 403
youtube requires a sign-in to confirm you're not a bot
youtube rate limited the requests
```

Change one import, and the rest of your code stays as it is:

```diff
- import "github.com/kkdai/youtube/v2"
+ import "suprsonic.ai/go/youtube"
```

```go
client := youtube.Client{}

video, err := client.GetVideo("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
if err != nil {
	panic(err)
}
formats := video.Formats.WithAudioChannels() // every file here has sound
stream, size, err := client.GetStream(video, &formats[0])
```

Or save the file in one call:

```go
file, err := client.Download(ctx, "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "video.mp4", youtube.Options{Quality: "1080"})
```

The file is fetched by [Suprsonic's video download API](https://suprsonic.ai/apis/video-download?utm_source=go&utm_medium=readme), so it
does not matter whether YouTube lets your server in. There are no cookies, no tokens, no proxy and no FFmpeg to look after, and the
module has no dependencies. It needs Go 1.22 or newer.

## Install

```bash
go get suprsonic.ai/go/youtube
export SUPRSONIC_API_KEY=omk_...
```

A key comes with 25 free credits, enough for 8 videos, and needs no card:
[get a key](https://suprsonic.ai/get-api-key?utm_source=go&utm_medium=readme). `youtube.Client{Key: "omk_..."}` takes it from anywhere
else.

## What works on a server

On 25 December 2026 we asked for eight public YouTube videos from eight of GitHub's cloud machines, with the lines of each package's
README. [The runs are public](https://github.com/founden-bot/suprsonic-go/actions/workflows/measure.yml):

| Package | Videos that arrived, of 64 | What it said otherwise |
|---|---|---|
| `github.com/kkdai/youtube/v2` v2.10.8 | 8, the same one on each machine | requires a sign-in to confirm you're not a bot, or rate limited the requests |
| `suprsonic.ai/go/youtube` | 64 | |

On a home connection YouTube is less strict, and kkdai/youtube is free: use it where it gets your videos. The two work together (below).

## What is the same

- `Client` with `GetVideo`, `GetStream`, `GetStreamURL`, `GetPlaylist` and `VideoFromPlaylistEntry`, each also with `Context`
- `Video`: `ID`, `Title`, `Author`, `Views`, `Duration`, `PublishDate`, `Thumbnails`, `Formats` and `FilterQuality`
- `FormatList`: `Itag`, `Type`, `Quality`, `AudioChannels`, `WithAudioChannels`, `Language`, `Select` and `Sort`
- `Format`: `ItagNo`, `MimeType`, `Quality`, `QualityLabel`, `Width`, `Height` and `AudioChannels`
- `Playlist` and `PlaylistEntry`, `ExtractVideoID`, and `ErrLoginRequired`, `ErrVideoPrivate` and `ErrInvalidPlaylist`

## What is different

- **One MP4 with picture and sound, up to 1080p**, where YouTube only has them apart. A video smaller than the size you choose comes at
  the size it has.
- **Choosing is free, the file is made when you ask for its stream.** The first bytes take about 5 to 30 seconds. An hour-long video can
  take a few minutes: give the context the time, or have the link sent to you (below).
- The files on offer are always the same: 720p, 1080p, 480p and 360p (itags 22, 37, 59 and 18), and the sound as M4A (140). `Download`
  also makes MP3.
- A stream whose connection breaks goes on where it stopped.
- `Options{Start: 30 * time.Second, End: 90 * time.Second}` gives that part of the video alone.
- `PlayerParams`, `MaxRoutines` and `ChunkSize` are accepted and not used.
- Captions, live streams and private videos are not in it.
- **More sites:** public TikTok, Instagram, Facebook, X and Vimeo links work in the same calls.

## A long video, without waiting

```go
job, err := client.SendTo(ctx, "https://your-app.com/hooks/video", link, youtube.Options{Quality: "1080"})
```

```go
http.HandleFunc("POST /hooks/video", func(w http.ResponseWriter, r *http.Request) {
	sent, err := youtube.ReadWebhook(r, secret) // from client.WebhookSecret, once
	if err != nil {
		http.Error(w, "not ours", http.StatusUnauthorized)
		return
	}
	if sent.File != nil {
		go save(sent.JobID, sent.File.URL)
	}
})
```

A server that does not answer is tried again for up to 18 hours.

## Free where YouTube lets you in

Your own machine is asked first, and what it gets is free. What YouTube refuses comes through Suprsonic, from the same call:

```go
import (
	kkdai "github.com/kkdai/youtube/v2"
	"suprsonic.ai/go/youtube"
)

client := youtube.Client{First: func(ctx context.Context, link string, o youtube.Options) (string, error) {
	own := kkdai.Client{}
	video, err := own.GetVideoContext(ctx, link)
	if err != nil {
		return "", err
	}
	formats := video.Formats.WithAudioChannels().Type("video/mp4")
	if len(formats) == 0 {
		return "", youtube.ErrNoFormat
	}
	return own.GetStreamURLContext(ctx, video, &formats[0])
}}
```

What YouTube still gives this way is mostly 360p.

## What it costs

| | |
|---|---|
| A video, whatever its length (up to 12 hours and 2 GB) | 3 credits |
| Its sound only, as M4A or MP3 | 2 credits |
| `GetVideo`: its title, channel, length and views | 1 credit |
| `GetPlaylist`: up to 200 videos with their titles | 1 credit |
| The same file again within an hour | nothing |
| A video that does not arrive, or that your machine got by itself | nothing |

500 credits are $9 once, and do not expire: about 166 videos. Monthly plans bring a video to about $0.03
([prices](https://suprsonic.ai/plans?utm_source=go&utm_medium=readme)). `File.Credits` says what a file cost.

## When something goes wrong

```go
switch {
case errors.Is(err, youtube.ErrVideoNotFound), errors.Is(err, youtube.ErrVideoPrivate):
	// there is no such video for anybody
case errors.Is(err, youtube.ErrNoCredits):
	// the message has the address to buy more
}
```

`errors.As` with `*youtube.Error` has the whole answer: `Code` is a word your code can read
([all of them](https://suprsonic.ai/apis/video-download?utm_source=go&utm_medium=readme#error-codes)), and `Retriable` says whether asking
again can help. Nothing is charged for an error.

## Good to know

- The video's address is sent to Suprsonic, with your key. Nothing else is.
- Download only what you have the right to. The sites' own terms apply to you.
- The package exists for [Python](https://github.com/founden-bot/pytube-suprsonic),
  [Node](https://github.com/founden-bot/ytdl-core-suprsonic) and [PHP](https://github.com/founden-bot/youtube-downloader-php) too, and
  there is [a plugin for yt-dlp](https://github.com/founden-bot/yt-dlp-suprsonic).
- Not affiliated with kkdai/youtube or YouTube. Made by [Suprsonic](https://suprsonic.ai/?utm_source=go&utm_medium=readme); questions to
  support@suprsonic.ai or the [issues](https://github.com/founden-bot/suprsonic-go/issues).

MIT license.

## Live Browser Tools, Agent Skills & Hugging Face Spaces

Try Suprsonic capabilities directly in your browser (25 free credits on signup, no card; failed calls cost $0; keyless x402 & Stripe MPP available from `$0.01-$0.18/call`):

- **Web Data & Enrichment:** [Email Verifier](https://suprsonic.ai/email-verifier), [Work Email Finder](https://suprsonic.ai/email-finder), [Phone Validator](https://suprsonic.ai/phone-validator), [Google Maps Scraper](https://suprsonic.ai/google-maps-scraper), [Company Enrichment](https://suprsonic.ai/company-enrichment), [Website Screenshot](https://suprsonic.ai/website-screenshot)
- **Video, Audio & Media:** [TikTok Downloader](https://suprsonic.ai/tiktok-video-downloader), [Facebook Downloader](https://suprsonic.ai/facebook-video-downloader), [Video Clipper](https://suprsonic.ai/video-clipper), [Subtitle Generator](https://suprsonic.ai/subtitle-generator), [Video to Frames](https://suprsonic.ai/video-to-frames), [Audio Transcriber](https://suprsonic.ai/audio-transcriber), [Background Remover](https://suprsonic.ai/background-remover)
- **Document AI:** [Invoice OCR Parser](https://suprsonic.ai/invoice-parser), [File Converter](https://suprsonic.ai/file-converter), [JSON Extractor](https://suprsonic.ai/json-extractor)
- **Ecosystem:** [14 Agent Skills](https://github.com/founden-bot/suprsonic-skills) | [20 Live Hugging Face Spaces](https://huggingface.co/suprsonic) | [n8n Verified Node & 9 Blueprints](https://github.com/founden-bot/n8n-suprsonic-workflows)

## Try Live (Zero Login), Hosted Video MCP & Pricing

- **Zero-login browser playground:** [suprsonic.ai/playground](https://suprsonic.ai/playground?utm_source=github&utm_medium=suprsonic-go)
- **Hosted Video MCP Server (Claude Code, Cursor, Codex, OpenAI Agents):** `https://suprsonic.ai/v1/mcp/video` (full 29-tool server: `https://suprsonic.ai/v1/mcp`)
- **9-Framework AI Agent Starter Cookbook:** [github.com/founden-bot/suprsonic-mcp-cookbook](https://github.com/founden-bot/suprsonic-mcp-cookbook)
- **Pricing ($0 on failed downloads):** 25 free credits on email confirmation (no card) at [suprsonic.ai/get-api-key](https://suprsonic.ai/get-api-key?utm_source=github&utm_medium=suprsonic-go), non-expiring packs from [$9 Starter Pack (500 credits)](https://suprsonic.ai/get-api-key?buy_pack=starter_500&utm_source=github&utm_medium=suprsonic-go), Pro $29/mo (7-day / 300-credit free trial) at [suprsonic.ai/plans](https://suprsonic.ai/plans), or [$290 Pro Annual Pass (24,000 credits)](https://suprsonic.ai/get-api-key?buy_pack=annual_pro_290&utm_source=github&utm_medium=suprsonic-go).
