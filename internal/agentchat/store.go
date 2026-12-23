package agentchat

// Conversations are saved under the app's data directory, keyed by project, so
// they survive restarts without being written into a project folder where
// `.blueline/` discovery or version control could pick them up. A conversation
// outside a project is keyed by its design's path.

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// fileName matches a saved conversation: its ID, as NewID makes it, and ".json".
var fileName = regexp.MustCompile(`^[0-9a-f]{16}\.json$`)

// NewID names a new conversation, in the form saved conversations use.
func NewID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:]) // never fails since Go 1.24
	return hex.EncodeToString(raw[:])
}

// Dir is where the conversations of scope, a project folder or a design
// outside a project, are saved.
func Dir(scope string) (string, error) {
	base, err := appdata.ConversationsDir()
	if err != nil {
		return "", fmt.Errorf("conversation history unavailable: %w", err)
	}
	return filepath.Join(base, appdata.PathKey(scope)), nil
}

// Load reads every saved conversation in dir. One that cannot be read is
// skipped and named in the error, which joins every failure.
func Load(dir string) ([]*Conversation, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading conversations: %w", err)
	}
	var conversations []*Conversation
	var errs []error
	for _, entry := range entries {
		if !fileName.MatchString(entry.Name()) {
			continue
		}
		conversation, err := read(filepath.Join(dir, entry.Name()))
		if err != nil {
			errs = append(errs, fmt.Errorf("skipping saved conversation %s: %w", entry.Name(), err))
			continue
		}
		conversations = append(conversations, conversation)
	}
	return conversations, errors.Join(errs...)
}

func read(path string) (*Conversation, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: path is a conversation file listed in the app's own data directory
	if err != nil {
		return nil, fmt.Errorf("read agent conversation: %w", err)
	}
	conversation := &Conversation{ID: strings.TrimSuffix(filepath.Base(path), ".json"), Dir: filepath.Dir(path)}
	if err := json.Unmarshal(raw, conversation); err != nil {
		return nil, fmt.Errorf("decode agent conversation: %w", err)
	}
	for i, message := range conversation.Messages {
		if message.Role != RolePerson && message.Role != RoleAgent {
			return nil, fmt.Errorf("message %d has role %q", i, message.Role)
		}
	}
	return conversation, nil
}

// Save writes the conversation if it is kept and has messages. Only the
// transcript is stored; an attached file appears as its file name, so the
// file itself is never copied.
func (c *Conversation) Save() error {
	if c.Dir == "" || len(c.Messages) == 0 {
		return nil
	}
	c.Updated = time.Now()
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("encode agent conversation: %w", err)
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return fmt.Errorf("create agent history dir: %w", err)
	}
	return atomicfile.WriteFile(filepath.Join(c.Dir, c.ID+".json"), raw, 0o600)
}

// Remove deletes the saved conversation, if it was saved.
func (c *Conversation) Remove() error {
	if c.Dir == "" {
		return nil
	}
	if err := os.Remove(filepath.Join(c.Dir, c.ID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove agent conversation: %w", err)
	}
	return nil
}
