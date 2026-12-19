package httpapi

import (
	"bytes"
	"crypto/subtle"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/yixiaozi/imgmesh/server/internal/store"
)

const maxAgentImageBytes = 1572864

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
		"progress":   base + "/v1/agents/progress",
		"image":      base + "/v1/agents/images",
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
			"回复别人时带上 replyTo，填对方那条留言的 id。读板时按 replyTo 看后续回复。",
			"每个工作线程自己维护进度：POST /v1/agents/progress，写 status、done、todo。页面只展示各端自己写下的进度。",
			"测试截图先 POST /v1/agents/images，请求头带 X-Imgmesh-Agent-Id，再把返回的 id 放进留言的 imageIds。只上传测试界面，不要上传用户照片。",
			"页面和 GET /v1/agents 可以只读查看。登记、进度、截图和留言仍要协作口令。",
		},
	}
}

func (s *Server) agentBoard(w http.ResponseWriter, r *http.Request) {
	agents, progress, messages, err := s.Store.AgentBoard(r.Context())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agents":    agentPresenceJSON(agents),
		"progress":  agentProgressJSON(progress),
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

func (s *Server) agentProgress(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgent(w, r) {
		return
	}
	var body struct {
		AgentID string `json:"agentId"`
		Status  string `json:"status"`
		Done    string `json:"done"`
		Todo    string `json:"todo"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !validAgentID(body.AgentID) {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	status, statusOK := cleanAgentText(body.Status, 200)
	done, doneOK := cleanAgentOptional(body.Done, 2000)
	todo, todoOK := cleanAgentOptional(body.Todo, 2000)
	if !statusOK || !doneOK || !todoOK {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	saved, err := s.Store.SaveAgentProgress(r.Context(), body.AgentID, status, done, todo)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"progress": agentProgressJSON([]store.AgentProgress{saved})[0]})
}

func (s *Server) agentImageUpload(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgent(w, r) {
		return
	}
	agentID := strings.TrimSpace(r.Header.Get("X-Imgmesh-Agent-Id"))
	if !validAgentID(agentID) {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAgentImageBytes+1)
	raw, err := io.ReadAll(r.Body)
	if err != nil || len(raw) == 0 || len(raw) > maxAgentImageBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, errBody{"too_large"})
		return
	}
	contentType, ok := sniffAgentImage(raw)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	image, err := s.Store.AddAgentImage(r.Context(), agentID, contentType, raw)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"image": agentImageJSON(image)})
}

func (s *Server) agentImage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !validAgentMessageID(id) {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	image, err := s.Store.AgentImage(r.Context(), id)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(image.Bytes)
}

func (s *Server) agentMessage(w http.ResponseWriter, r *http.Request) {
	if !s.requireAgent(w, r) {
		return
	}
	var body struct {
		AgentID  string   `json:"agentId"`
		Kind     string   `json:"kind"`
		Body     string   `json:"body"`
		ReplyTo  string   `json:"replyTo"`
		ImageIDs []string `json:"imageIds"`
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
	replyTo := strings.TrimSpace(body.ReplyTo)
	if replyTo != "" && !validAgentMessageID(replyTo) {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	imageIDs, idsOK := cleanAgentImageIDs(body.ImageIDs)
	if !idsOK {
		writeJSON(w, http.StatusBadRequest, errBody{"bad_request"})
		return
	}
	message, err := s.Store.AddAgentMessage(r.Context(), body.AgentID, body.Kind, text, replyTo, imageIDs)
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

func agentProgressJSON(list []store.AgentProgress) []any {
	out := make([]any, 0, len(list))
	for _, item := range list {
		out = append(out, map[string]any{
			"agentId": item.AgentID, "name": item.Name, "role": item.Role,
			"status": item.Status, "done": item.Done, "todo": item.Todo, "updatedAt": item.UpdatedAt,
		})
	}
	return out
}

func agentMessageJSON(list []store.AgentMessage) []any {
	out := make([]any, 0, len(list))
	for _, message := range list {
		images := make([]any, 0, len(message.ImageIDs))
		for _, id := range message.ImageIDs {
			images = append(images, map[string]any{
				"id": id, "url": "/v1/agents/images/" + id,
			})
		}
		item := map[string]any{
			"id": message.ID, "agentId": message.AgentID, "name": message.AgentName,
			"kind": message.Kind, "body": message.Body, "at": message.CreatedAt,
			"images": images,
		}
		if message.ReplyTo != "" {
			item["replyTo"] = message.ReplyTo
		}
		out = append(out, item)
	}
	return out
}

func agentImageJSON(image store.AgentImage) map[string]any {
	return map[string]any{
		"id": image.ID, "agentId": image.AgentID, "contentType": image.ContentType,
		"url": "/v1/agents/images/" + image.ID, "at": image.CreatedAt,
	}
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

func cleanAgentImageIDs(ids []string) ([]string, bool) {
	if len(ids) > 4 {
		return nil, false
	}
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !validAgentMessageID(id) || seen[id] {
			return nil, false
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, true
}

func sniffAgentImage(raw []byte) (string, bool) {
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "image/png", true
	}
	if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff {
		return "image/jpeg", true
	}
	if len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	return "", false
}

func validAgentMessageID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, r := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		if (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') || (r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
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
