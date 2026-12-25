package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	home  = "https://suprsonic.ai/v1"
	tries = 4
)

// pause is how long to wait before trying again what could not be reached; tests shorten it.
var pause = 2 * time.Second

type request struct {
	URL          string  `json:"url,omitempty"`
	JobID        string  `json:"job_id,omitempty"`
	Quality      string  `json:"quality,omitempty"`
	Format       string  `json:"format,omitempty"`
	StartSeconds float64 `json:"start_seconds,omitempty"`
	EndSeconds   float64 `json:"end_seconds,omitempty"`
	WebhookURL   string  `json:"webhook_url,omitempty"`
	MaxVideos    int     `json:"max_videos,omitempty"`
}

func (o Options) request(link string) request {
	return request{URL: link, Quality: o.Quality, Format: o.Format, StartSeconds: o.Start.Seconds(), EndSeconds: o.End.Seconds()}
}

type told struct {
	ID              string    `json:"id"`
	URL             string    `json:"url"`
	Title           string    `json:"title"`
	Uploader        string    `json:"uploader"`
	UploadDate      string    `json:"upload_date"`
	ViewCount       int       `json:"view_count"`
	DurationSeconds float64   `json:"duration_seconds"`
	ThumbnailURL    string    `json:"thumbnail_url"`
	Status          string    `json:"status"`
	JobID           string    `json:"job_id"`
	RetryAfter      float64   `json:"retry_after_seconds"`
	DownloadURL     string    `json:"download_url"`
	ExpiresAt       time.Time `json:"expires_at"`
	Filename        string    `json:"filename"`
	Quality         string    `json:"quality"`
	Secret          string    `json:"secret"`
	Videos          []told    `json:"videos"`
}

func (t told) video(link string) *Video {
	v := &Video{ID: t.ID, URL: link, Title: t.Title, Author: t.Uploader, Views: t.ViewCount, Duration: seconds(t.DurationSeconds), Formats: everyFormat()}
	if v.ID == "" {
		v.ID, _ = ExtractVideoID(link)
	}
	if t.ThumbnailURL != "" {
		v.Thumbnails = Thumbnails{{URL: t.ThumbnailURL}}
	}
	v.PublishDate, _ = time.Parse("2006-01-02", t.UploadDate)
	return v
}

type refusal struct {
	Status     int     `json:"status"`
	Code       string  `json:"code"`
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	PaymentURL string  `json:"payment_url"`
	Retriable  bool    `json:"is_retriable"`
	RetryAfter float64 `json:"retry_after_seconds"`
}

type answer struct {
	Success     *bool    `json:"success"`
	Data        told     `json:"data"`
	Error       *refusal `json:"error"`
	CreditsUsed int      `json:"credits_used"`
}

// ask puts one question. A long video is asked for again until its file is ready: asking is free, and asking again for
// the same file never starts or charges a second one.
func (c *Client) ask(ctx context.Context, path string, body any, wait bool) (answer, error) {
	for failures := 0; ; {
		got, err := c.once(ctx, path, body)
		if err != nil {
			if failures++; failures >= tries || ctx.Err() != nil || errors.Is(err, ErrNoKey) {
				return answer{}, err
			}
			if err := sleep(ctx, time.Duration(failures)*pause); err != nil {
				return answer{}, err
			}
			continue
		}
		again := 0.0
		switch {
		case *got.Success && (!wait || got.Data.Status != "processing"):
			return got, nil
		case *got.Success:
			again = max(got.Data.RetryAfter, 0.01)
			if got.Data.JobID != "" {
				body = request{JobID: got.Data.JobID}
			}
		case got.Error == nil:
			return answer{}, &Error{Message: "Suprsonic gave no reason"}
		case got.Error.Status == http.StatusTooManyRequests && got.Error.RetryAfter > 0:
			again = got.Error.RetryAfter
		default:
			why := got.Error
			said := why.Detail
			if said == "" {
				said = why.Title
			}
			if why.Status == http.StatusUnauthorized {
				said = "Suprsonic refused the API key: " + said
			}
			return answer{}, &Error{Status: why.Status, Code: why.Code, Message: said, PaymentURL: why.PaymentURL, Retriable: why.Retriable}
		}
		if err := sleep(ctx, seconds(again)); err != nil {
			return answer{}, fmt.Errorf("the file was not ready in time. Ask for the same video again: it is kept for you, and charged once: %w", err)
		}
	}
}

func (c *Client) once(ctx context.Context, path string, body any) (got answer, err error) {
	key := strings.TrimSpace(c.Key)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("SUPRSONIC_API_KEY"))
	}
	if key == "" {
		return got, ErrNoKey
	}
	address, method, content := c.address, http.MethodGet, io.Reader(nil)
	if address == "" {
		address = home
	}
	if body != nil {
		said, err := json.Marshal(body)
		if err != nil {
			return got, err
		}
		method, content = http.MethodPost, bytes.NewReader(said)
	}
	ask, err := http.NewRequestWithContext(ctx, method, address+"/"+path, content)
	if err != nil {
		return got, err
	}
	ask.Header.Set("Authorization", "Bearer "+key)
	ask.Header.Set("Content-Type", "application/json")
	ask.Header.Set("User-Agent", "suprsonic-go-youtube/"+Version)
	response, err := c.http().Do(ask)
	if err != nil {
		return got, err
	}
	defer response.Body.Close()
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil || got.Success == nil {
		return got, fmt.Errorf("Suprsonic could not be reached (HTTP %d)", response.StatusCode)
	}
	return got, nil
}

// answers says whether an address gives a file at all: YouTube also hands out addresses that it then refuses.
func (c *Client) answers(ctx context.Context, address string) bool {
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	ask.Header.Set("Range", "bytes=0-1")
	response, err := c.http().Do(ask)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	n, _ := io.Copy(io.Discard, io.LimitReader(response.Body, 2))
	return response.StatusCode < 300 && n > 0
}

func (c *Client) http() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// file reads a finished file to its end, and takes a connection that breaks up again where it stopped.
type file struct {
	ctx      context.Context
	client   *http.Client
	link     string
	body     io.ReadCloser
	at, size int64
	breaks   int
}

func (c *Client) open(ctx context.Context, link string) (io.ReadCloser, int64, error) {
	f := &file{ctx: ctx, client: c.http(), link: link}
	for {
		err := f.connect()
		if err == nil {
			return f, f.size, nil
		}
		if err := f.broke(err); err != nil {
			return nil, 0, err
		}
	}
}

func (f *file) connect() error {
	ask, err := http.NewRequestWithContext(f.ctx, http.MethodGet, f.link, nil)
	if err != nil {
		return err
	}
	if f.at > 0 {
		ask.Header.Set("Range", "bytes="+strconv.FormatInt(f.at, 10)+"-")
	}
	response, err := f.client.Do(ask)
	if err != nil {
		return err
	}
	if (f.at == 0 && response.StatusCode != http.StatusOK) || (f.at > 0 && response.StatusCode != http.StatusPartialContent) {
		response.Body.Close()
		return fmt.Errorf("the file answered with HTTP %d", response.StatusCode)
	}
	if f.at == 0 {
		f.size = response.ContentLength
	}
	f.body = response.Body
	return nil
}

func (f *file) broke(err error) error {
	if f.breaks++; f.breaks > 5 || f.ctx.Err() != nil {
		return fmt.Errorf("the file could not be read to its end. Asked for again within an hour, it is free: %w", err)
	}
	return sleep(f.ctx, time.Duration(f.breaks)*pause/2)
}

func (f *file) Read(p []byte) (int, error) {
	for {
		if f.body != nil {
			n, err := f.body.Read(p)
			f.at += int64(n)
			if n > 0 {
				f.breaks = 0
				return n, nil
			}
			if err == nil || (errors.Is(err, io.EOF) && (f.size < 0 || f.at >= f.size)) {
				return 0, err
			}
			f.body.Close()
			f.body = nil
			if err := f.broke(err); err != nil {
				return 0, err
			}
		}
		if err := f.connect(); err != nil {
			if err := f.broke(err); err != nil {
				return 0, err
			}
		}
	}
}

func (f *file) Close() error {
	if f.body == nil {
		return nil
	}
	return f.body.Close()
}
