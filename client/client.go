// Package client provides a zero-dependency Go SDK for the unified Suprsonic API:
// web search, JS/anti-bot Markdown scraping, website screenshots, email verification,
// B2B company enrichment, tech stack intel, deep research, audio/video transcription,
// speech synthesis, and cloud video downloads behind one API key.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://suprsonic.ai"
	KeyPageURL     = "https://suprsonic.ai/get-api-key"
	StarterPackURL = "https://suprsonic.ai/get-api-key?buy_pack=starter_500&utm_campaign=out_of_credits"
)

// APIError is returned whenever the Suprsonic API answers with a non-2xx HTTP status.
type APIError struct {
	StatusCode int
	Message    string
	Payload    map[string]any
}

func (e *APIError) Error() string {
	return fmt.Sprintf("suprsonic: HTTP %d: %s", e.StatusCode, e.Message)
}

// Client calls the unified Suprsonic API with zero external dependencies.
type Client struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
}

// New constructs a Client using explicit apiKey, SUPRSONIC_API_KEY, or ~/.config/suprsonic/key.
func New(apiKey string) (*Client, error) {
	key, err := ResolveAPIKey(apiKey)
	if err != nil {
		return nil, err
	}
	return &Client{
		APIKey:  key,
		BaseURL: DefaultBaseURL,
		HTTPClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}, nil
}

// ResolveAPIKey resolves an API key from explicit value, env var, or saved CLI key file.
func ResolveAPIKey(explicit string) (string, error) {
	if k := strings.TrimSpace(explicit); k != "" {
		return k, nil
	}
	if k := strings.TrimSpace(os.Getenv("SUPRSONIC_API_KEY")); k != "" {
		return k, nil
	}
	cfgDir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgDir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cfgDir = filepath.Join(home, ".config")
		}
	}
	if cfgDir != "" {
		if b, err := os.ReadFile(filepath.Join(cfgDir, "suprsonic", "key")); err == nil {
			if k := strings.TrimSpace(string(b)); k != "" {
				return k, nil
			}
		}
	}
	return "", &APIError{
		StatusCode: http.StatusUnauthorized,
		Message:    "missing Suprsonic API key: set SUPRSONIC_API_KEY, run `suprsonic login`, or get 25 free credits at " + KeyPageURL,
	}
}

func (c *Client) baseURL() string {
	if strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	}
	return DefaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// Post sends a JSON POST request to a Suprsonic API path such as "/v1/scrape".
func (c *Client) Post(ctx context.Context, path string, body map[string]any) (map[string]any, error) {
	key, err := ResolveAPIKey(c.APIKey)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+path, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "suprsonic-go/0.2.1")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		if jerr := json.Unmarshal(raw, &payload); jerr != nil {
			payload = map[string]any{"raw": string(raw)}
		}
	} else {
		payload = map[string]any{}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		refusal := refusalIn(payload)
		msg := extractMessage(refusal, "")
		if msg == "" {
			msg = extractMessage(payload, string(raw))
		}
		if resp.StatusCode == http.StatusPaymentRequired {
			link, _ := refusal["payment_url"].(string)
			if link == "" {
				link = StarterPackURL
			}
			if !strings.Contains(msg, link) {
				msg = fmt.Sprintf("%s Add 500 prepaid credits ($9): %s", msg, link)
			}
		}
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Message:    msg,
			Payload:    payload,
		}
	}
	return payload, nil
}

// refusalIn is the API's refusal, wherever its answer carries it. Its message says what to do next and holds the link.
func refusalIn(payload map[string]any) map[string]any {
	for _, k := range []string{"error", "detail"} {
		if part, ok := payload[k].(map[string]any); ok {
			return part
		}
	}
	return nil
}

func extractMessage(payload map[string]any, fallback string) string {
	for _, k := range []string{"message", "detail", "error", "title"} {
		if s, ok := payload[k].(string); ok && s != "" {
			return s
		}
	}
	return fallback
}

func cleanDomain(raw string) string {
	d := strings.TrimSpace(raw)
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	d = strings.TrimPrefix(d, "www.")
	if idx := strings.IndexByte(d, '/'); idx >= 0 {
		d = d[:idx]
	}
	return d
}

// Search queries /v1/search (mode defaults to "serp").
func (c *Client) Search(ctx context.Context, query string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"query": query, "mode": "serp"}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/search", body)
}

// Scrape converts any URL to clean Markdown via /v1/scrape.
func (c *Client) Scrape(ctx context.Context, targetURL string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"url": targetURL, "mode": "standard", "output": "markdown"}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/scrape", body)
}

// Screenshot captures a rendered website screenshot via /v1/screenshots/capture.
func (c *Client) Screenshot(ctx context.Context, targetURL string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"url": targetURL, "width": 1280, "height": 720, "format": "png"}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/screenshots/capture", body)
}

// VerifyEmail validates an email address via /v1/emails/verify.
func (c *Client) VerifyEmail(ctx context.Context, email string) (map[string]any, error) {
	return c.Post(ctx, "/v1/emails/verify", map[string]any{"email": email})
}

// EnrichCompany enriches a B2B company domain via /v1/companies/find.
func (c *Client) EnrichCompany(ctx context.Context, domain string) (map[string]any, error) {
	return c.Post(ctx, "/v1/companies/find", map[string]any{"domain": cleanDomain(domain)})
}

// SiteIntel inspects tech stack, WHOIS, DNS, or SSL via /v1/sites/intel.
func (c *Client) SiteIntel(ctx context.Context, domain string, mode string) (map[string]any, error) {
	if strings.TrimSpace(mode) == "" {
		mode = "tech-stack"
	}
	return c.Post(ctx, "/v1/sites/intel", map[string]any{"domain": cleanDomain(domain), "mode": mode})
}

// DeepResearch runs multi-source cited research via /v1/research.
func (c *Client) DeepResearch(ctx context.Context, query string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"query": query, "depth": "standard"}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/research", body)
}

// Transcribe transcribes an audio or video URL via /v1/speech/transcribe.
func (c *Client) Transcribe(ctx context.Context, audioURL string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"audio_url": audioURL}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/speech/transcribe", body)
}

// SynthesizeSpeech generates speech audio via /v1/speech/synthesize.
func (c *Client) SynthesizeSpeech(ctx context.Context, text string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"text": text}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/speech/synthesize", body)
}

// DownloadVideo downloads a public video via /v1/video/download.
func (c *Client) DownloadVideo(ctx context.Context, videoURL string, opts map[string]any) (map[string]any, error) {
	body := map[string]any{"url": videoURL, "quality": "720", "format": "mp4"}
	for k, v := range opts {
		body[k] = v
	}
	return c.Post(ctx, "/v1/video/download", body)
}
