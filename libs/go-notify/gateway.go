package go_notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

const (
	// socketWriteTimeout keeps a stalled client from blocking the emitting HTTP
	// handler indefinitely. A connection that misses the deadline is closed.
	socketWriteTimeout = 3 * time.Second
	socketPongWait     = 60 * time.Second
	socketPingPeriod   = 30 * time.Second
	socketMaxMsgBytes  = 64 << 10 // 64 KiB
)

// socketConn serializes writes: gorilla/websocket permits one concurrent writer
// per connection, and multiple handlers can emit to the same user at once.
type socketConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

type socketGateway struct {
	opts   Options
	up     websocket.Upgrader
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.RWMutex
	rooms  map[string]map[*socketConn]bool
}

// RegisterSocket mounts the WebSocket stream. The route is only registered
// when socket.enable is true.
func (s *Service) RegisterSocket(rg *gin.RouterGroup) {
	s.RegisterSocketWithContext(context.Background(), rg)
}

// RegisterSocketWithContext mounts the WebSocket stream and returns a close
// function that gracefully disconnects active clients. Canceling ctx also
// disconnects active clients.
func (s *Service) RegisterSocketWithContext(ctx context.Context, rg *gin.RouterGroup) func() {
	if s.opts.Socket == nil || !s.opts.Socket.Enable {
		return func() {}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	gwCtx, cancel := context.WithCancel(ctx)
	gateway := &socketGateway{
		opts:   s.opts,
		up:     websocket.Upgrader{CheckOrigin: sameOrigin},
		ctx:    gwCtx,
		cancel: cancel,
		rooms:  make(map[string]map[*socketConn]bool),
	}
	s.opts.Hub.Register(gateway.emitToUser)
	path := s.opts.Socket.Path
	if path == "" {
		path = "/notify/ws"
	}
	rg.GET(path, gateway.handle)
	return gateway.close
}

func (g *socketGateway) close() {
	if g.cancel != nil {
		g.cancel()
	}
	g.mu.Lock()
	var conns []*socketConn
	for _, room := range g.rooms {
		for client := range room {
			conns = append(conns, client)
		}
	}
	g.rooms = make(map[string]map[*socketConn]bool)
	g.mu.Unlock()

	closeMsg := websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down")
	for _, client := range conns {
		client.mu.Lock()
		_ = client.conn.SetWriteDeadline(time.Now().Add(socketWriteTimeout))
		_ = client.conn.WriteMessage(websocket.CloseMessage, closeMsg)
		_ = client.conn.SetWriteDeadline(time.Time{})
		_ = client.conn.Close()
		client.mu.Unlock()
	}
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

func abortUnauthorized(c *gin.Context) {
	appErr := goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	path := ""
	if c.Request != nil && c.Request.URL != nil {
		path = c.Request.URL.Path
	}
	c.AbortWithStatusJSON(http.StatusUnauthorized, goerror.ErrorBody{
		Status:     "error",
		Code:       string(appErr.Key),
		Message:    appErr.Error(),
		StatusCode: appErr.StatusCode,
		Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
		Path:       path,
	})
}

func (g *socketGateway) handle(c *gin.Context) {
	token := g.extractToken(c)
	if token == "" {
		abortUnauthorized(c)
		return
	}
	userID, err := g.resolveUser(token)
	if err != nil {
		abortUnauthorized(c)
		return
	}
	conn, err := g.up.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	client := &socketConn{conn: conn}
	conn.SetReadLimit(socketMaxMsgBytes)
	_ = conn.SetReadDeadline(time.Now().Add(socketPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(socketPongWait))
	})

	g.add(userID, client)
	done := make(chan struct{})
	defer func() {
		close(done)
		g.remove(userID, client)
		_ = conn.Close()
	}()

	reqCtx := c.Request.Context()
	gwCtx := g.ctx
	if gwCtx == nil {
		gwCtx = context.Background()
	}
	go func() {
		ticker := time.NewTicker(socketPingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-reqCtx.Done():
				_ = conn.Close()
				return
			case <-gwCtx.Done():
				_ = conn.Close()
				return
			case <-ticker.C:
				client.mu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(socketWriteTimeout))
				err := conn.WriteMessage(websocket.PingMessage, nil)
				_ = conn.SetWriteDeadline(time.Time{})
				client.mu.Unlock()
				if err != nil {
					_ = conn.Close()
					return
				}
			}
		}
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
