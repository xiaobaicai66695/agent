package observability

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudwego/eino/schema"
)

type LangfuseConfig struct {
	Enabled   bool
	PublicKey string
	SecretKey string
	Host      string
}

type LangfuseTracer struct {
	config    *LangfuseConfig
	enabled   bool
}

func NewLangfuseTracer(cfg *LangfuseConfig) (*LangfuseTracer, error) {
	if !cfg.Enabled {
		return &LangfuseTracer{enabled: false}, nil
	}

	return &LangfuseTracer{
		config:  cfg,
		enabled: true,
	}, nil
}

func (t *LangfuseTracer) IsEnabled() bool {
	return t.enabled
}

func (t *LangfuseTracer) StartTrace(ctx context.Context, name string) (context.Context, *TraceSpan) {
	span := &TraceSpan{
		Name:      name,
		StartTime: time.Now(),
		Attributes: make(map[string]interface{}),
	}
	return ctx, span
}

func (t *LangfuseTracer) EndTrace(span *TraceSpan) {
	span.EndTime = time.Now()
	span.Duration = span.EndTime.Sub(span.StartTime)
}

func (t *LangfuseTracer) RecordTokenUsage(span *TraceSpan, promptTokens, completionTokens int) {
	if span.Attributes == nil {
		span.Attributes = make(map[string]interface{})
	}
	span.Attributes["prompt_tokens"] = promptTokens
	span.Attributes["completion_tokens"] = completionTokens
	span.Attributes["total_tokens"] = promptTokens + completionTokens
}

func (t *LangfuseTracer) RecordModelCall(span *TraceSpan, model string, inputTokens, outputTokens int, latency time.Duration) {
	if span.Attributes == nil {
		span.Attributes = make(map[string]interface{})
	}
	span.Attributes["model"] = model
	span.Attributes["input_tokens"] = inputTokens
	span.Attributes["output_tokens"] = outputTokens
	span.Attributes["latency_ms"] = latency.Milliseconds()
}

func (t *LangfuseTracer) RecordToolCall(span *TraceSpan, toolName string, success bool, latency time.Duration) {
	if span.Attributes == nil {
		span.Attributes = make(map[string]interface{})
	}
	if span.Attributes["tool_calls"] == nil {
		span.Attributes["tool_calls"] = []map[string]interface{}{}
	}
	toolCalls := span.Attributes["tool_calls"].([]map[string]interface{})
	toolCalls = append(toolCalls, map[string]interface{}{
		"name":     toolName,
		"success":  success,
		"latency_ms": latency.Milliseconds(),
	})
	span.Attributes["tool_calls"] = toolCalls
}

type TraceSpan struct {
	Name        string
	StartTime   time.Time
	EndTime     time.Time
	Duration    time.Duration
	Attributes  map[string]interface{}
	Messages    []*schema.Message
	Error       error
}

type TraceHandler struct {
	tracer    *LangfuseTracer
	onTrace   func(span *TraceSpan)
	onEvent   func(event string, data map[string]interface{})
}

func NewTraceHandler(tracer *LangfuseTracer) *TraceHandler {
	return &TraceHandler{
		tracer: tracer,
	}
}

func (h *TraceHandler) OnTrace(fn func(span *TraceSpan)) {
	h.onTrace = fn
}

func (h *TraceHandler) OnEvent(fn func(event string, data map[string]interface{})) {
	h.onEvent = fn
}

func (h *TraceHandler) HandleAgentEvent(event interface{}) {
	if h.onEvent != nil {
		h.onEvent(fmt.Sprintf("%T", event), h.extractEventData(event))
	}
}

func (h *TraceHandler) extractEventData(event interface{}) map[string]interface{} {
	data := make(map[string]interface{})
	data["type"] = fmt.Sprintf("%T", event)

	switch e := event.(type) {
	case *schema.Message:
		data["role"] = e.Role
		data["content_length"] = len(e.Content)
	case error:
		data["error"] = e.Error()
	}
	return data
}

func (h *TraceHandler) StartSpan(name string) *TraceSpan {
	_, span := h.tracer.StartTrace(context.Background(), name)
	return span
}

func (h *TraceHandler) EndSpan(span *TraceSpan) {
	h.tracer.EndTrace(span)
	if h.onTrace != nil {
		h.onTrace(span)
	}
}
