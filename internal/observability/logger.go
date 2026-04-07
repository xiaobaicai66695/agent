package observability

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	LevelDebug = "DEBUG"
	LevelInfo  = "INFO"
	LevelWarn  = "WARN"
	LevelError = "ERROR"
)

type LogEntry struct {
	Time     string                 `json:"time"`
	Level    string                 `json:"level"`
	Source   string                 `json:"source"`
	Message  string                 `json:"message"`
	Duration string                 `json:"duration,omitempty"`
	Tokens   map[string]int         `json:"tokens,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

type Logger struct {
	mu       sync.Mutex
	logFile  *os.File
	dataDir  string
	minLevel string
}

var (
	defaultLogger *Logger
	once          sync.Once
)

func InitLogger(dataDir string) error {
	var initErr error
	once.Do(func() {
		defaultLogger = &Logger{dataDir: dataDir, minLevel: LevelInfo}
		initErr = defaultLogger.openFile()
	})
	return initErr
}

func DefaultLogger() *Logger {
	return defaultLogger
}

func (l *Logger) openFile() error {
	logsDir := filepath.Join(l.dataDir, "logs")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return fmt.Errorf("create logs dir: %w", err)
	}

	filename := fmt.Sprintf("eino_%s.log", time.Now().Format("2006-01-02"))
	logPath := filepath.Join(logsDir, filename)

	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	l.logFile = file
	return nil
}

func (l *Logger) rotateIfNeeded() error {
	if l.logFile == nil {
		return nil
	}
	currentFile := l.logFile.Name()
	expected := filepath.Join(l.dataDir, "logs", fmt.Sprintf("eino_%s.log", time.Now().Format("2006-01-02")))
	if currentFile != expected {
		l.logFile.Close()
		return l.openFile()
	}
	return nil
}

func (l *Logger) shouldLog(level string) bool {
	levels := map[string]int{LevelDebug: 0, LevelInfo: 1, LevelWarn: 2, LevelError: 3}
	return levels[level] >= levels[l.minLevel]
}

func (l *Logger) log(level, source, message string, opts ...LogOption) {
	if !l.shouldLog(level) {
		return
	}

	entry := LogEntry{
		Time:    time.Now().Format(time.RFC3339),
		Level:   level,
		Source:  source,
		Message: message,
	}

	for _, opt := range opts {
		opt(&entry)
	}

	data, _ := json.Marshal(entry)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.logFile != nil {
		l.logFile.Write(data)
		l.logFile.WriteString("\n")
	}
	fmt.Fprintf(os.Stdout, "[%s] [%s] %s: %s\n", entry.Time, level, source, message)
}

func (l *Logger) Debug(source, message string, opts ...LogOption) { l.log(LevelDebug, source, message, opts...) }
func (l *Logger) Info(source, message string, opts ...LogOption)  { l.log(LevelInfo, source, message, opts...) }
func (l *Logger) Warn(source, message string, opts ...LogOption)  { l.log(LevelWarn, source, message, opts...) }
func (l *Logger) Error(source, message string, opts ...LogOption) { l.log(LevelError, source, message, opts...) }

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.logFile != nil {
		return l.logFile.Close()
	}
	return nil
}

type LogOption func(*LogEntry)

func WithDuration(d time.Duration) LogOption {
	return func(e *LogEntry) {
		e.Duration = d.String()
	}
}

func WithTokens(prompt, completion int) LogOption {
	return func(e *LogEntry) {
		e.Tokens = map[string]int{"prompt": prompt, "completion": completion}
	}
}

func WithMetadata(kv map[string]interface{}) LogOption {
	return func(e *LogEntry) {
		e.Metadata = kv
	}
}
