// Package youtube downloads YouTube videos from any server, with the calls of github.com/kkdai/youtube.
//
// YouTube refuses most cloud machines ("Sign in to confirm you're not a bot", [ErrBotCheck] in kkdai/youtube), and it
// keeps picture and sound apart above 360p. Here the same calls give one MP4 with both, up to 1080p, without cookies,
// a proxy or FFmpeg:
//
//	client := youtube.Client{} // the key is read from SUPRSONIC_API_KEY
//	video, err := client.GetVideo("https://www.youtube.com/watch?v=aqz-KE-bpKQ")
//	formats := video.Formats.WithAudioChannels()
//	stream, size, err := client.GetStream(video, &formats[0])
//
// or in one call:
//
//	file, err := client.Download(ctx, "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "video.mp4", youtube.Options{})
//
// The file is fetched by Suprsonic's API (https://suprsonic.ai/apis/video-download), which charges only for a file that
// arrives. TikTok, Instagram, Facebook, X and 1,000 more sites work the same way.
package youtube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Version is this package's own.
const Version = "0.1.0"

// Client downloads videos. Its zero value is ready to use, with the key in SUPRSONIC_API_KEY.
type Client struct {
	// Key is your API key. SUPRSONIC_API_KEY is read where it is empty.
	Key string

	// HTTPClient is used for every request. http.DefaultClient where it is nil.
	HTTPClient *http.Client

	// PlayerParams, MaxRoutines and ChunkSize are kkdai/youtube's. They are accepted, not needed and never sent on.
	PlayerParams string
	MaxRoutines  int
	ChunkSize    int64

	// First is asked for a video's own address before the API is, so what your server can still get by itself is free. What
	// it answers is tried, and any error of it is only a reason to go on. The README has it for kkdai/youtube.
	First func(ctx context.Context, link string, o Options) (string, error)

	address string // another API in tests
}

// Options choose the file. The zero value is a 720p MP4.
type Options struct {
	Quality string        // "360", "480", "720", "1080" or "best". A smaller video comes at the size it has.
	Format  string        // "mp4", or "mp3" or "m4a" for the sound alone
	Start   time.Duration // with End: that part of the video alone, up to three minutes
	End     time.Duration
}

func (o Options) format() string {
	if o.Format == "" {
		return "mp4"
	}
	return o.Format
}

// File is a finished file.
type File struct {
	URL       string // where the file is, until ExpiresAt
	ExpiresAt time.Time
	Name      string // the video's title as a file name
	Title     string
	Duration  time.Duration
	Quality   string
	Path      string // where Download saved it
	Credits   int    // what it cost: 0 when the same file was asked for within the hour
}

// Video is what is known of a video.
type Video struct {
	ID          string
	URL         string
	Title       string
	Description string
	Author      string
	Views       int
	Duration    time.Duration
	PublishDate time.Time
	Formats     FormatList
	Thumbnails  Thumbnails
}

// Thumbnails are a video's pictures.
type Thumbnails []Thumbnail

// Thumbnail is one picture.
type Thumbnail struct {
	URL    string
	Width  uint
	Height uint
}

// Format is a file a video can be had as. The file is made, and charged, when its stream or address is asked for.
type Format struct {
	ItagNo        int
	URL           string // empty: GetStreamURL makes it
	MimeType      string
	Quality       string
	QualityLabel  string
	Bitrate       int
	FPS           int
	Width         int
	Height        int
	ContentLength int64
	AudioQuality  string
	AudioChannels int
}

// LanguageDisplayName is always empty: a file has the video's own language.
func (f *Format) LanguageDisplayName() string { return "" }

func (f *Format) options() Options {
	if f.Height == 0 {
		return Options{Format: "m4a"}
	}
	return Options{Quality: strconv.Itoa(f.Height), Format: "mp4"}
}

// The files of every video, the best for most uses first. The numbers are YouTube's own for picture and sound together.
func everyFormat() FormatList {
	const both, sound = `video/mp4; codecs="avc1.640028, mp4a.40.2"`, `audio/mp4; codecs="mp4a.40.2"`
	list := FormatList{}
	for _, f := range []struct {
		itag, width, height int
		quality             string
	}{{22, 1280, 720, "hd720"}, {37, 1920, 1080, "hd1080"}, {59, 854, 480, "large"}, {18, 640, 360, "medium"}} {
		list = append(list, Format{ItagNo: f.itag, MimeType: both, Quality: f.quality, QualityLabel: strconv.Itoa(f.height) + "p",
			Width: f.width, Height: f.height, AudioQuality: "AUDIO_QUALITY_MEDIUM", AudioChannels: 2})
	}
	return append(list, Format{ItagNo: 140, MimeType: sound, Quality: "tiny", AudioQuality: "AUDIO_QUALITY_MEDIUM", AudioChannels: 2})
}

// FormatList is the files of a video.
type FormatList []Format

// Select keeps the formats f says yes to.
func (list FormatList) Select(f func(Format) bool) (result FormatList) {
	for i := range list {
		if f(list[i]) {
			result = append(result, list[i])
		}
	}
	return result
}

// Itag keeps the formats with this number.
func (list FormatList) Itag(itagNo int) FormatList {
	return list.Select(func(f Format) bool { return f.ItagNo == itagNo })
}

// Type keeps the formats whose MIME type holds value, such as "video/mp4" or "audio".
func (list FormatList) Type(value string) FormatList {
	return list.Select(func(f Format) bool { return strings.Contains(f.MimeType, value) })
}

// Language keeps the formats of a language: all of them for an empty name.
func (list FormatList) Language(displayName string) FormatList {
	return list.Select(func(f Format) bool { return f.LanguageDisplayName() == displayName })
}

// Quality keeps the formats with this quality ("hd720") or label ("720p").
func (list FormatList) Quality(quality string) FormatList {
	return list.Select(func(f Format) bool {
		return f.Quality == quality || f.QualityLabel == quality || strconv.Itoa(f.ItagNo) == quality
	})
}

// AudioChannels keeps the formats with n channels of sound.
func (list FormatList) AudioChannels(n int) FormatList {
	return list.Select(func(f Format) bool { return f.AudioChannels == n })
}

// WithAudioChannels keeps the formats with sound: here that is every one.
func (list FormatList) WithAudioChannels() FormatList {
	return list.Select(func(f Format) bool { return f.AudioChannels > 0 })
}

// Sort puts the largest picture first.
func (list FormatList) Sort() {
	sort.SliceStable(list, func(i, j int) bool { return list[i].Width > list[j].Width })
}

// FilterQuality keeps the formats of a quality.
func (v *Video) FilterQuality(quality string) {
	v.Formats = v.Formats.Quality(quality)
	v.Formats.Sort()
}

// Playlist is a playlist, a channel or a TikTok account, up to its first 200 videos.
type Playlist struct {
	ID          string
	Title       string
	Description string
	Author      string
	Videos      []*PlaylistEntry
}

// PlaylistEntry is a video as its list tells of it.
type PlaylistEntry struct {
	ID         string
	URL        string
	Title      string
	Author     string
	Duration   time.Duration
	Thumbnails Thumbnails
}

// GetVideo reads what is known of a video, by its link or its YouTube id (1 credit).
func (c *Client) GetVideo(link string) (*Video, error) {
	return c.GetVideoContext(context.Background(), link)
}

// GetVideoContext is GetVideo with a context.
func (c *Client) GetVideoContext(ctx context.Context, link string) (*Video, error) {
	link, err := videoLink(link)
	if err != nil {
		return nil, err
	}
	answer, err := c.ask(ctx, "video/info", request{URL: link}, true)
	if err != nil {
		return nil, err
	}
	return answer.Data.video(link), nil
}

// GetStream opens the file of a format, and says its size. Close it when you are done. A connection that breaks is taken
// up where it stopped.
func (c *Client) GetStream(video *Video, format *Format) (io.ReadCloser, int64, error) {
	return c.GetStreamContext(context.Background(), video, format)
}

// GetStreamContext is GetStream with a context.
func (c *Client) GetStreamContext(ctx context.Context, video *Video, format *Format) (io.ReadCloser, int64, error) {
	link, err := c.GetStreamURLContext(ctx, video, format)
	if err != nil {
		return nil, 0, err
	}
	return c.open(ctx, link)
}

// GetStreamURL is the address of a format's file, for one hour.
func (c *Client) GetStreamURL(video *Video, format *Format) (string, error) {
	return c.GetStreamURLContext(context.Background(), video, format)
}

// GetStreamURLContext is GetStreamURL with a context.
func (c *Client) GetStreamURLContext(ctx context.Context, video *Video, format *Format) (string, error) {
	if format == nil {
		return "", ErrNoFormat
	}
	link := video.URL
	if link == "" {
		link = video.ID
	}
	file, err := c.Get(ctx, link, format.options())
	if err != nil {
		return "", err
	}
	return file.URL, nil
}

// GetPlaylist reads a playlist, a channel or a TikTok account (1 credit for the whole list).
func (c *Client) GetPlaylist(link string) (*Playlist, error) {
	return c.GetPlaylistContext(context.Background(), link)
}

var playlistID = regexp.MustCompile(`^[A-Za-z0-9_-]{13,42}$`)

// GetPlaylistContext is GetPlaylist with a context.
func (c *Client) GetPlaylistContext(ctx context.Context, link string) (*Playlist, error) {
	if playlistID.MatchString(link) {
		link = "https://www.youtube.com/playlist?list=" + link
	}
	at, err := url.Parse(link)
	if err != nil || at.Host == "" {
		return nil, ErrInvalidPlaylist
	}
	answer, err := c.ask(ctx, "video/info", request{URL: link, MaxVideos: 200}, true)
	if err != nil {
		return nil, err
	}
	list := &Playlist{ID: at.Query().Get("list"), Title: answer.Data.Title, Author: answer.Data.Uploader}
	for _, one := range answer.Data.Videos {
		v := one.video(one.URL)
		list.Videos = append(list.Videos, &PlaylistEntry{ID: v.ID, URL: v.URL, Title: v.Title, Author: v.Author, Duration: v.Duration, Thumbnails: v.Thumbnails})
	}
	return list, nil
}

// VideoFromPlaylistEntry is the entry as a video whose stream can be asked for. It costs nothing: the list told it all.
func (c *Client) VideoFromPlaylistEntry(entry *PlaylistEntry) (*Video, error) {
	return c.VideoFromPlaylistEntryContext(context.Background(), entry)
}

// VideoFromPlaylistEntryContext is VideoFromPlaylistEntry with a context.
func (c *Client) VideoFromPlaylistEntryContext(_ context.Context, entry *PlaylistEntry) (*Video, error) {
	return &Video{ID: entry.ID, URL: entry.URL, Title: entry.Title, Author: entry.Author, Duration: entry.Duration, Thumbnails: entry.Thumbnails, Formats: everyFormat()}, nil
}

// Get has a file made and answers with its address (3 credits a video, 2 its sound). A long video is waited for until ctx
// ends: asking again for the same file goes on with the same one, and is charged once.
func (c *Client) Get(ctx context.Context, link string, o Options) (*File, error) {
	link, err := videoLink(link)
	if err != nil {
		return nil, err
	}
	if c.First != nil && o.Start == 0 && o.End == 0 {
		if own, err := c.First(ctx, link, o); err == nil && c.answers(ctx, own) {
			return &File{URL: own, Quality: o.Quality}, nil
		}
	}
	answer, err := c.ask(ctx, "video/download", o.request(link), true)
	if err != nil {
		return nil, err
	}
	d := answer.Data
	return &File{URL: d.DownloadURL, ExpiresAt: d.ExpiresAt, Name: d.Filename, Title: d.Title, Quality: d.Quality,
		Duration: seconds(d.DurationSeconds), Credits: answer.CreditsUsed}, nil
}

// Download saves a file at path, or in the folder path under the video's title.
func (c *Client) Download(ctx context.Context, link, path string, o Options) (*File, error) {
	file, err := c.Get(ctx, link, o)
	if err != nil {
		return nil, err
	}
	if at, err := os.Stat(path); (err == nil && at.IsDir()) || strings.HasSuffix(path, "/") {
		name := filepath.Base(file.Name)
		if file.Name == "" { // First has no title to tell
			name, _ = ExtractVideoID(link)
			name += "." + o.format()
		}
		path = filepath.Join(path, name)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	stream, _, err := c.open(ctx, file.URL)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	part, err := os.Create(path + ".part")
	if err != nil {
		return nil, err
	}
	if _, err = io.Copy(part, stream); err != nil {
		part.Close()
		os.Remove(part.Name())
		return nil, err
	}
	if err = part.Close(); err != nil {
		return nil, err
	}
	file.Path = path
	return file, os.Rename(part.Name(), path)
}

// SendTo has the file's address sent to your own server when it is ready, so nothing here waits. It answers at once with
// the job's id; read what arrives with ReadWebhook.
func (c *Client) SendTo(ctx context.Context, webhookURL, link string, o Options) (string, error) {
	link, err := videoLink(link)
	if err != nil {
		return "", err
	}
	body := o.request(link)
	body.WebhookURL = webhookURL
	answer, err := c.ask(ctx, "video/download", body, false)
	return answer.Data.JobID, err
}

var id = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var idInLink = regexp.MustCompile(`(?:v=|/)([A-Za-z0-9_-]{11})(?:[?&#/]|$)`)

// ExtractVideoID is the id in a YouTube link.
func ExtractVideoID(link string) (string, error) {
	if id.MatchString(link) {
		return link, nil
	}
	if found := idInLink.FindStringSubmatch(link); found != nil {
		return found[1], nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidVideoID, link)
}

func videoLink(link string) (string, error) {
	link = strings.TrimSpace(link)
	if id.MatchString(link) {
		return "https://www.youtube.com/watch?v=" + link, nil
	}
	if at, err := url.Parse(link); err != nil || at.Host == "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidVideoID, link)
	}
	return link, nil
}

func seconds(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

// What can go wrong. Compare with errors.Is; errors.As with *Error has the whole answer.
var (
	ErrNoKey           = errors.New("no API key: set SUPRSONIC_API_KEY to one from https://suprsonic.ai/get-api-key?utm_source=go&utm_medium=package (25 free credits, 3 a video, 2 its sound)")
	ErrNoCredits       = errors.New("not enough credits")
	ErrNoFormat        = errors.New("no video format provided")
	ErrInvalidVideoID  = errors.New("neither a video's link nor its id")
	ErrInvalidPlaylist = errors.New("no playlist detected or invalid playlist ID")
	ErrVideoNotFound   = errors.New("the site has no such video")
	ErrVideoPrivate    = errors.New("user restricted access to this video")
	ErrLoginRequired   = errors.New("login required to confirm your age")
	ErrRateLimited     = errors.New("too many requests")

	// ErrBotCheck and ErrNotPlayableInEmbed are kkdai/youtube's, so code that compares with them still builds. They do
	// not happen here.
	ErrBotCheck           = errors.New("youtube requires a sign-in to confirm you're not a bot")
	ErrNotPlayableInEmbed = errors.New("embedding of this video has been disabled")
)

// Error is why no file came. Nothing was charged.
type Error struct {
	Status     int    // the HTTP status
	Code       string // a word your code can read, such as video_private: https://suprsonic.ai/apis/video-download#error-codes
	Message    string
	PaymentURL string // where to buy credits, when there were not enough
	Retriable  bool   // whether asking again can help
}

func (e *Error) Error() string {
	if e.PaymentURL != "" && !strings.Contains(e.Message, e.PaymentURL) {
		return e.Message + " " + e.PaymentURL
	}
	return e.Message
}

// Is ties an answer to the errors above.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrNoCredits:
		return e.Status == http.StatusPaymentRequired
	case ErrRateLimited:
		return e.Status == http.StatusTooManyRequests
	case ErrVideoNotFound:
		return e.Code == "video_not_found"
	case ErrVideoPrivate:
		return e.Code == "video_private"
	case ErrLoginRequired:
		return e.Code == "age_restricted" || e.Code == "sign_in_required"
	}
	return false
}
