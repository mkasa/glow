package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const azureAPIVersion = "2024-10-21"

// openAIProvider speaks the chat-completions wire format, which covers both
// OpenAI and Azure OpenAI (they differ only in URL shape and auth header).
type openAIProvider struct {
	name    string
	key     string
	url     string // full chat-completions endpoint URL
	model   string
	isAzure bool
}

func newOpenAI(key, base, model string) *openAIProvider {
	return &openAIProvider{
		name:  "openai",
		key:   key,
		url:   chatCompletionsURL(base),
		model: model,
	}
}

// chatCompletionsURL derives the chat-completions endpoint from a base URL,
// tolerating the several shapes people configure: a bare host
// (https://api.openai.com), an SDK-style base that already includes the
// version path (http://127.0.0.1:8000/v1, the OpenAI/vLLM convention), or the
// full endpoint. This avoids emitting a doubled ".../v1/v1/chat/completions".
func chatCompletionsURL(base string) string {
	b := strings.TrimSuffix(base, "/")
	switch {
	case strings.HasSuffix(b, "/chat/completions"):
		return b
	case strings.HasSuffix(b, "/v1"):
		return b + "/chat/completions"
	default:
		return b + "/v1/chat/completions"
	}
}

func newAzureOpenAI(key, endpoint, deployment string) *openAIProvider {
	return &openAIProvider{
		name: "azure",
		key:  key,
		url: fmt.Sprintf("%s/openai/deployments/%s/chat/completions?api-version=%s",
			strings.TrimSuffix(endpoint, "/"), url.PathEscape(deployment), azureAPIVersion),
		model:   deployment,
		isAzure: true,
	}
}

func (p *openAIProvider) Name() string  { return p.name }
func (p *openAIProvider) Model() string { return p.model }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model,omitempty"` // omitted for Azure (it's in the URL)
	Messages []chatMessage `json:"messages"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *apiError `json:"error"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

func (p *openAIProvider) Translate(ctx context.Context, req Request) (string, error) {
	body := chatRequest{
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt(req.TargetLang)},
			{Role: "user", Content: userPrompt(req.Context, req.Source)},
		},
	}
	if !p.isAzure {
		body.Model = p.model
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("error encoding request: %w", err)
	}

	resp, err := doWithRetry(ctx, func() (*http.Request, error) {
		hr, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("error creating %s request: %w", p.name, err)
		}
		hr.Header.Set("Content-Type", "application/json")
		if p.isAzure {
			hr.Header.Set("api-key", p.key)
		} else {
			hr.Header.Set("Authorization", "Bearer "+p.key)
		}
		return hr, nil
	})
	if err != nil {
		return "", fmt.Errorf("%s request failed: %w", p.name, err)
	}
	defer resp.Body.Close() //nolint:errcheck

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return "", fmt.Errorf("error reading %s response: %w", p.name, err)
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("error decoding %s response (HTTP %d): %w", p.name, resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		if out.Error != nil && out.Error.Message != "" {
			return "", fmt.Errorf("%s API error (HTTP %d): %s", p.name, resp.StatusCode, out.Error.Message)
		}
		return "", fmt.Errorf("%s API error: HTTP %d", p.name, resp.StatusCode)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s API returned no choices", p.name)
	}
	choice := out.Choices[0]
	if choice.FinishReason == "length" {
		return "", fmt.Errorf("%s translation truncated (finish_reason=length)", p.name)
	}
	return choice.Message.Content, nil
}
