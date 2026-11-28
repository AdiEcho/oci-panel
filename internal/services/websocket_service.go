package services

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// wsClient 是单个 WebSocket 订阅者。conn 只由写协程写入，
// send 是该连接独占的有界发送队列，慢连接不会波及其他订阅者。
type wsClient struct {
	conn *websocket.Conn
	send chan []byte
	// closed 由 WebSocketService.mu 保护，用于避免 send 被重复关闭。
	closed bool
}

type WebSocketService struct {
	clients map[*wsClient]bool
	tickets map[string]webSocketTicket
	mu      sync.RWMutex
}

const (
	maxWebSocketClients = 64
	// maxClientSendBuffer 为每个连接独立缓冲的最大待发消息数。
	maxClientSendBuffer = 64
	webSocketTicketTTL  = time.Minute
	maxWebSocketTickets = 1024
)

type webSocketTicket struct {
	username  string
	expiresAt time.Time
}

func NewWebSocketService() *WebSocketService {
	return &WebSocketService{
		clients: make(map[*wsClient]bool),
		tickets: make(map[string]webSocketTicket),
	}
}

func (ws *WebSocketService) IssueTicket(username string) (string, error) {
	if username == "" {
		return "", fmt.Errorf("missing authenticated username")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	ticket := hex.EncodeToString(raw)
	now := time.Now()

	ws.mu.Lock()
	defer ws.mu.Unlock()
	for existing, value := range ws.tickets {
		if !now.Before(value.expiresAt) {
			delete(ws.tickets, existing)
		}
	}
	if len(ws.tickets) >= maxWebSocketTickets {
		return "", fmt.Errorf("too many pending websocket tickets")
	}
	ws.tickets[ticket] = webSocketTicket{username: username, expiresAt: now.Add(webSocketTicketTTL)}
	return ticket, nil
}

func (ws *WebSocketService) ConsumeTicket(ticket string) bool {
	if ticket == "" {
		return false
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	value, ok := ws.tickets[ticket]
	delete(ws.tickets, ticket)
	return ok && time.Now().Before(value.expiresAt)
}

// removeClient 在锁内摘除连接、关闭发送队列（只关一次），锁外关闭底层连接。
func (ws *WebSocketService) removeClient(client *wsClient) {
	ws.mu.Lock()
	if client.closed {
		ws.mu.Unlock()
		return
	}
	client.closed = true
	delete(ws.clients, client)
	close(client.send)
	count := len(ws.clients)
	ws.mu.Unlock()

	_ = client.conn.Close()
	log.Printf("Client disconnected. Total clients: %d", count)
}

// writePump 独占该连接的写权限：逐条取出消息并设置 5 秒写超时。
// 某个客户端卡住只会占住自己的写协程，不会阻塞广播或其他客户端。
func (ws *WebSocketService) writePump(client *wsClient) {
	for message := range client.send {
		_ = client.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := client.conn.WriteMessage(websocket.TextMessage, message); err != nil {
			log.Printf("Error writing to client: %v", err)
			ws.removeClient(client)
			return
		}
	}
}

func (ws *WebSocketService) RegisterClient(conn *websocket.Conn) bool {
	client := &wsClient{conn: conn, send: make(chan []byte, maxClientSendBuffer)}

	ws.mu.Lock()
	if len(ws.clients) >= maxWebSocketClients {
		ws.mu.Unlock()
		return false
	}
	ws.clients[client] = true
	count := len(ws.clients)
	ws.mu.Unlock()

	go ws.writePump(client)
	log.Printf("Client connected. Total clients: %d", count)
	return true
}

func (ws *WebSocketService) UnregisterClient(conn *websocket.Conn) {
	ws.mu.RLock()
	var target *wsClient
	for client := range ws.clients {
		if client.conn == conn {
			target = client
			break
		}
	}
	ws.mu.RUnlock()

	if target == nil {
		_ = conn.Close()
		return
	}
	ws.removeClient(target)
}

// BroadcastMessage 按连接扇出消息，绝不阻塞调用方。
// 已去掉全局广播队列与 fan-out 协程：全局队列只是把阻塞点前移，
// 且无法隔离慢连接；现在每连接一个有界缓冲，广播仅在读锁下做非阻塞投递。
func (ws *WebSocketService) BroadcastMessage(message []byte) {
	ws.mu.RLock()
	var slow []*wsClient
	for client := range ws.clients {
		select {
		case client.send <- message:
		default:
			// 该连接缓冲已满：稍后摘除，避免拖慢整轮广播。
			slow = append(slow, client)
		}
	}
	ws.mu.RUnlock()

	for _, client := range slow {
		log.Printf("WebSocket client send queue full; dropping slow client")
		ws.removeClient(client)
	}
}

func (ws *WebSocketService) SendLog(level string, message string) {
	logMsg := fmt.Sprintf("[%s] %s: %s", time.Now().Format("2006-01-02 15:04:05"), level, message)
	ws.BroadcastMessage([]byte(logMsg))
}

func (ws *WebSocketService) SendInfo(message string) {
	ws.SendLog("INFO", message)
}

func (ws *WebSocketService) SendError(message string) {
	ws.SendLog("ERROR", message)
}

func (ws *WebSocketService) SendWarning(message string) {
	ws.SendLog("WARN", message)
}

func (ws *WebSocketService) SendDebug(message string) {
	ws.SendLog("DEBUG", message)
}

func (ws *WebSocketService) SendSuccess(message string) {
	ws.SendLog("SUCCESS", message)
}

type LogMessage struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

func (ws *WebSocketService) SendStructuredLog(logMsg LogMessage) {
	data, err := json.Marshal(logMsg)
	if err != nil {
		ws.SendError(fmt.Sprintf("failed to marshal log message: %v", err))
		return
	}
	ws.BroadcastMessage(data)
}
