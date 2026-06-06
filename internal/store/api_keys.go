package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/openedt/openedt/internal/graph"
)

const apiKeyTokenPrefix = "oedt_"

func normalizeProjectAPIKeyInput(input graph.CreateProjectAPIKeyInput) graph.CreateProjectAPIKeyInput {
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.Name = strings.TrimSpace(input.Name)
	input.CreatedBy = strings.TrimSpace(input.CreatedBy)
	if len(input.Scopes) == 0 {
		input.Scopes = graph.DefaultAPIKeyScopes()
	}
	scopes := make([]string, 0, len(input.Scopes))
	for _, scope := range input.Scopes {
		scopes = append(scopes, strings.TrimSpace(scope))
	}
	sort.Strings(scopes)
	input.Scopes = scopes
	return input
}

func newAPIKeyToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return apiKeyTokenPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func apiKeyTokenHash(token string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(digest[:])
}

func apiKeyTokenPublicPrefix(token string) string {
	token = strings.TrimSpace(token)
	if len(token) <= 16 {
		return token
	}
	return token[:16]
}

func serviceAccountEmail(projectID string, keyID string) string {
	return fmt.Sprintf("api-key-%s-%s@service.openedt.local", shortID(projectID), shortID(keyID))
}

func serviceAccountDisplayName(name string) string {
	return "Service account: " + name
}

func shortID(value string) string {
	value = strings.ReplaceAll(strings.TrimSpace(value), "-", "")
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}
