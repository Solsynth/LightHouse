package config

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPostClassificationDefaults(t *testing.T) {
	cfg := &Config{}
	applyDefaults(cfg)
	classifier := cfg.Posts.Classification
	if classifier.Interval != "10m" {
		t.Errorf("interval = %q, want 10m", classifier.Interval)
	}
	if classifier.Timeout != "30s" {
		t.Errorf("timeout = %q, want 30s", classifier.Timeout)
	}
	if classifier.LookbackDays != 45 {
		t.Errorf("lookbackDays = %d, want 45", classifier.LookbackDays)
	}
	if classifier.MaxCategories != 3 {
		t.Errorf("maxCategories = %d, want 3", classifier.MaxCategories)
	}
	if classifier.ConfidenceThreshold != 0.4 {
		t.Errorf("confidenceThreshold = %v, want 0.4", classifier.ConfidenceThreshold)
	}
}

func TestValidatePostClassificationRequiresConfiguredAgent(t *testing.T) {
	full := &Config{}
	applyDefaults(full)
	classifier := full.Posts.Classification
	classifier.Enabled = true

	if err := validatePostClassification(&classifier); err == nil || !strings.Contains(err.Error(), "agentId") {
		t.Fatalf("error = %v, want a missing agentId error", err)
	}
	// accountId is optional now: Persona skips billing when it is empty.
	classifier.AgentID = "post-classifier"
	if err := validatePostClassification(&classifier); err != nil {
		t.Fatalf("error = %v, want an omitted accountId to be accepted", err)
	}
	classifier.AccountID = "not-a-uuid"
	if err := validatePostClassification(&classifier); err == nil || !strings.Contains(err.Error(), "UUID") {
		t.Fatalf("error = %v, want a UUID error", err)
	}
}

func TestValidatePostClassificationAcceptsValidConfig(t *testing.T) {
	full := &Config{}
	applyDefaults(full)
	classifier := full.Posts.Classification
	classifier.Enabled = true
	classifier.AgentID = "post-classifier"
	classifier.AccountID = uuid.NewString()
	if err := validatePostClassification(&classifier); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestValidatePostClassificationRejectsUnboundedValues(t *testing.T) {
	base := &Config{}
	applyDefaults(base)
	classifier := base.Posts.Classification
	classifier.Enabled = true
	classifier.AgentID = "post-classifier"
	classifier.AccountID = uuid.NewString()

	cases := []struct {
		name   string
		change func(*PostClassificationConfig)
		want   string
	}{
		{"interval", func(c *PostClassificationConfig) { c.Interval = "soon" }, "interval"},
		{"timeout", func(c *PostClassificationConfig) { c.Timeout = "0s" }, "timeout"},
		{"lookback", func(c *PostClassificationConfig) { c.LookbackDays = -1 }, "lookbackDays"},
		{"batch", func(c *PostClassificationConfig) { c.BatchSize = 1000 }, "batchSize"},
		{"concurrency", func(c *PostClassificationConfig) { c.Concurrency = 20 }, "concurrency"},
		{"categories", func(c *PostClassificationConfig) { c.MaxCategories = 20 }, "maxCategories"},
		{"content", func(c *PostClassificationConfig) { c.MaxContentChars = 10 }, "maxContentChars"},
		{"confidence", func(c *PostClassificationConfig) { c.ConfidenceThreshold = 2 }, "confidenceThreshold"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := classifier
			tc.change(&value)
			if err := validatePostClassification(&value); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one mentioning %q", err, tc.want)
			}
		})
	}
}

func TestPostSignalDefaults(t *testing.T) {
	cfg := &Config{}
	applyDefaults(cfg)
	signals := cfg.Posts.Signals
	if signals.Interval != "15m" {
		t.Errorf("interval = %q, want 15m", signals.Interval)
	}
	if signals.Timeout != "30s" {
		t.Errorf("timeout = %q, want 30s", signals.Timeout)
	}
	if signals.LookbackDays != 30 {
		t.Errorf("lookbackDays = %d, want 30", signals.LookbackDays)
	}
	if signals.BatchSize != 50 {
		t.Errorf("batchSize = %d, want 50", signals.BatchSize)
	}
	if signals.Concurrency != 2 {
		t.Errorf("concurrency = %d, want 2", signals.Concurrency)
	}
}

func TestValidatePostSignalsRequiresConfiguredAgent(t *testing.T) {
	full := &Config{}
	applyDefaults(full)
	signals := full.Posts.Signals
	signals.Enabled = true

	if err := validatePostSignals(&signals); err == nil || !strings.Contains(err.Error(), "agentId") {
		t.Fatalf("error = %v, want a missing agentId error", err)
	}
	// accountId is optional: Persona skips billing when it is empty.
	signals.AgentID = "post-signals"
	if err := validatePostSignals(&signals); err != nil {
		t.Fatalf("error = %v, want an omitted accountId to be accepted", err)
	}
	signals.AccountID = "not-a-uuid"
	if err := validatePostSignals(&signals); err == nil || !strings.Contains(err.Error(), "UUID") {
		t.Fatalf("error = %v, want a UUID error", err)
	}
}

func TestValidatePostSignalsRejectsUnboundedValues(t *testing.T) {
	base := &Config{}
	applyDefaults(base)
	signals := base.Posts.Signals
	signals.Enabled = true
	signals.AgentID = "post-signals"

	cases := []struct {
		name   string
		change func(*PostSignalConfig)
		want   string
	}{
		{"interval", func(c *PostSignalConfig) { c.Interval = "soon" }, "interval"},
		{"timeout", func(c *PostSignalConfig) { c.Timeout = "0s" }, "timeout"},
		{"lookback", func(c *PostSignalConfig) { c.LookbackDays = -1 }, "lookbackDays"},
		{"batch", func(c *PostSignalConfig) { c.BatchSize = 1000 }, "batchSize"},
		{"concurrency", func(c *PostSignalConfig) { c.Concurrency = 20 }, "concurrency"},
		{"content", func(c *PostSignalConfig) { c.MaxContentChars = 10 }, "maxContentChars"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := signals
			tc.change(&value)
			if err := validatePostSignals(&value); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want one mentioning %q", err, tc.want)
			}
		})
	}
}
