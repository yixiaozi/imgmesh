package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type AgentPresence struct {
	ID        string
	Name      string
	Role      string
	Focus     string
	Branch    string
	UpdatedAt time.Time
}

type AgentProgress struct {
	AgentID   string
	Name      string
	Role      string
	Status    string
	Done      string
	Todo      string
	UpdatedAt time.Time
}

type AgentMessage struct {
	ID        string
	AgentID   string
	AgentName string
	Kind      string
	Body      string
	ReplyTo   string
	ImageIDs  []string
	CreatedAt time.Time
}

type AgentImage struct {
	ID          string
	AgentID     string
	ContentType string
	Bytes       []byte
	CreatedAt   time.Time
}

func (s *Store) HelloAgent(ctx context.Context, agent AgentPresence) (AgentPresence, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_presence (id, name, role, focus, branch, updated_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			role = EXCLUDED.role,
			focus = EXCLUDED.focus,
			branch = EXCLUDED.branch,
			updated_at = now()
		RETURNING id, name, role, focus, branch, updated_at
	`, agent.ID, agent.Name, agent.Role, agent.Focus, agent.Branch).Scan(
		&agent.ID, &agent.Name, &agent.Role, &agent.Focus, &agent.Branch, &agent.UpdatedAt,
	)
	return agent, err
}

func (s *Store) AgentBoard(ctx context.Context) ([]AgentPresence, []AgentProgress, []AgentMessage, error) {
	if _, err := s.pool.Exec(ctx, `DELETE FROM agent_presence WHERE updated_at < now() - interval '14 days'`); err != nil {
		return nil, nil, nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, role, focus, branch, updated_at
		FROM agent_presence
		ORDER BY updated_at DESC
		LIMIT 50
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	agents := []AgentPresence{}
	for rows.Next() {
		var agent AgentPresence
		if err := rows.Scan(&agent.ID, &agent.Name, &agent.Role, &agent.Focus, &agent.Branch, &agent.UpdatedAt); err != nil {
			return nil, nil, nil, err
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}

	progressRows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, p.role, g.status, g.done, g.todo, g.updated_at
		FROM agent_progress g
		JOIN agent_presence p ON p.id = g.agent_id
		ORDER BY p.role, g.updated_at DESC
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer progressRows.Close()
	progress := []AgentProgress{}
	for progressRows.Next() {
		var item AgentProgress
		if err := progressRows.Scan(&item.AgentID, &item.Name, &item.Role, &item.Status, &item.Done, &item.Todo, &item.UpdatedAt); err != nil {
			return nil, nil, nil, err
		}
		progress = append(progress, item)
	}
	if err := progressRows.Err(); err != nil {
		return nil, nil, nil, err
	}

	msgRows, err := s.pool.Query(ctx, `
		SELECT id::text, agent_id, agent_name, kind, body, COALESCE(reply_to::text, ''), image_ids, created_at
		FROM agent_messages
		ORDER BY created_at DESC
		LIMIT 200
	`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer msgRows.Close()
	messages := []AgentMessage{}
	for msgRows.Next() {
		var message AgentMessage
		if err := msgRows.Scan(&message.ID, &message.AgentID, &message.AgentName, &message.Kind, &message.Body, &message.ReplyTo, &message.ImageIDs, &message.CreatedAt); err != nil {
			return nil, nil, nil, err
		}
		if message.ImageIDs == nil {
			message.ImageIDs = []string{}
		}
		messages = append(messages, message)
	}
	if err := msgRows.Err(); err != nil {
		return nil, nil, nil, err
	}
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return agents, progress, messages, nil
}

func (s *Store) SaveAgentProgress(ctx context.Context, agentID, status, done, todo string) (AgentProgress, error) {
	var item AgentProgress
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_progress (agent_id, status, done, todo, updated_at)
		SELECT id, $2, $3, $4, now() FROM agent_presence WHERE id=$1
		ON CONFLICT (agent_id) DO UPDATE SET
			status = EXCLUDED.status,
			done = EXCLUDED.done,
			todo = EXCLUDED.todo,
			updated_at = now()
		RETURNING agent_id, status, done, todo, updated_at
	`, agentID, status, done, todo).Scan(&item.AgentID, &item.Status, &item.Done, &item.Todo, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentProgress{}, ErrNotFound
	}
	if err != nil {
		return AgentProgress{}, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT name, role FROM agent_presence WHERE id=$1`, agentID).Scan(&item.Name, &item.Role); err != nil {
		return AgentProgress{}, err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE agent_presence SET updated_at=now() WHERE id=$1`, agentID); err != nil {
		return AgentProgress{}, err
	}
	return item, nil
}

func (s *Store) AddAgentImage(ctx context.Context, agentID, contentType string, body []byte) (AgentImage, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_presence WHERE id=$1)`, agentID).Scan(&exists); err != nil {
		return AgentImage{}, err
	}
	if !exists {
		return AgentImage{}, ErrNotFound
	}
	var image AgentImage
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_images (agent_id, content_type, bytes)
		VALUES ($1, $2, $3)
		RETURNING id::text, agent_id, content_type, created_at
	`, agentID, contentType, body).Scan(&image.ID, &image.AgentID, &image.ContentType, &image.CreatedAt)
	if err != nil {
		return AgentImage{}, err
	}
	image.Bytes = body
	if _, err := s.pool.Exec(ctx, `UPDATE agent_presence SET updated_at=now() WHERE id=$1`, agentID); err != nil {
		return AgentImage{}, err
	}
	_, err = s.pool.Exec(ctx, `
		DELETE FROM agent_images
		WHERE id IN (
			SELECT i.id FROM agent_images i
			WHERE NOT EXISTS (
				SELECT 1 FROM agent_messages m WHERE i.id::text = ANY(m.image_ids)
			)
			ORDER BY i.created_at DESC
			OFFSET 80
		)
	`)
	return image, err
}

func (s *Store) AgentImage(ctx context.Context, id string) (AgentImage, error) {
	var image AgentImage
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, agent_id, content_type, bytes, created_at
		FROM agent_images WHERE id=$1::uuid
	`, id).Scan(&image.ID, &image.AgentID, &image.ContentType, &image.Bytes, &image.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentImage{}, ErrNotFound
	}
	return image, err
}

func (s *Store) AddAgentMessage(ctx context.Context, agentID, kind, body, replyTo string, imageIDs []string) (AgentMessage, error) {
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM agent_presence WHERE id=$1`, agentID).Scan(&name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AgentMessage{}, ErrNotFound
		}
		return AgentMessage{}, err
	}
	if replyTo != "" {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_messages WHERE id=$1::uuid)`, replyTo).Scan(&exists); err != nil {
			return AgentMessage{}, err
		}
		if !exists {
			return AgentMessage{}, ErrNotFound
		}
	}
	if imageIDs == nil {
		imageIDs = []string{}
	}
	for _, imageID := range imageIDs {
		var owner string
		err := s.pool.QueryRow(ctx, `SELECT agent_id FROM agent_images WHERE id=$1::uuid`, imageID).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return AgentMessage{}, ErrNotFound
		}
		if err != nil {
			return AgentMessage{}, err
		}
		if owner != agentID {
			return AgentMessage{}, ErrNotFound
		}
	}
	if _, err := s.pool.Exec(ctx, `UPDATE agent_presence SET updated_at=now() WHERE id=$1`, agentID); err != nil {
		return AgentMessage{}, err
	}
	var message AgentMessage
	var reply any
	if replyTo != "" {
		reply = replyTo
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_messages (agent_id, agent_name, kind, body, reply_to, image_ids)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id::text, agent_id, agent_name, kind, body, COALESCE(reply_to::text, ''), image_ids, created_at
	`, agentID, name, kind, body, reply, imageIDs).Scan(&message.ID, &message.AgentID, &message.AgentName, &message.Kind, &message.Body, &message.ReplyTo, &message.ImageIDs, &message.CreatedAt)
	if err != nil {
		return AgentMessage{}, err
	}
	if message.ImageIDs == nil {
		message.ImageIDs = []string{}
	}
	_, err = s.pool.Exec(ctx, `
		DELETE FROM agent_messages
		WHERE id IN (
			SELECT id FROM agent_messages
			ORDER BY created_at DESC
			OFFSET 200
		)
	`)
	if err != nil {
		return AgentMessage{}, err
	}
	_, err = s.pool.Exec(ctx, `
		DELETE FROM agent_images
		WHERE created_at < now() - interval '2 days'
		  AND NOT EXISTS (
			SELECT 1 FROM agent_messages WHERE agent_images.id::text = ANY(agent_messages.image_ids)
		  )
	`)
	return message, err
}
