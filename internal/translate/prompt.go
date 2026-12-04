package translate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"unicode/utf8"
)

// maxContextBytes caps how much preceding document text is sent with each
// request. The cache key hashes the context exactly as truncated here.
const maxContextBytes = 6000

// TruncateContext returns the trailing portion of context that fits in
// maxContextBytes, cut at a rune boundary.
func TruncateContext(context string) string {
	if len(context) <= maxContextBytes {
		return context
	}
	cut := len(context) - maxContextBytes
	for cut < len(context) && !utf8.RuneStart(context[cut]) {
		cut++
	}
	return context[cut:]
}

// CacheKey identifies one translation result: the same model, target
// language, (truncated) context, and source always map to the same key.
// NUL separators prevent field-boundary ambiguity.
func CacheKey(model, targetLang, context, source string) string {
	h := sha256.New()
	_, _ = io.WriteString(h, model)
	h.Write([]byte{0})
	_, _ = io.WriteString(h, targetLang)
	h.Write([]byte{0})
	_, _ = io.WriteString(h, context)
	h.Write([]byte{0})
	_, _ = io.WriteString(h, source)
	return hex.EncodeToString(h.Sum(nil))
}

func systemPrompt(targetLang string) string {
	return fmt.Sprintf(`You are a professional translator. Translate Markdown into the target language identified by the locale code %q (e.g. "ja" = Japanese, "en_US" = American English).
Rules:
- Output ONLY the translated Markdown of the source section — no preamble, no explanations, and do not wrap the output in code fences.
- Preserve Markdown structure exactly: heading levels, list markers and numbering, emphasis, tables, images; translate link text but never change URLs.
- Never translate or alter inline code, code blocks, commands, file paths, or identifiers.
- Preserve the source's line-break style where practical.`, targetLang)
}

func userPrompt(context, source string) string {
	if context == "" {
		return fmt.Sprintf("Translate the following Markdown section:\n<source>\n%s\n</source>", source)
	}
	return fmt.Sprintf(`<context>
%s
</context>
The context above is earlier text from the same document, provided only for terminology and consistency. Do not translate or repeat it.

Translate the following Markdown section:
<source>
%s
</source>`, context, source)
}
