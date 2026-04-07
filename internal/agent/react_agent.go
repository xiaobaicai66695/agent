package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
)

type AgentConfig struct {
	Model       model.BaseChatModel
	MaxSteps    int
	Instruction string
	Tools       []tool.BaseTool
}

type ReActAgent struct {
	chatModel   model.BaseChatModel
	tools       map[string]tool.BaseTool
	maxSteps    int
	instruction string
}

func NewReActAgent(ctx context.Context, cfg *AgentConfig) (*ReActAgent, error) {
	if cfg == nil || cfg.Model == nil {
		return nil, fmt.Errorf("model is required")
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = 10
	}
	if cfg.Instruction == "" {
		cfg.Instruction = defaultInstruction
	}

	toolMap := make(map[string]tool.BaseTool)
	for _, t := range cfg.Tools {
		info, _ := t.Info(ctx)
		if info != nil {
			toolMap[info.Name] = t
		}
	}

	return &ReActAgent{
		chatModel:   cfg.Model,
		tools:       toolMap,
		maxSteps:    cfg.MaxSteps,
		instruction: cfg.Instruction,
	}, nil
}

func (a *ReActAgent) Run(ctx context.Context, userMessage string, history []*schema.Message) (string, error) {
	var messages []*schema.Message
	if len(history) > 0 {
		messages = make([]*schema.Message, 0, len(history)+10)
		messages = append(messages, schema.SystemMessage(a.instruction))
		messages = append(messages, history...)
	} else {
		messages = []*schema.Message{schema.SystemMessage(a.instruction)}
	}
	// history 已经包含本轮 user 消息，无需重复追加

	for step := 0; step < a.maxSteps; step++ {
		resp, err := a.chatModel.Generate(ctx, messages)
		if err != nil {
			return "", fmt.Errorf("model generate failed: %w", err)
		}

		modelText := strings.TrimSpace(resp.Content)
		if modelText != "" {
			messages = append(messages, schema.AssistantMessage(modelText, nil))
		}

		action, args, err := parseReActOutput(modelText)
		if err != nil || action == "" {
			return modelText, nil
		}

		if action == "finish" {
			return extractFinalAnswer(modelText), nil
		}

		toolInst, ok := a.tools[action]
		if !ok {
			messages = append(messages, schema.AssistantMessage(
				fmt.Sprintf("Tool '%s' not found. Available tools: %v", action, mapKeys(a.tools)), nil))
			continue
		}

		toolResult, err := a.executeTool(ctx, toolInst, args)
		if err != nil {
			toolResult = fmt.Sprintf("Tool execution error: %v", err)
		}

		messages = append(messages, schema.AssistantMessage(
			fmt.Sprintf("Tool result: %s", toolResult), nil))
	}

	return "Maximum steps reached without final answer", nil
}

func (a *ReActAgent) RunStream(ctx context.Context, handler func(step int, action, args, result string)) error {
	fmt.Print("")
	return nil
}

func (a *ReActAgent) GetChatModel() model.BaseChatModel {
	return a.chatModel
}

func (a *ReActAgent) GetTools() []tool.BaseTool {
	tools := make([]tool.BaseTool, 0, len(a.tools))
	for _, t := range a.tools {
		tools = append(tools, t)
	}
	return tools
}

func (a *ReActAgent) GetMaxSteps() int {
	return a.maxSteps
}

func (a *ReActAgent) executeTool(ctx context.Context, t tool.BaseTool, args string) (string, error) {
	if invokable, ok := t.(tool.InvokableTool); ok {
		return invokable.InvokableRun(ctx, args)
	}
	return "", fmt.Errorf("tool does not implement InvokableTool")
}

var (
	actionRegex      = regexp.MustCompile(`(?i)Action\s*:\s*(\w+)`)
	actionInputRegex = regexp.MustCompile(`(?i)Action Input\s*:\s*(\{[^}]+\}|\[[^\]]+\]|"[^"]*")`)
)

func parseReActOutput(output string) (action, args string, err error) {
	actionMatch := actionRegex.FindStringSubmatch(output)
	if len(actionMatch) < 2 {
		return "", "", fmt.Errorf("no action found in output")
	}
	action = strings.TrimSpace(actionMatch[1])

	if action == "finish" || action == "respond" || action == "answer" {
		return "finish", "", nil
	}

	inputMatch := actionInputRegex.FindStringSubmatch(output)
	if len(inputMatch) >= 2 {
		args = strings.TrimSpace(inputMatch[1])
		args = strings.Trim(args, " \n")
	}

	return action, args, nil
}

func extractFinalAnswer(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(strings.ToLower(line), "final") ||
			strings.HasPrefix(strings.ToLower(line), "answer") ||
			strings.HasPrefix(strings.ToLower(line), "result") {
			if idx := strings.Index(line, ":"); idx != -1 {
				return strings.TrimSpace(line[idx+1:])
			}
		}
	}

	actionIdx := strings.LastIndex(strings.ToLower(output), "action:")
	if actionIdx != -1 {
		rest := output[actionIdx:]
		if nextAction := strings.Index(rest[7:], "action:"); nextAction != -1 {
			return strings.TrimSpace(output[:actionIdx+7+nextAction])
		}
		return strings.TrimSpace(output[:actionIdx])
	}

	return strings.TrimSpace(output)
}

func mapKeys[M ~map[K]V, K comparable, V any](m M) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

type ToolInput struct {
	City       string `json:"city,omitempty" jsonschema:"required" jsonschema_description:"城市名称"`
	Expression string `json:"expression,omitempty" jsonschema_description:"数学表达式，如 10 + 20"`
	Keyword    string `json:"keyword,omitempty" jsonschema_description:"搜索关键词"`
}

const defaultInstruction = `你是一个智能助手，可以调用工具来回答用户问题。

可用工具：
- get_weather(city): 查询城市天气预报
- calculator(expression): 数学计算，支持加减乘除，例如 10 + 20
- get_current_time(): 获取当前时间
- search_news(keyword): 搜索最新新闻

每次只执行一个工具，按以下格式输出：
Thought: <思考需要什么>
Action: <工具名>
Action Input: <参数，JSON格式>

如果无需工具或已有足够信息，直接输出最终答案。`

func CreateWeatherTool() (tool.BaseTool, error) {
	return utils.InferTool[ToolInput, string](
		"get_weather",
		"获取指定城市的天气预报",
		func(ctx context.Context, input ToolInput) (string, error) {
			if input.City == "" {
				return "", fmt.Errorf("city is required")
			}
			return fmt.Sprintf("%s 今日天气：晴，温度 22°C，湿度 60%%，适合外出", input.City), nil
		},
	)
}

func CreateCalculatorTool() (tool.BaseTool, error) {
	return utils.InferTool[ToolInput, string](
		"calculator",
		"数学计算，支持加减乘除，例如 10 + 20",
		func(ctx context.Context, input ToolInput) (string, error) {
			if input.Expression == "" {
				return "", fmt.Errorf("expression is required")
			}
			var a, b float64
			var op byte
			n, err := fmt.Sscanf(input.Expression, "%f %c %f", &a, &op, &b)
			if n != 3 || err != nil {
				return "", fmt.Errorf("invalid expression format: %s, expected: 10 + 20", input.Expression)
			}
			var result float64
			switch op {
			case '+':
				result = a + b
			case '-':
				result = a - b
			case '*':
				result = a * b
			case '/':
				if b == 0 {
					return "", fmt.Errorf("division by zero")
				}
				result = a / b
			default:
				return "", fmt.Errorf("unsupported operator: %c", op)
			}
			return fmt.Sprintf("%.2f", result), nil
		},
	)
}

func CreateTimeTool() (tool.BaseTool, error) {
	return utils.InferTool[ToolInput, string](
		"get_current_time",
		"获取当前时间",
		func(ctx context.Context, input ToolInput) (string, error) {
			return "当前时间：2026-04-07 12:00:00（北京时间）", nil
		},
	)
}

func CreateNewsTool() (tool.BaseTool, error) {
	return utils.InferTool[ToolInput, string](
		"search_news",
		"搜索最新新闻资讯",
		func(ctx context.Context, input ToolInput) (string, error) {
			if input.Keyword == "" {
				return "", fmt.Errorf("keyword is required")
			}
			return fmt.Sprintf("关于「%s」的最新新闻：\n1. 新闻标题1\n2. 新闻标题2\n3. 新闻标题3", input.Keyword), nil
		},
	)
}

func LoadBuiltInTools() ([]tool.BaseTool, error) {
	tools := make([]tool.BaseTool, 0, 4)

	if t, err := CreateWeatherTool(); err == nil {
		tools = append(tools, t)
	}
	if t, err := CreateCalculatorTool(); err == nil {
		tools = append(tools, t)
	}
	if t, err := CreateTimeTool(); err == nil {
		tools = append(tools, t)
	}
	if t, err := CreateNewsTool(); err == nil {
		tools = append(tools, t)
	}

	return tools, nil
}
