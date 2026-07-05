package translate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// ErrNoCredentials means no LLM provider is configured in the environment.
var ErrNoCredentials = errors.New(
	"no LLM credentials found; set AZURE_OPENAI_API_KEY, OPENAI_API_KEY, or ANTHROPIC_API_KEY")

// Request is one translation call.
type Request struct {
	Context    string // preceding original markdown, already truncated
	Source     string // the markdown segment to translate
	TargetLang string // locale code, e.g. "ja", "ja_JP", "en_US"
}

// Provider translates markdown segments via an LLM API.
type Provider interface {
	Name() string
	Model() string
	Translate(ctx context.Context, req Request) (string, error)
}

// Overrides carries glow-level settings that take precedence over the
// provider-standard environment variables.
type Overrides struct {
	Provider string // GLOW_LLM_PROVIDER: "azure", "openai", or "anthropic"
	Model    string // GLOW_LLM_MODEL: overrides any per-provider model var
}

var httpClient = &http.Client{Timeout: 120 * time.Second}

func envOr(def string, keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return def
}

// NewFromEnv picks a provider from the environment: an explicit
// GLOW_LLM_PROVIDER wins; otherwise the first of Azure OpenAI, OpenAI,
// Anthropic with credentials configured is used.
func NewFromEnv(o Overrides) (Provider, error) {
	if o.Provider != "" {
		switch strings.ToLower(o.Provider) {
		case "azure":
			return newAzureFromEnv(o)
		case "openai":
			return newOpenAIFromEnv(o)
		case "anthropic":
			return newAnthropicFromEnv(o)
		default:
			return nil, fmt.Errorf("unknown GLOW_LLM_PROVIDER %q (want azure, openai, or anthropic)", o.Provider)
		}
	}
	if os.Getenv("AZURE_OPENAI_API_KEY") != "" {
		return newAzureFromEnv(o)
	}
	if os.Getenv("OPENAI_API_KEY") != "" {
		return newOpenAIFromEnv(o)
	}
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		return newAnthropicFromEnv(o)
	}
	return nil, ErrNoCredentials
}

func newAzureFromEnv(o Overrides) (Provider, error) {
	key := os.Getenv("AZURE_OPENAI_API_KEY")
	if key == "" {
		return nil, errors.New("AZURE_OPENAI_API_KEY is not set")
	}
	endpoint := envOr("", "AZURE_OPENAI_ENDPOINT", "AZURE_OPENAI_API_BASE")
	if endpoint == "" {
		return nil, errors.New("AZURE_OPENAI_ENDPOINT (or AZURE_OPENAI_API_BASE) is not set")
	}
	model := o.Model
	if model == "" {
		model = os.Getenv("AZURE_MODEL")
	}
	if model == "" {
		return nil, errors.New("AZURE_MODEL (the deployment name) is not set")
	}
	return newAzureOpenAI(key, endpoint, model), nil
}

func newOpenAIFromEnv(o Overrides) (Provider, error) {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		return nil, errors.New("OPENAI_API_KEY is not set")
	}
	base := envOr("https://api.openai.com", "OPENAI_BASE_URL", "OPENAI_API_BASE")
	model := o.Model
	if model == "" {
		model = envOr("gpt-4o-mini", "OPENAI_MODEL")
	}
	return newOpenAI(key, base, model), nil
}

func newAnthropicFromEnv(o Overrides) (Provider, error) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is not set")
	}
	base := envOr("https://api.anthropic.com", "ANTHROPIC_BASE_URL")
	model := o.Model
	if model == "" {
		model = envOr("claude-opus-4-8", "ANTHROPIC_MODEL")
	}
	return newAnthropic(key, base, model), nil
}

// retryable reports whether an HTTP status is worth one retry.
func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status >= 500
}

// doWithRetry performs the request built by build, retrying once with a
// short backoff on 429/5xx responses and transport errors. build must
// return a fresh request each call (bodies are single-use).
func doWithRetry(ctx context.Context, build func() (*http.Request, error)) (*http.Response, error) {
	const backoff = 2 * time.Second
	var lastErr error
	for attempt := range 2 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("request canceled: %w", ctx.Err())
			case <-time.After(backoff):
			}
		}
		req, err := build()
		if err != nil {
			return nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if retryable(resp.StatusCode) && attempt == 0 {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		return resp, nil
	}
	return nil, lastErr
}
