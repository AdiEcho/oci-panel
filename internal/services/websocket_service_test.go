package services

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWebSocketTicketIsSingleUse(t *testing.T) {
	ws := &WebSocketService{tickets: make(map[string]webSocketTicket)}
	ticket, err := ws.IssueTicket("admin")
	if err != nil {
		t.Fatal(err)
	}
	if !ws.ConsumeTicket(ticket) {
		t.Fatal("fresh websocket ticket was rejected")
	}
	if ws.ConsumeTicket(ticket) {
		t.Fatal("websocket ticket was accepted more than once")
	}
}

func TestWebSocketTicketRequiresUser(t *testing.T) {
	ws := &WebSocketService{tickets: make(map[string]webSocketTicket)}
	if _, err := ws.IssueTicket(""); err == nil {
		t.Fatal("websocket ticket was issued without an authenticated user")
	}
}

// newTestWebSocketPair 建立一对真实 WebSocket 连接，返回服务端与客户端两侧。
func newTestWebSocketPair(t *testing.T) (server *websocket.Conn, client *websocket.Conn, cleanup func()) {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	serverSide := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverSide <- conn
	}))

	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		srv.Close()
		t.Fatalf("failed to dial test websocket: %v", err)
	}
	select {
	case server = <-serverSide:
	case <-time.After(2 * time.Second):
		srv.Close()
		t.Fatal("timed out waiting for server-side websocket connection")
	}

	cleanup = func() {
		_ = client.Close()
		_ = server.Close()
		srv.Close()
	}
	return server, client, cleanup
}

// 真实连接上的广播必须送达客户端，格式保持纯文本。
func TestWebSocketBroadcastDeliversToClient(t *testing.T) {
	ws := NewWebSocketService()
	server, client, cleanup := newTestWebSocketPair(t)
	defer cleanup()

	if !ws.RegisterClient(server) {
		t.Fatal("failed to register client")
	}
	defer ws.UnregisterClient(server)

	ws.BroadcastMessage([]byte("hello"))

	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("client did not receive broadcast: %v", err)
	}
	if string(msg) != "hello" {
		t.Fatalf("unexpected message %q", msg)
	}
}

// 发送缓冲已满且无人消费的客户端不得阻塞广播，并且应被摘除。
func TestWebSocketBroadcastSkipsStalledClient(t *testing.T) {
	ws := NewWebSocketService()
	server, _, cleanup := newTestWebSocketPair(t)
	defer cleanup()

	stalled := &wsClient{conn: server, send: make(chan []byte, maxClientSendBuffer)}
	for i := 0; i < maxClientSendBuffer; i++ {
		stalled.send <- []byte("queued")
	}
	ws.mu.Lock()
	ws.clients[stalled] = true
	ws.mu.Unlock()

	done := make(chan struct{})
	go func() {
		ws.BroadcastMessage([]byte("next"))
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("BroadcastMessage blocked on a client with a full send buffer")
	}

	ws.mu.RLock()
	_, stillRegistered := ws.clients[stalled]
	ws.mu.RUnlock()
	if stillRegistered {
		t.Fatal("stalled client was not dropped")
	}
}

// 重复注销同一条连接不得 panic（发送通道只能关闭一次）。
func TestWebSocketUnregisterIsIdempotent(t *testing.T) {
	ws := NewWebSocketService()
	server, _, cleanup := newTestWebSocketPair(t)
	defer cleanup()

	if !ws.RegisterClient(server) {
		t.Fatal("failed to register client")
	}
	ws.UnregisterClient(server)
	ws.UnregisterClient(server)

	ws.mu.RLock()
	count := len(ws.clients)
	ws.mu.RUnlock()
	if count != 0 {
		t.Fatalf("expected no clients after unregister, got %d", count)
	}
}
