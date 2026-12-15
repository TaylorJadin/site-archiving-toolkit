package toolkit

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// LogLevel is how important a log line is.
type LogLevel int

const (
	LevelInfo LogLevel = iota
	LevelWarn
	LevelError
)

// FormatBrowsertrixLine turns one of Browsertrix Crawler's JSON log lines into
// something readable. Other lines are returned unchanged.
func FormatBrowsertrixLine(line string) (string, LogLevel) {
	if !strings.HasPrefix(line, "{") {
		return line, LevelInfo
	}
	var entry struct {
		Timestamp string          `json:"timestamp"`
		LogLevel  string          `json:"logLevel"`
		Context   string          `json:"context"`
		Message   string          `json:"message"`
		Details   json.RawMessage `json:"details"`
	}
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return line, LevelInfo
	}

	level := LevelInfo
	switch entry.LogLevel {
	case "warn":
		level = LevelWarn
	case "error", "fatal":
		level = LevelError
	}

	msg := entry.Message
	var details map[string]any
	_ = json.Unmarshal(entry.Details, &details)
	if entry.Context == "crawlStatus" && details != nil {
		msg = fmt.Sprintf("%v of %v pages crawled, %v pending, %v failed",
			details["crawled"], details["total"], details["pending"], details["failed"])
	} else if details != nil {
		for _, key := range []string{"page", "url", "msg", "reason", "status", "type", "error"} {
			if v, ok := details[key]; ok {
				if s := fmt.Sprint(v); s != "" {
					msg += "  " + s
				}
			}
		}
	}

	ts := ""
	if t, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil {
		ts = t.Local().Format("15:04:05") + "  "
	}
	return ts + msg, level
}
