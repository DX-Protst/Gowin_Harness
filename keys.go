package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// fetchModels pulls the model list for a provider endpoint. It tries the
// OpenAI-compatible /models and /v1/models shapes and parses {"data":[{"id"}]}.
func fetchModels(baseURL, apiKey, protocol string) ([]string, error) {
	base := strings.TrimSuffix(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	candidates := []string{base + "/models"}
	if !strings.HasSuffix(base, "/v1") {
		candidates = append(candidates, base+"/v1/models")
	}
	var lastErr error
	for _, url := range candidates {
		models, err := fetchModelsFrom(url, apiKey, protocol)
		if err == nil {
			return models, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// fetchModelsFrom queries one candidate endpoint and parses {"data":[{"id"}]}.
func fetchModelsFrom(url, apiKey, protocol string) ([]string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if protocol == "anthropic" {
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned %s", url, resp.Status)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	models := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("no models returned")
	}
	sort.Strings(models)
	return models, nil
}

// handleKeys lists the saved key registry.
func (s *server) handleKeys(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.mu.Lock()
		keys := s.cfg.Keys
		active := s.cfg.ActiveKey
		s.mu.Unlock()
		if keys == nil {
			keys = []ProviderKey{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"keys": keys, "active": active})
		return
	}
	// POST: upsert one key (by name).
	var in ProviderKey
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}
	if in.Protocol == "" {
		in.Protocol = "openai"
	}
	s.mu.Lock()
	replaced := false
	for i, k := range s.cfg.Keys {
		if k.Name == in.Name {
			// Preserve the last-used model when the form did not set one.
			if in.Model == "" {
				in.Model = s.cfg.Keys[i].Model
			}
			s.cfg.Keys[i] = in
			replaced = true
			break
		}
	}
	if !replaced {
		s.cfg.Keys = append(s.cfg.Keys, in)
	}
	// Keep the active endpoint fields in sync when the active key is edited.
	if in.Name == s.cfg.ActiveKey {
		s.cfg.Provider = in.Provider
		s.cfg.Protocol = in.Protocol
		s.cfg.BaseURL = in.BaseURL
		s.cfg.APIKey = in.APIKey
	}
	s.rebuildAgent() // inside the lock: rebuildAgent reads s.cfg
	cfg := s.cfg
	s.mu.Unlock()
	if err := saveConfig(s.cfgPath, cfg); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	logf("KEYS", "saved key %q (provider=%s)", in.Name, in.Provider)
	writeJSON(w, http.StatusOK, map[string]string{"ok": "saved"})
}

// handleKeyDelete removes one key from the registry.
func (s *server) handleKeyDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.mu.Lock()
	removed := false
	for i, k := range s.cfg.Keys {
		if k.Name == name {
			s.cfg.Keys = append(s.cfg.Keys[:i], s.cfg.Keys[i+1:]...)
			removed = true
			break
		}
	}
	if s.cfg.ActiveKey == name {
		s.cfg.ActiveKey = ""
	}
	cfg := s.cfg
	s.mu.Unlock()
	if removed {
		if err := saveConfig(s.cfgPath, cfg); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	logf("KEYS", "deleted key %q", name)
	writeJSON(w, http.StatusOK, map[string]string{"ok": "deleted"})
}

// handleKeySelect activates one key: its endpoint/key/model become the active
// provider configuration (the legacy single fields).
func (s *server) handleKeySelect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	var found *ProviderKey
	for i := range s.cfg.Keys {
		if s.cfg.Keys[i].Name == in.Name {
			k := s.cfg.Keys[i]
			found = &k
			break
		}
	}
	if found == nil {
		s.mu.Unlock()
		http.Error(w, "key not found", http.StatusNotFound)
		return
	}
	// Save the currently active model back into the previously active key.
	s.saveModelToActiveLocked()
	s.cfg.ActiveKey = found.Name
	s.cfg.Provider = found.Provider
	s.cfg.Protocol = found.Protocol
	s.cfg.BaseURL = found.BaseURL
	s.cfg.APIKey = found.APIKey
	if found.Model != "" {
		s.cfg.Model = found.Model
	}
	s.rebuildAgent() // inside the lock: rebuildAgent reads s.cfg
	cfg := s.cfg
	s.mu.Unlock()
	if err := saveConfig(s.cfgPath, cfg); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	logf("KEYS", "activated key %q provider=%s model=%s", found.Name, found.Provider, cfg.Model)
	writeJSON(w, http.StatusOK, cfg)
}

// saveModelToActiveLocked writes cfg.Model into the active key's saved model.
// Caller must hold s.mu.
func (s *server) saveModelToActiveLocked() {
	if s.cfg.ActiveKey == "" {
		return
	}
	for i := range s.cfg.Keys {
		if s.cfg.Keys[i].Name == s.cfg.ActiveKey {
			s.cfg.Keys[i].Model = s.cfg.Model
			break
		}
	}
}

// handleKeyModels fetches the model list for an endpoint (or the active key).
func (s *server) handleKeyModels(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
		Protocol string `json:"protocol"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if in.BaseURL == "" {
		s.mu.Lock()
		in.BaseURL = s.cfg.BaseURL
		in.APIKey = s.cfg.APIKey
		in.Protocol = s.cfg.Protocol
		s.mu.Unlock()
	}
	models, err := fetchModels(in.BaseURL, in.APIKey, in.Protocol)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	logf("KEYS", "fetched %d models from %s", len(models), in.BaseURL)
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}
