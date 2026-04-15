package chat

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/store"
)

const chatSubDir = "chat"

// Manager handles CRUD and persistence for chat sessions.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	store    *store.Store
}

// NewManager creates a Manager and starts restoring persisted sessions in the background.
func NewManager(s *store.Store) *Manager {
	m := &Manager{
		sessions: make(map[string]*Session),
		store:    s,
	}
	go m.restore() // non-blocking: UI can render while sessions load
	return m
}

// CreateSession creates a new chat session.
func (m *Manager) CreateSession(skills []Skill) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(skills) == 0 {
		skills = []Skill{SkillGeneral}
	}

	s := &Session{
		ID:           uuid.NewString(),
		Title:        "New Chat",
		ActiveSkills: skills,
		Messages:     []Message{},
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	m.sessions[s.ID] = s
	_ = m.persist(s)
	return s
}

// GetSession returns a session by ID.
func (m *Manager) GetSession(id string) (*Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, fmt.Errorf("session %q not found", id)
	}
	return s, nil
}

// ListSessions returns all sessions ordered by last update (newest first).
func (m *Manager) ListSessions() []*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()

	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	return list
}

// RenameSession changes the title.
func (m *Manager) RenameSession(id, title string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %q not found", id)
	}
	s.Title = title
	s.UpdatedAt = time.Now()
	return m.persist(s)
}

// UpdateSkills changes the active skill set.
func (m *Manager) UpdateSkills(id string, skills []Skill) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %q not found", id)
	}
	s.ActiveSkills = skills
	s.UpdatedAt = time.Now()
	return m.persist(s)
}

// UpdateContext merges the provided key-value overrides into the session context.
func (m *Manager) UpdateContext(id string, ctx map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %q not found", id)
	}
	if s.Context == nil {
		s.Context = make(map[string]string)
	}
	for k, v := range ctx {
		if v == "" {
			delete(s.Context, k)
		} else {
			s.Context[k] = v
		}
	}
	s.UpdatedAt = time.Now()
	return m.persist(s)
}

// AppendMessage adds a message to a session and persists.
func (m *Manager) AppendMessage(id string, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %q not found", id)
	}
	s.Messages = append(s.Messages, msg)
	s.UpdatedAt = time.Now()

	// Accumulate token usage from message metadata
	if tokens, ok := msg.Metadata["tokens"]; ok {
		if t, ok := tokens.(int); ok && t > 0 {
			s.TokenUsage.TotalTokens += t
			s.TokenUsage.MessageCount++
		}
	}

	return m.persist(s)
}

// DeleteSession removes a session.
func (m *Manager) DeleteSession(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[id]; !ok {
		return fmt.Errorf("session %q not found", id)
	}
	delete(m.sessions, id)
	return m.store.DeleteFile(chatSubDir, id+".json")
}

// --- persistence helpers ---

func (m *Manager) persist(s *Session) error {
	if m.store == nil {
		return nil
	}
	return m.store.SaveJSON(chatSubDir, s.ID+".json", s)
}

func (m *Manager) restore() {
	if m.store == nil {
		return
	}
	files, err := m.store.ListFiles(chatSubDir, ".json")
	if err != nil {
		return
	}
	for _, f := range files {
		var s Session
		if err := m.store.LoadJSON(chatSubDir, f, &s); err == nil && s.ID != "" {
			m.sessions[s.ID] = &s
		}
	}
}
