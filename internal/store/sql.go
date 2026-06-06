package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
)

type SQLStore struct {
	db *sql.DB
}

func OpenSQL(ctx context.Context, databaseURL string) (*SQLStore, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLStore{db: db}, nil
}

func (s *SQLStore) Close() error {
	return s.db.Close()
}

func (s *SQLStore) Health(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *SQLStore) UpsertUser(ctx context.Context, input graph.UpsertUserInput) (*graph.User, error) {
	if err := graph.ValidateUserInput(input); err != nil {
		return nil, err
	}
	user := &graph.User{
		ID:          input.ID,
		Email:       input.Email,
		DisplayName: input.DisplayName,
		AuthSubject: input.AuthSubject,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO users (id, email, display_name, auth_subject)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET
			email = EXCLUDED.email,
			display_name = EXCLUDED.display_name,
			auth_subject = EXCLUDED.auth_subject
		RETURNING id::text, email, display_name, COALESCE(auth_subject, ''), created_at
	`, user.ID, user.Email, user.DisplayName, nullIfEmpty(user.AuthSubject)).Scan(&user.ID, &user.Email, &user.DisplayName, &user.AuthSubject, &user.CreatedAt)
	if isUniqueViolation(err) {
		return nil, ConflictError{Message: "user email or auth subject already exists"}
	}
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (s *SQLStore) CreateOrganization(ctx context.Context, input graph.CreateOrganizationInput) (*graph.Organization, error) {
	if err := graph.ValidateOrganizationInput(input); err != nil {
		return nil, err
	}
	org := &graph.Organization{ID: uuid.NewString(), Slug: input.Slug, Name: input.Name}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO organizations (id, slug, name)
		VALUES ($1, $2, $3)
		RETURNING created_at
	`, org.ID, org.Slug, org.Name).Scan(&org.CreatedAt)
	if isUniqueViolation(err) {
		return nil, ConflictError{Message: "organization slug already exists"}
	}
	if err != nil {
		return nil, err
	}
	return org, nil
}

func (s *SQLStore) AddOrganizationMember(ctx context.Context, input graph.AddOrganizationMemberInput) (*graph.OrganizationMember, error) {
	if err := graph.ValidateOrganizationMemberInput(input); err != nil {
		return nil, err
	}
	member := &graph.OrganizationMember{
		OrgID:  input.OrgID,
		UserID: input.UserID,
		Role:   input.Role,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO organization_members (org_id, user_id, role)
		VALUES ($1, $2, $3)
		ON CONFLICT (org_id, user_id) DO UPDATE SET role = EXCLUDED.role
		RETURNING org_id::text, user_id::text, role, created_at
	`, member.OrgID, member.UserID, member.Role).Scan(&member.OrgID, &member.UserID, &member.Role, &member.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "organization member parent", ID: input.OrgID + ":" + input.UserID}
	}
	if err != nil {
		return nil, err
	}
	return member, nil
}

func (s *SQLStore) GetOrganizationRole(ctx context.Context, orgID string, userID string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `
		SELECT role
		FROM organization_members
		WHERE org_id = $1 AND user_id = $2
	`, orgID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", NotFoundError{Resource: "organization member", ID: orgID + ":" + userID}
	}
	return role, err
}

func (s *SQLStore) ListOrganizationMembers(ctx context.Context, orgID string) ([]*graph.OrganizationMember, error) {
	var existingOrgID string
	if err := s.db.QueryRowContext(ctx, `SELECT id::text FROM organizations WHERE id = $1`, orgID).Scan(&existingOrgID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, NotFoundError{Resource: "organization", ID: orgID}
		}
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT org_id::text, user_id::text, role, created_at
		FROM organization_members
		WHERE org_id = $1
		ORDER BY created_at ASC, user_id ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := []*graph.OrganizationMember{}
	for rows.Next() {
		member := &graph.OrganizationMember{}
		if err := rows.Scan(&member.OrgID, &member.UserID, &member.Role, &member.CreatedAt); err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, rows.Err()
}

func (s *SQLStore) CreateProject(ctx context.Context, input graph.CreateProjectInput) (*graph.Project, error) {
	if input.UnitSystem == "" {
		input.UnitSystem = "SI"
	}
	if err := graph.ValidateProjectInput(input); err != nil {
		return nil, err
	}
	project := &graph.Project{
		ID:          uuid.NewString(),
		OrgID:       input.OrgID,
		Key:         input.Key,
		Name:        input.Name,
		Description: input.Description,
		UnitSystem:  input.UnitSystem,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO projects (id, org_id, key, name, description, unit_system)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, project.ID, project.OrgID, project.Key, project.Name, nullIfEmpty(project.Description), project.UnitSystem).Scan(&project.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "organization", ID: input.OrgID}
	}
	if isUniqueViolation(err) {
		return nil, ConflictError{Message: "project key already exists in organization"}
	}
	if err != nil {
		return nil, err
	}
	return project, nil
}

func (s *SQLStore) AddProjectMember(ctx context.Context, input graph.AddProjectMemberInput) (*graph.ProjectMember, error) {
	if err := graph.ValidateProjectMemberInput(input); err != nil {
		return nil, err
	}
	member := &graph.ProjectMember{
		ProjectID: input.ProjectID,
		UserID:    input.UserID,
		Role:      input.Role,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO project_members (project_id, user_id, role)
		VALUES ($1, $2, $3)
		ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role
		RETURNING project_id::text, user_id::text, role, created_at
	`, member.ProjectID, member.UserID, member.Role).Scan(&member.ProjectID, &member.UserID, &member.Role, &member.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "project member parent", ID: input.ProjectID + ":" + input.UserID}
	}
	if err != nil {
		return nil, err
	}
	return member, nil
}

func (s *SQLStore) GetProjectRole(ctx context.Context, projectID string, userID string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `
		SELECT role
		FROM project_members
		WHERE project_id = $1 AND user_id = $2
	`, projectID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", NotFoundError{Resource: "project member", ID: projectID + ":" + userID}
	}
	return role, err
}

func (s *SQLStore) ListProjectMembers(ctx context.Context, projectID string) ([]*graph.ProjectMember, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id::text, user_id::text, role, created_at
		FROM project_members
		WHERE project_id = $1
		ORDER BY created_at ASC, user_id ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := []*graph.ProjectMember{}
	for rows.Next() {
		member := &graph.ProjectMember{}
		if err := rows.Scan(&member.ProjectID, &member.UserID, &member.Role, &member.CreatedAt); err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, rows.Err()
}

func (s *SQLStore) GetProject(ctx context.Context, projectID string) (*graph.Project, error) {
	project := &graph.Project{}
	var description sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT id::text, org_id::text, key, name, description, unit_system, created_at
		FROM projects
		WHERE id = $1
	`, projectID).Scan(&project.ID, &project.OrgID, &project.Key, &project.Name, &description, &project.UnitSystem, &project.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	if err != nil {
		return nil, err
	}
	project.Description = description.String
	return project, nil
}

func (s *SQLStore) CreateNode(ctx context.Context, input graph.CreateNodeInput) (*graph.Node, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if err := graph.ValidateNodeInput(input); err != nil {
		return nil, err
	}
	properties, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	nodeID := uuid.NewString()
	revisionID := uuid.NewString()
	node := &graph.Node{
		ID:          nodeID,
		ProjectID:   input.ProjectID,
		NodeType:    input.NodeType,
		ExternalKey: input.ExternalKey,
		CreatedBy:   input.CreatedBy,
	}

	err = tx.QueryRowContext(ctx, `
		INSERT INTO nodes (id, project_id, node_type, external_key, created_by)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at
	`, node.ID, node.ProjectID, node.NodeType, nullIfEmpty(node.ExternalKey), nullIfEmpty(node.CreatedBy)).Scan(&node.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if isUniqueViolation(err) {
		return nil, ConflictError{Message: "node external_key already exists in project"}
	}
	if err != nil {
		return nil, err
	}

	revision := graph.NodeRevision{
		ID:             revisionID,
		NodeID:         nodeID,
		RevisionNumber: 1,
		Title:          input.Title,
		Status:         input.Status,
		Properties:     input.Properties,
		CreatedBy:      input.CreatedBy,
		ChangeReason:   input.ChangeReason,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO node_revisions (id, node_id, revision_number, title, status, properties, created_by, change_reason)
		VALUES ($1, $2, 1, $3, $4, $5, $6, $7)
		RETURNING created_at
	`, revision.ID, revision.NodeID, revision.Title, revision.Status, properties, nullIfEmpty(revision.CreatedBy), nullIfEmpty(revision.ChangeReason)).Scan(&revision.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE nodes SET current_revision_id = $1 WHERE id = $2`, revision.ID, node.ID); err != nil {
		return nil, err
	}
	if err = upsertSearchDocument(ctx, tx, node.ProjectID, "node", node.ID, revision.Title, searchBody(node, revision), nil); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	node.CurrentRevision = revision
	return node, nil
}

func (s *SQLStore) GetNode(ctx context.Context, projectID string, nodeID string) (*graph.Node, error) {
	node, err := scanNode(s.db.QueryRowContext(ctx, nodeSelectSQL+`
		WHERE n.project_id = $1 AND n.id = $2 AND n.archived_at IS NULL
	`, projectID, nodeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "node", ID: nodeID}
	}
	return node, err
}

func (s *SQLStore) ListNodes(ctx context.Context, projectID string, nodeType string, limit int) ([]*graph.Node, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args := []any{projectID, limit}
	filter := "WHERE n.project_id = $1 AND n.archived_at IS NULL"
	if nodeType != "" {
		filter += " AND n.node_type = $3"
		args = append(args, nodeType)
	}
	rows, err := s.db.QueryContext(ctx, nodeSelectSQL+filter+` ORDER BY n.created_at ASC LIMIT $2`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := []*graph.Node{}
	for rows.Next() {
		node, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nodes, nil
}

func (s *SQLStore) CreateNodeRevision(ctx context.Context, input graph.CreateNodeRevisionInput) (*graph.Node, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if err := graph.ValidateNodeRevisionInput(input); err != nil {
		return nil, err
	}
	properties, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	node := &graph.Node{}
	var archivedAt sql.NullTime
	var currentRevisionNumber int
	err = tx.QueryRowContext(ctx, `
		SELECT n.id::text, n.project_id::text, n.node_type, COALESCE(n.external_key, ''),
		       COALESCE(n.created_by::text, ''), n.created_at, n.archived_at, nr.revision_number
		FROM nodes n
		JOIN node_revisions nr ON nr.id = n.current_revision_id
		WHERE n.project_id = $1 AND n.id = $2 AND n.archived_at IS NULL
		FOR UPDATE OF n
	`, input.ProjectID, input.NodeID).Scan(
		&node.ID,
		&node.ProjectID,
		&node.NodeType,
		&node.ExternalKey,
		&node.CreatedBy,
		&node.CreatedAt,
		&archivedAt,
		&currentRevisionNumber,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "node", ID: input.NodeID}
	}
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		return nil, NotFoundError{Resource: "node", ID: input.NodeID}
	}

	revision := graph.NodeRevision{
		ID:             uuid.NewString(),
		NodeID:         node.ID,
		RevisionNumber: currentRevisionNumber + 1,
		Title:          input.Title,
		Status:         input.Status,
		Properties:     input.Properties,
		CreatedBy:      input.CreatedBy,
		ChangeReason:   input.ChangeReason,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO node_revisions (id, node_id, revision_number, title, status, properties, created_by, change_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING created_at
	`, revision.ID, revision.NodeID, revision.RevisionNumber, revision.Title, revision.Status, properties, nullIfEmpty(revision.CreatedBy), nullIfEmpty(revision.ChangeReason)).Scan(&revision.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE nodes SET current_revision_id = $1 WHERE id = $2`, revision.ID, node.ID); err != nil {
		return nil, err
	}
	if err = upsertSearchDocument(ctx, tx, node.ProjectID, "node", node.ID, revision.Title, searchBody(node, revision), nil); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	node.CurrentRevision = revision
	return node, nil
}

func (s *SQLStore) ArchiveNode(ctx context.Context, projectID string, nodeID string) (*graph.Node, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	var archivedAt time.Time
	err = tx.QueryRowContext(ctx, `
		UPDATE nodes
		SET archived_at = now()
		WHERE project_id = $1 AND id = $2 AND archived_at IS NULL
		RETURNING archived_at
	`, projectID, nodeID).Scan(&archivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "node", ID: nodeID}
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM search_documents
		WHERE project_id = $1 AND resource_type = 'node' AND resource_id = $2
	`, projectID, nodeID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE edges
		SET archived_at = COALESCE(archived_at, $3)
		WHERE project_id = $1 AND (src_node_id = $2 OR dst_node_id = $2) AND archived_at IS NULL
	`, projectID, nodeID, archivedAt); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE artifact_links
		SET archived_at = COALESCE(archived_at, $3)
		WHERE project_id = $1 AND node_id = $2 AND archived_at IS NULL
	`, projectID, nodeID, archivedAt); err != nil {
		return nil, err
	}
	node, err := scanNode(tx.QueryRowContext(ctx, nodeSelectSQL+`
		WHERE n.project_id = $1 AND n.id = $2
	`, projectID, nodeID))
	if err != nil {
		return nil, err
	}
	if node.ArchivedAt == nil {
		node.ArchivedAt = &archivedAt
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return node, nil
}

func (s *SQLStore) CreateEdge(ctx context.Context, input graph.CreateEdgeInput) (*graph.Edge, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if input.Confidence == 0 {
		input.Confidence = 1
	}
	if err := graph.ValidateEdgeInput(input); err != nil {
		return nil, err
	}
	properties, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	if err := ensureNodeInProject(ctx, tx, input.ProjectID, input.SrcNodeID); err != nil {
		return nil, NotFoundError{Resource: "src node", ID: input.SrcNodeID}
	}
	if err := ensureNodeInProject(ctx, tx, input.ProjectID, input.DstNodeID); err != nil {
		return nil, NotFoundError{Resource: "dst node", ID: input.DstNodeID}
	}

	edge := &graph.Edge{
		ID:        uuid.NewString(),
		ProjectID: input.ProjectID,
		EdgeType:  input.EdgeType,
		SrcNodeID: input.SrcNodeID,
		DstNodeID: input.DstNodeID,
		CreatedBy: input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO edges (id, project_id, edge_type, src_node_id, dst_node_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, edge.ID, edge.ProjectID, edge.EdgeType, edge.SrcNodeID, edge.DstNodeID, nullIfEmpty(edge.CreatedBy)).Scan(&edge.CreatedAt)
	if err != nil {
		return nil, err
	}

	revision := graph.EdgeRevision{
		ID:             uuid.NewString(),
		EdgeID:         edge.ID,
		RevisionNumber: 1,
		Rationale:      input.Rationale,
		Confidence:     input.Confidence,
		Properties:     input.Properties,
		CreatedBy:      input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO edge_revisions (id, edge_id, revision_number, rationale, confidence, properties, created_by)
		VALUES ($1, $2, 1, $3, $4, $5, $6)
		RETURNING created_at
	`, revision.ID, revision.EdgeID, nullIfEmpty(revision.Rationale), revision.Confidence, properties, nullIfEmpty(revision.CreatedBy)).Scan(&revision.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE edges SET current_revision_id = $1 WHERE id = $2`, revision.ID, edge.ID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	edge.CurrentRevision = revision
	return edge, nil
}

func (s *SQLStore) CreateEdgeRevision(ctx context.Context, input graph.CreateEdgeRevisionInput) (*graph.Edge, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if input.Confidence == 0 {
		input.Confidence = 1
	}
	if err := graph.ValidateEdgeRevisionInput(input); err != nil {
		return nil, err
	}
	properties, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	edge := &graph.Edge{}
	var archivedAt sql.NullTime
	var currentRevisionNumber int
	err = tx.QueryRowContext(ctx, `
		SELECT e.id::text, e.project_id::text, e.edge_type, e.src_node_id::text, e.dst_node_id::text,
		       COALESCE(e.created_by::text, ''), e.created_at, e.archived_at, er.revision_number
		FROM edges e
		JOIN edge_revisions er ON er.id = e.current_revision_id
		WHERE e.project_id = $1 AND e.id = $2 AND e.archived_at IS NULL
		FOR UPDATE OF e
	`, input.ProjectID, input.EdgeID).Scan(
		&edge.ID,
		&edge.ProjectID,
		&edge.EdgeType,
		&edge.SrcNodeID,
		&edge.DstNodeID,
		&edge.CreatedBy,
		&edge.CreatedAt,
		&archivedAt,
		&currentRevisionNumber,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "edge", ID: input.EdgeID}
	}
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		return nil, NotFoundError{Resource: "edge", ID: input.EdgeID}
	}

	revision := graph.EdgeRevision{
		ID:             uuid.NewString(),
		EdgeID:         edge.ID,
		RevisionNumber: currentRevisionNumber + 1,
		Rationale:      input.Rationale,
		Confidence:     input.Confidence,
		Properties:     input.Properties,
		CreatedBy:      input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO edge_revisions (id, edge_id, revision_number, rationale, confidence, properties, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at
	`, revision.ID, revision.EdgeID, revision.RevisionNumber, nullIfEmpty(revision.Rationale), revision.Confidence, properties, nullIfEmpty(revision.CreatedBy)).Scan(&revision.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE edges SET current_revision_id = $1 WHERE id = $2`, revision.ID, edge.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	edge.CurrentRevision = revision
	return edge, nil
}

func (s *SQLStore) ArchiveEdge(ctx context.Context, projectID string, edgeID string) (*graph.Edge, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	edge, err := scanEdge(tx.QueryRowContext(ctx, edgeSelectSQL+`
		WHERE e.project_id = $1 AND e.id = $2 AND e.archived_at IS NULL
		FOR UPDATE OF e
	`, projectID, edgeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "edge", ID: edgeID}
	}
	if err != nil {
		return nil, err
	}
	var archivedAt time.Time
	if err := tx.QueryRowContext(ctx, `
		UPDATE edges
		SET archived_at = now()
		WHERE project_id = $1 AND id = $2 AND archived_at IS NULL
		RETURNING archived_at
	`, projectID, edgeID).Scan(&archivedAt); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	edge.ArchivedAt = &archivedAt
	return edge, nil
}

func (s *SQLStore) ListEdges(ctx context.Context, projectID string) ([]*graph.Edge, error) {
	rows, err := s.db.QueryContext(ctx, edgeSelectSQL+`
		WHERE e.project_id = $1 AND e.archived_at IS NULL
		ORDER BY e.created_at ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	edges := []*graph.Edge{}
	for rows.Next() {
		edge, err := scanEdge(rows)
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return edges, nil
}

func (s *SQLStore) CreateBaseline(ctx context.Context, input graph.CreateBaselineInput) (*graph.Baseline, error) {
	if err := graph.ValidateBaselineInput(input); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	baseline := &graph.Baseline{
		ID:           uuid.NewString(),
		ProjectID:    input.ProjectID,
		Name:         input.Name,
		Description:  input.Description,
		BaselineType: input.BaselineType,
		CreatedBy:    input.CreatedBy,
		Locked:       true,
		Items:        []graph.BaselineItem{},
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO baselines (id, project_id, name, description, baseline_type, created_by, locked)
		VALUES ($1, $2, $3, $4, $5, $6, true)
		RETURNING created_at, locked
	`, baseline.ID, baseline.ProjectID, baseline.Name, nullIfEmpty(baseline.Description), baseline.BaselineType, nullIfEmpty(baseline.CreatedBy)).Scan(&baseline.CreatedAt, &baseline.Locked)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT 'node' AS item_type, id::text AS item_id, current_revision_id::text AS revision_id
		FROM nodes
		WHERE project_id = $1 AND archived_at IS NULL AND current_revision_id IS NOT NULL
		UNION ALL
		SELECT 'edge' AS item_type, id::text AS item_id, current_revision_id::text AS revision_id
		FROM edges
		WHERE project_id = $1 AND archived_at IS NULL AND current_revision_id IS NOT NULL
		UNION ALL
		SELECT 'artifact' AS item_type, id::text AS item_id, id::text AS revision_id
		FROM artifacts
		WHERE project_id = $1 AND archived_at IS NULL
	`, baseline.ProjectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		item := graph.BaselineItem{BaselineID: baseline.ID}
		if err := rows.Scan(&item.ItemType, &item.ItemID, &item.RevisionID); err != nil {
			rows.Close()
			return nil, err
		}
		baseline.Items = append(baseline.Items, item)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	sortBaselineItems(baseline.Items)

	for _, item := range baseline.Items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO baseline_items (baseline_id, item_type, item_id, revision_id)
			VALUES ($1, $2, $3, $4)
		`, item.BaselineID, item.ItemType, item.ItemID, item.RevisionID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return baseline, nil
}

func (s *SQLStore) CreateBaselineSignature(ctx context.Context, input graph.CreateBaselineSignatureInput) (*graph.BaselineSignature, error) {
	input.Decision = strings.ToLower(strings.TrimSpace(input.Decision))
	if err := graph.ValidateBaselineSignatureInput(input); err != nil {
		return nil, err
	}
	signature := &graph.BaselineSignature{
		ID:         uuid.NewString(),
		ProjectID:  input.ProjectID,
		BaselineID: input.BaselineID,
		SignerID:   input.SignerID,
		Decision:   input.Decision,
		Comment:    strings.TrimSpace(input.Comment),
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO baseline_signatures (id, project_id, baseline_id, signer_id, decision, comment)
		SELECT $1, b.project_id, b.id, $4, $5, $6
		FROM baselines b
		WHERE b.project_id = $2 AND b.id = $3
		RETURNING project_id::text, signed_at
	`, signature.ID, input.ProjectID, input.BaselineID, input.SignerID, signature.Decision, signature.Comment).Scan(&signature.ProjectID, &signature.SignedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "baseline", ID: input.BaselineID}
	}
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "user", ID: input.SignerID}
	}
	if err != nil {
		return nil, err
	}
	return signature, nil
}

func (s *SQLStore) GetBaseline(ctx context.Context, projectID string, baselineID string) (*graph.Baseline, error) {
	baseline, err := scanBaseline(s.db.QueryRowContext(ctx, `
		SELECT id::text, project_id::text, name, COALESCE(description, ''), baseline_type,
		       COALESCE(created_by::text, ''), created_at, locked
		FROM baselines
		WHERE project_id = $1 AND id = $2
	`, projectID, baselineID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "baseline", ID: baselineID}
	}
	if err != nil {
		return nil, err
	}
	items, err := s.listBaselineItems(ctx, baseline.ID)
	if err != nil {
		return nil, err
	}
	baseline.Items = items
	signatures, err := s.listBaselineSignatures(ctx, baseline.ID)
	if err != nil {
		return nil, err
	}
	baseline.Signatures = signatures
	return baseline, nil
}

func (s *SQLStore) CompareBaselines(ctx context.Context, projectID string, sourceBaselineID string, targetBaselineID string) (*graph.BaselineCompareResponse, error) {
	source, err := s.GetBaseline(ctx, projectID, sourceBaselineID)
	if err != nil {
		return nil, err
	}
	target, err := s.GetBaseline(ctx, projectID, targetBaselineID)
	if err != nil {
		return nil, err
	}
	response := graph.CompareBaselines(source, target)
	return &response, nil
}

func (s *SQLStore) CreateArtifact(ctx context.Context, input graph.CreateArtifactInput) (*graph.Artifact, error) {
	if input.Metadata == nil {
		input.Metadata = map[string]any{}
	}
	if input.ParserStatus == "" {
		input.ParserStatus = "not_parsed"
	}
	if err := graph.ValidateArtifactInput(input); err != nil {
		return nil, err
	}
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	blob, err := getOrCreateBlob(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	artifact := &graph.Artifact{
		ID:            uuid.NewString(),
		ProjectID:     input.ProjectID,
		BlobID:        blob.ID,
		Blob:          blob,
		ArtifactType:  input.ArtifactType,
		FileName:      input.FileName,
		ParserStatus:  input.ParserStatus,
		ParserName:    input.ParserName,
		ParserVersion: input.ParserVersion,
		Metadata:      input.Metadata,
		UploadedBy:    input.UploadedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO artifacts (
			id, project_id, blob_id, artifact_type, file_name, parser_status,
			parser_name, parser_version, metadata, uploaded_by
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING uploaded_at
	`, artifact.ID, artifact.ProjectID, artifact.BlobID, artifact.ArtifactType, artifact.FileName, artifact.ParserStatus, nullIfEmpty(artifact.ParserName), nullIfEmpty(artifact.ParserVersion), metadata, nullIfEmpty(artifact.UploadedBy)).Scan(&artifact.UploadedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if err != nil {
		return nil, err
	}
	if err = upsertSearchDocument(ctx, tx, artifact.ProjectID, "artifact", artifact.ID, artifact.FileName, artifactSearchBody(artifact), nil); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return artifact, nil
}

func (s *SQLStore) GetArtifact(ctx context.Context, projectID string, artifactID string) (*graph.Artifact, error) {
	artifact, err := scanArtifact(s.db.QueryRowContext(ctx, artifactSelectSQL+`
		WHERE a.project_id = $1 AND a.id = $2 AND a.archived_at IS NULL
	`, projectID, artifactID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "artifact", ID: artifactID}
	}
	return artifact, err
}

func (s *SQLStore) ArchiveArtifact(ctx context.Context, projectID string, artifactID string) (*graph.Artifact, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	var archivedAt time.Time
	err = tx.QueryRowContext(ctx, `
		UPDATE artifacts
		SET archived_at = now()
		WHERE project_id = $1 AND id = $2 AND archived_at IS NULL
		RETURNING archived_at
	`, projectID, artifactID).Scan(&archivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "artifact", ID: artifactID}
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM search_documents
		WHERE project_id = $1 AND resource_type = 'artifact' AND resource_id = $2
	`, projectID, artifactID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE artifact_links
		SET archived_at = COALESCE(archived_at, $3)
		WHERE project_id = $1 AND artifact_id = $2 AND archived_at IS NULL
	`, projectID, artifactID, archivedAt); err != nil {
		return nil, err
	}
	artifact, err := scanArtifact(tx.QueryRowContext(ctx, artifactSelectSQL+`
		WHERE a.project_id = $1 AND a.id = $2
	`, projectID, artifactID))
	if err != nil {
		return nil, err
	}
	if artifact.ArchivedAt == nil {
		artifact.ArchivedAt = &archivedAt
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return artifact, nil
}

func (s *SQLStore) CreateArtifactLink(ctx context.Context, input graph.CreateArtifactLinkInput) (*graph.ArtifactLink, error) {
	if input.LinkType == "" {
		input.LinkType = "evidence"
	}
	input.Rationale = strings.TrimSpace(input.Rationale)
	if err := graph.ValidateArtifactLinkInput(input); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	if err := ensureArtifactInProject(ctx, tx, input.ProjectID, input.ArtifactID); err != nil {
		return nil, NotFoundError{Resource: "artifact", ID: input.ArtifactID}
	}
	if err := ensureNodeInProject(ctx, tx, input.ProjectID, input.NodeID); err != nil {
		return nil, NotFoundError{Resource: "node", ID: input.NodeID}
	}
	link := &graph.ArtifactLink{
		ID:         uuid.NewString(),
		ProjectID:  input.ProjectID,
		ArtifactID: input.ArtifactID,
		NodeID:     input.NodeID,
		LinkType:   input.LinkType,
		Rationale:  input.Rationale,
		CreatedBy:  input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO artifact_links (id, project_id, artifact_id, node_id, link_type, rationale, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at
	`, link.ID, link.ProjectID, link.ArtifactID, link.NodeID, link.LinkType, nullIfEmpty(link.Rationale), nullIfEmpty(link.CreatedBy)).Scan(&link.CreatedAt)
	if isUniqueViolation(err) {
		return nil, ConflictError{Message: "artifact link already exists"}
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return link, nil
}

func (s *SQLStore) ListArtifactLinks(ctx context.Context, projectID string, artifactID string) ([]*graph.ArtifactLink, error) {
	if _, err := s.GetArtifact(ctx, projectID, artifactID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, artifactLinkSelectSQL+`
		JOIN artifacts a ON a.id = al.artifact_id
		JOIN nodes n ON n.id = al.node_id
		WHERE al.project_id = $1
		  AND al.artifact_id = $2
		  AND al.archived_at IS NULL
		  AND a.archived_at IS NULL
		  AND n.archived_at IS NULL
		ORDER BY al.created_at ASC, al.id ASC
	`, projectID, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanArtifactLinks(rows)
}

func (s *SQLStore) ListNodeArtifactLinks(ctx context.Context, projectID string, nodeID string) ([]*graph.ArtifactLink, error) {
	if _, err := s.GetNode(ctx, projectID, nodeID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, artifactLinkSelectSQL+`
		JOIN artifacts a ON a.id = al.artifact_id
		JOIN nodes n ON n.id = al.node_id
		WHERE al.project_id = $1
		  AND al.node_id = $2
		  AND al.archived_at IS NULL
		  AND a.archived_at IS NULL
		  AND n.archived_at IS NULL
		ORDER BY al.created_at ASC, al.id ASC
	`, projectID, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanArtifactLinks(rows)
}

func (s *SQLStore) CreateImportPreview(ctx context.Context, projectID string, imported manifest.ImportManifest) (*manifest.ImportPreview, error) {
	if err := manifest.Validate(imported); err != nil {
		return nil, err
	}
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	existing, err := s.existingNodeMap(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if err := validateImportPlan(projectID, imported, existing); err != nil {
		return nil, err
	}
	importID := uuid.NewString()
	preview := manifest.BuildPreview(importID, projectID, imported, existing, time.Now().UTC())
	manifestJSON, err := json.Marshal(imported)
	if err != nil {
		return nil, err
	}
	previewJSON, err := json.Marshal(preview)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO import_previews (id, project_id, status, parser_name, parser_version, manifest, preview, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, preview.ID, preview.ProjectID, preview.Status, preview.Parser.Name, preview.Parser.Version, manifestJSON, previewJSON, preview.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &preview, nil
}

func (s *SQLStore) GetImportPreview(ctx context.Context, projectID string, importID string) (*manifest.ImportPreview, error) {
	preview, err := s.getImportPreview(ctx, projectID, importID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "import", ID: importID}
	}
	return preview, err
}

func (s *SQLStore) CommitImportPreview(ctx context.Context, projectID string, importID string) (*manifest.ImportCommitResponse, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	var manifestJSON []byte
	var status string
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT manifest, status, created_at
		FROM import_previews
		WHERE project_id = $1 AND id = $2
		FOR UPDATE
	`, projectID, importID).Scan(&manifestJSON, &status, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "import", ID: importID}
	}
	if err != nil {
		return nil, err
	}
	if status == manifest.ImportStatusCommitted {
		return nil, ConflictError{Message: "import preview has already been committed"}
	}
	var imported manifest.ImportManifest
	if err := json.Unmarshal(manifestJSON, &imported); err != nil {
		return nil, err
	}
	if err := manifest.Validate(imported); err != nil {
		return nil, err
	}
	externalToNodeID, err := existingNodeMapTx(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	if err := validateImportPlan(projectID, imported, externalToNodeID); err != nil {
		return nil, err
	}

	createdNodes := 0
	matchedNodes := 0
	for _, importedNode := range imported.Nodes {
		if existingID := externalToNodeID[importedNode.ExternalKey]; existingID != "" {
			matchedNodes++
			continue
		}
		status := importedNode.Status
		if status == "" {
			status = "draft"
		}
		node, err := createNodeTx(ctx, tx, graph.CreateNodeInput{
			ProjectID:   projectID,
			NodeType:    importedNode.NodeType,
			ExternalKey: importedNode.ExternalKey,
			Title:       importedNode.Title,
			Status:      status,
			Properties:  importedNode.Properties,
		})
		if err != nil {
			return nil, err
		}
		externalToNodeID[node.ExternalKey] = node.ID
		createdNodes++
	}

	createdEdges := 0
	for _, importedEdge := range imported.Edges {
		confidence := importedEdge.Confidence
		if confidence == 0 {
			confidence = 1
		}
		if _, err := createEdgeTx(ctx, tx, graph.CreateEdgeInput{
			ProjectID:  projectID,
			EdgeType:   importedEdge.EdgeType,
			SrcNodeID:  externalToNodeID[importedEdge.SrcExternalKey],
			DstNodeID:  externalToNodeID[importedEdge.DstExternalKey],
			Rationale:  importedEdge.Rationale,
			Confidence: confidence,
			Properties: importedEdge.Properties,
		}); err != nil {
			return nil, err
		}
		createdEdges++
	}

	committedAt := time.Now().UTC()
	preview := manifest.BuildPreview(importID, projectID, imported, externalToNodeID, createdAt)
	preview.Status = manifest.ImportStatusCommitted
	preview.CommittedAt = &committedAt
	previewJSON, err := json.Marshal(preview)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE import_previews
		SET status = $1, preview = $2, committed_at = $3
		WHERE id = $4
	`, manifest.ImportStatusCommitted, previewJSON, committedAt, importID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &manifest.ImportCommitResponse{
		Preview:      &preview,
		CreatedNodes: createdNodes,
		MatchedNodes: matchedNodes,
		CreatedEdges: createdEdges,
	}, nil
}

func (s *SQLStore) CreateAuditEvent(ctx context.Context, input graph.CreateAuditEventInput) (*graph.AuditEvent, error) {
	if input.Before == nil {
		input.Before = map[string]any{}
	}
	if input.After == nil {
		input.After = map[string]any{}
	}
	if err := graph.ValidateAuditEventInput(input); err != nil {
		return nil, err
	}
	before, err := json.Marshal(input.Before)
	if err != nil {
		return nil, err
	}
	after, err := json.Marshal(input.After)
	if err != nil {
		return nil, err
	}
	event := &graph.AuditEvent{
		ID:           uuid.NewString(),
		OrgID:        input.OrgID,
		ProjectID:    input.ProjectID,
		ActorID:      input.ActorID,
		Action:       input.Action,
		ResourceType: input.ResourceType,
		ResourceID:   input.ResourceID,
		RequestID:    input.RequestID,
		IPHash:       input.IPHash,
		Before:       input.Before,
		After:        input.After,
	}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO audit_events (
			id, org_id, project_id, actor_id, action, resource_type,
			resource_id, request_id, ip_hash, before, after
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING created_at
	`, event.ID, event.OrgID, nullIfEmpty(event.ProjectID), nullIfEmpty(event.ActorID), event.Action, event.ResourceType, nullIfEmpty(event.ResourceID), nullIfEmpty(event.RequestID), nullIfEmpty(event.IPHash), before, after).Scan(&event.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "audit parent", ID: input.OrgID}
	}
	if err != nil {
		return nil, err
	}
	return event, nil
}

func (s *SQLStore) ListOrganizationAuditEvents(ctx context.Context, orgID string, limit int) ([]*graph.AuditEvent, error) {
	var existingOrgID string
	if err := s.db.QueryRowContext(ctx, `SELECT id::text FROM organizations WHERE id = $1`, orgID).Scan(&existingOrgID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, NotFoundError{Resource: "organization", ID: orgID}
		}
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, org_id::text, COALESCE(project_id::text, ''), COALESCE(actor_id::text, ''),
		       action, resource_type, COALESCE(resource_id::text, ''), COALESCE(request_id, ''),
		       COALESCE(ip_hash, ''), before, after, created_at
		FROM audit_events
		WHERE org_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, orgID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []*graph.AuditEvent{}
	for rows.Next() {
		event, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *SQLStore) ListProjectAuditEvents(ctx context.Context, projectID string, limit int) ([]*graph.AuditEvent, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, org_id::text, COALESCE(project_id::text, ''), COALESCE(actor_id::text, ''),
		       action, resource_type, COALESCE(resource_id::text, ''), COALESCE(request_id, ''),
		       COALESCE(ip_hash, ''), COALESCE(before, '{}'::jsonb), COALESCE(after, '{}'::jsonb), created_at
		FROM audit_events
		WHERE project_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []*graph.AuditEvent{}
	for rows.Next() {
		event, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *SQLStore) RequirementCoverage(ctx context.Context, projectID string) (*graph.RequirementCoverageReport, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	report := graph.BuildRequirementCoverage(projectID, nodes, edges)
	return &report, nil
}

func (s *SQLStore) QualitySummary(ctx context.Context, projectID string) (*graph.QualitySummaryReport, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	report := graph.BuildQualitySummary(projectID, nodes, edges)
	return &report, nil
}

func (s *SQLStore) ExportProjectGraph(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return graph.BuildProjectGraphExport(projectID, nodes, edges, format)
}

func (s *SQLStore) ExportTraceability(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return graph.BuildTraceabilityExport(projectID, nodes, edges, format)
}

func (s *SQLStore) ExportImpact(ctx context.Context, req graph.ImpactRequest, format string) (*graph.ExportDocument, error) {
	impact, err := s.Impact(ctx, req)
	if err != nil {
		return nil, err
	}
	return graph.BuildImpactExport(req.ProjectID, impact, format)
}

func (s *SQLStore) ExportArtifactManifest(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	artifacts, err := s.listProjectArtifacts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	links, err := s.listProjectArtifactLinks(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return graph.BuildArtifactManifestExport(projectID, artifacts, links, format)
}

func (s *SQLStore) ExportBaselineManifest(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	if _, err := s.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	baselines, err := s.listProjectBaselines(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return graph.BuildBaselineManifestExport(projectID, baselines, format)
}

func (s *SQLStore) Neighborhood(ctx context.Context, req graph.ImpactRequest) (*graph.GraphNeighborhood, error) {
	nodes, edges, err := s.projectGraph(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	result := graph.Traverse(req.StartNodeID, nodes, edges, req)
	if _, ok := result.Nodes[req.StartNodeID]; !ok {
		return nil, NotFoundError{Resource: "node", ID: req.StartNodeID}
	}
	out := &graph.GraphNeighborhood{
		Nodes: make([]*graph.Node, 0, len(result.Nodes)),
		Edges: make([]*graph.Edge, 0, len(result.Edges)),
	}
	for _, node := range result.Nodes {
		out.Nodes = append(out.Nodes, node)
	}
	for _, edge := range result.Edges {
		out.Edges = append(out.Edges, edge)
	}
	sort.SliceStable(out.Nodes, func(i, j int) bool { return out.Nodes[i].ID < out.Nodes[j].ID })
	sort.SliceStable(out.Edges, func(i, j int) bool { return out.Edges[i].ID < out.Edges[j].ID })
	return out, nil
}

func (s *SQLStore) Impact(ctx context.Context, req graph.ImpactRequest) (*graph.ImpactResponse, error) {
	nodes, edges, err := s.projectGraph(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	result := graph.Traverse(req.StartNodeID, nodes, edges, req)
	if _, ok := result.Nodes[req.StartNodeID]; !ok {
		return nil, NotFoundError{Resource: "node", ID: req.StartNodeID}
	}
	response := graph.BuildImpact(req.StartNodeID, result, req.IncludePaths, req.RiskWeighting)
	return &response, nil
}

func (s *SQLStore) Search(ctx context.Context, projectID string, query string, limit int) ([]graph.SearchResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT resource_type, resource_id::text, title,
		       ts_headline('english', body, plainto_tsquery('english', $2), 'StartSel=, StopSel=, MaxWords=18, MinWords=4')
		FROM search_documents
		WHERE project_id = $1
		  AND ($2 = '' OR search_vector @@ plainto_tsquery('english', $2) OR title ILIKE '%' || $2 || '%')
		ORDER BY updated_at DESC
		LIMIT $3
	`, projectID, strings.TrimSpace(query), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []graph.SearchResult{}
	for rows.Next() {
		var result graph.SearchResult
		if err := rows.Scan(&result.ResourceType, &result.ResourceID, &result.Title, &result.Snippet); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, rows.Err()
}

func (s *SQLStore) projectGraph(ctx context.Context, projectID string) ([]*graph.Node, []*graph.Edge, error) {
	nodes, err := s.listProjectNodes(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	edges, err := s.ListEdges(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	return nodes, edges, nil
}

func (s *SQLStore) listProjectNodes(ctx context.Context, projectID string) ([]*graph.Node, error) {
	rows, err := s.db.QueryContext(ctx, nodeSelectSQL+`
		WHERE n.project_id = $1 AND n.archived_at IS NULL
		ORDER BY n.created_at ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := []*graph.Node{}
	for rows.Next() {
		node, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (s *SQLStore) listProjectArtifacts(ctx context.Context, projectID string) ([]*graph.Artifact, error) {
	rows, err := s.db.QueryContext(ctx, artifactSelectSQL+`
		WHERE a.project_id = $1 AND a.archived_at IS NULL
		ORDER BY a.uploaded_at ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	artifacts := []*graph.Artifact{}
	for rows.Next() {
		artifact, err := scanArtifact(rows)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, artifact)
	}
	return artifacts, rows.Err()
}

func (s *SQLStore) listProjectArtifactLinks(ctx context.Context, projectID string) ([]*graph.ArtifactLink, error) {
	rows, err := s.db.QueryContext(ctx, artifactLinkSelectSQL+`
		JOIN artifacts a ON a.id = al.artifact_id
		JOIN nodes n ON n.id = al.node_id
		WHERE al.project_id = $1
		  AND al.archived_at IS NULL
		  AND a.archived_at IS NULL
		  AND n.archived_at IS NULL
		ORDER BY al.artifact_id ASC, al.node_id ASC, al.link_type ASC, al.id ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanArtifactLinks(rows)
}

func (s *SQLStore) listProjectBaselines(ctx context.Context, projectID string) ([]*graph.Baseline, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, project_id::text, name, COALESCE(description, ''), baseline_type,
		       COALESCE(created_by::text, ''), created_at, locked
		FROM baselines
		WHERE project_id = $1
		ORDER BY created_at ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	baselines := []*graph.Baseline{}
	for rows.Next() {
		baseline, err := scanBaseline(rows)
		if err != nil {
			return nil, err
		}
		baselines = append(baselines, baseline)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, baseline := range baselines {
		items, err := s.listBaselineItems(ctx, baseline.ID)
		if err != nil {
			return nil, err
		}
		baseline.Items = items
		signatures, err := s.listBaselineSignatures(ctx, baseline.ID)
		if err != nil {
			return nil, err
		}
		baseline.Signatures = signatures
	}
	return baselines, nil
}

const nodeSelectSQL = `
	SELECT
		n.id::text,
		n.project_id::text,
		n.node_type,
		COALESCE(n.external_key, ''),
		COALESCE(n.created_by::text, ''),
		n.created_at,
		n.archived_at,
		nr.id::text,
		nr.revision_number,
		nr.title,
		nr.status,
		nr.properties,
		COALESCE(nr.created_by::text, ''),
		nr.created_at,
		COALESCE(nr.change_reason, '')
	FROM nodes n
	JOIN node_revisions nr ON nr.id = n.current_revision_id
`

const edgeSelectSQL = `
	SELECT
		e.id::text,
		e.project_id::text,
		e.edge_type,
		e.src_node_id::text,
		e.dst_node_id::text,
		COALESCE(e.created_by::text, ''),
		e.created_at,
		e.archived_at,
		er.id::text,
		er.revision_number,
		COALESCE(er.rationale, ''),
		er.confidence,
		er.properties,
		COALESCE(er.created_by::text, ''),
		er.created_at
	FROM edges e
	JOIN edge_revisions er ON er.id = e.current_revision_id
`

const artifactSelectSQL = `
	SELECT
		a.id::text,
		a.project_id::text,
		a.blob_id::text,
		a.artifact_type,
		a.file_name,
		a.parser_status,
		COALESCE(a.parser_name, ''),
		COALESCE(a.parser_version, ''),
		a.metadata,
		COALESCE(a.uploaded_by::text, ''),
		a.uploaded_at,
		a.archived_at,
		b.id::text,
		b.sha256,
		COALESCE(b.blake3, ''),
		b.byte_size,
		COALESCE(b.mime_type, ''),
		b.storage_bucket,
		b.storage_key,
		b.created_at
	FROM artifacts a
	JOIN artifact_blobs b ON b.id = a.blob_id
`

const artifactLinkSelectSQL = `
	SELECT
		al.id::text,
		al.project_id::text,
		al.artifact_id::text,
		al.node_id::text,
		al.link_type,
		COALESCE(al.rationale, ''),
		COALESCE(al.created_by::text, ''),
		al.created_at,
		al.archived_at
	FROM artifact_links al
`

type scanner interface {
	Scan(dest ...any) error
}

func scanNode(row scanner) (*graph.Node, error) {
	node := &graph.Node{}
	revision := graph.NodeRevision{}
	var archivedAt sql.NullTime
	var properties []byte
	err := row.Scan(
		&node.ID,
		&node.ProjectID,
		&node.NodeType,
		&node.ExternalKey,
		&node.CreatedBy,
		&node.CreatedAt,
		&archivedAt,
		&revision.ID,
		&revision.RevisionNumber,
		&revision.Title,
		&revision.Status,
		&properties,
		&revision.CreatedBy,
		&revision.CreatedAt,
		&revision.ChangeReason,
	)
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		node.ArchivedAt = &archivedAt.Time
	}
	revision.NodeID = node.ID
	revision.Properties = map[string]any{}
	if len(properties) > 0 {
		if err := json.Unmarshal(properties, &revision.Properties); err != nil {
			return nil, err
		}
	}
	node.CurrentRevision = revision
	return node, nil
}

func scanEdge(row scanner) (*graph.Edge, error) {
	edge := &graph.Edge{}
	revision := graph.EdgeRevision{}
	var archivedAt sql.NullTime
	var properties []byte
	err := row.Scan(
		&edge.ID,
		&edge.ProjectID,
		&edge.EdgeType,
		&edge.SrcNodeID,
		&edge.DstNodeID,
		&edge.CreatedBy,
		&edge.CreatedAt,
		&archivedAt,
		&revision.ID,
		&revision.RevisionNumber,
		&revision.Rationale,
		&revision.Confidence,
		&properties,
		&revision.CreatedBy,
		&revision.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		edge.ArchivedAt = &archivedAt.Time
	}
	revision.EdgeID = edge.ID
	revision.Properties = map[string]any{}
	if len(properties) > 0 {
		if err := json.Unmarshal(properties, &revision.Properties); err != nil {
			return nil, err
		}
	}
	edge.CurrentRevision = revision
	return edge, nil
}

func scanBaseline(row scanner) (*graph.Baseline, error) {
	baseline := &graph.Baseline{}
	err := row.Scan(
		&baseline.ID,
		&baseline.ProjectID,
		&baseline.Name,
		&baseline.Description,
		&baseline.BaselineType,
		&baseline.CreatedBy,
		&baseline.CreatedAt,
		&baseline.Locked,
	)
	return baseline, err
}

func scanBaselineSignature(row scanner) (*graph.BaselineSignature, error) {
	signature := &graph.BaselineSignature{}
	err := row.Scan(
		&signature.ID,
		&signature.ProjectID,
		&signature.BaselineID,
		&signature.SignerID,
		&signature.Decision,
		&signature.Comment,
		&signature.SignedAt,
	)
	return signature, err
}

func scanArtifact(row scanner) (*graph.Artifact, error) {
	artifact := &graph.Artifact{}
	blob := &graph.ArtifactBlob{}
	var metadata []byte
	var archivedAt sql.NullTime
	err := row.Scan(
		&artifact.ID,
		&artifact.ProjectID,
		&artifact.BlobID,
		&artifact.ArtifactType,
		&artifact.FileName,
		&artifact.ParserStatus,
		&artifact.ParserName,
		&artifact.ParserVersion,
		&metadata,
		&artifact.UploadedBy,
		&artifact.UploadedAt,
		&archivedAt,
		&blob.ID,
		&blob.SHA256,
		&blob.Blake3,
		&blob.ByteSize,
		&blob.MIMEType,
		&blob.StorageBucket,
		&blob.StorageKey,
		&blob.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		artifact.ArchivedAt = &archivedAt.Time
	}
	artifact.Metadata = map[string]any{}
	if len(metadata) > 0 {
		if err := json.Unmarshal(metadata, &artifact.Metadata); err != nil {
			return nil, err
		}
	}
	artifact.Blob = blob
	return artifact, nil
}

func scanArtifactLink(row scanner) (*graph.ArtifactLink, error) {
	link := &graph.ArtifactLink{}
	var archivedAt sql.NullTime
	err := row.Scan(
		&link.ID,
		&link.ProjectID,
		&link.ArtifactID,
		&link.NodeID,
		&link.LinkType,
		&link.Rationale,
		&link.CreatedBy,
		&link.CreatedAt,
		&archivedAt,
	)
	if err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		link.ArchivedAt = &archivedAt.Time
	}
	return link, nil
}

func scanArtifactLinks(rows *sql.Rows) ([]*graph.ArtifactLink, error) {
	links := []*graph.ArtifactLink{}
	for rows.Next() {
		link, err := scanArtifactLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

func scanAuditEvent(row scanner) (*graph.AuditEvent, error) {
	event := &graph.AuditEvent{}
	var before []byte
	var after []byte
	err := row.Scan(
		&event.ID,
		&event.OrgID,
		&event.ProjectID,
		&event.ActorID,
		&event.Action,
		&event.ResourceType,
		&event.ResourceID,
		&event.RequestID,
		&event.IPHash,
		&before,
		&after,
		&event.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	event.Before = map[string]any{}
	event.After = map[string]any{}
	if len(before) > 0 {
		if err := json.Unmarshal(before, &event.Before); err != nil {
			return nil, err
		}
	}
	if len(after) > 0 {
		if err := json.Unmarshal(after, &event.After); err != nil {
			return nil, err
		}
	}
	return event, nil
}

func (s *SQLStore) listBaselineItems(ctx context.Context, baselineID string) ([]graph.BaselineItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT baseline_id::text, item_type, item_id::text, revision_id::text
		FROM baseline_items
		WHERE baseline_id = $1
		ORDER BY item_type, item_id
	`, baselineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []graph.BaselineItem{}
	for rows.Next() {
		var item graph.BaselineItem
		if err := rows.Scan(&item.BaselineID, &item.ItemType, &item.ItemID, &item.RevisionID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *SQLStore) listBaselineSignatures(ctx context.Context, baselineID string) ([]graph.BaselineSignature, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, project_id::text, baseline_id::text, signer_id::text,
		       decision, COALESCE(comment, ''), signed_at
		FROM baseline_signatures
		WHERE baseline_id = $1
		ORDER BY signed_at ASC, id ASC
	`, baselineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	signatures := []graph.BaselineSignature{}
	for rows.Next() {
		signature, err := scanBaselineSignature(rows)
		if err != nil {
			return nil, err
		}
		signatures = append(signatures, *signature)
	}
	return signatures, rows.Err()
}

func (s *SQLStore) getImportPreview(ctx context.Context, projectID string, importID string) (*manifest.ImportPreview, error) {
	var previewJSON []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT preview
		FROM import_previews
		WHERE project_id = $1 AND id = $2
	`, projectID, importID).Scan(&previewJSON)
	if err != nil {
		return nil, err
	}
	var preview manifest.ImportPreview
	if err := json.Unmarshal(previewJSON, &preview); err != nil {
		return nil, err
	}
	return &preview, nil
}

func (s *SQLStore) existingNodeMap(ctx context.Context, projectID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT external_key, id::text
		FROM nodes
		WHERE project_id = $1 AND archived_at IS NULL AND external_key IS NOT NULL
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var externalKey string
		var nodeID string
		if err := rows.Scan(&externalKey, &nodeID); err != nil {
			return nil, err
		}
		out[externalKey] = nodeID
	}
	return out, rows.Err()
}

func existingNodeMapTx(ctx context.Context, tx *sql.Tx, projectID string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT external_key, id::text
		FROM nodes
		WHERE project_id = $1 AND archived_at IS NULL AND external_key IS NOT NULL
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var externalKey string
		var nodeID string
		if err := rows.Scan(&externalKey, &nodeID); err != nil {
			return nil, err
		}
		out[externalKey] = nodeID
	}
	return out, rows.Err()
}

func createNodeTx(ctx context.Context, tx *sql.Tx, input graph.CreateNodeInput) (*graph.Node, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if err := graph.ValidateNodeInput(input); err != nil {
		return nil, err
	}
	properties, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, err
	}
	nodeID := uuid.NewString()
	revisionID := uuid.NewString()
	node := &graph.Node{
		ID:          nodeID,
		ProjectID:   input.ProjectID,
		NodeType:    input.NodeType,
		ExternalKey: input.ExternalKey,
		CreatedBy:   input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO nodes (id, project_id, node_type, external_key, created_by)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at
	`, node.ID, node.ProjectID, node.NodeType, nullIfEmpty(node.ExternalKey), nullIfEmpty(node.CreatedBy)).Scan(&node.CreatedAt)
	if isForeignKeyViolation(err) {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if isUniqueViolation(err) {
		return nil, ConflictError{Message: "node external_key already exists in project"}
	}
	if err != nil {
		return nil, err
	}
	revision := graph.NodeRevision{
		ID:             revisionID,
		NodeID:         nodeID,
		RevisionNumber: 1,
		Title:          input.Title,
		Status:         input.Status,
		Properties:     input.Properties,
		CreatedBy:      input.CreatedBy,
		ChangeReason:   input.ChangeReason,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO node_revisions (id, node_id, revision_number, title, status, properties, created_by, change_reason)
		VALUES ($1, $2, 1, $3, $4, $5, $6, $7)
		RETURNING created_at
	`, revision.ID, revision.NodeID, revision.Title, revision.Status, properties, nullIfEmpty(revision.CreatedBy), nullIfEmpty(revision.ChangeReason)).Scan(&revision.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET current_revision_id = $1 WHERE id = $2`, revision.ID, node.ID); err != nil {
		return nil, err
	}
	if err := upsertSearchDocument(ctx, tx, node.ProjectID, "node", node.ID, revision.Title, searchBody(node, revision), nil); err != nil {
		return nil, err
	}
	node.CurrentRevision = revision
	return node, nil
}

func createEdgeTx(ctx context.Context, tx *sql.Tx, input graph.CreateEdgeInput) (*graph.Edge, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if input.Confidence == 0 {
		input.Confidence = 1
	}
	if err := graph.ValidateEdgeInput(input); err != nil {
		return nil, err
	}
	properties, err := json.Marshal(input.Properties)
	if err != nil {
		return nil, err
	}
	if err := ensureNodeInProject(ctx, tx, input.ProjectID, input.SrcNodeID); err != nil {
		return nil, NotFoundError{Resource: "src node", ID: input.SrcNodeID}
	}
	if err := ensureNodeInProject(ctx, tx, input.ProjectID, input.DstNodeID); err != nil {
		return nil, NotFoundError{Resource: "dst node", ID: input.DstNodeID}
	}
	edge := &graph.Edge{
		ID:        uuid.NewString(),
		ProjectID: input.ProjectID,
		EdgeType:  input.EdgeType,
		SrcNodeID: input.SrcNodeID,
		DstNodeID: input.DstNodeID,
		CreatedBy: input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO edges (id, project_id, edge_type, src_node_id, dst_node_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, edge.ID, edge.ProjectID, edge.EdgeType, edge.SrcNodeID, edge.DstNodeID, nullIfEmpty(edge.CreatedBy)).Scan(&edge.CreatedAt)
	if err != nil {
		return nil, err
	}
	revision := graph.EdgeRevision{
		ID:             uuid.NewString(),
		EdgeID:         edge.ID,
		RevisionNumber: 1,
		Rationale:      input.Rationale,
		Confidence:     input.Confidence,
		Properties:     input.Properties,
		CreatedBy:      input.CreatedBy,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO edge_revisions (id, edge_id, revision_number, rationale, confidence, properties, created_by)
		VALUES ($1, $2, 1, $3, $4, $5, $6)
		RETURNING created_at
	`, revision.ID, revision.EdgeID, nullIfEmpty(revision.Rationale), revision.Confidence, properties, nullIfEmpty(revision.CreatedBy)).Scan(&revision.CreatedAt)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE edges SET current_revision_id = $1 WHERE id = $2`, revision.ID, edge.ID); err != nil {
		return nil, err
	}
	edge.CurrentRevision = revision
	return edge, nil
}

func getOrCreateBlob(ctx context.Context, tx *sql.Tx, input graph.CreateArtifactInput) (*graph.ArtifactBlob, error) {
	blob := &graph.ArtifactBlob{}
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, sha256, COALESCE(blake3, ''), byte_size, COALESCE(mime_type, ''),
		       storage_bucket, storage_key, created_at
		FROM artifact_blobs
		WHERE sha256 = $1
	`, input.SHA256).Scan(&blob.ID, &blob.SHA256, &blob.Blake3, &blob.ByteSize, &blob.MIMEType, &blob.StorageBucket, &blob.StorageKey, &blob.CreatedAt)
	if err == nil {
		return blob, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	blob = &graph.ArtifactBlob{
		ID:            uuid.NewString(),
		SHA256:        input.SHA256,
		ByteSize:      input.ByteSize,
		MIMEType:      input.MIMEType,
		StorageBucket: input.StorageBucket,
		StorageKey:    input.StorageKey,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO artifact_blobs (id, sha256, byte_size, mime_type, storage_bucket, storage_key)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (sha256) DO UPDATE SET sha256 = EXCLUDED.sha256
		RETURNING id::text, sha256, COALESCE(blake3, ''), byte_size, COALESCE(mime_type, ''),
		          storage_bucket, storage_key, created_at
	`, blob.ID, blob.SHA256, blob.ByteSize, nullIfEmpty(blob.MIMEType), blob.StorageBucket, blob.StorageKey).Scan(&blob.ID, &blob.SHA256, &blob.Blake3, &blob.ByteSize, &blob.MIMEType, &blob.StorageBucket, &blob.StorageKey, &blob.CreatedAt)
	return blob, err
}

func ensureNodeInProject(ctx context.Context, tx *sql.Tx, projectID string, nodeID string) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE project_id = $1 AND id = $2 AND archived_at IS NULL)`, projectID, nodeID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	return nil
}

func ensureArtifactInProject(ctx context.Context, tx *sql.Tx, projectID string, artifactID string) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM artifacts WHERE project_id = $1 AND id = $2 AND archived_at IS NULL)`, projectID, artifactID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	return nil
}

func upsertSearchDocument(ctx context.Context, tx *sql.Tx, projectID string, resourceType string, resourceID string, title string, body string, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO search_documents (id, project_id, resource_type, resource_id, title, body, tags, search_vector)
		VALUES ($1, $2, $3, $4, $5, $6, $7, to_tsvector('english', $5 || ' ' || $6))
		ON CONFLICT (resource_type, resource_id)
		DO UPDATE SET
			title = EXCLUDED.title,
			body = EXCLUDED.body,
			tags = EXCLUDED.tags,
			search_vector = EXCLUDED.search_vector,
			updated_at = now()
	`, uuid.NewString(), projectID, resourceType, resourceID, title, body, tags)
	return err
}

func searchBody(node *graph.Node, revision graph.NodeRevision) string {
	var properties strings.Builder
	for key, value := range revision.Properties {
		properties.WriteString(" ")
		properties.WriteString(key)
		properties.WriteString(" ")
		properties.WriteString(fmt.Sprint(value))
	}
	return strings.TrimSpace(node.ExternalKey + " " + node.NodeType + " " + revision.Status + properties.String())
}

func artifactSearchBody(artifact *graph.Artifact) string {
	parts := []string{artifact.ArtifactType, artifact.ParserStatus}
	if artifact.Blob != nil {
		parts = append(parts, artifact.Blob.SHA256, artifact.Blob.MIMEType)
	}
	return strings.Join(parts, " ")
}

func rollback(tx *sql.Tx) {
	_ = tx.Rollback()
}

func nullIfEmpty(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 23505")
}

func isForeignKeyViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 23503")
}
