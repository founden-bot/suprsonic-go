// Package agenttools exposes OpenAI, Anthropic, Gemini, Genkit Go, and LangChainGo
// compatible JSON-Schema tool definitions and a typed dispatcher backed by Suprsonic's
// unified API (https://suprsonic.ai) on a single SUPRSONIC_API_KEY.
package agenttools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"suprsonic.ai/go/client"
)

const (
	// KeyURL is the self-serve signup page (25 free credits, no card required).
	KeyURL = "https://suprsonic.ai/get-api-key?utm_source=pkg_go_dev&utm_medium=agenttools"
	// TopUpURL opens instant Stripe checkout for the $9 Starter Pack (500 credits, valid 12 months).
	TopUpURL = "https://suprsonic.ai/get-api-key?buy_pack=starter_500&utm_source=pkg_go_dev&utm_medium=agenttools"
	// PartnersURL is the self-serve Developer & Creator Partner Referral Program (+500/+250 credits).
	PartnersURL = "https://suprsonic.ai/partners?utm_source=pkg_go_dev&utm_medium=agenttools"
	// HostedMCPURL is Suprsonic's OAuth 2.1 Streamable HTTP MCP server exposing all 28 tools.
	HostedMCPURL = "https://suprsonic.ai/v1/mcp"
)

// ToolSpec describes one Suprsonic agent tool in standard JSON Schema format,
// directly usable with OpenAI, Anthropic, Gemini, Genkit Go, Google ADK Go, and LangChainGo.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Toolkit wraps a Suprsonic client with typed JSON-Schema definitions,
// tool-call execution, and programmatic Stripe credit top-up link lookup.
type Toolkit struct {
	Client  *client.Client
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New creates a Toolkit using explicit apiKey or SUPRSONIC_API_KEY from the environment.
func New(apiKey string) (*Toolkit, error) {
	resolved, err := client.ResolveAPIKey(apiKey)
	if err != nil {
		return nil, err
	}
	c, err := client.New(resolved)
	if err != nil {
		return nil, err
	}
	return &Toolkit{
		Client:  c,
		BaseURL: "https://suprsonic.ai",
		APIKey:  resolved,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// Specs returns standard JSON-Schema tool definitions for Suprsonic's core AI-agent capabilities.
func Specs() []ToolSpec {
	return []ToolSpec{
		{
			Name:        "suprsonic_search",
			Description: "Search Google (web, news, scholar, shopping, Maps places or reviews) via Suprsonic.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":    map[string]any{"type": "string", "description": "Search query."},
					"mode":     map[string]any{"type": "string", "enum": []string{"serp", "ai", "deep"}, "description": "serp ($3/1k), ai, or deep."},
					"vertical": map[string]any{"type": "string", "enum": []string{"web", "news", "scholar", "shopping", "maps", "reviews"}},
					"country":  map[string]any{"type": "string", "description": "Two-letter country code such as us or de."},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "suprsonic_scrape",
			Description: "Read a public web page and return clean LLM-ready Markdown (handles JS and anti-bot).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":    map[string]any{"type": "string", "description": "Full https:// URL to scrape."},
					"mode":   map[string]any{"type": "string", "enum": []string{"fast", "standard", "thorough"}},
					"output": map[string]any{"type": "string", "enum": []string{"markdown", "html"}},
				},
				"required": []string{"url"},
			},
		},
		{
			Name:        "suprsonic_video_download",
			Description: "Download public YouTube, TikTok, Instagram, Facebook, X, Vimeo, or Bilibili video (MP4) or audio (MP3/M4A) from cloud servers without IP blocks. Failed calls cost 0 credits.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":     map[string]any{"type": "string", "description": "Public video URL."},
					"quality": map[string]any{"type": "string", "description": "Video height: 360, 480, 720, 1080, or best."},
					"format":  map[string]any{"type": "string", "enum": []string{"mp4", "mp3", "m4a"}},
				},
				"required": []string{"url"},
			},
		},
		{
			Name:        "suprsonic_transcribe",
			Description: "Transcribe an audio file, video file, or YouTube URL with timestamps and speaker labels.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"audio_url":      map[string]any{"type": "string", "description": "Public audio, video, or YouTube URL."},
					"language":       map[string]any{"type": "string", "description": "Language code such as en or es."},
					"speaker_labels": map[string]any{"type": "boolean"},
				},
				"required": []string{"audio_url"},
			},
		},
		{
			Name:        "suprsonic_tts",
			Description: "Synthesize natural speech from text and return a hosted audio URL.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text":        map[string]any{"type": "string", "description": "Text to speak."},
					"voice_model": map[string]any{"type": "string", "description": "Optional voice model name."},
					"encoding":    map[string]any{"type": "string", "enum": []string{"mp3", "linear16"}},
				},
				"required": []string{"text"},
			},
		},
		{
			Name:        "suprsonic_research",
			Description: "Run cited multi-source web research on a question and return a synthesized answer.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":       map[string]any{"type": "string", "description": "Research question."},
					"depth":       map[string]any{"type": "string", "enum": []string{"standard", "deep", "comprehensive"}},
					"max_sources": map[string]any{"type": "integer"},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "suprsonic_verify_email",
			Description: "Verify email syntax, MX, SMTP deliverability, disposable, and role status.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"email": map[string]any{"type": "string"},
				},
				"required": []string{"email"},
			},
		},
		{
			Name:        "suprsonic_enrich_company",
			Description: "Enrich a B2B company by domain (name, headcount, industry, headquarters, socials).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"domain": map[string]any{"type": "string"},
				},
				"required": []string{"domain"},
			},
		},
		{
			Name:        "suprsonic_site_intel",
			Description: "Inspect a domain tech stack, WHOIS, DNS, security headers, or subdomains.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"domain": map[string]any{"type": "string"},
					"mode":   map[string]any{"type": "string", "enum": []string{"overview", "tech-stack", "whois", "dns", "security", "subdomains"}},
				},
				"required": []string{"domain"},
			},
		},
		{
			Name:        "suprsonic_screenshot",
			Description: "Capture a rendered browser screenshot of a public web page.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":       map[string]any{"type": "string"},
					"full_page": map[string]any{"type": "boolean"},
				},
				"required": []string{"url"},
			},
		},
	}
}

// OpenAITools formats Specs() for OpenAI Chat Completions / Responses API tool declarations.
func OpenAITools() []map[string]any {
	specs := Specs()
	out := make([]map[string]any, 0, len(specs))
	for _, s := range specs {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        s.Name,
				"description": s.Description,
				"parameters":  s.Parameters,
			},
		})
	}
	return out
}

// AnthropicTools formats Specs() for Anthropic Claude Messages API tool declarations.
func AnthropicTools() []map[string]any {
	specs := Specs()
	out := make([]map[string]any, 0, len(specs))
	for _, s := range specs {
		out = append(out, map[string]any{
			"name":         s.Name,
			"description":  s.Description,
			"input_schema": s.Parameters,
		})
	}
	return out
}

// Execute runs a named Suprsonic tool with JSON arguments and returns the JSON-encoded response.
func (t *Toolkit) Execute(ctx context.Context, name string, argsJSON string) (string, error) {
	args := map[string]any{}
	if strings.TrimSpace(argsJSON) != "" {
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return "", fmt.Errorf("agenttools: invalid args JSON: %w", err)
		}
	}
	strArg := func(k string) string {
		if v, ok := args[k].(string); ok {
			return v
		}
		return ""
	}

	var (
		res map[string]any
		err error
	)
	switch name {
	case "suprsonic_search":
		res, err = t.Client.Search(ctx, strArg("query"), args)
	case "suprsonic_scrape":
		res, err = t.Client.Scrape(ctx, strArg("url"), args)
	case "suprsonic_video_download":
		res, err = t.Client.DownloadVideo(ctx, strArg("url"), args)
	case "suprsonic_transcribe":
		res, err = t.Client.Transcribe(ctx, strArg("audio_url"), args)
	case "suprsonic_tts":
		res, err = t.Client.SynthesizeSpeech(ctx, strArg("text"), args)
	case "suprsonic_research":
		res, err = t.Client.DeepResearch(ctx, strArg("query"), args)
	case "suprsonic_verify_email":
		res, err = t.Client.VerifyEmail(ctx, strArg("email"))
	case "suprsonic_enrich_company":
		res, err = t.Client.EnrichCompany(ctx, strArg("domain"))
	case "suprsonic_site_intel":
		mode := strArg("mode")
		if mode == "" {
			mode = "overview"
		}
		res, err = t.Client.SiteIntel(ctx, strArg("domain"), mode)
	case "suprsonic_screenshot":
		res, err = t.Client.Screenshot(ctx, strArg("url"), args)
	default:
		return "", fmt.Errorf("agenttools: unknown tool %q", name)
	}
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// Topup fetches private Stripe credit-pack checkout links and refill terms without spending credits.
// Pass pack such as "starter_500" ($9 / 500 credits) or "builder_2000" ($25 / 2,000 credits).
func (t *Toolkit) Topup(ctx context.Context, pack string) (map[string]any, error) {
	base := strings.TrimRight(t.BaseURL, "/")
	if base == "" {
		base = "https://suprsonic.ai"
	}
	q := url.Values{}
	if pack != "" {
		q.Set("pack", pack)
	}
	q.Set("source", "go-agenttools")
	endpoint := base + "/v1/account/topup?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+t.APIKey)
	req.Header.Set("Accept", "application/json")
	hc := t.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("agenttools: topup status %d: %s", resp.StatusCode, string(body))
	}
	if resp.StatusCode >= 400 {
		return parsed, fmt.Errorf("agenttools: topup status %d", resp.StatusCode)
	}
	return parsed, nil
}
