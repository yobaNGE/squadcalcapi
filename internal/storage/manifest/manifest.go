package manifest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Entry struct {
	ResourceKey   string    `json:"resource_key"`
	ResourceType  string    `json:"resource_type"`
	LastSuccessAt time.Time `json:"last_success_at,omitempty"`
	LastAttemptAt time.Time `json:"last_attempt_at,omitempty"`
	LastStatus    string    `json:"last_status,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	Size          int64     `json:"size,omitempty"`
}

type File struct {
	Entries map[string]Entry `json:"entries"`
}

type Store struct {
	path string
	mu   sync.RWMutex
	data File
}

func New(path string) *Store {
	return &Store{
		path: path,
		data: File{Entries: make(map[string]Entry)},
	}
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.data = File{Entries: make(map[string]Entry)}
			return nil
		}
		return fmt.Errorf("read manifest: %w", err)
	}

	var decoded File
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("decode manifest: %w", err)
	}
	if decoded.Entries == nil {
		decoded.Entries = make(map[string]Entry)
	}
	s.data = decoded
	return nil
}

func (s *Store) Snapshot() File {
	s.mu.RLock()
	defer s.mu.RUnlock()

	copied := File{Entries: make(map[string]Entry, len(s.data.Entries))}
	for key, value := range s.data.Entries {
		copied.Entries[key] = value
	}
	return copied
}

func (s *Store) Upsert(ctx context.Context, entry Entry) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.data.Entries[entry.ResourceKey] = entry
	return s.flushLocked()
}

func (s *Store) Get(resourceKey string) (Entry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entry, ok := s.data.Entries[resourceKey]
	return entry, ok
}

func (s *Store) flushLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create manifest dir: %w", err)
	}

	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}

	temp, err := os.CreateTemp(dir, ".manifest-*")
	if err != nil {
		return fmt.Errorf("create temp manifest: %w", err)
	}
	tempName := temp.Name()
	cleanup := true
	defer func() {
		_ = temp.Close()
		if cleanup {
			_ = os.Remove(tempName)
		}
	}()

	if _, err := temp.Write(data); err != nil {
		return fmt.Errorf("write manifest temp file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		return fmt.Errorf("sync manifest temp file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close manifest temp file: %w", err)
	}
	if err := os.Rename(tempName, s.path); err != nil {
		return fmt.Errorf("rename manifest temp file: %w", err)
	}
	cleanup = false
	return nil
}
