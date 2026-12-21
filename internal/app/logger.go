package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	logConfig *AppConfig
	logMu     sync.Mutex
)

func initLogger(cfg *AppConfig) {
	logConfig = cfg
}

func logLine(message string, data any) {
	line := fmt.Sprintf("[%s] %s", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), message)
	if data != nil {
		if encoded, err := json.Marshal(data); err == nil {
			line += " " + string(encoded)
		}
	}
	logMu.Lock()
	defer logMu.Unlock()
	if logConfig != nil {
		name := fmt.Sprintf("%04d-%02d-%02d.log", time.Now().Year(), int(time.Now().Month()), time.Now().Day())
		file := filepath.Join(logConfig.LogsDir, name)
		if f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			// Logging must never break a timesheet operation.
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}
	if os.Getenv("SUITEPROJECTS_DEBUG") == "1" {
		fmt.Fprintln(os.Stderr, line)
	}
}

func logMsg(message string) {
	logLine(message, nil)
}

func logData(message string, data any) {
	logLine(message, data)
}
