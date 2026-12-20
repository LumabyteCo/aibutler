package webchat

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LumabyteCo/aibutler/internal/channel"
	"github.com/LumabyteCo/aibutler/internal/instance"
	"github.com/LumabyteCo/aibutler/internal/media"
	"nhooyr.io/websocket"
)

// Config holds WebChat adapter settings.
type Config struct {
	Port           int
	BindAddress    string
	MaxUploadSize  int64  // bytes
	MaxConnections int    // max concurrent WebSocket connections (0 = 100 default)
	Version        string // displayed in the sidebar footer and Settings → About
	Pipeline       *media.Pipeline
	ExtraHandlers  map[string]http.Handler // Additional route prefixes to mount (e.g., "/api/dashboard/" -> handler)
	AllowedOrigins []string                // extra WebSocket origin host patterns (e.g. "localhost:5173") beyond same-host/loopback
	// AutoPort binds the first free port at or above Port instead of failing
	// when Port is busy. The actual port is available via Port().
	AutoPort bool
	// InstanceID identifies this process in the X-Aibutler-Instance response
	// header (used by `aibutler up` to verify its health check reached the
	// intended instance).
	InstanceID string
	// HandoffToken, when non-empty, enables local-session auth: clients
	// exchange /auth/handoff?code=<token> for an HttpOnly SameSite=Strict
	// cookie before accessing WebChat routes.
	HandoffToken string
	// LoopbackOnlyHosts enforces the loopback Host-header guard and
	// loopback WebSocket origin patterns even when BindAddress is not a
	// loopback address (e.g. a container bound 0.0.0.0 but published only
	// on 127.0.0.1 by Docker/Compose).
	LoopbackOnlyHosts bool
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		Port:          8080,
		BindAddress:   "localhost",
		MaxUploadSize: 20 * 1024 * 1024, // 20 MB
	}
}

// wsFrame is the JSON structure exchanged over the WebSocket.
type wsFrame struct {
	Type   string `json:"type"` // "message", "typing", "file"
	Text   string `json:"text,omitempty"`
	FileID string `json:"file_id,omitempty"`
}

type wsConn struct {
	conn      *websocket.Conn
	accountID string
}

// Adapter implements channel.Channel for the built-in web chat.
type Adapter struct {
	cfg     Config
	server  *http.Server
	handler channel.MessageHandler

	mu              sync.RWMutex
	conns           map[string]*wsConn // accountID -> conn
	extraHandlers   map[string]http.Handler
	ownAuthPrefixes map[string]bool   // paths whose handler performs its own auth (cookie or bearer)
	history         HistoryStore      // optional; enables /api/history
	notifications   NotificationStore // optional; queued scheduled results
	notifyMu        sync.Mutex        // serializes pending-notification delivery

	port         int    // actual bound port after Start
	instanceID   string // copied from cfg for header middleware
	handoffToken string // copied from cfg
	sessionToken string // per-run cookie value derived/generated at Start
}

// New creates a WebChat adapter.
func New(cfg Config) *Adapter {
	return &Adapter{
		cfg:   cfg,
		conns: make(map[string]*wsConn),
	}
}

func (a *Adapter) Name() string { return "webchat" }

// MountHandler registers an additional HTTP handler at the given path prefix.
// Must be called before Start().
func (a *Adapter) MountHandler(prefix string, h http.Handler) {
	if a.extraHandlers == nil {
		a.extraHandlers = make(map[string]http.Handler)
	}
	a.extraHandlers[prefix] = h
}

// MountOwnAuthHandler registers a handler that performs its own
// authentication (either the local-session cookie OR a bearer token).
// Requests to the prefix bypass the outer session-cookie gate so non-browser
// clients (MCP v2, VS Code) can authenticate with a bearer token, while
// browser requests still carry the session context injected by the outer
// middleware. Must be called before Start().
func (a *Adapter) MountOwnAuthHandler(prefix string, h http.Handler) {
	if a.extraHandlers == nil {
		a.extraHandlers = make(map[string]http.Handler)
	}
	if a.ownAuthPrefixes == nil {
		a.ownAuthPrefixes = make(map[string]bool)
	}
	a.extraHandlers[prefix] = h
	a.ownAuthPrefixes[prefix] = true
}

// Start begins serving HTTP and WebSocket connections.
func (a *Adapter) Start(_ context.Context, handler channel.MessageHandler) error {
	a.handler = handler
	a.instanceID = a.cfg.InstanceID
	a.handoffToken = a.cfg.HandoffToken
	a.sessionToken = ""
	if a.handoffToken != "" {
		tok, err := instance.NewToken()
		if err != nil {
			return fmt.Errorf("webchat: session token: %w", err)
		}
		a.sessionToken = tok
	}

	mux := http.NewServeMux()

	// Static files from embedded FS. Cache-Control: no-cache keeps the
	// browser revalidating on every load — without it browsers
	// heuristically cache /static/* indefinitely and users miss UI
	// updates until their cache expires (B5 testing hit this: the
	// rehydrated chat.js never reached the browser).
	staticHandler := http.FileServer(http.FS(staticFS))
	mux.Handle("/static/", noCache(staticHandler))
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/chat", a.handleIndex) // /chat route alias
	mux.HandleFunc("/ws", a.handleWebSocket)
	mux.HandleFunc("/upload", a.handleUpload)
	mux.HandleFunc("/api/history", a.handleHistory)
	mux.HandleFunc("/auth/handoff", a.handleHandoff)

	// Mount any extra handlers (e.g., dashboard, setup wizard, PWA).
	// PWA manifest + service worker are mounted by cli/app.go via
	// MountHandler so they're available in both local and internet modes.
	for prefix, h := range a.cfg.ExtraHandlers {
		mux.Handle(prefix, h)
	}
	for prefix, h := range a.extraHandlers {
		mux.Handle(prefix, h)
	}

	var root http.Handler = mux
	if a.handoffToken != "" {
		root = a.requireLocalSession(root)
	}
	if IsLoopbackBind(a.cfg.BindAddress) || a.cfg.LoopbackOnlyHosts {
		root = hostGuard(a.cfg.BindAddress, root)
	}
	if a.instanceID != "" {
		root = withInstanceHeader(a.instanceID, root)
	}

	var (
		ln  net.Listener
		err error
	)
	if a.cfg.AutoPort {
		ln, a.port, err = instance.ListenAuto(a.cfg.BindAddress, a.cfg.Port, instance.DefaultPortAttempts)
	} else {
		ln, a.port, err = instance.Listen(a.cfg.BindAddress, a.cfg.Port)
	}
	if err != nil {
		return fmt.Errorf("webchat: listen on %s: %w", a.cfg.BindAddress, err)
	}

	a.server = &http.Server{
		Addr:         ln.Addr().String(),
		Handler:      root,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
	}

	go func() {
		log.Printf("webchat: listening on %s", ln.Addr().String())
		if err := a.server.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("webchat: server error: %v", err)
		}
	}()

	return nil
}

// Port returns the actual bound port after a successful Start.
func (a *Adapter) Port() int { return a.port }

// handleHandoff exchanges the per-run handoff code for an HttpOnly session
// cookie and redirects to the chat UI.
func (a *Adapter) handleHandoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if a.handoffToken == "" || a.sessionToken == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	code := r.URL.Query().Get("code")
	if subtle.ConstantTimeCompare([]byte(code), []byte(a.handoffToken)) != 1 {
		http.Error(w, "invalid handoff code", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "aibutler_session",
		Value:    a.sessionToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   86400,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

type localSessionCtxKey struct{}

// HasLocalSession reports whether the request was authenticated by the
// local-session handoff cookie. Only set by requireLocalSession after the
// cookie value matched the per-run session token in constant time.
func HasLocalSession(r *http.Request) bool {
	if r == nil {
		return false
	}
	v, _ := r.Context().Value(localSessionCtxKey{}).(bool)
	return v
}

func (a *Adapter) hasValidSession(r *http.Request) bool {
	if a.sessionToken == "" {
		return false
	}
	c, err := r.Cookie("aibutler_session")
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(a.sessionToken)) == 1
}

func (a *Adapter) isOwnAuthPath(path string) bool {
	for prefix := range a.ownAuthPrefixes {
		if prefix == "/" || strings.HasSuffix(prefix, "/") {
			if strings.HasPrefix(path, prefix) {
				return true
			}
			continue
		}
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// requireLocalSession protects every route except /healthz (open health
// check, identity-verified by the caller), /auth/handoff (exchanges the
// per-run code for the cookie), and handlers mounted with
// MountOwnAuthHandler (which enforce session-cookie-or-bearer themselves).
func (a *Adapter) requireLocalSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/auth/handoff":
			next.ServeHTTP(w, r)
			return
		}
		if a.hasValidSession(r) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), localSessionCtxKey{}, true)))
			return
		}
		if a.isOwnAuthPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "unauthorized — open the handoff link printed by `aibutler up` or `aibutler status`", http.StatusUnauthorized)
	})
}

func withInstanceHeader(id string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(instance.InstanceHeader, id)
		next.ServeHTTP(w, r)
	})
}

// hostGuard rejects requests whose Host header is not localhost/loopback or
// the configured loopback bind address. This blocks DNS-rebinding attacks
// against the local WebChat listener. Non-loopback binds keep their existing
// behaviour because they are intentionally reachable under arbitrary hosts.
func hostGuard(bind string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := hostOnly(r.Host)
		if host == "" || !isAllowedLoopbackHost(host, bind) {
			http.Error(w, "misdirected request: invalid Host header", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hostOnly(hostport string) string {
	h := strings.TrimSpace(hostport)
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	return strings.ToLower(strings.Trim(h, "[]"))
}

func isAllowedLoopbackHost(host, bind string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	b := strings.ToLower(strings.Trim(strings.TrimSpace(bind), "[]"))
	return b != "" && host == b
}

// Stop gracefully shuts down the HTTP server.
func (a *Adapter) Stop(ctx context.Context) error {
	if a.server == nil {
		return nil
	}

	// Close all WebSocket connections.
	a.mu.Lock()
	for id, wc := range a.conns {
		wc.conn.Close(websocket.StatusGoingAway, "server shutdown")
		delete(a.conns, id)
	}
	a.mu.Unlock()

	return a.server.Shutdown(ctx)
}

// Send sends a message to a connected WebSocket client.
func (a *Adapter) Send(ctx context.Context, accountID string, msg channel.OutgoingMessage) error {
	a.mu.RLock()
	wc, ok := a.conns[accountID]
	a.mu.RUnlock()
	if !ok {
		return fmt.Errorf("webchat: client %s not connected", accountID)
	}

	frame := wsFrame{Type: "message", Text: msg.Text}
	data, _ := json.Marshal(frame)
	return wc.conn.Write(ctx, websocket.MessageText, data)
}

// SendTyping sends a typing indicator to the client.
// Broadcast sends a message to every connected webchat client. Scheduled
// runs use this because a webchat account ID is derived from the
// connection's remote address and changes on every reconnect — targeting
// one account would silently drop the notification.
func (a *Adapter) Broadcast(ctx context.Context, msg channel.OutgoingMessage) error {
	a.mu.RLock()
	conns := make([]*wsConn, 0, len(a.conns))
	for _, wc := range a.conns {
		conns = append(conns, wc)
	}
	a.mu.RUnlock()
	if len(conns) == 0 {
		return fmt.Errorf("webchat: no connected clients")
	}

	frame := wsFrame{Type: "message", Text: msg.Text}
	data, _ := json.Marshal(frame)
	var firstErr error
	for _, wc := range conns {
		if err := wc.conn.Write(ctx, websocket.MessageText, data); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (a *Adapter) SendTyping(ctx context.Context, accountID string) error {
	a.mu.RLock()
	wc, ok := a.conns[accountID]
	a.mu.RUnlock()
	if !ok {
		return nil // Silently ignore if not connected.
	}

	frame := wsFrame{Type: "typing"}
	data, _ := json.Marshal(frame)
	return wc.conn.Write(ctx, websocket.MessageText, data)
}

func (a *Adapter) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/chat" {
		http.NotFound(w, r)
		return
	}
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	version := a.cfg.Version
	if version == "" {
		version = "0.0.0-dev"
	}
	rendered := strings.ReplaceAll(string(data), "{{VERSION}}", html.EscapeString(version))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, rendered)
}

// wsAcceptOptions builds the WebSocket origin policy.
//
// Loopback binds used to set InsecureSkipVerify, which accepts ANY origin:
// a hostile web page could open a WebSocket to the loopback listener and
// send chat frames straight into the agent — no network-visible bind
// required. nhooyr always allows same-host origins and requests with no
// Origin header, so tightening this only blocks genuinely cross-origin
// browser pages; CLI and agent WebSocket clients are unaffected.
func (a *Adapter) wsAcceptOptions() *websocket.AcceptOptions {
	if !IsLoopbackBind(a.cfg.BindAddress) && !a.cfg.LoopbackOnlyHosts {
		// Non-loopback: keep nhooyr's default same-host check. The CORS
		// middleware in internet.go handles public deployments.
		return &websocket.AcceptOptions{}
	}
	patterns := []string{"localhost:*", "127.0.0.1:*", "[::1]:*"}
	patterns = append(patterns, a.cfg.AllowedOrigins...)
	return &websocket.AcceptOptions{OriginPatterns: patterns}
}

// IsLoopbackBind reports whether the configured bind address is loopback-only.
func IsLoopbackBind(bind string) bool {
	b := strings.ToLower(strings.TrimSpace(bind))
	b = strings.TrimSuffix(strings.TrimPrefix(b, "["), "]")
	return b == "localhost" || b == "127.0.0.1" || b == "::1"
}

func (a *Adapter) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Enforce connection limit to prevent resource exhaustion.
	maxConns := a.cfg.MaxConnections
	if maxConns <= 0 {
		maxConns = 100 // default limit
	}
	a.mu.RLock()
	currentConns := len(a.conns)
	a.mu.RUnlock()
	if currentConns >= maxConns {
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}

	conn, err := websocket.Accept(w, r, a.wsAcceptOptions())
	if err != nil {
		log.Printf("webchat: ws accept: %v", err)
		return
	}

	// Generate account ID from remote address for simplicity.
	accountID := r.RemoteAddr

	a.mu.Lock()
	a.conns[accountID] = &wsConn{conn: conn, accountID: accountID}
	a.mu.Unlock()

	// Deliver results that were queued while no tab was open.
	a.deliverPending(conn)

	defer func() {
		a.mu.Lock()
		delete(a.conns, accountID)
		a.mu.Unlock()
		conn.Close(websocket.StatusNormalClosure, "")
	}()

	ctx := r.Context()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return // Client disconnected.
		}

		var frame wsFrame
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}

		if frame.Type == "message" && a.handler != nil {
			env := channel.Envelope{
				ID:        fmt.Sprintf("wc-%d", time.Now().UnixNano()),
				Channel:   "webchat",
				AccountID: accountID,
				Type:      channel.TypeText,
				Text:      frame.Text,
				Timestamp: time.Now(),
			}
			if err := a.handler(ctx, env); err != nil {
				log.Printf("webchat: handler error: %v", err)
			}
		}
	}
}

func (a *Adapter) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, a.cfg.MaxUploadSize)
	if err := r.ParseMultipartForm(a.cfg.MaxUploadSize); err != nil {
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "read error", http.StatusInternalServerError)
		return
	}

	fileID := fmt.Sprintf("upload-%d", time.Now().UnixNano())

	// Detect MIME type for the response and envelope.
	mimeType := media.DetectMIME(data, header.Filename)

	// Process through media pipeline if available.
	resp := map[string]interface{}{
		"file_id":  fileID,
		"filename": header.Filename,
		"size":     len(data),
	}
	if a.cfg.Pipeline != nil {
		result, err := a.cfg.Pipeline.Process(r.Context(), data, header.Filename)
		if err != nil {
			resp["processing_error"] = err.Error()
		} else {
			resp["type"] = result.Type
			resp["mime"] = result.MimeType
			if result.Language != "" {
				resp["language"] = result.Language
			}
		}
	}

	// Dispatch file as an Envelope so the router/agent can process it.
	if a.handler != nil {
		accountID := r.URL.Query().Get("account_id")
		if accountID == "" {
			accountID = r.RemoteAddr
		}
		env := channel.Envelope{
			ID:        fmt.Sprintf("wc-upload-%d", time.Now().UnixNano()),
			Channel:   "webchat",
			AccountID: accountID,
			Type:      channel.TypeFile,
			Text:      r.FormValue("message"),
			Attachments: []channel.Attachment{{
				Type:     channel.TypeFile,
				MimeType: mimeType,
				Data:     data,
				Filename: header.Filename,
				Size:     int64(len(data)),
			}},
			Timestamp: time.Now(),
		}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("PANIC recovered in webchat-upload: %v", r)
				}
			}()
			handlerCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := a.handler(handlerCtx, env); err != nil {
				log.Printf("webchat: upload handler error: %v", err)
			}
		}()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Verify interface compliance.
var _ channel.Channel = (*Adapter)(nil)
