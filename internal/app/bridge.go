package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type BridgeClientInfo struct {
	ConnectedAt string  `json:"connectedAt"`
	URL         *string `json:"url,omitempty"`
	Title       *string `json:"title,omitempty"`
	Version     *string `json:"version,omitempty"`
	ExtensionID *string `json:"extensionId,omitempty"`
}

type BridgeDisconnect struct {
	At     string `json:"at"`
	Code   int    `json:"code"`
	Reason string `json:"reason"`
}

type BridgeStatus struct {
	Connected      bool              `json:"connected"`
	Port           int               `json:"port"`
	Token          string            `json:"token"`
	WSURL          string            `json:"wsUrl"`
	ServerVersion  string            `json:"serverVersion,omitempty"`
	Client         *BridgeClientInfo `json:"client"`
	LastError      *string           `json:"lastError"`
	LastDisconnect *BridgeDisconnect `json:"lastDisconnect,omitempty"`
}

func EnsureBridgeToken(config *AppConfig) string {
	file := filepath.Join(config.DataDir, "bridge-token")
	if data, err := os.ReadFile(file); err == nil {
		if value := strings.TrimSpace(string(data)); value != "" {
			return value
		}
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	token := hex.EncodeToString(raw)
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	_ = os.WriteFile(file, []byte(token), 0o600)
	return token
}

func sameToken(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type bridgeMessage struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	Command   string          `json:"command,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	TimeoutMs int             `json:"timeoutMs,omitempty"`
	Status    *BridgeStatus   `json:"status,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     any             `json:"error,omitempty"`
	URL       string          `json:"url,omitempty"`
	Title     string          `json:"title,omitempty"`
	Version   string          `json:"version,omitempty"`
	Ts        int64           `json:"ts,omitempty"`
}

type requestResult struct {
	data json.RawMessage
	err  error
}

type BridgeServer struct {
	config *AppConfig
	Port   int
	Token  string
	// Version is the server version this process reports in its status
	// and bridge messages. Production sets it to serverVersion; tests
	// may inject an older value.
	Version string

	mu             sync.Mutex
	httpServer     *http.Server
	extConn        *websocket.Conn
	extDone        chan struct{}
	client         *BridgeClientInfo
	pending        map[string]chan requestResult
	nextID         int
	controlConn    *websocket.Conn
	controlPending map[string]chan requestResult
	proxyStatus    *BridgeStatus
	lastError      *string
	lastDisconnect *BridgeDisconnect
	stopped        bool
	promotionTimer *time.Timer
	// OnActivity, when set, fires on bridge traffic (extension messages and
	// control requests). The daemon uses it for idle shutdown; the
	// foreground `bridge` CLI leaves it nil.
	OnActivity func()
}

const bridgeHeartbeat = 15 * time.Second

func NewBridgeServer(config *AppConfig) *BridgeServer {
	return &BridgeServer{
		config:         config,
		Port:           bridgePort(),
		Token:          EnsureBridgeToken(config),
		Version:        serverVersion,
		pending:        map[string]chan requestResult{},
		controlPending: map[string]chan requestResult{},
	}
}

// bridgeVersion reports the version this process claims to be. It falls
// back to the serverVersion const for servers built without
// NewBridgeServer.
func (s *BridgeServer) bridgeVersion() string {
	if s.Version != "" {
		return s.Version
	}
	return serverVersion
}

func (s *BridgeServer) wsURL() string {
	return fmt.Sprintf("ws://127.0.0.1:%d/?token=%s", s.Port, url.QueryEscape(s.Token))
}

func (s *BridgeServer) Start() error {
	s.mu.Lock()
	if s.httpServer != nil || s.controlConn != nil {
		s.mu.Unlock()
		return nil
	}
	s.stopped = false
	s.mu.Unlock()

	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.Port))
	if err != nil {
		if strings.Contains(err.Error(), "address already in use") {
			return s.startFollower()
		}
		return err
	}
	return s.startOwner(listener)
}

func (s *BridgeServer) startOwner(listener net.Listener) error {
	server := &http.Server{Handler: http.HandlerFunc(s.handleHTTP)}
	s.mu.Lock()
	s.httpServer = server
	s.mu.Unlock()
	logData("bridge listening", map[string]any{"port": s.Port})
	go func() { _ = server.Serve(listener) }()
	return nil
}

func (s *BridgeServer) startFollower() error {
	controlURL := fmt.Sprintf("ws://127.0.0.1:%d/?token=%s&role=control", s.Port, url.QueryEscape(s.Token))
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if err := s.connectControl(controlURL); err != nil {
			lastErr = err
			time.Sleep(400 * time.Millisecond)
			continue
		}
		logData("bridge follower connected", map[string]any{"port": s.Port})
		return nil
	}
	return fmt.Errorf("bridge port %d is already in use and the owning bridge did not accept a control connection: %v", s.Port, lastErr)
}

func (s *BridgeServer) connectControl(controlURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, controlURL, nil)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.controlConn = conn
	s.proxyStatus = &BridgeStatus{
		Connected: false,
		Port:      s.Port,
		Token:     s.Token,
		WSURL:     s.wsURL(),
		LastError: strPtr("Connecting through the existing bridge owner."),
	}
	s.mu.Unlock()
	go s.readLoop(conn, true)
	_ = s.writeJSON(conn, bridgeMessage{Type: "status"})
	return nil
}

func (s *BridgeServer) schedulePromotion() {
	s.mu.Lock()
	if s.promotionTimer != nil || s.stopped {
		s.mu.Unlock()
		return
	}
	s.promotionTimer = time.AfterFunc(2*time.Second, func() {
		s.mu.Lock()
		s.promotionTimer = nil
		shouldStop := s.stopped || s.httpServer != nil || s.controlConn != nil
		s.mu.Unlock()
		if shouldStop {
			return
		}
		if err := s.Start(); err != nil {
			logData("bridge promotion failed", map[string]any{"error": err.Error()})
		}
	})
	s.mu.Unlock()
}

func (s *BridgeServer) handleHTTP(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	originOK := origin == "" || strings.HasPrefix(origin, "chrome-extension://")
	if !originOK {
		if parsed, err := url.Parse(origin); err == nil {
			host := parsed.Hostname()
			originOK = host == "localhost" || host == "127.0.0.1"
		}
	}
	token := r.URL.Query().Get("token")
	if !sameToken(token, s.Token) || !originOK {
		logData("bridge rejected connection", map[string]any{"origin": origin, "tokenOk": sameToken(token, s.Token)})
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	role := r.URL.Query().Get("role")
	if role == "control" {
		s.mu.Lock()
		s.controlConn = conn
		s.mu.Unlock()
		logMsg("bridge control client connected")
		go s.readLoop(conn, true)
		return
	}
	s.mu.Lock()
	if s.extConn != nil && s.extConn != conn {
		old := s.extConn
		go old.CloseNow()
	}
	s.extConn = conn
	done := make(chan struct{})
	s.extDone = done
	client := &BridgeClientInfo{ConnectedAt: time.Now().UTC().Format(time.RFC3339)}
	if strings.HasPrefix(origin, "chrome-extension://") {
		client.ExtensionID = strPtr(strings.TrimPrefix(origin, "chrome-extension://"))
	}
	s.client = client
	s.lastError = nil
	s.lastDisconnect = nil
	s.mu.Unlock()
	logData("bridge extension connected", map[string]any{"origin": origin})
	_ = s.writeJSON(conn, bridgeMessage{Type: "welcome", Ts: int64(s.Port), Version: s.bridgeVersion()})
	go s.heartbeat(conn, done)
	go s.readLoop(conn, false)
}

func (s *BridgeServer) heartbeat(conn *websocket.Conn, done chan struct{}) {
	ticker := time.NewTicker(bridgeHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			s.mu.Lock()
			current := s.extConn
			s.mu.Unlock()
			if current != conn {
				return
			}
			if err := s.writeJSON(conn, bridgeMessage{Type: "ping", Ts: time.Now().UnixMilli(), Version: s.bridgeVersion()}); err != nil {
				return
			}
		}
	}
}

func (s *BridgeServer) writeJSON(conn *websocket.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}

func (s *BridgeServer) readLoop(conn *websocket.Conn, isControl bool) {
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			s.onConnClose(conn, isControl, err)
			return
		}
		var msg bridgeMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if isControl {
			s.handleControlMessage(conn, msg)
		} else {
			s.handleExtensionMessage(conn, msg)
		}
	}
}

func (s *BridgeServer) handleExtensionMessage(conn *websocket.Conn, msg bridgeMessage) {
	if s.OnActivity != nil {
		s.OnActivity()
	}
	switch msg.Type {
	case "hello":
		s.mu.Lock()
		if s.client != nil {
			if msg.URL != "" {
				s.client.URL = &msg.URL
			}
			if msg.Title != "" {
				s.client.Title = &msg.Title
			}
			if msg.Version != "" {
				s.client.Version = &msg.Version
			}
		}
		client := s.client
		s.mu.Unlock()
		logData("bridge hello", map[string]any{"url": strVal(clientURL(client)), "title": strVal(clientTitle(client)), "version": strVal(clientVersion(client))})
	case "response":
		s.mu.Lock()
		ch, ok := s.pending[msg.ID]
		if ok {
			delete(s.pending, msg.ID)
		}
		s.mu.Unlock()
		if !ok {
			return
		}
		if msg.Error != nil {
			select {
			case ch <- requestResult{err: fmt.Errorf("%v", msg.Error)}:
			default:
			}
		} else {
			select {
			case ch <- requestResult{data: msg.Data}:
			default:
			}
		}
	case "ping":
		_ = s.writeJSON(conn, bridgeMessage{Type: "pong"})
	}
}

func clientURL(c *BridgeClientInfo) *string {
	if c == nil {
		return nil
	}
	return c.URL
}
func clientTitle(c *BridgeClientInfo) *string {
	if c == nil {
		return nil
	}
	return c.Title
}
func clientVersion(c *BridgeClientInfo) *string {
	if c == nil {
		return nil
	}
	return c.Version
}

func (s *BridgeServer) handleControlMessage(conn *websocket.Conn, msg bridgeMessage) {
	switch msg.Type {
	case "status":
		status := s.statusInternal()
		_ = s.writeJSON(conn, bridgeMessage{Type: "status", Status: &status})
	case "request":
		if s.OnActivity != nil {
			s.OnActivity()
		}
		go func() {
			timeoutMs := msg.TimeoutMs
			if timeoutMs <= 0 {
				timeoutMs = 120000
			}
			data, err := s.requestDirect(msg.Command, msg.Payload, time.Duration(timeoutMs)*time.Millisecond)
			if err != nil {
				_ = s.writeJSON(conn, bridgeMessage{Type: "response", ID: msg.ID, Error: err.Error()})
				return
			}
			_ = s.writeJSON(conn, bridgeMessage{Type: "response", ID: msg.ID, Data: data})
		}()
	case "response":
		s.mu.Lock()
		ch, ok := s.controlPending[msg.ID]
		if ok {
			delete(s.controlPending, msg.ID)
		}
		s.mu.Unlock()
		if !ok {
			return
		}
		if msg.Error != nil {
			select {
			case ch <- requestResult{err: fmt.Errorf("%v", msg.Error)}:
			default:
			}
		} else {
			select {
			case ch <- requestResult{data: msg.Data}:
			default:
			}
		}
	}
}

func (s *BridgeServer) onConnClose(conn *websocket.Conn, isControl bool, readErr error) {
	code := int(websocket.CloseStatus(readErr))
	if code < 0 {
		code = 1006
	}
	s.mu.Lock()
	if isControl {
		if s.controlConn == conn {
			s.controlConn = nil
			s.proxyStatus = nil
			pending := s.controlPending
			s.controlPending = map[string]chan requestResult{}
			s.mu.Unlock()
			for _, ch := range pending {
				select {
				case ch <- requestResult{err: errors.New("the bridge owner disconnected")}:
				default:
				}
			}
			if !s.isStopped() {
				logMsg("bridge follower disconnected; retrying ownership")
				s.schedulePromotion()
			}
			return
		}
		s.mu.Unlock()
		return
	}
	if s.extConn == conn {
		if s.extDone != nil {
			close(s.extDone)
			s.extDone = nil
		}
		s.extConn = nil
		s.client = nil
		msg := "Extension disconnected."
		s.lastError = &msg
		s.lastDisconnect = &BridgeDisconnect{
			At:     time.Now().UTC().Format(time.RFC3339),
			Code:   code,
			Reason: reasonFromErr(readErr),
		}
		pending := s.pending
		s.pending = map[string]chan requestResult{}
		s.mu.Unlock()
		for _, ch := range pending {
			select {
			case ch <- requestResult{err: errors.New("the browser extension disconnected before replying")}:
			default:
			}
		}
		logData("bridge extension disconnected", map[string]any{"code": code, "reason": reasonFromErr(readErr)})
		return
	}
	s.mu.Unlock()
}

func reasonFromErr(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if idx := strings.Index(text, ": "); idx >= 0 {
		return text[idx+2:]
	}
	return text
}

func (s *BridgeServer) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

func (s *BridgeServer) statusInternal() BridgeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	// controlConn is overloaded: on a follower it is the uplink dialed to
	// the owner in connectControl, while on the owner it is a downlink to a
	// follower. Only a follower (no httpServer of its own) reports the
	// proxy status; the owner falls through to its real extension status.
	if s.controlConn != nil && s.httpServer == nil {
		if s.proxyStatus != nil {
			return *s.proxyStatus
		}
		return BridgeStatus{
			Connected: false, Port: s.Port, Token: s.Token, WSURL: s.wsURL(),
			LastError: strPtr("Waiting for the bridge owner status."),
		}
	}
	status := BridgeStatus{
		Connected:      s.extConn != nil,
		Port:           s.Port,
		Token:          s.Token,
		WSURL:          s.wsURL(),
		ServerVersion:  s.bridgeVersion(),
		Client:         s.client,
		LastError:      s.lastError,
		LastDisconnect: s.lastDisconnect,
	}
	return status
}

func (s *BridgeServer) Status() BridgeStatus { return s.statusInternal() }

// Request sends a command to the extension, directly or via the bridge owner
// when this server is a follower.
func (s *BridgeServer) Request(command string, payload any, timeout time.Duration) (json.RawMessage, error) {
	s.mu.Lock()
	viaControl := s.controlConn != nil
	s.mu.Unlock()
	if viaControl {
		return s.controlRequest(command, payload, timeout)
	}
	return s.requestDirect(command, payload, timeout)
}

func (s *BridgeServer) requestDirect(command string, payload any, timeout time.Duration) (json.RawMessage, error) {
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	s.mu.Lock()
	conn := s.extConn
	if conn == nil {
		s.mu.Unlock()
		return nil, errors.New("the browser bridge is not connected. Load the extension in your browser, open the SuiteProjects Pro timesheet tab, and paste the bridge token into the extension popup")
	}
	s.nextID++
	id := strconv.Itoa(s.nextID)
	ch := make(chan requestResult, 1)
	s.pending[id] = ch
	s.mu.Unlock()

	payloadJSON, err := marshalPayload(payload)
	if err != nil {
		return nil, err
	}
	if err := s.writeJSON(conn, bridgeMessage{Type: "request", ID: id, Command: command, Payload: payloadJSON}); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return nil, err
	}
	select {
	case result := <-ch:
		return result.data, result.err
	case <-time.After(timeout):
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return nil, fmt.Errorf("the browser extension did not reply to %q within %ds", command, int(timeout.Seconds()))
	}
}

func (s *BridgeServer) controlRequest(command string, payload any, timeout time.Duration) (json.RawMessage, error) {
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	s.mu.Lock()
	conn := s.controlConn
	if conn == nil {
		s.mu.Unlock()
		return nil, errors.New("the bridge owner is not connected")
	}
	s.nextID++
	id := "f" + strconv.Itoa(s.nextID)
	ch := make(chan requestResult, 1)
	s.controlPending[id] = ch
	s.mu.Unlock()

	payloadJSON, err := marshalPayload(payload)
	if err != nil {
		return nil, err
	}
	if err := s.writeJSON(conn, bridgeMessage{Type: "request", ID: id, Command: command, Payload: payloadJSON, TimeoutMs: int(timeout.Milliseconds())}); err != nil {
		s.mu.Lock()
		delete(s.controlPending, id)
		s.mu.Unlock()
		return nil, err
	}
	select {
	case result := <-ch:
		return result.data, result.err
	case <-time.After(timeout):
		s.mu.Lock()
		delete(s.controlPending, id)
		s.mu.Unlock()
		return nil, fmt.Errorf("the bridge owner did not reply to %q within %ds", command, int(timeout.Seconds()))
	}
}

func marshalPayload(payload any) (json.RawMessage, error) {
	if payload == nil {
		return json.RawMessage("{}"), nil
	}
	if raw, ok := payload.(json.RawMessage); ok {
		if len(raw) == 0 {
			return json.RawMessage("{}"), nil
		}
		return raw, nil
	}
	return json.Marshal(payload)
}

func (s *BridgeServer) Stop() error {
	s.mu.Lock()
	s.stopped = true
	if s.promotionTimer != nil {
		s.promotionTimer.Stop()
		s.promotionTimer = nil
	}
	extConn := s.extConn
	controlConn := s.controlConn
	server := s.httpServer
	s.extConn = nil
	s.controlConn = nil
	s.httpServer = nil
	s.client = nil
	pending := s.pending
	controlPending := s.controlPending
	s.pending = map[string]chan requestResult{}
	s.controlPending = map[string]chan requestResult{}
	if s.extDone != nil {
		close(s.extDone)
		s.extDone = nil
	}
	s.mu.Unlock()
	for _, ch := range pending {
		select {
		case ch <- requestResult{err: errors.New("bridge server stopped")}:
		default:
		}
	}
	for _, ch := range controlPending {
		select {
		case ch <- requestResult{err: errors.New("bridge server stopped")}:
		default:
		}
	}
	if controlConn != nil {
		_ = controlConn.CloseNow()
	}
	if extConn != nil {
		_ = extConn.CloseNow()
	}
	if server != nil {
		return server.Close()
	}
	return nil
}
