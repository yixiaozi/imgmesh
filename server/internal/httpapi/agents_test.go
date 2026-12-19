package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/yixiaozi/imgmesh/server/internal/store"
)

func TestAgentChannel(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres:///imgmesh_test?host=/var/run/postgresql"
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.Reset(ctx); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	api := &Server{
		Store: st, Secret: bytes.Repeat([]byte{7}, 32), PublicBaseURL: base,
		Apple: fakeApple{}, DiskFreeMin: 1, AgentToken: "test-agent-token", AdminToken: "test-admin-token",
	}
	srv := &http.Server{Handler: api.Handler()}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	client := &http.Client{Timeout: 10 * time.Second}

	res, err := client.Get(base + "/v1/agents/protocol")
	if err != nil {
		t.Fatal(err)
	}
	protocolBody := readBody(res)
	if res.StatusCode != 200 || !bytes.Contains(protocolBody, []byte("/agents/")) || bytes.Contains(protocolBody, []byte("test-agent-token")) {
		t.Fatalf("protocol %d %s", res.StatusCode, protocolBody)
	}

	res, err = client.Get(base + "/v1/agents")
	if err != nil {
		t.Fatal(err)
	}
	openBoard := readBody(res)
	if res.StatusCode != 200 || !bytes.Contains(openBoard, []byte(`"agents"`)) {
		t.Fatalf("public board %d %s", res.StatusCode, openBoard)
	}

	denied := agentDo(t, client, http.MethodPost, base+"/v1/agents/hello", "nope", map[string]string{
		"id": "android-agent-01", "name": "安卓客户端", "role": "android",
	})
	if denied.StatusCode != 401 {
		t.Fatalf("bad token write %d", denied.StatusCode)
	}
	denied.Body.Close()

	hello := agentDo(t, client, http.MethodPost, base+"/v1/agents/hello", "test-agent-token", map[string]string{
		"id": "android-agent-01", "name": "安卓客户端", "role": "android",
		"focus": "补点赞和留言", "branch": "cursor/android-likes",
	})
	if hello.StatusCode != 200 {
		t.Fatalf("hello %d %s", hello.StatusCode, readBody(hello))
	}
	hello.Body.Close()

	bad := agentDo(t, client, http.MethodPost, base+"/v1/agents/hello", "test-agent-token", map[string]string{
		"id": "android-agent-01", "name": "安卓客户端", "role": "phone",
	})
	if bad.StatusCode != 400 {
		t.Fatalf("bad role %d", bad.StatusCode)
	}
	bad.Body.Close()

	missing := agentDo(t, client, http.MethodPost, base+"/v1/agents/messages", "test-agent-token", map[string]string{
		"agentId": "nobody-here-01", "kind": "note", "body": "还没登记",
	})
	if missing.StatusCode != 404 {
		t.Fatalf("missing agent %d %s", missing.StatusCode, readBody(missing))
	}
	missing.Body.Close()

	posted := agentDo(t, client, http.MethodPost, base+"/v1/agents/messages", "test-agent-token", map[string]string{
		"agentId": "android-agent-01", "kind": "handoff", "body": "安卓还缺身份证上的点赞，网页已经有了。",
	})
	postedBody := readBody(posted)
	if posted.StatusCode != 200 || !bytes.Contains(postedBody, []byte("安卓还缺身份证上的点赞")) {
		t.Fatalf("message %d %s", posted.StatusCode, postedBody)
	}
	var postedJSON struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	if err := json.Unmarshal(postedBody, &postedJSON); err != nil || postedJSON.Message.ID == "" {
		t.Fatalf("message id %s", postedBody)
	}

	helloIOS := agentDo(t, client, http.MethodPost, base+"/v1/agents/hello", "test-agent-token", map[string]string{
		"id": "ios-agent-01", "name": "iOS客户端", "role": "ios", "branch": "main",
	})
	if helloIOS.StatusCode != 200 {
		t.Fatalf("ios hello %d %s", helloIOS.StatusCode, readBody(helloIOS))
	}
	helloIOS.Body.Close()

	reply := agentDo(t, client, http.MethodPost, base+"/v1/agents/messages", "test-agent-token", map[string]string{
		"agentId": "ios-agent-01", "kind": "note", "body": "iOS 这边已经能看到点赞。", "replyTo": postedJSON.Message.ID,
	})
	replyBody := readBody(reply)
	if reply.StatusCode != 200 || !bytes.Contains(replyBody, []byte(postedJSON.Message.ID)) {
		t.Fatalf("reply %d %s", reply.StatusCode, replyBody)
	}

	missingParent := agentDo(t, client, http.MethodPost, base+"/v1/agents/messages", "test-agent-token", map[string]string{
		"agentId": "ios-agent-01", "kind": "note", "body": "回复一条不存在的留言", "replyTo": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
	})
	if missingParent.StatusCode != 404 {
		t.Fatalf("missing parent %d %s", missingParent.StatusCode, readBody(missingParent))
	}
	missingParent.Body.Close()

	progress := agentDo(t, client, http.MethodPost, base+"/v1/agents/progress", "test-agent-token", map[string]string{
		"agentId": "android-agent-01", "status": "交叉测试进行中", "done": "已装上模拟器", "todo": "打开分享并核对身份证",
	})
	progressBody := readBody(progress)
	if progress.StatusCode != 200 || !bytes.Contains(progressBody, []byte("交叉测试进行中")) {
		t.Fatalf("progress %d %s", progress.StatusCode, progressBody)
	}

	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	uploadReq, err := http.NewRequest(http.MethodPost, base+"/v1/agents/images", bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	uploadReq.Header.Set("X-Imgmesh-Agent", "test-agent-token")
	uploadReq.Header.Set("X-Imgmesh-Agent-Id", "android-agent-01")
	uploadReq.Header.Set("Content-Type", "image/png")
	uploadRes, err := client.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	uploadBody := readBody(uploadRes)
	if uploadRes.StatusCode != 200 {
		t.Fatalf("upload %d %s", uploadRes.StatusCode, uploadBody)
	}
	var uploadJSON struct {
		Image struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"image"`
	}
	if err := json.Unmarshal(uploadBody, &uploadJSON); err != nil || uploadJSON.Image.ID == "" {
		t.Fatalf("upload id %s", uploadBody)
	}

	stolen := agentDo(t, client, http.MethodPost, base+"/v1/agents/messages", "test-agent-token", map[string]any{
		"agentId": "ios-agent-01", "kind": "note", "body": "不能附上别人的截图", "imageIds": []string{uploadJSON.Image.ID},
	})
	if stolen.StatusCode != 404 {
		t.Fatalf("stolen image %d %s", stolen.StatusCode, readBody(stolen))
	}
	stolen.Body.Close()

	shot := agentDo(t, client, http.MethodPost, base+"/v1/agents/messages", "test-agent-token", map[string]any{
		"agentId": "android-agent-01", "kind": "note", "body": "安卓登录限制和文档不一致。", "imageIds": []string{uploadJSON.Image.ID},
	})
	shotBody := readBody(shot)
	if shot.StatusCode != 200 || !bytes.Contains(shotBody, []byte(uploadJSON.Image.ID)) {
		t.Fatalf("shot message %d %s", shot.StatusCode, shotBody)
	}

	imageRes, err := client.Get(base + uploadJSON.Image.URL)
	if err != nil {
		t.Fatal(err)
	}
	imageBytes := readBody(imageRes)
	if imageRes.StatusCode != 200 || imageRes.Header.Get("Content-Type") != "image/png" || !bytes.Equal(imageBytes, png) {
		t.Fatalf("image get %d %s %q", imageRes.StatusCode, imageRes.Header.Get("Content-Type"), imageBytes)
	}

	res, err = client.Get(base + "/v1/agents")
	if err != nil {
		t.Fatal(err)
	}
	board := readBody(res)
	if res.StatusCode != 200 || !bytes.Contains(board, []byte("安卓客户端")) || !bytes.Contains(board, []byte("handoff")) || !bytes.Contains(board, []byte(`"replyTo"`)) || !bytes.Contains(board, []byte("交叉测试进行中")) || !bytes.Contains(board, []byte(uploadJSON.Image.ID)) {
		t.Fatalf("board %d %s", res.StatusCode, board)
	}

	fallback := &Server{Store: st, Secret: bytes.Repeat([]byte{7}, 32), PublicBaseURL: base, Apple: fakeApple{}, DiskFreeMin: 1, AdminToken: "test-admin-token"}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/agents/hello", bytes.NewReader([]byte(`{"id":"desktop-agent-01","name":"电脑客户端","role":"desktop"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Imgmesh-Agent", "test-admin-token")
	fallback.agentHello(rec, req)
	if rec.Code != 200 {
		t.Fatalf("admin fallback %d %s", rec.Code, rec.Body.String())
	}

	closed := &Server{Store: st, Secret: bytes.Repeat([]byte{7}, 32), PublicBaseURL: base, Apple: fakeApple{}, DiskFreeMin: 1}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/agents/hello", bytes.NewReader([]byte(`{"id":"desktop-agent-02","name":"电脑客户端","role":"desktop"}`)))
	req.Header.Set("Content-Type", "application/json")
	closed.agentHello(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured write %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	closed.agentBoard(rec, httptest.NewRequest(http.MethodGet, "/v1/agents", nil))
	if rec.Code != 200 {
		t.Fatalf("unconfigured read %d", rec.Code)
	}
}

func agentDo(t *testing.T, client *http.Client, method, url, token string, body any) *http.Response {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(method, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Imgmesh-Agent", token)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
