package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
)

func (s *SQLStore) CreateProjectAPIKey(ctx context.Context, input graph.CreateProjectAPIKeyInput) (*graph.CreateProjectAPIKeyResponse, error) {
	input = normalizeProjectAPIKeyInput(input)
	if err := graph.ValidateProjectAPIKeyInput(input); err != nil {
		return nil, err
	}
	token, err := newAPIKeyToken()
	if err != nil {
		return nil, err
	}
	scopes, err := json.Marshal(input.Scopes)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	if err := ensureProjectTx(ctx, tx, input.ProjectID); err != nil {
		return nil, err
	}

	keyID := uuid.NewString()
	userID := uuid.NewString()
	userEmail := serviceAccountEmail(input.ProjectID, keyID)
	userName := serviceAccountDisplayName(input.Name)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, email, display_name, auth_subject)
		VALUES ($1, $2, $3, $4)
	`, userID, userEmail, userName, "api_key:"+keyID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_members (project_id, user_id, role)
		VALUES ($1, $2, 'service_account')
	`, input.ProjectID, userID); err != nil {
		return nil, err
	}
	apiKey, err := scanAPIKey(tx.QueryRowContext(ctx, `
		INSERT INTO api_keys (id, project_id, user_id, name, key_prefix, key_hash, scopes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id::text, project_id::text, user_id::text, name, key_prefix, scopes,
		          COALESCE(created_by::text, ''), created_at, last_used_at, revoked_at
	`, keyID, input.ProjectID, userID, input.Name, apiKeyTokenPublicPrefix(token), apiKeyTokenHash(token), string(scopes), nullIfEmpty(input.CreatedBy)))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &graph.CreateProjectAPIKeyResponse{APIKey: apiKey, Token: token}, nil
}

func (s *SQLStore) ListProjectAPIKeys(ctx context.Context, projectID string) ([]*graph.APIKey, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, project_id::text, user_id::text, name, key_prefix, scopes,
		       COALESCE(created_by::text, ''), created_at, last_used_at, revoked_at
		FROM api_keys
		WHERE project_id = $1
		ORDER BY created_at ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []*graph.APIKey{}
	for rows.Next() {
		apiKey, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, apiKey)
	}
	return keys, rows.Err()
}

func (s *SQLStore) RevokeProjectAPIKey(ctx context.Context, projectID string, apiKeyID string) (*graph.APIKey, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	apiKey, err := scanAPIKey(s.db.QueryRowContext(ctx, `
		UPDATE api_keys
		SET revoked_at = COALESCE(revoked_at, now())
		WHERE project_id = $1 AND id = $2
		RETURNING id::text, project_id::text, user_id::text, name, key_prefix, scopes,
		          COALESCE(created_by::text, ''), created_at, last_used_at, revoked_at
	`, projectID, apiKeyID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "api key", ID: apiKeyID}
	}
	return apiKey, err
}

func (s *SQLStore) ResolveAPIKey(ctx context.Context, token string) (*graph.APIKey, *graph.User, error) {
	hash := apiKeyTokenHash(token)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer rollback(tx)

	apiKey, err := scanAPIKey(tx.QueryRowContext(ctx, `
		SELECT id::text, project_id::text, user_id::text, name, key_prefix, scopes,
		       COALESCE(created_by::text, ''), created_at, last_used_at, revoked_at
		FROM api_keys
		WHERE key_hash = $1 AND revoked_at IS NULL
	`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, NotFoundError{Resource: "api key", ID: apiKeyTokenPublicPrefix(token)}
	}
	if err != nil {
		return nil, nil, err
	}
	var lastUsedAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `
		UPDATE api_keys
		SET last_used_at = now()
		WHERE id = $1
		RETURNING last_used_at
	`, apiKey.ID).Scan(&lastUsedAt); err != nil {
		return nil, nil, err
	}
	if lastUsedAt.Valid {
		value := lastUsedAt.Time
		apiKey.LastUsedAt = &value
	}
	user, err := scanAPIKeyUser(tx.QueryRowContext(ctx, `
		SELECT id::text, email, display_name, COALESCE(auth_subject, ''), created_at
		FROM users
		WHERE id = $1 AND disabled_at IS NULL
	`, apiKey.UserID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, NotFoundError{Resource: "api key user", ID: apiKey.UserID}
	}
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return apiKey, user, nil
}

func scanAPIKey(row scanner) (*graph.APIKey, error) {
	apiKey := &graph.APIKey{}
	var scopesRaw []byte
	var lastUsedAt sql.NullTime
	var revokedAt sql.NullTime
	if err := row.Scan(
		&apiKey.ID,
		&apiKey.ProjectID,
		&apiKey.UserID,
		&apiKey.Name,
		&apiKey.KeyPrefix,
		&scopesRaw,
		&apiKey.CreatedBy,
		&apiKey.CreatedAt,
		&lastUsedAt,
		&revokedAt,
	); err != nil {
		return nil, err
	}
	if len(scopesRaw) > 0 {
		if err := json.Unmarshal(scopesRaw, &apiKey.Scopes); err != nil {
			return nil, err
		}
	}
	if lastUsedAt.Valid {
		value := lastUsedAt.Time
		apiKey.LastUsedAt = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		apiKey.RevokedAt = &value
	}
	return apiKey, nil
}

func scanAPIKeyUser(row scanner) (*graph.User, error) {
	user := &graph.User{}
	if err := row.Scan(&user.ID, &user.Email, &user.DisplayName, &user.AuthSubject, &user.CreatedAt); err != nil {
		return nil, err
	}
	return user, nil
}

func ensureProjectTx(ctx context.Context, tx *sql.Tx, projectID string) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM projects WHERE id = $1 AND archived_at IS NULL`, projectID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return NotFoundError{Resource: "project", ID: projectID}
	}
	return err
}
