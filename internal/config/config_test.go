package config_test

import (
	"math"
	"testing"
	"time"

	"github.com/Altafhossain72/go-catalog-crawler/internal/config"
)

func TestConfigValidateRejectsBadInputs(t *testing.T) {
	base := func() config.Config {
		c := config.DefaultConfig()
		c.Mode = "http"
		return c
	}

	cases := []struct {
		name string
		mod  func(*config.Config)
	}{
		{"nan rate", func(c *config.Config) { c.RatePerSecond = math.NaN() }},
		{"inf rate", func(c *config.Config) { c.RatePerSecond = math.Inf(1) }},
		{"nan cb rate", func(c *config.Config) { c.CBFailureRate = math.NaN() }},
		{"loopback suffix bypass", func(c *config.Config) { c.BaseURL = "http://127.0.0.1.evil.com" }},
		{"embedded creds", func(c *config.Config) { c.BaseURL = "https://user:pass@www.adidas.jp" }},
		{"plain http public", func(c *config.Config) { c.BaseURL = "http://www.adidas.jp" }},
		{"same wal and dlq", func(c *config.Config) { c.DLQPath = c.StateWAL }},
		{"tight lease", func(c *config.Config) { c.RequestTimeout = 15 * time.Second; c.LeaseTTL = 10 * time.Second }},
		{"no taxonomies", func(c *config.Config) { c.SeedTaxonomies = nil }},
		{"bad reviews per page", func(c *config.Config) { c.ReviewsPerPage = 0 }},
		{"replay missing input", func(c *config.Config) { c.Mode = "replay"; c.InputJSONL = "" }},
		{"target out of brief", func(c *config.Config) { c.TargetMin = 50 }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			tc.mod(&c)
			if err := c.Validate(); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestConfigNormalizeModeCase(t *testing.T) {
	c := config.DefaultConfig()
	c.Mode = "  HTTP  "
	if err := c.Validate(); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if c.Mode != "http" {
		t.Fatalf("expected normalized mode 'http', got %q", c.Mode)
	}
}
