package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yixiaozi/imgmesh/server/internal/store"
)

func (s *Server) agentToken() string {
	if s.AgentToken != "" {
		return s.AgentToken
	}
	return s.AdminToken
}

func (s *Server) requireAgent(w http.ResponseWriter, r *http.Request) bool {
	token := s.agentToken()
	if token == "" {
		writeJSON(w, http.StatusServiceUnavailable, errBody{"agent_unconfigured"})
		return false
	}
	got := r.Header.Get("X-Imgmesh-Agent")
	if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		writeJSON(w, http.StatusUnauthorized, errBody{"unauthorized"})
		return false
	}
	return true
}

func (s *Server) agentProtocol(w http.ResponseWriter, r *http.Request) {
	base := strings.TrimRight(s.PublicBaseURL, "/")
	if base == "" {
		base = "https://imgmesh.com"
	}
	writeJSON(w, http.StatusOK, agentProtocolBody(base))
}

func agentProtocolBody(base string) map[string]any {
	return map[string]any{
		"name":       "imgmesh agent channel",
		"page":       base + "/agents/",
		"protocol":   base + "/v1/agents/protocol",
		"board":      base + "/v1/agents",
		"hello":      base + "/v1/agents/hello",
		"message":    base + "/v1/agents/messages",
		"authHeader": "X-Imgmesh-Agent",
		"roles":      []string{"coordinator", "ios", "android", "desktop", "web", "server", "other"},
		"kinds":      []string{"note", "handoff", "question", "done"},
		"read":       "public",
		"write":      "token",
		"rules": []string{
			"开始改这个仓库时先登记自己，再读取最近的协作记录。",
			"改加密、清单或 /v1 接口前，先看其他 Agent 是否正在改同一处。",
			"做完后写一条 handoff，写明分支、改了哪些平台、还没对齐的端。",
			"不要把分享链接里的 #k=、口令或用户照片写进通道。",
			"页面和 GET /v1/agents 可以只读查看。登记和留言仍要协作口令。",
		},
	}
}

func (s *Server) agentBoard(w http.ResponseWriter, r *http.Request) {
	agents, messages, err := s.Store.AgentBoard(r.Context())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agents":    agentPresenceJSON(agents),
		"messages":  agentMessageJSON(messages),
		"updatedAt": time.Now().UTC(),
	})
}

func (s *Server) agentHello(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgent(w, r) {
		return
	}
	var body struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Role   string `json:"role"`
		Focus  string `json:"focus"`
		Branch string `json:"branch"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	agent, ok := cleanAgentPresence(body.ID, body.Name, body.Role, body.Focus, body.Branch)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	saved, err := s.Store.HelloAgent(r.Context(), agent)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": agentPresenceJSON([]store.AgentPresence{saved})[0]})
}

func (s *Server) agentMessage(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgent(w, r) {
		return
	}
	var body struct {
		AgentID string `json:"agentId"`
		Kind    string `json:"kind"`
		Body    string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !validAgentID(body.AgentID) || !validAgentKind(body.Kind) {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	text, ok := cleanAgentText(body.Body, 2000)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	message, err := s.Store.AddAgentMessage(r.Context(), body.AgentID, body.Kind, text)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": agentMessageJSON([]store.AgentMessage{message})[0]})
}

func agentPresenceJSON(list []store.AgentPresence) []any {
	out := make([]any, 0, len(list))
	for _, agent := range list {
		out = append(out, map[string]any{
			"id": agent.ID, "name": agent.Name, "role": agent.Role,
			"focus": agent.Focus, "branch": agent.Branch, "updatedAt": agent.UpdatedAt,
		})
	}
	return out
}

func agentMessageJSON(list []store.AgentMessage) []any {
	out := make([]any, 0, len(list))
	for _, message := range list {
		out = append(out, map[string]any{
			"id": message.ID, "agentId": message.AgentID, "name": message.AgentName,
			"kind": message.Kind, "body": message.Body, "at": message.CreatedAt,
		})
	}
	return out
}

func cleanAgentPresence(id, name, role, focus, branch string) (store.AgentPresence, bool) {
	id = strings.TrimSpace(id)
	name, nameOK := cleanAgentText(name, 40)
	focus, focusOK := cleanAgentOptional(focus, 200)
	branch, branchOK := cleanAgentOptional(branch, 80)
	if !validAgentID(id) || !nameOK || !validAgentRole(role) || !focusOK || !branchOK {
		return store.AgentPresence{}, false
	}
	return store.AgentPresence{ID: id, Name: name, Role: role, Focus: focus, Branch: branch}, true
}

func validAgentID(id string) bool {
	if len(id) < 8 || len(id) > 80 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == ':' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func validAgentRole(role string) bool {
	switch role {
	case "coordinator", "ios", "android", "desktop", "web", "server", "other":
		return true
	default:
		return false
	}
}

func validAgentKind(kind string) bool {
	switch kind {
	case "note", "handoff", "question", "done":
		return true
	default:
		return false
	}
}

func cleanAgentOptional(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	return cleanAgentText(s, max)
}

func cleanAgentText(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > max {
		return "", false
	}
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}
