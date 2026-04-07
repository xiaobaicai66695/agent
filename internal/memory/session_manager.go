package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
)

const (
	defaultMaxMessages = 100
	sessionsDirName     = "sessions"
)

type storedSession struct {
	ID        string                 `json:"id"`
	Messages  []*schema.Message     `json:"messages"`
	CreatedAt int64                 `json:"created_at"`
	UpdatedAt int64                 `json:"updated_at"`
}

type SimpleMemory struct {
	sessions    map[string]*Session
	maxMessages int
	dataDir     string
	mu          sync.RWMutex
}

func NewSimpleMemory(maxMessages int) *SimpleMemory {
	return &SimpleMemory{
		sessions:    make(map[string]*Session),
		maxMessages: defaultMaxMessages,
	}
}

func NewPersistentMemory(dataDir string, maxMessages int) (*SimpleMemory, error) {
	if maxMessages <= 0 {
		maxMessages = defaultMaxMessages
	}

	sessionsDir := filepath.Join(dataDir, sessionsDirName)
	if err := os.MkdirAll(sessionsDir, 0755); err != nil {
		return nil, fmt.Errorf("create sessions dir: %w", err)
	}

	m := &SimpleMemory{
		sessions:    make(map[string]*Session),
		maxMessages: maxMessages,
		dataDir:     dataDir,
	}

	if err := m.loadAllSessions(sessionsDir); err != nil {
		return nil, fmt.Errorf("load sessions: %w", err)
	}

	return m, nil
}

func (m *SimpleMemory) loadAllSessions(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var s storedSession
		if err := json.Unmarshal(data, &s); err != nil {
			continue
		}
		m.sessions[s.ID] = &Session{
			ID:       s.ID,
			Messages:  s.Messages,
			filePath:  path,
			dirty:     false,
		}
	}
	return nil
}

func (m *SimpleMemory) CreateSession(ctx context.Context, sessionID string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if s, ok := m.sessions[sessionID]; ok {
		return s, nil
	}

	s := &Session{
		ID:      sessionID,
		Messages: make([]*schema.Message, 0),
	}
	if m.dataDir != "" {
		s.filePath = filepath.Join(m.dataDir, sessionsDirName, sessionID+".json")
	}
	m.sessions[sessionID] = s
	s.dirty = true
	return s, nil
}

func (m *SimpleMemory) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	m.mu.RLock()
	s, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	return s, nil
}

func (m *SimpleMemory) AddMessage(ctx context.Context, sessionID string, msg *schema.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	s, ok := m.sessions[sessionID]
	if !ok {
		s = &Session{
			ID:       sessionID,
			Messages: make([]*schema.Message, 0),
		}
		if m.dataDir != "" {
			s.filePath = filepath.Join(m.dataDir, sessionsDirName, sessionID+".json")
		}
		m.sessions[sessionID] = s
	}

	s.Messages = append(s.Messages, msg)
	s.UpdatedAt = time.Now().Unix()

	if len(s.Messages) > m.maxMessages {
		s.Messages = s.Messages[len(s.Messages)-m.maxMessages:]
	}

	s.dirty = true
	return s.persist()
}

func (m *SimpleMemory) GetMessages(ctx context.Context, sessionID string) ([]*schema.Message, error) {
	m.mu.RLock()
	s, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	messages := make([]*schema.Message, len(s.Messages))
	copy(messages, s.Messages)
	return messages, nil
}

func (m *SimpleMemory) ClearSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	s, ok := m.sessions[sessionID]
	if ok && s.filePath != "" {
		os.Remove(s.filePath)
	}
	delete(m.sessions, sessionID)
	return nil
}

func (m *SimpleMemory) ListSessions(ctx context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	return ids, nil
}

type Session struct {
	ID        string
	Messages  []*schema.Message
	CreatedAt int64
	UpdatedAt int64
	filePath string
	dirty   bool
}

func (s *Session) persist() error {
	if s.filePath == "" || !s.dirty {
		return nil
	}
	if s.CreatedAt == 0 {
		s.CreatedAt = time.Now().Unix()
	}
	if s.UpdatedAt == 0 {
		s.UpdatedAt = s.CreatedAt
	}
	data, err := json.Marshal(storedSession{
		ID:        s.ID,
		Messages:  s.Messages,
		CreatedAt: s.CreatedAt,
		UpdatedAt: s.UpdatedAt,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(s.filePath, data, 0644)
}

func (m *SimpleMemory) FlushAll() error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.sessions {
		if s.dirty && s.filePath != "" {
			if err := s.persist(); err != nil {
				return err
			}
		}
	}
	return nil
}

var (
	ErrSessionNotFound = fmt.Errorf("session not found")
	ErrInvalidInput    = fmt.Errorf("invalid input")
)

type SessionManager struct {
	memory *SimpleMemory
}

func NewSessionManager(mem *SimpleMemory) *SessionManager {
	return &SessionManager{memory: mem}
}

func (sm *SessionManager) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	return sm.memory.GetSession(ctx, sessionID)
}

func (sm *SessionManager) AddUserMessage(ctx context.Context, sessionID, content string) error {
	return sm.memory.AddMessage(ctx, sessionID, schema.UserMessage(content))
}

func (sm *SessionManager) AddAssistantMessage(ctx context.Context, sessionID, content string) error {
	return sm.memory.AddMessage(ctx, sessionID, schema.AssistantMessage(content, nil))
}

func (sm *SessionManager) AddSystemMessage(ctx context.Context, sessionID, content string) error {
	return sm.memory.AddMessage(ctx, sessionID, schema.SystemMessage(content))
}

func (sm *SessionManager) GetHistory(ctx context.Context, sessionID string) ([]*schema.Message, error) {
	return sm.memory.GetMessages(ctx, sessionID)
}
