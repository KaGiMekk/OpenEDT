package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
)

func (s *MemoryStore) CreateProjectAPIKey(_ context.Context, input graph.CreateProjectAPIKeyInput) (*graph.CreateProjectAPIKeyResponse, error) {
	input = normalizeProjectAPIKeyInput(input)
	if err := graph.ValidateProjectAPIKeyInput(input); err != nil {
		return nil, err
	}
	token, err := newAPIKeyToken()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}

	now := time.Now().UTC()
	keyID := uuid.NewString()
	userID := uuid.NewString()
	user := &graph.User{
		ID:          userID,
		Email:       serviceAccountEmail(input.ProjectID, keyID),
		DisplayName: serviceAccountDisplayName(input.Name),
		AuthSubject: "api_key:" + keyID,
		CreatedAt:   now,
	}
	s.users[user.ID] = user
	if s.projectMembers[input.ProjectID] == nil {
		s.projectMembers[input.ProjectID] = map[string]*graph.ProjectMember{}
	}
	s.projectMembers[input.ProjectID][user.ID] = &graph.ProjectMember{
		ProjectID: input.ProjectID,
		UserID:    user.ID,
		Role:      "service_account",
		CreatedAt: now,
	}

	apiKey := &graph.APIKey{
		ID:        keyID,
		ProjectID: input.ProjectID,
		UserID:    user.ID,
		Name:      input.Name,
		KeyPrefix: apiKeyTokenPublicPrefix(token),
		Scopes:    append([]string{}, input.Scopes...),
		CreatedBy: input.CreatedBy,
		CreatedAt: now,
	}
	s.apiKeys[keyID] = &memoryAPIKey{keyHash: apiKeyTokenHash(token), apiKey: apiKey}
	return &graph.CreateProjectAPIKeyResponse{APIKey: cloneAPIKey(apiKey), Token: token}, nil
}

func (s *MemoryStore) ListProjectAPIKeys(_ context.Context, projectID string) ([]*graph.APIKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	keys := []*graph.APIKey{}
	for _, record := range s.apiKeys {
		if record.apiKey.ProjectID == projectID {
			keys = append(keys, cloneAPIKey(record.apiKey))
		}
	}
	sortAPIKeys(keys)
	return keys, nil
}

func (s *MemoryStore) RevokeProjectAPIKey(_ context.Context, projectID string, apiKeyID string) (*graph.APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	record := s.apiKeys[apiKeyID]
	if record == nil || record.apiKey.ProjectID != projectID {
		return nil, NotFoundError{Resource: "api key", ID: apiKeyID}
	}
	if record.apiKey.RevokedAt == nil {
		now := time.Now().UTC()
		record.apiKey.RevokedAt = &now
	}
	return cloneAPIKey(record.apiKey), nil
}

func (s *MemoryStore) ResolveAPIKey(_ context.Context, token string) (*graph.APIKey, *graph.User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil, NotFoundError{Resource: "api key", ID: ""}
	}
	hash := apiKeyTokenHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.apiKeys {
		if record.keyHash != hash || record.apiKey.RevokedAt != nil {
			continue
		}
		user := s.users[record.apiKey.UserID]
		if user == nil {
			return nil, nil, NotFoundError{Resource: "api key user", ID: record.apiKey.UserID}
		}
		now := time.Now().UTC()
		record.apiKey.LastUsedAt = &now
		return cloneAPIKey(record.apiKey), cloneUser(user), nil
	}
	return nil, nil, NotFoundError{Resource: "api key", ID: apiKeyTokenPublicPrefix(token)}
}

func cloneAPIKey(apiKey *graph.APIKey) *graph.APIKey {
	if apiKey == nil {
		return nil
	}
	out := *apiKey
	out.Scopes = append([]string{}, apiKey.Scopes...)
	if apiKey.LastUsedAt != nil {
		lastUsed := *apiKey.LastUsedAt
		out.LastUsedAt = &lastUsed
	}
	if apiKey.RevokedAt != nil {
		revoked := *apiKey.RevokedAt
		out.RevokedAt = &revoked
	}
	return &out
}

func sortAPIKeys(keys []*graph.APIKey) {
	sort.SliceStable(keys, func(i, j int) bool {
		if keys[i].CreatedAt.Equal(keys[j].CreatedAt) {
			return keys[i].ID < keys[j].ID
		}
		return keys[i].CreatedAt.Before(keys[j].CreatedAt)
	})
}
