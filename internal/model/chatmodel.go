package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type SiliconFlowChatModel struct {
	model   string
	temp    float64
	maxTok  int
	apiKey  string
	baseURL string
	client  *http.Client
}

type sfMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type sfRequest struct {
	Model       string      `json:"model"`
	Messages    []sfMessage `json:"messages"`
	Temperature float64     `json:"temperature"`
	MaxTokens   int         `json:"max_tokens"`
}

type sfResponse struct {
	Choices []struct {
		Message struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func NewSiliconFlowChatModel(modelName, apiKey, baseURL string, temperature float64, maxTokens int) *SiliconFlowChatModel {
	return &SiliconFlowChatModel{
		model:   modelName,
		temp:    temperature,
		maxTok:  maxTokens,
		apiKey:  apiKey,
		baseURL: baseURL,
		client:  &http.Client{},
	}
}

func (m *SiliconFlowChatModel) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	options := model.GetCommonOptions(&model.Options{
		Temperature: floatPtr(m.temp),
		MaxTokens:   intPtr(m.maxTok),
	}, opts...)

	temp := m.temp
	if options.Temperature != nil {
		temp = float64(*options.Temperature)
	}
	maxTokens := m.maxTok
	if options.MaxTokens != nil {
		maxTokens = *options.MaxTokens
	}

	sfMessages := make([]sfMessage, len(messages))
	for i, msg := range messages {
		sfMessages[i] = sfMessage{
			Role:    string(msg.Role),
			Content: msg.Content,
		}
	}

	reqBody := sfRequest{
		Model:       m.model,
		Messages:    sfMessages,
		Temperature: temp,
		MaxTokens:   maxTokens,
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", m.baseURL+"/chat/completions", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+m.apiKey)

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API error: %s - %s", resp.Status, string(body))
	}

	var sfResp sfResponse
	if err := json.Unmarshal(body, &sfResp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	if len(sfResp.Choices) == 0 {
		return schema.AssistantMessage("", nil), nil
	}

	choice := sfResp.Choices[0].Message
	var toolCalls []schema.ToolCall
	for _, tc := range choice.ToolCalls {
		toolCalls = append(toolCalls, schema.ToolCall{
			ID:   tc.ID,
			Type: tc.Type,
			Function: schema.FunctionCall{
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			},
		})
	}

	return schema.AssistantMessage(choice.Content, toolCalls), nil
}

func (m *SiliconFlowChatModel) Stream(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, fmt.Errorf("stream not implemented, use Generate instead")
}

func NewChatModelByConfig(ctx context.Context, provider, modelName, apiKey, baseURL string, temperature float64, maxTokens int) (model.BaseChatModel, error) {
	switch provider {
	case "openai":
		return nil, fmt.Errorf("openai provider: set api_key in config.yaml")
	case "ollama":
		return nil, fmt.Errorf("ollama provider: start ollama server")
	case "siliconflow":
		return NewSiliconFlowChatModel(modelName, apiKey, baseURL, temperature, maxTokens), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", provider)
	}
}

func floatPtr(v float64) *float32 {
	f := float32(v)
	return &f
}

func intPtr(v int) *int {
	return &v
}
