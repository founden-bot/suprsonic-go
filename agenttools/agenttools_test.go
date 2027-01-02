package agenttools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"suprsonic.ai/go/client"
)

func TestSpecsAndProviderAdapters(t *testing.T) {
	specs := Specs()
	if len(specs) < 10 {
		t.Fatalf("expected at least 10 tool specs, got %d", len(specs))
	}
	oai := OpenAITools()
	if len(oai) != len(specs) {
		t.Fatalf("OpenAITools length mismatch: %d != %d", len(oai), len(specs))
	}
	anth := AnthropicTools()
	if len(anth) != len(specs) {
		t.Fatalf("AnthropicTools length mismatch: %d != %d", len(anth), len(specs))
	}
}

func TestExecuteAndTopup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/account/topup" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pack":         r.URL.Query().Get("pack"),
				"checkout_url": "https://checkout.stripe.com/c/pay/test",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":   true,
			"path": r.URL.Path,
		})
	}))
	defer srv.Close()

	c, err := client.New("omk_test_key")
	if err != nil {
		t.Fatalf("client.New failed: %v", err)
	}
	c.BaseURL = srv.URL

	tk := &Toolkit{
		Client:  c,
		BaseURL: srv.URL,
		APIKey:  "omk_test_key",
		HTTP:    srv.Client(),
	}

	out, err := tk.Execute(context.Background(), "suprsonic_search", `{"query":"suprsonic"}`)
	if err != nil {
		t.Fatalf("Execute suprsonic_search failed: %v", err)
	}
	if !strings.Contains(out, `"ok":true`) {
		t.Fatalf("unexpected Execute output: %s", out)
	}

	if _, err := tk.Execute(context.Background(), "suprsonic_unknown", `{}`); err == nil {
		t.Fatal("expected error for unknown tool")
	}

	topup, err := tk.Topup(context.Background(), "starter_500")
	if err != nil {
		t.Fatalf("Topup failed: %v", err)
	}
	if topup["pack"] != "starter_500" {
		t.Fatalf("expected starter_500, got %v", topup["pack"])
	}
}
