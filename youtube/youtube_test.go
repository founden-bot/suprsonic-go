package youtube

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const zoo = "https://www.youtube.com/watch?v=jNQXAC9IVRw"

var film = bytes.Repeat([]byte("0123456789abcdef"), 20000)

// api stands in for Suprsonic's API and its storage, and remembers what it was asked.
func api(t *testing.T) (*Client, *[]map[string]any) {
	t.Helper()
	pause = time.Millisecond
	asked := &[]map[string]any{}
	var here string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/files/") {
			if r.URL.Path == "/files/breaks.mp4" && r.Header.Get("Range") == "" { // a connection that drops half way
				w.Header().Set("Content-Length", strconv.Itoa(len(film)))
				_, _ = w.Write(film[:100000])
				return
			}
			http.ServeContent(w, r, "zoo.mp4", time.Time{}, bytes.NewReader(film))
			return
		}
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["path"], body["key"], body["agent"] = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("User-Agent")
		*asked = append(*asked, body)
		link, _ := body["url"].(string)
		file := func(name string) string {
			return fmt.Sprintf(`{"success":true,"data":{"status":"done","download_url":"%s/files/%s","filename":"Me_at_the_zoo.mp4","title":"Me at the zoo","quality":"360p","duration_seconds":19,"expires_at":"2026-12-25T12:00:00Z"},"credits_used":3}`, here, name)
		}
		switch {
		case r.URL.Path == "/webhooks/secret":
			fmt.Fprint(w, `{"success":true,"data":{"secret":"whsec_`+base64.StdEncoding.EncodeToString([]byte("a secret"))+`"}}`)
		case r.URL.Path == "/video/info" && body["max_videos"] != nil:
			fmt.Fprint(w, `{"success":true,"data":{"title":"A list","uploader":"jawed","videos":[{"id":"jNQXAC9IVRw","url":"`+zoo+`","title":"Me at the zoo","duration_seconds":19}]},"credits_used":1}`)
		case r.URL.Path == "/video/info":
			fmt.Fprint(w, `{"success":true,"data":{"title":"Me at the zoo","duration_seconds":19,"uploader":"jawed","view_count":452548881,"upload_date":"2005-04-24","thumbnail_url":"https://i.ytimg.com/a.jpg"},"credits_used":1}`)
		case body["webhook_url"] != nil:
			fmt.Fprint(w, `{"success":true,"data":{"status":"processing","job_id":"vdl_hook","retry_after_seconds":20}}`)
		case body["job_id"] != nil:
			fmt.Fprint(w, file("zoo.mp4"))
		case strings.Contains(link, "aLongVideo1"):
			fmt.Fprint(w, `{"success":true,"data":{"status":"processing","job_id":"vdl_long","retry_after_seconds":0.01}}`)
		case strings.Contains(link, "goneVideo11"):
			w.WriteHeader(404)
			fmt.Fprint(w, `{"success":false,"data":null,"error":{"status":404,"code":"video_not_found","detail":"YouTube has no video at this link."}}`)
		case strings.Contains(link, "noCredits11"):
			w.WriteHeader(402)
			fmt.Fprint(w, `{"success":false,"data":null,"error":{"status":402,"detail":"This needs 3 credits.","payment_url":"https://suprsonic.ai/plans?pack=9"}}`)
		case strings.Contains(link, "wrongKey111"):
			w.WriteHeader(401)
			fmt.Fprint(w, `{"success":false,"data":null,"error":{"status":401,"title":"API key not found or revoked"}}`)
		case strings.Contains(link, "breaksHere1"):
			fmt.Fprint(w, file("breaks.mp4"))
		default:
			fmt.Fprint(w, file("zoo.mp4"))
		}
	}))
	t.Cleanup(server.Close)
	here = server.URL
	return &Client{Key: "omk_test", address: server.URL}, asked
}

// The lines of kkdai/youtube's own README, unchanged but for the import.
func TestItsReadmeRunsAsItIs(t *testing.T) {
	c, asked := api(t)
	client := *c
	video, err := client.GetVideo("jNQXAC9IVRw")
	if err != nil {
		t.Fatal(err)
	}
	if video.Title != "Me at the zoo" || video.Author != "jawed" || video.Duration != 19*time.Second || video.Views != 452548881 || video.ID != "jNQXAC9IVRw" || video.PublishDate.Year() != 2005 || len(video.Thumbnails) != 1 {
		t.Fatalf("%+v", video)
	}
	formats := video.Formats.WithAudioChannels()
	stream, size, err := client.GetStream(video, &formats[0])
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	got, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(got, film) || size != int64(len(film)) {
		t.Fatal(err, len(got), size)
	}
	last := (*asked)[len(*asked)-1]
	if last["url"] != zoo || last["quality"] != "720" || last["format"] != "mp4" || last["key"] != "Bearer omk_test" || last["agent"] != "suprsonic-go-youtube/"+Version {
		t.Fatal(last)
	}
}

func TestFormatsAreChosenAsThere(t *testing.T) {
	list := everyFormat()
	if f := list.Quality("1080p"); len(f) != 1 || f[0].ItagNo != 37 {
		t.Fatal(f)
	}
	if f := list.Itag(18).Type("video/mp4").AudioChannels(2); len(f) != 1 || f[0].Height != 360 {
		t.Fatal(f)
	}
	if f := list.Type("audio"); len(f) != 1 || f[0].options() != (Options{Format: "m4a"}) {
		t.Fatal(f)
	}
	video := Video{Formats: list}
	video.FilterQuality("hd720")
	if len(video.Formats) != 1 {
		t.Fatal(video.Formats)
	}
	list.Sort()
	if list[0].Height != 1080 {
		t.Fatal(list[0])
	}
}

func TestAListIsReadOnceAndItsVideosStream(t *testing.T) {
	c, asked := api(t)
	list, err := c.GetPlaylist("PLQZgI7en5XEgM0L1_ZcKmEzxW1sCOVZwP")
	if err != nil || list.Title != "A list" || len(list.Videos) != 1 {
		t.Fatal(list, err)
	}
	if (*asked)[0]["url"] != "https://www.youtube.com/playlist?list=PLQZgI7en5XEgM0L1_ZcKmEzxW1sCOVZwP" {
		t.Fatal((*asked)[0])
	}
	video, err := c.VideoFromPlaylistEntry(list.Videos[0])
	if err != nil || len(*asked) != 1 {
		t.Fatal(err, len(*asked))
	}
	link, err := c.GetStreamURL(video, &video.Formats[0])
	if err != nil || !strings.HasSuffix(link, "/files/zoo.mp4") {
		t.Fatal(link, err)
	}
	if _, err := c.GetPlaylist("no list"); !errors.Is(err, ErrInvalidPlaylist) {
		t.Fatal(err)
	}
}

func TestALongVideoIsWaitedForAndADroppedConnectionTakenUp(t *testing.T) {
	c, asked := api(t)
	folder := t.TempDir()
	file, err := c.Download(context.Background(), "aLongVideo1", folder, Options{Quality: "1080"})
	if err != nil || file.Path != filepath.Join(folder, "Me_at_the_zoo.mp4") || file.Credits != 3 {
		t.Fatal(file, err)
	}
	if n := len(*asked); n != 2 || (*asked)[1]["job_id"] != "vdl_long" || (*asked)[1]["url"] != nil {
		t.Fatal(*asked)
	}
	path := filepath.Join(folder, "in", "here.mp4")
	if _, err = c.Download(context.Background(), "breaksHere1", path, Options{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, film) {
		t.Fatal(len(got))
	}
	ctx, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if _, err = c.Get(ctx, zoo, Options{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestEveryRefusalSaysWhy(t *testing.T) {
	c, _ := api(t)
	for link, want := range map[string]error{"goneVideo11": ErrVideoNotFound, "noCredits11": ErrNoCredits} {
		if _, err := c.Get(context.Background(), link, Options{}); !errors.Is(err, want) {
			t.Fatal(link, err)
		}
	}
	_, err := c.Get(context.Background(), "noCredits11", Options{})
	var whole *Error
	if !errors.As(err, &whole) || whole.PaymentURL == "" || !strings.HasSuffix(err.Error(), "https://suprsonic.ai/plans?pack=9") {
		t.Fatal(err)
	}
	if _, err = c.Get(context.Background(), "wrongKey111", Options{}); err == nil || err.Error() != "Suprsonic refused the API key: API key not found or revoked" {
		t.Fatal(err)
	}
	if _, err = c.Get(context.Background(), "not a link", Options{}); !errors.Is(err, ErrInvalidVideoID) {
		t.Fatal(err)
	}
	t.Setenv("SUPRSONIC_API_KEY", "")
	if _, err = (&Client{}).GetVideo(zoo); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
	none := &Client{Key: "k", address: "http://127.0.0.1:1"}
	if _, err = none.GetVideo(zoo); err == nil || errors.As(err, &whole) {
		t.Fatal(err)
	}
}

func TestWhatTheServerGetsByItselfIsFree(t *testing.T) {
	c, asked := api(t)
	own := c.address + "/files/zoo.mp4"
	c.First = func(context.Context, string, Options) (string, error) { return own, nil }
	folder := t.TempDir()
	file, err := c.Download(context.Background(), zoo, folder, Options{})
	if err != nil || file.Credits != 0 || file.Path != filepath.Join(folder, "jNQXAC9IVRw.mp4") || len(*asked) != 0 {
		t.Fatal(file, err, *asked)
	}
	own = "http://127.0.0.1:1/refused"
	if file, err = c.Get(context.Background(), zoo, Options{}); err != nil || file.Credits != 3 {
		t.Fatal(file, err)
	}
	c.First = func(context.Context, string, Options) (string, error) { return "", ErrBotCheck }
	if file, err = c.Get(context.Background(), zoo, Options{}); err != nil || file.Credits != 3 {
		t.Fatal(file, err)
	}
}

func TestAnIDIsFoundInALink(t *testing.T) {
	for _, link := range []string{"jNQXAC9IVRw", zoo, zoo + "&t=3", "https://youtu.be/jNQXAC9IVRw?si=a", "https://www.youtube.com/shorts/jNQXAC9IVRw", "https://www.youtube.com/embed/jNQXAC9IVRw/"} {
		if got, err := ExtractVideoID(link); err != nil || got != "jNQXAC9IVRw" {
			t.Fatal(link, got, err)
		}
	}
	if _, err := ExtractVideoID("https://example.com/"); !errors.Is(err, ErrInvalidVideoID) {
		t.Fatal(err)
	}
}

func TestADeliveryIsReadOnlyWhenItIsOurs(t *testing.T) {
	c, asked := api(t)
	job, err := c.SendTo(context.Background(), "https://example.com/hook", zoo, Options{Format: "mp3"})
	if err != nil || job != "vdl_hook" || (*asked)[0]["webhook_url"] != "https://example.com/hook" {
		t.Fatal(job, err)
	}
	secret, err := c.WebhookSecret(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	deliver := func(body string, at time.Time, key string) (*Delivery, error) {
		stamp := strconv.FormatInt(at.Unix(), 10)
		made := hmac.New(sha256.New, []byte(key))
		made.Write([]byte("evt_1." + stamp + "." + body))
		r := httptest.NewRequest("POST", "/hook", strings.NewReader(body))
		r.Header.Set("webhook-id", "evt_1")
		r.Header.Set("webhook-timestamp", stamp)
		r.Header.Set("webhook-signature", "v1,b2xk v1,"+base64.StdEncoding.EncodeToString(made.Sum(nil)))
		return ReadWebhook(r, secret)
	}
	done := `{"type":"video.download.done","data":{"job_id":"vdl_hook","url":"` + zoo + `","download_url":"https://files/zoo.mp4","filename":"zoo.mp4"},"credits_used":3}`
	got, err := deliver(done, time.Now(), "a secret")
	if err != nil || got.File == nil || got.File.URL != "https://files/zoo.mp4" || got.File.Credits != 3 || got.JobID != job || got.Video != zoo || got.Err != nil {
		t.Fatal(got, err)
	}
	gone := `{"type":"video.download.failed","data":{"job_id":"vdl_hook","url":"` + zoo + `"},"error":{"code":"video_private","message":"This video is private.","is_retriable":false}}`
	if got, err = deliver(gone, time.Now(), "a secret"); err != nil || got.File != nil || !errors.Is(got.Err, ErrVideoPrivate) {
		t.Fatal(got, err)
	}
	if _, err = deliver(done, time.Now(), "another"); !errors.Is(err, ErrNotSigned) {
		t.Fatal(err)
	}
	if _, err = deliver(done, time.Now().Add(-time.Hour), "a secret"); !errors.Is(err, ErrNotSigned) {
		t.Fatal(err)
	}
}
