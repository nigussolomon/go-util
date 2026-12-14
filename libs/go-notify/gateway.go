package go_notify

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// socketWriteTimeout keeps a stalled client from blocking the emitting HTTP
// handler indefinitely. A connection that misses the deadline is closed.
const socketWriteTimeout = 3 * time.Second

// socketConn serializes writes: gorilla/websocket permits one concurrent writer
// per connection, and multiple handlers can emit to the same user at once.
type socketConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

type socketGateway struct {
	opts  Options
	up    websocket.Upgrader
	mu    sync.RWMutex
	rooms map[string]map[*socketConn]bool
}

// RegisterSocket mounts the WebSocket stream. The route is only registered
// when socket.enable is true.
func (s *Service) RegisterSocket(rg *gin.RouterGroup) {
	if s.opts.Socket == nil || !s.opts.Socket.Enable {
		return
	}
	gateway := &socketGateway{
		opts:  s.opts,
		up:    websocket.Upgrader{CheckOrigin: sameOrigin},
		rooms: make(map[string]map[*socketConn]bool),
	}
	s.opts.Hub.Register(gateway.emitToUser)
	path := s.opts.Socket.Path
	if path == "" {
		path = "/notify/ws"
	}
	rg.GET(path, gateway.handle)
}

func sameOrigin(req *http.Request) bool {
	origin := req.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return parsed.Host == req.Host
}

func (g *socketGateway) handle(c *gin.Context) {
	token := g.extractToken(c)
	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized", "status": "error"})
		return
	}
	userID, err := g.resolveUser(token)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized", "status": "error"})
		return
	}
	conn, err := g.up.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	client := &socketConn{conn: conn}
	g.add(userID, client)
	defer func() {
		g.remove(userID, client)
		_ = conn.Close()
	}()
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (g *socketGateway) extractToken(c *gin.Context) string {
	param := g.opts.Socket.TokenQueryParam
	if param == "" {
		param = "token"
	}
	if value := c.Query(param); value != "" {
		return value
	}
	header := c.GetHeader("Authorization")
	if len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return ""
}

func (g *socketGateway) resolveUser(token string) (string, error) {
	if g.opts.Socket.Authorize != nil {
		return g.opts.Socket.Authorize(token)
	}
	if g.opts.Verifier == nil {
		return "", errNoVerifier
	}
	return g.opts.Verifier.Verify(token)
}

var errNoVerifier = &socketError{"go-notify: socket requires socket.authorize or a TokenVerifier"}

type socketError struct{ message string }

func (e *socketError) Error() string { return e.message }

func (g *socketGateway) add(userID string, client *socketConn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.rooms[userID] == nil {
		g.rooms[userID] = make(map[*socketConn]bool)
	}
	g.rooms[userID][client] = true
}

func (g *socketGateway) remove(userID string, client *socketConn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if connections := g.rooms[userID]; connections != nil {
		delete(connections, client)
		if len(connections) == 0 {
			delete(g.rooms, userID)
		}
	}
}

func (g *socketGateway) emitToUser(userID, event string, payload any) {
	data, err := json.Marshal(map[string]any{"event": event, "data": payload})
	if err != nil {
		return
	}
	g.mu.RLock()
	connections := make([]*socketConn, 0, len(g.rooms[userID]))
	for conn := range g.rooms[userID] {
		connections = append(connections, conn)
	}
	g.mu.RUnlock()
	var failed []*socketConn
	for _, client := range connections {
		client.mu.Lock()
		_ = client.conn.SetWriteDeadline(time.Now().Add(socketWriteTimeout))
		err := client.conn.WriteMessage(websocket.TextMessage, data)
		_ = client.conn.SetWriteDeadline(time.Time{})
		client.mu.Unlock()
		if err != nil {
			_ = client.conn.Close()
			failed = append(failed, client)
		}
	}
	for _, client := range failed {
		g.remove(userID, client)
	}
}
