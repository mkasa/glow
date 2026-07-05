package translate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	gap "github.com/muesli/go-app-paths"

	// Pure-Go SQLite driver (no cgo), registered as "sqlite".
	_ "modernc.org/sqlite"
)

// Cache stores translation results keyed by CacheKey. All methods are safe
// to call on a nil receiver (they no-op), so a failed cache open degrades to
// translating without a cache.
type Cache struct {
	db *sql.DB
}

// DefaultCachePath returns the SQLite database location under the user's
// glow cache directory (the same scope the debug log uses).
func DefaultCachePath() (string, error) {
	scope := gap.NewScope(gap.User, "glow")
	dir, err := scope.CacheDir()
	if err != nil {
		return "", fmt.Errorf("error finding cache dir: %w", err)
	}
	return filepath.Join(dir, "translate.db"), nil
}

// OpenCache opens (creating if necessary) the translation cache at path.
func OpenCache(path string) (*Cache, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("error creating cache dir: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("error opening translation cache: %w", err)
	}
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("error configuring translation cache: %w", err)
		}
	}
	const schema = `
CREATE TABLE IF NOT EXISTS translations (
    key         TEXT PRIMARY KEY,
    model       TEXT NOT NULL,
    target_lang TEXT NOT NULL,
    target_str  TEXT NOT NULL,
    created_at  INTEGER NOT NULL
);`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("error creating translation cache schema: %w", err)
	}
	return &Cache{db: db}, nil
}

// Get returns the cached translation for key, if any.
func (c *Cache) Get(key string) (string, bool, error) {
	if c == nil || c.db == nil {
		return "", false, nil
	}
	var target string
	err := c.db.QueryRowContext(context.Background(),
		"SELECT target_str FROM translations WHERE key = ?", key).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("error reading translation cache: %w", err)
	}
	return target, true, nil
}

// Put stores a translation result, replacing any previous value for key.
func (c *Cache) Put(key, model, targetLang, target string) error {
	if c == nil || c.db == nil {
		return nil
	}
	_, err := c.db.ExecContext(context.Background(),
		"INSERT OR REPLACE INTO translations (key, model, target_lang, target_str, created_at) VALUES (?, ?, ?, ?, ?)",
		key, model, targetLang, target, time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("error writing translation cache: %w", err)
	}
	return nil
}

// Close closes the underlying database.
func (c *Cache) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	if err := c.db.Close(); err != nil {
		return fmt.Errorf("error closing translation cache: %w", err)
	}
	return nil
}
