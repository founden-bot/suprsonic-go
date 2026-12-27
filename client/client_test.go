package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScrapeAndEnrichCompany(t *testing.T) {
	var paths []string
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer omk_test" {
			t.Errorf("unexpected auth header: %q", got)
		}
		paths = append(paths, r.URL.Path)
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		bodies = append(bodies, m)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"ok":true}}`))
	}))
	defer srv.Close()

	c := &Client{APIKey: "omk_test", BaseURL: srv.URL, HTTPClient: srv.Client()}
	ctx := context.Background()

	if _, err := c.Scrape(ctx, "https://example.com", nil); err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if _, err := c.EnrichCompany(ctx, "https://www.stripe.com/pricing"); err != nil {
		t.Fatalf("EnrichCompany failed: %v", err)
	}
	if len(paths) != 2 || paths[0] != "/v1/scrape" || paths[1] != "/v1/companies/find" {
		t.Fatalf("unexpected paths: %v", paths)
	}
	if bodies[1]["domain"] != "stripe.com" {
		t.Fatalf("expected normalized domain stripe.com, got %v", bodies[1]["domain"])
	}
}

func TestPaymentRequiredIncludesOutOfCreditsLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"detail":"Insufficient credits"}`))
	}))
	defer srv.Close()

	c := &Client{APIKey: "omk_test", BaseURL: srv.URL, HTTPClient: srv.Client()}
	_, err := c.VerifyEmail(context.Background(), "hello@stripe.com")
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("expected 402 APIError, got %v", err)
	}
	if !strings.Contains(apiErr.Error(), "utm_campaign=out_of_credits") {
		t.Fatalf("expected out_of_credits pack URL in error, got %q", apiErr.Error())
	}
}
