package translate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testRequest() Request {
	return Request{Context: "Earlier text.", Source: "Hello world.", TargetLang: "ja"}
}

func TestOpenAITranslate(t *testing.T) {
	var got struct {
		Model    string        `json:"model"`
		Messages []chatMessage `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-key" {
			t.Errorf("Authorization = %q", auth)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"こんにちは世界。"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	p := newOpenAI("test-key", srv.URL, "gpt-4o-mini")
	out, err := p.Translate(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	if out != "こんにちは世界。" {
		t.Errorf("out = %q", out)
	}
	if got.Model != "gpt-4o-mini" {
		t.Errorf("model = %q", got.Model)
	}
	if len(got.Messages) != 2 || got.Messages[0].Role != "system" || got.Messages[1].Role != "user" {
		t.Fatalf("messages = %+v", got.Messages)
	}
	if !strings.Contains(got.Messages[0].Content, `"ja"`) {
		t.Error("system prompt missing target language")
	}
	if !strings.Contains(got.Messages[1].Content, "<source>\nHello world.\n</source>") {
		t.Errorf("user prompt missing source: %q", got.Messages[1].Content)
	}
	if !strings.Contains(got.Messages[1].Content, "<context>\nEarlier text.\n</context>") {
		t.Errorf("user prompt missing context: %q", got.Messages[1].Content)
	}
}

func TestChatCompletionsURL(t *testing.T) {
	cases := map[string]string{
		"https://api.openai.com":                    "https://api.openai.com/v1/chat/completions",
		"https://api.openai.com/":                   "https://api.openai.com/v1/chat/completions",
		"http://127.0.0.1:8000/v1":                  "http://127.0.0.1:8000/v1/chat/completions",
		"http://127.0.0.1:8000/v1/":                 "http://127.0.0.1:8000/v1/chat/completions",
		"http://127.0.0.1:8000/v1/chat/completions": "http://127.0.0.1:8000/v1/chat/completions",
	}
	for base, want := range cases {
		if got := chatCompletionsURL(base); got != want {
			t.Errorf("chatCompletionsURL(%q) = %q, want %q", base, got, want)
		}
	}
}

func TestAzureTranslate(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/openai/deployments/my-deploy/chat/completions"
		if r.URL.Path != wantPath {
			t.Errorf("path = %q, want %q", r.URL.Path, wantPath)
		}
		if v := r.URL.Query().Get("api-version"); v != azureAPIVersion {
			t.Errorf("api-version = %q", v)
		}
		if k := r.Header.Get("api-key"); k != "azure-key" {
			t.Errorf("api-key header = %q", k)
		}
		if a := r.Header.Get("Authorization"); a != "" {
			t.Errorf("unexpected Authorization header %q", a)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"訳文"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	p := newAzureOpenAI("azure-key", srv.URL, "my-deploy")
	out, err := p.Translate(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	if out != "訳文" {
		t.Errorf("out = %q", out)
	}
	if _, hasModel := gotBody["model"]; hasModel {
		t.Error("Azure request body should omit model (it's in the URL)")
	}
}

func TestAnthropicTranslate(t *testing.T) {
	var got anthropicRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if k := r.Header.Get("x-api-key"); k != "ant-key" {
			t.Errorf("x-api-key = %q", k)
		}
		if v := r.Header.Get("anthropic-version"); v != anthropicVersion {
			t.Errorf("anthropic-version = %q", v)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"こん"},{"type":"text","text":"にちは"}],"stop_reason":"end_turn"}`)
	}))
	defer srv.Close()

	p := newAnthropic("ant-key", srv.URL, "claude-opus-4-8")
	out, err := p.Translate(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	if out != "こんにちは" {
		t.Errorf("multi-block concatenation failed: %q", out)
	}
	if got.Model != "claude-opus-4-8" {
		t.Errorf("model = %q", got.Model)
	}
	if got.MaxTokens != anthropicMaxTokens {
		t.Errorf("max_tokens = %d", got.MaxTokens)
	}
	if got.System == "" || len(got.Messages) != 1 || got.Messages[0].Role != "user" {
		t.Errorf("prompt shape wrong: system=%q messages=%+v", got.System, got.Messages)
	}
}

func TestAnthropicMaxTokensStop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"partial"}],"stop_reason":"max_tokens"}`)
	}))
	defer srv.Close()

	p := newAnthropic("k", srv.URL, "m")
	if _, err := p.Translate(context.Background(), testRequest()); err == nil ||
		!strings.Contains(err.Error(), "truncated") {
		t.Errorf("want truncation error, got %v", err)
	}
}

func TestErrorEnvelopes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key","type":"authentication_error"}}`)
	}))
	defer srv.Close()

	for _, p := range []Provider{
		newOpenAI("k", srv.URL, "m"),
		newAnthropic("k", srv.URL, "m"),
	} {
		_, err := p.Translate(context.Background(), testRequest())
		if err == nil || !strings.Contains(err.Error(), "bad key") {
			t.Errorf("%s: want API error message surfaced, got %v", p.Name(), err)
		}
	}
}

func TestRetryOn429(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	p := newOpenAI("k", srv.URL, "m")
	out, err := p.Translate(context.Background(), testRequest())
	if err != nil {
		t.Fatalf("Translate after retry: %v", err)
	}
	if out != "ok" || calls != 2 {
		t.Errorf("out=%q calls=%d", out, calls)
	}
}

func TestNewFromEnv(t *testing.T) {
	clear := func() {
		for _, k := range []string{
			"AZURE_OPENAI_API_KEY", "AZURE_OPENAI_ENDPOINT", "AZURE_OPENAI_API_BASE", "AZURE_MODEL",
			"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_API_BASE", "OPENAI_MODEL",
			"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL",
		} {
			t.Setenv(k, "")
		}
	}

	t.Run("no credentials", func(t *testing.T) {
		clear()
		if _, err := NewFromEnv(Overrides{}); err != ErrNoCredentials {
			t.Errorf("want ErrNoCredentials, got %v", err)
		}
	})

	t.Run("azure wins over openai", func(t *testing.T) {
		clear()
		t.Setenv("AZURE_OPENAI_API_KEY", "ak")
		t.Setenv("AZURE_OPENAI_ENDPOINT", "https://x.openai.azure.com")
		t.Setenv("AZURE_MODEL", "dep")
		t.Setenv("OPENAI_API_KEY", "ok")
		p, err := NewFromEnv(Overrides{})
		if err != nil || p.Name() != "azure" {
			t.Errorf("p=%v err=%v", p, err)
		}
	})

	t.Run("azure via API_BASE alias", func(t *testing.T) {
		clear()
		t.Setenv("AZURE_OPENAI_API_KEY", "ak")
		t.Setenv("AZURE_OPENAI_API_BASE", "https://x.openai.azure.com")
		t.Setenv("AZURE_MODEL", "dep")
		if _, err := NewFromEnv(Overrides{}); err != nil {
			t.Errorf("err=%v", err)
		}
	})

	t.Run("azure missing model errors", func(t *testing.T) {
		clear()
		t.Setenv("AZURE_OPENAI_API_KEY", "ak")
		t.Setenv("AZURE_OPENAI_ENDPOINT", "https://x.openai.azure.com")
		if _, err := NewFromEnv(Overrides{}); err == nil || !strings.Contains(err.Error(), "AZURE_MODEL") {
			t.Errorf("want AZURE_MODEL error, got %v", err)
		}
	})

	t.Run("openai fallback with default model", func(t *testing.T) {
		clear()
		t.Setenv("OPENAI_API_KEY", "ok")
		p, err := NewFromEnv(Overrides{})
		if err != nil || p.Name() != "openai" || p.Model() != "gpt-4o-mini" {
			t.Errorf("p=%v err=%v", p, err)
		}
	})

	t.Run("anthropic fallback", func(t *testing.T) {
		clear()
		t.Setenv("ANTHROPIC_API_KEY", "ak")
		p, err := NewFromEnv(Overrides{})
		if err != nil || p.Name() != "anthropic" || p.Model() != "claude-opus-4-8" {
			t.Errorf("p=%v err=%v", p, err)
		}
	})

	t.Run("explicit provider overrides order", func(t *testing.T) {
		clear()
		t.Setenv("AZURE_OPENAI_API_KEY", "ak")
		t.Setenv("AZURE_OPENAI_ENDPOINT", "e")
		t.Setenv("AZURE_MODEL", "d")
		t.Setenv("ANTHROPIC_API_KEY", "k")
		p, err := NewFromEnv(Overrides{Provider: "anthropic"})
		if err != nil || p.Name() != "anthropic" {
			t.Errorf("p=%v err=%v", p, err)
		}
	})

	t.Run("explicit provider missing creds errors", func(t *testing.T) {
		clear()
		t.Setenv("ANTHROPIC_API_KEY", "k")
		if _, err := NewFromEnv(Overrides{Provider: "openai"}); err == nil ||
			!strings.Contains(err.Error(), "OPENAI_API_KEY") {
			t.Errorf("want OPENAI_API_KEY error, got %v", err)
		}
	})

	t.Run("model override wins", func(t *testing.T) {
		clear()
		t.Setenv("OPENAI_API_KEY", "ok")
		t.Setenv("OPENAI_MODEL", "gpt-4o")
		p, err := NewFromEnv(Overrides{Model: "my-model"})
		if err != nil || p.Model() != "my-model" {
			t.Errorf("p=%v err=%v", p, err)
		}
	})

	t.Run("unknown provider errors", func(t *testing.T) {
		clear()
		if _, err := NewFromEnv(Overrides{Provider: "gemini"}); err == nil {
			t.Error("want error for unknown provider")
		}
	})
}
