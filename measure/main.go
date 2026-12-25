// What Go's YouTube libraries bring home from this machine: eight public videos, the first 200 KB of each file.
// Run by hand on cloud servers (.github/workflows/measure.yml). Without a Suprsonic key the last row is left out.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	kkdai "github.com/kkdai/youtube/v2"
	"suprsonic.ai/go/youtube"
)

var videos = []string{"jNQXAC9IVRw", "aqz-KE-bpKQ", "dQw4w9WgXcQ", "k5Z7sFwFF7Q", "UF8uR6Z6KLc", "arj7oStGLkU", "YE7VzlLtp-4", "LXb3EKWsInQ"}

func begins(stream io.ReadCloser, err error) error {
	if err != nil {
		return err
	}
	defer stream.Close()
	n, err := io.CopyN(io.Discard, stream, 200_000)
	if n == 0 && err == nil {
		err = errors.New("an empty file")
	}
	return err
}

// The lines of its README: the first format with sound.
func withSound(ctx context.Context, id string) error {
	client := kkdai.Client{}
	video, err := client.GetVideoContext(ctx, id)
	if err != nil {
		return err
	}
	formats := video.Formats.WithAudioChannels()
	if len(formats) == 0 {
		return errors.New("no format with sound")
	}
	stream, _, err := client.GetStreamContext(ctx, video, &formats[0])
	return begins(stream, err)
}

// The easiest there is: any file at all, silent ones included.
func anyFile(ctx context.Context, id string) error {
	client := kkdai.Client{}
	video, err := client.GetVideoContext(ctx, id)
	if err != nil {
		return err
	}
	err = errors.New("no format")
	for i := range video.Formats {
		if i == 4 {
			break
		}
		var stream io.ReadCloser
		stream, _, err = client.GetStreamContext(ctx, video, &video.Formats[i])
		if err = begins(stream, err); err == nil {
			return nil
		}
	}
	return err
}

func ours(ctx context.Context, id string) error {
	client := youtube.Client{}
	video := &youtube.Video{ID: id}
	stream, _, err := client.GetStreamContext(ctx, video, &youtube.Format{Height: 720})
	return begins(stream, err)
}

func main() {
	version := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, one := range info.Deps {
			if one.Path == "github.com/kkdai/youtube/v2" {
				version = one.Version
			}
		}
	}
	rows := []struct {
		name string
		get  func(context.Context, string) error
		once int
	}{
		{"kkdai/youtube " + version + ", a file with sound", withSound, 1}, // one after another, as gently as can be
		{"kkdai/youtube " + version + ", any file", anyFile, 1},
	}
	if os.Getenv("SUPRSONIC_API_KEY") != "" {
		rows = append(rows, struct {
			name string
			get  func(context.Context, string) error
			once int
		}{"suprsonic.ai/go/youtube " + youtube.Version + ", a file with sound", ours, len(videos)})
	}
	summary := "| Library | Arrived |\n|---|---|\n"
	for _, row := range rows {
		said, places, all := make([]string, len(videos)), make(chan struct{}, row.once), sync.WaitGroup{}
		arrived := 0
		var lock sync.Mutex
		for i, id := range videos {
			all.Add(1)
			places <- struct{}{}
			go func() {
				defer all.Done()
				defer func() { <-places }()
				limit := time.Minute
				if row.once > 1 {
					limit = 3 * time.Minute // asked for all at once
				}
				ctx, stop := context.WithTimeout(context.Background(), limit)
				defer stop()
				err := row.get(ctx, id)
				lock.Lock()
				defer lock.Unlock()
				if said[i] = id + ": arrived"; err == nil {
					arrived++
				} else {
					said[i] = fmt.Sprintf("%s: %.160s", id, strings.Join(strings.Fields(err.Error()), " "))
				}
			}()
		}
		all.Wait()
		line := fmt.Sprintf("| %s | %d of 8 |", row.name, arrived)
		fmt.Println(line + "\n    " + strings.Join(said, "\n    "))
		summary += line + "\n"
	}
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		_ = os.WriteFile(path, []byte(summary), 0o644)
	}
}
