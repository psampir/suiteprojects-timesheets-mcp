package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Fake token used only by these tests. It is seeded into a temp data dir
// bridge-token file so EnsureBridgeToken adopts it. It is not a real token.
const bridgeTestToken = "test-bridge-token-fixed-0123456789abcdef"

func bridgeTestFreePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for a free port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("close free port listener: %v", err)
	}
	return port
}

// startBridgeTestServer starts a real BridgeServer on ephemeral ports. The
// env vars are set before NewBridgeServer because bridgePort reads
// SUITEPROJECTS_BRIDGE_PORT at construction time, so the default ports
// 37421 and 37422 are never used here.
func startBridgeTestServer(t *testing.T) (*BridgeServer, int) {
	t.Helper()
	dir := t.TempDir()
	bridgePort := bridgeTestFreePort(t)
	daemonPort := bridgeTestFreePort(t)
	for daemonPort == bridgePort {
		daemonPort = bridgeTestFreePort(t)
	}
	t.Setenv("SUITEPROJECTS_BRIDGE_PORT", strconv.Itoa(bridgePort))
	t.Setenv("SUITEPROJECTS_DAEMON_PORT", strconv.Itoa(daemonPort))
	t.Setenv("SUITEPROJECTS_DATA_DIR", dir)
	t.Setenv("SUITEPROJECTS_LOGS", filepath.Join(dir, "logs"))
	t.Setenv("SUITEPROJECTS_MAPPINGS", filepath.Join(dir, "mappings.json"))
	t.Setenv("SUITEPROJECTS_DEBUG", "")

	config, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatalf("load test config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bridge-token"), []byte(bridgeTestToken), 0o600); err != nil {
		t.Fatalf("seed test bridge token: %v", err)
	}
	server := NewBridgeServer(config)
	if server.Port != bridgePort {
		t.Fatalf("bridge server port = %d, want free port %d from SUITEPROJECTS_BRIDGE_PORT", server.Port, bridgePort)
	}
	if server.Token != bridgeTestToken {
		t.Fatal("bridge server did not adopt the seeded test token from the temp data dir")
	}
	if err := server.Start(); err != nil {
		t.Fatalf("start bridge server: %v", err)
	}
	t.Cleanup(func() { _ = server.Stop() })
	return server, bridgePort
}

func dialBridgeWS(t *testing.T, port int, token string, extensionID string, role string) *websocket.Conn {
	t.Helper()
	query := url.Values{"token": {token}}
	if role != "" {
		query.Set("role", role)
	}
	u := fmt.Sprintf("ws://127.0.0.1:%d/?%s", port, query.Encode())
	header := http.Header{}
	header.Set("Origin", "chrome-extension://"+extensionID)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		if resp != nil {
			t.Fatalf("dial fake bridge client: handshake status %d: %v", resp.StatusCode, err)
		}
		t.Fatalf("dial fake bridge client: %v", err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func dialBridgeExtension(t *testing.T, port int, extensionID string) *websocket.Conn {
	t.Helper()
	return dialBridgeWS(t, port, bridgeTestToken, extensionID, "")
}

func writeBridgeMessageToConn(conn *websocket.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}

func writeBridgeMessage(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	if err := writeBridgeMessageToConn(conn, v); err != nil {
		t.Fatalf("write bridge message: %v", err)
	}
}

func readBridgeMessage(t *testing.T, conn *websocket.Conn) bridgeMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read bridge message: %v", err)
	}
	var msg bridgeMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("decode bridge message %q: %v", string(data), err)
	}
	return msg
}

func readBridgeWelcome(t *testing.T, conn *websocket.Conn, port int) {
	t.Helper()
	msg := readBridgeMessage(t, conn)
	if msg.Type != "welcome" {
		t.Fatalf("first extension message type = %q, want welcome", msg.Type)
	}
	if msg.Ts != int64(port) {
		t.Fatalf("welcome ts = %d, want bridge port %d", msg.Ts, port)
	}
	if msg.Version != serverVersion {
		t.Fatalf("welcome version = %q, want serverVersion %q", msg.Version, serverVersion)
	}
}

func sendBridgeHello(t *testing.T, conn *websocket.Conn, pageURL string, title string, version string) {
	t.Helper()
	writeBridgeMessage(t, conn, bridgeMessage{
		Type:    "hello",
		URL:     pageURL,
		Title:   title,
		Version: version,
	})
}

func describeBridgeStatus(st BridgeStatus) string {
	info := "no client"
	if st.Client != nil {
		info = fmt.Sprintf("url=%q title=%q version=%q extensionId=%q connectedAt=%q",
			strVal(st.Client.URL), strVal(st.Client.Title), strVal(st.Client.Version),
			strVal(st.Client.ExtensionID), st.Client.ConnectedAt)
	}
	return fmt.Sprintf("connected=%v port=%d %s", st.Connected, st.Port, info)
}

// copyBridgeStatusClient returns status with its client replaced by a copy
// made under the server lock. Status returns the server's live client
// pointer, and the hello handler writes that struct under the same lock, so
// reading its fields outside the lock races with hello processing. The copy
// is private to the test goroutine and safe to read afterwards.
func copyBridgeStatusClient(server *BridgeServer, status BridgeStatus) BridgeStatus {
	if status.Client == nil {
		return status
	}
	server.mu.Lock()
	client := *status.Client
	server.mu.Unlock()
	status.Client = &client
	return status
}

func waitForBridgeStatus(t *testing.T, server *BridgeServer, want func(BridgeStatus) bool, description string) BridgeStatus {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		status := copyBridgeStatusClient(server, server.Status())
		if want(status) {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s: last status %s", description, describeBridgeStatus(status))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func bridgeClientMatches(status BridgeStatus, pageURL string, title string, version string, extensionID string) bool {
	if !status.Connected || status.Client == nil {
		return false
	}
	return strVal(status.Client.URL) == pageURL &&
		strVal(status.Client.Title) == title &&
		strVal(status.Client.Version) == version &&
		strVal(status.Client.ExtensionID) == extensionID
}

// runBridgeFakeResponder reads server requests on the fake extension
// connection and replies to each with a response carrying the same id.
func runBridgeFakeResponder(conn *websocket.Conn, requests chan<- bridgeMessage) {
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			return
		}
		var msg bridgeMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "ping":
			_ = writeBridgeMessageToConn(conn, bridgeMessage{Type: "pong"})
		case "request":
			select {
			case requests <- msg:
			default:
			}
			payload, err := json.Marshal(struct {
				OK      bool   `json:"ok"`
				Command string `json:"command"`
				ID      string `json:"id"`
				Rows    int    `json:"rows"`
			}{OK: true, Command: msg.Command, ID: msg.ID, Rows: 2})
			if err != nil {
				continue
			}
			_ = writeBridgeMessageToConn(conn, bridgeMessage{Type: "response", ID: msg.ID, Data: payload})
		}
	}
}

func TestBridgeHelloAndStatus(t *testing.T) {
	server, port := startBridgeTestServer(t)
	conn := dialBridgeExtension(t, port, "testext")
	readBridgeWelcome(t, conn, port)

	const pageURL = "https://tenant.example.com/suiteprojectspro/timesheet"
	const title = "Timesheet | SuiteProjects Pro"
	const version = "1.2.3"
	sendBridgeHello(t, conn, pageURL, title, version)

	status := waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, pageURL, title, version, "testext")
	}, "connected extension with hello client info")

	if status.Port != port {
		t.Errorf("status port = %d, want %d", status.Port, port)
	}
	if status.Client == nil || status.Client.ConnectedAt == "" {
		t.Error("status client connectedAt is empty")
	}
	if status.LastError != nil {
		t.Errorf("status lastError = %q, want nil", strVal(status.LastError))
	}
}

func TestBridgeRequestResponse(t *testing.T) {
	server, port := startBridgeTestServer(t)
	conn := dialBridgeExtension(t, port, "testext")
	readBridgeWelcome(t, conn, port)

	const pageURL = "https://tenant.example.com/suiteprojectspro/timesheet"
	sendBridgeHello(t, conn, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3")
	waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3", "testext")
	}, "connected extension before request")

	requests := make(chan bridgeMessage, 4)
	go runBridgeFakeResponder(conn, requests)

	data, err := server.Request("read", map[string]string{"probe": "bridge-read"}, 5*time.Second)
	if err != nil {
		t.Fatalf("server Request(read): %v", err)
	}
	var reply struct {
		OK      bool   `json:"ok"`
		Command string `json:"command"`
		ID      string `json:"id"`
		Rows    int    `json:"rows"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		t.Fatalf("decode request response payload %q: %v", string(data), err)
	}
	if !reply.OK || reply.Command != "read" || reply.Rows != 2 || reply.ID == "" {
		t.Errorf("unexpected response payload: %s", string(data))
	}

	select {
	case req := <-requests:
		if req.Type != "request" || req.Command != "read" {
			t.Errorf("fake extension saw type=%q command=%q, want request/read", req.Type, req.Command)
		}
		if req.ID == "" || req.ID != reply.ID {
			t.Errorf("fake extension request id = %q, response id = %q, want same non-empty id", req.ID, reply.ID)
		}
		var payload map[string]string
		if err := json.Unmarshal(req.Payload, &payload); err != nil {
			t.Fatalf("decode request payload seen by fake extension: %v", err)
		}
		if payload["probe"] != "bridge-read" {
			t.Errorf("request payload probe = %q, want bridge-read", payload["probe"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fake extension did not report receiving the read request")
	}
}

func TestBridgeReplacementClosesFirstClient(t *testing.T) {
	server, port := startBridgeTestServer(t)

	first := dialBridgeExtension(t, port, "firstext")
	readBridgeWelcome(t, first, port)
	const firstURL = "https://tenant.example.com/suiteprojectspro/first"
	sendBridgeHello(t, first, firstURL, "First", "1.0.0")
	waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, firstURL, "First", "1.0.0", "firstext")
	}, "first extension connected")

	second := dialBridgeExtension(t, port, "secondext")
	readBridgeWelcome(t, second, port)
	const secondURL = "https://tenant.example.com/suiteprojectspro/second"
	sendBridgeHello(t, second, secondURL, "Second", "2.0.0")
	waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, secondURL, "Second", "2.0.0", "secondext")
	}, "second extension replacing the first")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := first.Read(ctx); err == nil {
		t.Fatal("expected first client read to fail after replacement, got a message instead")
	}

	status := waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, secondURL, "Second", "2.0.0", "secondext")
	}, "second extension still connected after first client closed")
	if !status.Connected {
		t.Error("status connected = false after replacement, want true")
	}
}

func TestBridgeBadTokenRejected(t *testing.T) {
	server, port := startBridgeTestServer(t)

	query := url.Values{"token": {"wrong-test-token-0000000000000000"}}
	u := fmt.Sprintf("ws://127.0.0.1:%d/?%s", port, query.Encode())
	header := http.Header{}
	header.Set("Origin", "chrome-extension://testext")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: header})
	if err == nil {
		_ = conn.CloseNow()
		t.Fatal("dial with wrong token succeeded, want handshake error")
	}
	if resp == nil {
		t.Fatalf("dial with wrong token: no handshake response, error %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("dial with wrong token: handshake status = %d, want %d, error %v", resp.StatusCode, http.StatusUnauthorized, err)
	}
	if server.Status().Connected {
		t.Fatal("server reports connected after a rejected bad token dial")
	}

	// The server still accepts a correctly tokened client afterwards.
	good := dialBridgeExtension(t, port, "testext")
	readBridgeWelcome(t, good, port)
	const pageURL = "https://tenant.example.com/suiteprojectspro/timesheet"
	sendBridgeHello(t, good, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3")
	waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3", "testext")
	}, "good extension connected after bad token rejection")
}

// TestBridgeControlStatusResponse covers a role=control connection
// asking the owner for status while an extension is connected. The owner
// must report its real extension status even though a control connection
// is attached: statusInternal only takes the proxy branch on a follower,
// identified by having no httpServer of its own.
func TestBridgeControlStatusResponse(t *testing.T) {
	server, port := startBridgeTestServer(t)
	conn := dialBridgeExtension(t, port, "testext")
	readBridgeWelcome(t, conn, port)
	const pageURL = "https://tenant.example.com/suiteprojectspro/timesheet"
	sendBridgeHello(t, conn, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3")
	waitForBridgeStatus(t, server, func(st BridgeStatus) bool {
		return bridgeClientMatches(st, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3", "testext")
	}, "extension connected before control status request")

	control := dialBridgeWS(t, port, bridgeTestToken, "testext", "control")
	writeBridgeMessage(t, control, bridgeMessage{Type: "status"})
	msg := readBridgeMessage(t, control)
	if msg.Type != "status" {
		t.Fatalf("control response type = %q, want status", msg.Type)
	}
	if msg.Status == nil {
		t.Fatal("control status response carries no status object")
	}
	if !msg.Status.Connected {
		t.Errorf("control status connected = false while a control connection is present on the owner, want the real extension status: %s", describeBridgeStatus(*msg.Status))
	}
	if msg.Status.Port != port {
		t.Errorf("control status port = %d, want %d", msg.Status.Port, port)
	}
	if !bridgeClientMatches(*msg.Status, pageURL, "Timesheet | SuiteProjects Pro", "1.2.3", "testext") {
		t.Errorf("control status does not report the expected client: %s", describeBridgeStatus(*msg.Status))
	}
}

// TestBridgeStatusReportsServerVersion proves the owner status carries the
// version injected into the BridgeServer (defaulting to serverVersion in
// production), under the serverVersion JSON field the daemon client reads.
func TestBridgeStatusReportsServerVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SUITEPROJECTS_DATA_DIR", dir)
	config, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatalf("load test config: %v", err)
	}
	server := NewBridgeServer(config)
	if got := server.Status().ServerVersion; got != serverVersion {
		t.Errorf("default status ServerVersion = %q, want serverVersion %q", got, serverVersion)
	}
	server.Version = "0.3.9"
	status := server.statusInternal()
	if status.ServerVersion != "0.3.9" {
		t.Errorf("injected status ServerVersion = %q, want %q", status.ServerVersion, "0.3.9")
	}
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if !strings.Contains(string(data), `"serverVersion":"0.3.9"`) {
		t.Error("status JSON missing the serverVersion field with the injected version")
	}
}

// TestBridgeDaemonClientShutdown proves the client POSTs to /shutdown with
// the x-bridge-token header and reports a non-200 answer as an error. The
// handler here is a local stand-in for the daemon HTTP endpoint: the real
// /shutdown handler lives in RunBridgeDaemon and exits the process, so it
// cannot run in-process.
func TestBridgeDaemonClientShutdown(t *testing.T) {
	dir := t.TempDir()
	config, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatalf("load test config: %v", err)
	}
	client := NewBridgeDaemonClient(config)

	var gotMethod, gotPath, gotToken string
	statusCode := http.StatusOK
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotToken = r.Header.Get("x-bridge-token")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer daemon.Close()
	daemonURL, err := url.Parse(daemon.URL)
	if err != nil {
		t.Fatalf("parse test daemon URL: %v", err)
	}
	t.Setenv("SUITEPROJECTS_DAEMON_PORT", daemonURL.Port())

	if err := client.Shutdown(); err != nil {
		t.Fatalf("client Shutdown against 200 stand-in: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("shutdown method = %q, want POST", gotMethod)
	}
	if gotPath != "/shutdown" {
		t.Errorf("shutdown path = %q, want /shutdown", gotPath)
	}
	if gotToken == "" || gotToken != client.Token {
		t.Error("shutdown request did not carry the client bridge token header")
	}

	statusCode = http.StatusUnauthorized
	if err := client.Shutdown(); err == nil {
		t.Error("client Shutdown against 401 stand-in = nil error, want failure")
	} else if !strings.Contains(err.Error(), "401") {
		t.Errorf("client Shutdown error = %v, want it to mention 401", err)
	}
}
