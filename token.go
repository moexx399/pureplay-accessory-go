package accessory

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Token is what Pureplay hands back after the player approves the app. Send it on every later
// connection and the player is not asked again.
type Token struct {
	Token    string `json:"token"`
	ClientID string `json:"clientId"`
}

// TokenStore keeps the pairing token between runs. Load returns an empty Token (and no error)
// when there is none yet.
type TokenStore interface {
	Load() (Token, error)
	Save(Token) error
	Clear() error
}

// FileTokenStore keeps the token in a JSON file (readable only by the current user).
type FileTokenStore string

func (f FileTokenStore) Load() (Token, error) {
	var t Token
	b, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	return t, json.Unmarshal(b, &t)
}

// Save writes the token to a temporary file next to the target and renames it into place, so a
// crash mid-write can't leave a truncated token (which would make the player approve the app again).
func (f FileTokenStore) Save(t Token) error {
	dir := filepath.Dir(string(f))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(string(f))+".*.tmp") // created 0600
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), string(f))
	}
	if werr != nil {
		os.Remove(tmp.Name())
	}
	return werr
}

func (f FileTokenStore) Clear() error {
	err := os.Remove(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// MemoryTokenStore keeps the token in memory only (the player approves again after a restart).
type MemoryTokenStore struct {
	mu sync.Mutex
	t  Token
}

func (m *MemoryTokenStore) Load() (Token, error) { m.mu.Lock(); defer m.mu.Unlock(); return m.t, nil }
func (m *MemoryTokenStore) Save(t Token) error   { m.mu.Lock(); defer m.mu.Unlock(); m.t = t; return nil }
func (m *MemoryTokenStore) Clear() error         { m.mu.Lock(); defer m.mu.Unlock(); m.t = Token{}; return nil }
