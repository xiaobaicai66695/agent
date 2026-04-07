package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/eino-agent/internal/memory"
	"github.com/eino-agent/internal/observability"
)

type HTTPServer struct {
	runner *AgentRunner
	memory *memory.SimpleMemory
	tracer *observability.LangfuseTracer
	log    *observability.Logger
	server *http.Server
	host   string
	port   int
}

type HTTPServerConfig struct {
	Host   string
	Port   int
	Runner *AgentRunner
	Memory *memory.SimpleMemory
	Tracer *observability.LangfuseTracer
	Log    *observability.Logger
}

func NewHTTPServer(cfg *HTTPServerConfig) *HTTPServer {
	return &HTTPServer{
		runner: cfg.Runner,
		memory: cfg.Memory,
		tracer: cfg.Tracer,
		host:   cfg.Host,
		port:   cfg.Port,
		log:    cfg.Log,
	}
}

func (s *HTTPServer) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/api/chat/stream", s.handleChatStream)
	mux.HandleFunc("/api/session", s.handleSession)
	mux.HandleFunc("/health", s.handleHealth)

	addr := fmt.Sprintf("%s:%d", s.host, s.port)
	s.server = &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
	}
	return s.server.ListenAndServe()
}

func (s *HTTPServer) Stop(ctx context.Context) error {
	if s.server != nil {
		return s.server.Shutdown(ctx)
	}
	return nil
}

type ChatRequest struct {
	Message   string `json:"message"`
	SessionID string `json:"session_id"`
}

type ChatResponse struct {
	Response  string `json:"response"`
	SessionID string `json:"session_id"`
	Error     string `json:"error,omitempty"`
}

func (s *HTTPServer) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("session_%d", time.Now().UnixNano())
	}

	if s.log != nil {
		s.log.Info("http", fmt.Sprintf("Chat request: session=%s, msg_len=%d", sessionID, len(req.Message)))
	}

	if s.tracer != nil && s.tracer.IsEnabled() {
		_, span := s.tracer.StartTrace(ctx, "http_chat")
		defer s.tracer.EndTrace(span)
	}

	var history []*schema.Message
	if s.memory != nil {
		s.memory.AddMessage(ctx, sessionID, schema.UserMessage(req.Message))
		history, _ = s.memory.GetMessages(ctx, sessionID)
	}

	start := time.Now()
	response, err := s.runner.Query(ctx, req.Message, history)
	duration := time.Since(start)

	if err != nil {
		if s.log != nil {
			s.log.Error("http", fmt.Sprintf("Query error: %v", err))
		}
		json.NewEncoder(w).Encode(ChatResponse{SessionID: sessionID, Error: err.Error()})
		return
	}

	if s.memory != nil {
		s.memory.AddMessage(ctx, sessionID, schema.AssistantMessage(response, nil))
	}

	if s.log != nil {
		s.log.Info("http", fmt.Sprintf("Chat response: session=%s, duration=%v", sessionID, duration))
	}

	json.NewEncoder(w).Encode(ChatResponse{Response: response, SessionID: sessionID})
}

func (s *HTTPServer) handleChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("session_%d", time.Now().UnixNano())
	}

	var history []*schema.Message
	if s.memory != nil {
		s.memory.AddMessage(ctx, sessionID, schema.UserMessage(req.Message))
		history, _ = s.memory.GetMessages(ctx, sessionID)
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	result, err := s.runner.Query(ctx, req.Message, history)
	if err != nil {
		fmt.Fprintf(w, "data: {\"error\":%q}\n", err.Error())
		flusher.Flush()
		return
	}

	fmt.Fprintf(w, "data: {\"result\":%q}\n", result)
	flusher.Flush()

	if s.memory != nil {
		s.memory.AddMessage(ctx, sessionID, schema.AssistantMessage(result, nil))
	}
}

type streamWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

func (sw *streamWriter) Write(p []byte) (n int, err error) {
	n, err = sw.w.Write(p)
	sw.flusher.Flush()
	return
}

type SessionRequest struct {
	SessionID string `json:"session_id"`
	Action    string `json:"action"`
}

type SessionResponse struct {
	SessionID string            `json:"session_id"`
	Messages  []*schema.Message `json:"messages,omitempty"`
	Error     string             `json:"error,omitempty"`
}

func (s *HTTPServer) handleSession(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		var req SessionRequest
		if r.Method == http.MethodPost {
			json.NewDecoder(r.Body).Decode(&req)
			sessionID = req.SessionID
		}
	}

	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	if s.memory != nil {
		messages, _ := s.memory.GetMessages(ctx, sessionID)
		if r.URL.Query().Get("action") == "clear" {
			s.memory.ClearSession(ctx, sessionID)
		}
		json.NewEncoder(w).Encode(SessionResponse{SessionID: sessionID, Messages: messages})
	} else {
		json.NewEncoder(w).Encode(SessionResponse{SessionID: sessionID})
	}
}

func (s *HTTPServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
