package ws

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

type Message struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

type Client struct {
	ID     string
	Conn   *websocket.Conn
	Send   chan Message
	Hub    *Hub
	UserID string
}

type Hub struct {
	clients      map[*Client]bool
	broadcast    chan Message
	register     chan *Client
	unregister   chan *Client
	mu           sync.RWMutex
	byUser       map[string]*Client
	qrMu         sync.RWMutex
	latestQRCode string
}

func NewHub() *Hub {
	return &Hub{
		clients:    make(map[*Client]bool),
		broadcast:  make(chan Message),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		byUser:     make(map[string]*Client),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			if client.UserID != "" {
				h.byUser[client.UserID] = client
			}
			h.mu.Unlock()
			log.Printf("Client connected: %s", client.ID)

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				if client.UserID != "" {
					delete(h.byUser, client.UserID)
				}
				close(client.Send)
			}
			h.mu.Unlock()
			log.Printf("Client disconnected: %s", client.ID)

		case message := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				select {
				case client.Send <- message:
				default:
					close(client.Send)
					delete(h.clients, client)
				}
			}
			h.mu.RUnlock()
		}
	}
}

func (h *Hub) Broadcast(message Message) {
	h.broadcast <- message
}

func (h *Hub) BroadcastMessage(msgType string, payload interface{}) {
	if msgType == "qr_code" {
		if m, ok := payload.(map[string]string); ok {
			h.qrMu.Lock()
			h.latestQRCode = m["code"]
			h.qrMu.Unlock()
		}
	} else if msgType == "auth_success" || msgType == "logged_out" {
		h.qrMu.Lock()
		h.latestQRCode = ""
		h.qrMu.Unlock()
	}
	h.broadcast <- Message{Type: msgType, Payload: payload}
}

// LatestQRCode returns the most recent unpaired QR code (empty after login/logout).
func (h *Hub) LatestQRCode() string {
	h.qrMu.RLock()
	defer h.qrMu.RUnlock()
	return h.latestQRCode
}

func (h *Hub) SendToUser(userID string, message Message) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if client, ok := h.byUser[userID]; ok {
		select {
		case client.Send <- message:
		default:
			log.Printf("Failed to send message to user %s", userID)
		}
	}
}

func (h *Hub) SendMessageToUser(userID string, msgType string, payload interface{}) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if client, ok := h.byUser[userID]; ok {
		select {
		case client.Send <- Message{Type: msgType, Payload: payload}:
		default:
			log.Printf("Failed to send message to user %s", userID)
		}
	}
}

func (c *Client) ReadPump() {
	defer func() {
		c.Hub.unregister <- c
		_ = c.Conn.Close()
	}()

	_ = c.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.Conn.SetPongHandler(func(string) error {
		_ = c.Conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("WebSocket error: %v", err)
			}
			break
		}

		var msg Message
		if err := json.Unmarshal(message, &msg); err != nil {
			log.Printf("JSON error: %v", err)
			continue
		}

		switch msg.Type {
		case "ping":
			c.Send <- Message{Type: "pong", Payload: nil}
		case "authenticate":
			if payload, ok := msg.Payload.(map[string]interface{}); ok {
				if userID, ok := payload["userId"].(string); ok {
					c.Hub.mu.Lock()
					c.UserID = userID
					c.Hub.byUser[userID] = c
					c.Hub.mu.Unlock()
				}
			}
		}
	}
}

func (c *Client) WritePump() {
	ticker := time.NewTicker(54 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			data, err := json.Marshal(message)
			if err != nil {
				log.Printf("Marshal error: %v", err)
				continue
			}

			if err := c.Conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}

		case <-ticker.C:
			_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// ServeWS upgrades an HTTP connection and registers it with the hub.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		return
	}

	client := &Client{
		ID:   generateClientID(),
		Conn: conn,
		Send: make(chan Message, 256),
		Hub:  h,
	}
	h.register <- client
	go client.WritePump()
	go client.ReadPump()
}

func generateClientID() string {
	return time.Now().Format("20060102150405") + "-" + randomString(6)
}

func randomString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[time.Now().UnixNano()%int64(len(letters))]
		time.Sleep(time.Nanosecond)
	}
	return string(b)
}
