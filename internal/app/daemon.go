package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// DaemonIdleTimeout is how long the auto-spawned bridge daemon stays alive
// without bridge traffic before exiting on its own (default 10 minutes;
// SUITEPROJECTS_DAEMON_IDLE_MINUTES=0 disables it). Fractional values work
// (e.g. 0.05 for tests). The foreground `bridge` CLI never idles out.
func DaemonIdleTimeout() time.Duration {
	raw := os.Getenv("SUITEPROJECTS_DAEMON_IDLE_MINUTES")
	if strings.TrimSpace(raw) == "" {
		return 10 * time.Minute
	}
	minutes, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || minutes < 0 {
		return 10 * time.Minute
	}
	if minutes == 0 {
		return 0
	}
	return time.Duration(minutes * float64(time.Minute))
}

func shouldStopForIdle(lastActivityNano int64, now time.Time, idle time.Duration) bool {
	if idle <= 0 {
		return false
	}
	return now.Sub(time.Unix(0, lastActivityNano)) >= idle
}

// RunBridgeDaemon is the detached bridge daemon entry point (hidden
// __bridge-daemon subcommand): owns the WebSocket bridge and the HTTP
// control API on SUITEPROJECTS_DAEMON_PORT (default 37422).
func RunBridgeDaemon() error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	initLogger(config)
	bridge := NewBridgeServer(config)
	var lastActivity atomic.Int64
	lastActivity.Store(time.Now().UnixNano())
	touch := func() { lastActivity.Store(time.Now().UnixNano()) }
	bridge.OnActivity = touch
	if err := bridge.Start(); err != nil {
		logData("bridge daemon could not start", map[string]any{"error": err.Error()})
		return err
	}
	idle := DaemonIdleTimeout()
	if idle > 0 {
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				if shouldStopForIdle(lastActivity.Load(), time.Now(), idle) {
					logData("bridge daemon idle shutdown", map[string]any{"idleMinutes": idle.Minutes()})
					stopAndExit(bridge, 0)
				}
			}
		}()
	}
	port := daemonPort()
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if !daemonAuthorized(r, bridge) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized."})
			return
		}
		writeJSON(w, http.StatusOK, bridge.Status())
	})
	mux.HandleFunc("/request", func(w http.ResponseWriter, r *http.Request) {
		if !daemonAuthorized(r, bridge) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized."})
			return
		}
		touch()
		var body struct {
			Command   string          `json:"command"`
			Payload   json.RawMessage `json:"payload"`
			TimeoutMs int             `json:"timeoutMs"`
		}
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		if body.Command == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing command."})
			return
		}
		timeout := time.Duration(body.TimeoutMs) * time.Millisecond
		if timeout <= 0 {
			timeout = 120 * time.Second
		}
		data, err := bridge.Request(body.Command, body.Payload, timeout)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		var decoded any
		if len(data) > 0 {
			_ = json.Unmarshal(data, &decoded)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": decoded})
	})
	mux.HandleFunc("/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if !daemonAuthorized(r, bridge) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		go func() {
			time.Sleep(200 * time.Millisecond)
			stopAndExit(bridge, 0)
		}()
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Unknown endpoint."})
	})

	server := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", port), Handler: mux}
	logData("bridge daemon listening", map[string]any{"httpPort": port, "wsPort": bridge.Port})

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		stopAndExit(bridge, 0)
	}()

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func stopAndExit(bridge *BridgeServer, code int) {
	_ = bridge.Stop()
	os.Exit(code)
}

func daemonAuthorized(r *http.Request, bridge *BridgeServer) bool {
	token := r.Header.Get("x-bridge-token")
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	return sameToken(token, bridge.Token)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, _ := json.Marshal(value)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

type BridgeDaemonClient struct {
	config *AppConfig
	Token  string
}

func NewBridgeDaemonClient(config *AppConfig) *BridgeDaemonClient {
	return &BridgeDaemonClient{config: config, Token: EnsureBridgeToken(config)}
}

func (c *BridgeDaemonClient) url(pathname string) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", daemonPort(), pathname)
}

func (c *BridgeDaemonClient) Status() (BridgeStatus, error) {
	var status BridgeStatus
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("/status"), nil)
	if err != nil {
		return status, err
	}
	req.Header.Set("x-bridge-token", c.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return status, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return status, fmt.Errorf("bridge daemon status failed (%d)", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return status, err
	}
	return status, nil
}

// Shutdown asks the daemon to exit via its /shutdown endpoint. Callers
// replacing an older daemon tolerate errors: a racing client may already
// have shut the daemon down, in which case the daemon may exit before or
// while answering.
func (c *BridgeDaemonClient) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("/shutdown"), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-bridge-token", c.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bridge daemon shutdown failed (%d)", resp.StatusCode)
	}
	return nil
}

// parseDottedVersion parses a dotted-numeric version such as "0.3.10"
// (an optional leading "v" is allowed) into its numeric components.
func parseDottedVersion(version string) ([]int, bool) {
	version = strings.TrimSpace(version)
	version = strings.TrimPrefix(version, "v")
	version = strings.TrimPrefix(version, "V")
	if version == "" {
		return nil, false
	}
	parts := strings.Split(version, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return nil, false
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// compareDottedVersions compares two dotted-numeric versions and returns
// -1, 0, or 1. Missing trailing components count as zero. It reports
// false when either version does not parse.
func compareDottedVersions(a, b string) (int, bool) {
	left, okLeft := parseDottedVersion(a)
	if !okLeft {
		return 0, false
	}
	right, okRight := parseDottedVersion(b)
	if !okRight {
		return 0, false
	}
	length := len(left)
	if len(right) > length {
		length = len(right)
	}
	for i := 0; i < length; i++ {
		var l, r int
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if l < r {
			return -1, true
		}
		if l > r {
			return 1, true
		}
	}
	return 0, true
}

// daemonNeedsReplacement reports whether a reachable daemon reporting
// daemonVersion should be shut down and replaced by this binary. Equal
// versions and a newer daemon are kept (an older client must never shut
// down a newer daemon). An empty daemon version (a daemon predating the
// version field) and an unparsable daemon version are treated as older.
func daemonNeedsReplacement(daemonVersion, ownVersion string) bool {
	daemonVersion = strings.TrimSpace(daemonVersion)
	ownVersion = strings.TrimSpace(ownVersion)
	if daemonVersion == ownVersion {
		return false
	}
	if daemonVersion == "" {
		return true
	}
	cmp, ok := compareDottedVersions(daemonVersion, ownVersion)
	if !ok {
		return true
	}
	return cmp < 0
}

// Request sends a command through the daemon. When out is non-nil the data
// payload is decoded into it; otherwise the raw payload is returned via out
// as *json.RawMessage when provided.
func (c *BridgeDaemonClient) Request(command string, payload any, timeoutMs int, out any) error {
	if timeoutMs <= 0 {
		timeoutMs = 120000
	}
	payloadJSON, err := marshalPayload(payload)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{
		"command":   command,
		"payload":   payloadJSON,
		"timeoutMs": timeoutMs,
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs+5000)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("/request"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-bridge-token", c.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var envelope struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK || !envelope.OK {
		if envelope.Error != "" {
			return fmt.Errorf("%s", envelope.Error)
		}
		return fmt.Errorf("bridge daemon request failed (%d)", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	switch target := out.(type) {
	case *json.RawMessage:
		*target = envelope.Data
		return nil
	default:
		if len(envelope.Data) == 0 {
			return nil
		}
		return json.Unmarshal(envelope.Data, out)
	}
}

func EnsureDaemon(config *AppConfig) (*BridgeDaemonClient, error) {
	client := NewBridgeDaemonClient(config)
	if _, err := client.Status(); err == nil {
		return client, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("could not locate the executable to start the bridge daemon: %w", err)
	}
	cmd := exec.Command(exe, "__bridge-daemon")
	cmd.Env = os.Environ()
	cmd.Dir = config.DataDir
	cmd.SysProcAttr = detachSysProcAttr()
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("could not start the bridge daemon: %w", err)
	}
	// Detached: do not wait for the child.
	_ = cmd.Process.Release()

	var lastErr error
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := client.Status(); err == nil {
			return client, nil
		} else {
			lastErr = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return nil, fmt.Errorf("could not start the bridge daemon: %v", lastErr)
}
