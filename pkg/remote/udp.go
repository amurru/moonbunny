package remote

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBufferSize    = 100
	DefaultFlushInterval = 1 * time.Second
)

// NormalizeEndpoint accepts "udp://host:port" or "host:port" and returns the
// bare "host:port" form that net.ResolveUDPAddr expects.
func NormalizeEndpoint(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	endpoint = strings.TrimPrefix(endpoint, "udp://")
	return endpoint
}

// NewRemoteLoggerFromConfig returns a started RemoteLogger when remote logging
// is enabled and an endpoint is configured; otherwise returns nil (logging
// disabled). The endpoint may use the "udp://host:port" form.
func NewRemoteLoggerFromConfig(enabled bool, endpoint string) (*RemoteLogger, error) {
	if !enabled || strings.TrimSpace(endpoint) == "" {
		return nil, nil
	}
	return NewRemoteLogger(endpoint)
}

type LogLevel string

const (
	LevelDebug LogLevel = "debug"
	LevelInfo  LogLevel = "info"
	LevelWarn  LogLevel = "warn"
	LevelError LogLevel = "error"
)

type LogEntry struct {
	Timestamp int64                  `json:"timestamp"`
	Level     LogLevel               `json:"level"`
	Message   string                 `json:"message"`
	Fields    map[string]interface{} `json:"fields,omitempty"`
}

type RemoteLogger struct {
	conn       *net.UDPConn
	endpoint   string
	buffer     chan *LogEntry
	bufferSize int
	stopChan   chan struct{}
	wg         sync.WaitGroup
}

func NewRemoteLogger(endpoint string) (*RemoteLogger, error) {
	udpAddr, err := net.ResolveUDPAddr("udp", NormalizeEndpoint(endpoint))
	if err != nil {
		return nil, fmt.Errorf("failed to resolve UDP endpoint: %w", err)
	}

	conn, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to dial UDP: %w", err)
	}

	return &RemoteLogger{
		conn:       conn,
		endpoint:   endpoint,
		buffer:     make(chan *LogEntry, DefaultBufferSize),
		bufferSize: DefaultBufferSize,
		stopChan:   make(chan struct{}),
	}, nil
}

func (l *RemoteLogger) Start() {
	l.wg.Add(1)
	go l.flusher()
}

func (l *RemoteLogger) Stop() {
	close(l.stopChan)
	l.wg.Wait()
	_ = l.conn.Close()
}

func (l *RemoteLogger) Log(level LogLevel, msg string, fields map[string]interface{}) {
	entry := &LogEntry{
		Timestamp: time.Now().Unix(),
		Level:     level,
		Message:   msg,
		Fields:    fields,
	}

	select {
	case l.buffer <- entry:
	default:

	}
}

func (l *RemoteLogger) Debug(msg string, fields map[string]interface{}) {
	l.Log(LevelDebug, msg, fields)
}

func (l *RemoteLogger) Info(msg string, fields map[string]interface{}) {
	l.Log(LevelInfo, msg, fields)
}

func (l *RemoteLogger) Warn(msg string, fields map[string]interface{}) {
	l.Log(LevelWarn, msg, fields)
}

func (l *RemoteLogger) Error(msg string, fields map[string]interface{}) {
	l.Log(LevelError, msg, fields)
}

func (l *RemoteLogger) flusher() {
	defer l.wg.Done()

	ticker := time.NewTicker(DefaultFlushInterval)
	defer ticker.Stop()

	for {
		select {
		case entry := <-l.buffer:
			l.send(entry)
		case <-ticker.C:
			for len(l.buffer) > 0 {
				entry := <-l.buffer
				l.send(entry)
			}
		case <-l.stopChan:
			return
		}
	}
}

func (l *RemoteLogger) send(entry *LogEntry) {
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}

	_, _ = l.conn.Write(data)
}
