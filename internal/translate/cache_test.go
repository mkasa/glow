package translate

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCacheKeyStability(t *testing.T) {
	k1 := CacheKey("gpt-4o-mini", "ja", "context", "source")
	k2 := CacheKey("gpt-4o-mini", "ja", "context", "source")
	if k1 != k2 {
		t.Error("CacheKey not deterministic")
	}
	if len(k1) != 64 {
		t.Errorf("CacheKey length = %d, want 64 hex chars", len(k1))
	}

	// NUL framing: shifting bytes across field boundaries must change the key.
	if CacheKey("m", "ja", "ab", "c") == CacheKey("m", "ja", "a", "bc") {
		t.Error("field boundary ambiguity in CacheKey")
	}
	if CacheKey("m", "ja", "", "x") == CacheKey("m", "j", "a", "x") {
		t.Error("field boundary ambiguity in CacheKey")
	}
}

func TestTruncateContext(t *testing.T) {
	if got := TruncateContext("short"); got != "short" {
		t.Errorf("short context modified: %q", got)
	}
	long := strings.Repeat("あ", maxContextBytes) // 3 bytes per rune
	got := TruncateContext(long)
	if len(got) > maxContextBytes {
		t.Errorf("truncated context too long: %d bytes", len(got))
	}
	for _, r := range got {
		if r != 'あ' {
			t.Errorf("rune boundary violated, got rune %q", r)
		}
	}
}

func TestCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translate.db")
	c, err := OpenCache(path)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	defer c.Close() //nolint:errcheck

	key := CacheKey("model", "ja", "ctx", "Hello")

	if _, ok, err := c.Get(key); err != nil || ok {
		t.Fatalf("Get on empty cache = ok=%v err=%v", ok, err)
	}
	if err := c.Put(key, "model", "ja", "こんにちは"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok, err := c.Get(key)
	if err != nil || !ok || got != "こんにちは" {
		t.Fatalf("Get after Put = %q ok=%v err=%v", got, ok, err)
	}

	// Overwrite is allowed.
	if err := c.Put(key, "model", "ja", "やあ"); err != nil {
		t.Fatalf("Put overwrite: %v", err)
	}
	if got, _, _ := c.Get(key); got != "やあ" {
		t.Errorf("overwrite failed, got %q", got)
	}

	// Reopen: data persists.
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	c2, err := OpenCache(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer c2.Close() //nolint:errcheck
	if got, ok, _ := c2.Get(key); !ok || got != "やあ" {
		t.Errorf("persistence failed, got %q ok=%v", got, ok)
	}
}

func TestNilCacheIsSafe(t *testing.T) {
	var c *Cache
	if _, ok, err := c.Get("k"); ok || err != nil {
		t.Error("nil cache Get should no-op")
	}
	if err := c.Put("k", "m", "ja", "v"); err != nil {
		t.Error("nil cache Put should no-op")
	}
	if err := c.Close(); err != nil {
		t.Error("nil cache Close should no-op")
	}
}
