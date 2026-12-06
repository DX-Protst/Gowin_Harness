package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Node is a single message in a conversation tree. Branching is expressed by
// multiple nodes sharing the same Parent (siblings) with distinct Children.
type Node struct {
	ID       string         `json:"id"`
	Role     string         `json:"role"` // "user" or "assistant"
	Content  string         `json:"content"`
	Steps    []Step         `json:"steps,omitempty"`
	Timeline []TimelineItem `json:"timeline,omitempty"`
	Parent   string         `json:"parent,omitempty"`
	Children []string       `json:"children,omitempty"`
}

type Conversation struct {
	ID        string           `json:"id"`
	Title     string           `json:"title"`
	CreatedAt int64            `json:"created_at"`
	UpdatedAt int64            `json:"updated_at"`
	Nodes     map[string]*Node `json:"nodes"`
}

type ConversationMeta struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type storeData struct {
	Conversations map[string]*Conversation `json:"conversations"`
}

// Store persists conversations to a single JSON file.
type Store struct {
	mu   sync.Mutex
	path string
	data storeData
}

func newStore(path string) (*Store, error) {
	s := &Store{path: path, data: storeData{Conversations: map[string]*Conversation{}}}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &s.data); err != nil {
			return nil, err
		}
		if s.data.Conversations == nil {
			s.data.Conversations = map[string]*Conversation{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000000")))
	}
	return hex.EncodeToString(b)
}

func (s *Store) List() []ConversationMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ConversationMeta, 0, len(s.data.Conversations))
	for _, c := range s.data.Conversations {
		out = append(out, ConversationMeta{ID: c.ID, Title: c.Title, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}

func (s *Store) Create() *Conversation {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &Conversation{
		ID:        newID(),
		Title:     "New chat",
		CreatedAt: time.Now().UnixMilli(),
		UpdatedAt: time.Now().UnixMilli(),
		Nodes:     map[string]*Node{},
	}
	s.data.Conversations[c.ID] = c
	_ = s.save()
	return c
}

func (s *Store) Get(id string) (*Conversation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.data.Conversations[id]
	return c, ok
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.data.Conversations[id]; !ok {
		return errors.New("conversation not found")
	}
	delete(s.data.Conversations, id)
	return s.save()
}

// Rename sets a conversation's title and persists.
func (s *Store) Rename(id, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.data.Conversations[id]
	if !ok {
		return errors.New("conversation not found")
	}
	c.Title = truncateTitle(title)
	if c.Title == "" {
		c.Title = "Untitled"
	}
	c.UpdatedAt = time.Now().UnixMilli()
	return s.save()
}

// Path returns the nodes from the root down to (and including) nodeID.
func (s *Store) Path(convID, nodeID string) []*Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv := s.data.Conversations[convID]
	if conv == nil {
		return nil
	}
	var rev []*Node
	cur := nodeID
	for cur != "" {
		n := conv.Nodes[cur]
		if n == nil {
			break
		}
		rev = append(rev, n)
		cur = n.Parent
	}
	out := make([]*Node, len(rev))
	for i := range rev {
		out[len(rev)-1-i] = rev[i]
	}
	return out
}

// AppendExchange adds a user node and its assistant reply as a new branch
// under parentID, then persists. It returns the new node ids.
func (s *Store) AppendExchange(convID, parentID, userContent, assistantContent string, steps []Step) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	conv := s.data.Conversations[convID]
	if conv == nil {
		return "", "", errors.New("conversation not found")
	}
	if parentID != "" && conv.Nodes[parentID] == nil {
		return "", "", errors.New("parent node not found")
	}

	userID := newID()
	assistantID := newID()

	user := &Node{ID: userID, Role: "user", Content: userContent, Parent: parentID}
	assistant := &Node{ID: assistantID, Role: "assistant", Content: assistantContent, Steps: steps, Parent: userID}
	user.Children = []string{assistantID}

	conv.Nodes[userID] = user
	conv.Nodes[assistantID] = assistant

	if parentID != "" {
		parent := conv.Nodes[parentID]
		parent.Children = append(parent.Children, userID)
	}

	if conv.Title == "" || conv.Title == "New chat" {
		conv.Title = truncateTitle(userContent)
	}
	conv.UpdatedAt = time.Now().UnixMilli()

	return userID, assistantID, s.save()
}

// SetTimeline attaches the interleaved activity timeline to a node.
func (s *Store) SetTimeline(convID, nodeID string, timeline []TimelineItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv := s.data.Conversations[convID]
	if conv == nil || conv.Nodes[nodeID] == nil {
		return errors.New("node not found")
	}
	conv.Nodes[nodeID].Timeline = timeline
	return s.save()
}

// DeleteNode removes a node and all of its descendants (a branch/subtree).
func (s *Store) DeleteNode(convID, nodeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	conv := s.data.Conversations[convID]
	if conv == nil {
		return errors.New("conversation not found")
	}
	node := conv.Nodes[nodeID]
	if node == nil {
		return errors.New("node not found")
	}

	queue := []string{nodeID}
	seen := map[string]bool{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		if n := conv.Nodes[cur]; n != nil {
			queue = append(queue, n.Children...)
		}
	}

	if node.Parent != "" {
		if p := conv.Nodes[node.Parent]; p != nil {
			p.Children = removeString(p.Children, nodeID)
		}
	}
	for id := range seen {
		delete(conv.Nodes, id)
	}
	conv.UpdatedAt = time.Now().UnixMilli()
	return s.save()
}

func removeString(list []string, target string) []string {
	out := list[:0]
	for _, v := range list {
		if v != target {
			out = append(out, v)
		}
	}
	return out
}

func truncateTitle(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}
