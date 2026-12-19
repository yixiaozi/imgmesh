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

type AgentMessage struct {
	ID        string
	AgentID   string
	AgentName string
	Kind      string
	Body      string
	CreatedAt time.Time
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

func (s *Store) AgentBoard(ctx context.Context) ([]AgentPresence, []AgentMessage, error) {
	if _, err := s.pool.Exec(ctx, `DELETE FROM agent_presence WHERE updated_at < now() - interval '14 days'`); err != nil {
		return nil, nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, role, focus, branch, updated_at
		FROM agent_presence
		ORDER BY updated_at DESC
		LIMIT 50
	`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	agents := []AgentPresence{}
	for rows.Next() {
		var agent AgentPresence
		if err := rows.Scan(&agent.ID, &agent.Name, &agent.Role, &agent.Focus, &agent.Branch, &agent.UpdatedAt); err != nil {
			return nil, nil, err
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	msgRows, err := s.pool.Query(ctx, `
		SELECT id::text, agent_id, agent_name, kind, body, created_at
		FROM agent_messages
		ORDER BY created_at DESC
		LIMIT 200
	`)
	if err != nil {
		return nil, nil, err
	}
	defer msgRows.Close()
	messages := []AgentMessage{}
	for msgRows.Next() {
		var message AgentMessage
		if err := msgRows.Scan(&message.ID, &message.AgentID, &message.AgentName, &message.Kind, &message.Body, &message.CreatedAt); err != nil {
			return nil, nil, err
		}
		messages = append(messages, message)
	}
	if err := msgRows.Err(); err != nil {
		return nil, nil, err
	}
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return agents, messages, nil
}

func (s *Store) AddAgentMessage(ctx context.Context, agentID, kind, body string) (AgentMessage, error) {
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM agent_presence WHERE id=$1`, agentID).Scan(&name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AgentMessage{}, ErrNotFound
		}
		return AgentMessage{}, err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE agent_presence SET updated_at=now() WHERE id=$1`, agentID); err != nil {
		return AgentMessage{}, err
	}
	var message AgentMessage
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_messages (agent_id, agent_name, kind, body)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text, agent_id, agent_name, kind, body, created_at
	`, agentID, name, kind, body).Scan(&message.ID, &message.AgentID, &message.AgentName, &message.Kind, &message.Body, &message.CreatedAt)
	if err != nil {
		return AgentMessage{}, err
	}
	_, err = s.pool.Exec(ctx, `
		DELETE FROM agent_messages
		WHERE id IN (
			SELECT id FROM agent_messages
			ORDER BY created_at DESC
			OFFSET 200
		)
	`)
	return message, err
}
