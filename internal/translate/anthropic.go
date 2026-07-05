package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	anthropicVersion   = "2023-06-01"
	anthropicMaxTokens = 8192
)

type anthropicProvider struct {
	key   string
	url   string
	model string
}

func newAnthropic(key, base, model string) *anthropicProvider {
	return &anthropicProvider{
		key:   key,
		url:   strings.TrimSuffix(base, "/") + "/v1/messages",
		model: model,
	}
}

func (p *anthropicProvider) Name() string  { return "anthropic" }
func (p *anthropicProvider) Model() string { return p.model }

type anthropicRequest struct {
	Model     string        `json:"model"`
	MaxTokens int           `json:"max_tokens"`
	System    string        `json:"system"`
	Messages  []chatMessage `json:"messages"`
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StopReason string    `json:"stop_reason"`
	Error      *apiError `json:"error"`
}

func (p *anthropicProvider) Translate(ctx context.Context, req Request) (string, error) {
	payload, err := json.Marshal(anthropicRequest{
		Model:     p.model,
		MaxTokens: anthropicMaxTokens,
		System:    systemPrompt(req.TargetLang),
		Messages: []chatMessage{
			{Role: "user", Content: userPrompt(req.Context, req.Source)},
		},
	})
	if err != nil {
		return "", fmt.Errorf("error encoding request: %w", err)
	}

	resp, err := doWithRetry(ctx, func() (*http.Request, error) {
		hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("error creating anthropic request: %w", err)
		}
		hr.Header.Set("Content-Type", "application/json")
		hr.Header.Set("x-api-key", p.key)
		hr.Header.Set("anthropic-version", anthropicVersion)
		return hr, nil
	})
	if err != nil {
		return "", fmt.Errorf("anthropic request failed: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return "", fmt.Errorf("error reading anthropic response: %w", err)
	}
	var out anthropicResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("error decoding anthropic response (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		if out.Error != nil && out.Error.Message != "" {
			return "", fmt.Errorf("anthropic API error (HTTP %d): %s", resp.StatusCode, out.Error.Message)
		}
		return "", fmt.Errorf("anthropic API error: HTTP %d", resp.StatusCode)
	}
	switch out.StopReason {
	case "max_tokens":
		return "", fmt.Errorf("anthropic translation truncated (stop_reason=max_tokens)")
	case "refusal":
		return "", fmt.Errorf("anthropic refused to translate this section")
	}
	var b strings.Builder
	for _, block := range out.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("anthropic API returned no text content")
	}
	return b.String(), nil
}
