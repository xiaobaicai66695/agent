package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/eino-agent/internal/agent"
	"github.com/eino-agent/internal/config"
	"github.com/eino-agent/internal/memory"
	"github.com/eino-agent/internal/model"
	"github.com/eino-agent/internal/observability"
	"github.com/eino-agent/internal/runner"
	"github.com/cloudwego/eino/schema"
)

var (
	configPath = flag.String("config", "config.yaml", "Path to config file")
	mode       = flag.String("mode", "cli", "Run mode: cli, http, or demo")
)

func main() {
	flag.Parse()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Printf("Failed to load config: %v\n", err)
		cfg = getDefaultConfig()
	}

	dataDir := cfg.DataDir
	if dataDir == "" {
		dataDir = "./data"
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}

	observability.InitLogger(dataDir)
	log := observability.DefaultLogger()
	log.Info("main", fmt.Sprintf("Data directory: %s", dataDir))

	mem, err := memory.NewPersistentMemory(dataDir, cfg.Memory.MaxMessages)
	if err != nil {
		log.Warn("main", fmt.Sprintf("Persistent memory failed: %v, using in-memory", err))
		mem = memory.NewSimpleMemory(cfg.Memory.MaxMessages)
	} else {
		sessions, _ := mem.ListSessions(ctx)
		log.Info("main", fmt.Sprintf("Loaded %d existing sessions", len(sessions)))
	}

	chatModel, err := model.NewChatModelByConfig(ctx, cfg.Model.Provider, cfg.Model.Model,
		getAPIKey(cfg), getBaseURL(cfg), cfg.Model.Temperature, cfg.Model.MaxTokens)
	if err != nil {
		log.Error("main", fmt.Sprintf("Initialize chat model failed: %v", err))
		return
	}
	log.Info("main", fmt.Sprintf("Chat model ready: %s / %s", cfg.Model.Provider, cfg.Model.Model))

	builtinTools, err := agent.LoadBuiltInTools()
	if err != nil {
		log.Error("main", fmt.Sprintf("Load built-in tools failed: %v", err))
		return
	}
	log.Info("main", fmt.Sprintf("Loaded %d built-in tools", len(builtinTools)))

	agentInstance, err := agent.NewReActAgent(ctx, &agent.AgentConfig{
		Model:    chatModel,
		MaxSteps: cfg.Agent.MaxSteps,
		Tools:    builtinTools,
	})
	if err != nil {
		log.Error("main", fmt.Sprintf("Create agent failed: %v", err))
		return
	}

	agentRunner, err := runner.NewAgentRunner(agentInstance)
	if err != nil {
		log.Error("main", fmt.Sprintf("Create runner failed: %v", err))
		return
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
		log.Info("main", "Shutdown signal received, flushing sessions...")
		mem.FlushAll()
		log.Close()
		os.Exit(0)
	}()

	switch *mode {
	case "cli":
		runCLI(ctx, agentRunner, mem, log)
	case "http":
		runHTTPServer(agentRunner, mem, cfg, log)
	case "demo":
		runDemo(ctx, agentRunner, log)
	default:
		fmt.Println("Unknown mode. Use: cli, http, or demo")
	}
}

func getAPIKey(cfg *config.Config) string {
	switch cfg.Model.Provider {
	case "openai":
		return cfg.OpenAI.APIKey
	case "siliconflow":
		return cfg.SiliconFlow.APIKey
	default:
		return ""
	}
}

func getBaseURL(cfg *config.Config) string {
	switch cfg.Model.Provider {
	case "openai":
		return cfg.OpenAI.BaseURL
	case "ollama":
		return cfg.Ollama.BaseURL
	case "siliconflow":
		return cfg.SiliconFlow.BaseURL
	default:
		return ""
	}
}

func runCLI(ctx context.Context, agentRunner *runner.AgentRunner, mem *memory.SimpleMemory, log *observability.Logger) {
	fmt.Println("=== Eino Agent CLI ===")
	fmt.Println("Type 'quit' or 'exit' to exit")
	fmt.Println("Type 'clear' to clear history")
	fmt.Println("======================")

	scanner := bufio.NewScanner(os.Stdin)
	sessionID := fmt.Sprintf("session_%d", time.Now().UnixNano())
	log.Info("cli", fmt.Sprintf("New session: %s", sessionID))

	for {
		fmt.Print("\nYou: ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}
		if input == "quit" || input == "exit" {
			log.Info("cli", fmt.Sprintf("Session ended: %s", sessionID))
			fmt.Println("Goodbye!")
			break
		}
		if input == "clear" {
			mem.ClearSession(ctx, sessionID)
			log.Info("cli", fmt.Sprintf("History cleared: %s", sessionID))
			fmt.Println("History cleared")
			continue
		}

		// 存入用户消息，这样 history 包含本轮输入
		mem.AddMessage(ctx, sessionID, schema.UserMessage(input))
		history, _ := mem.GetMessages(ctx, sessionID)

		start := time.Now()
		response, err := agentRunner.Query(ctx, input, history)
		duration := time.Since(start)

		if err != nil {
			log.Error("cli", fmt.Sprintf("Query error: %v", err), observability.WithDuration(duration))
			fmt.Printf("Error: %v\n", err)
			continue
		}

		mem.AddMessage(ctx, sessionID, schema.AssistantMessage(response, nil))

		if response == "" {
			log.Warn("cli", "Empty response from agent", observability.WithDuration(duration))
			fmt.Println("Agent returned empty response.")
		} else {
			log.Info("cli", fmt.Sprintf("Response in %v", duration),
				observability.WithDuration(duration),
				observability.WithMetadata(map[string]interface{}{"session_id": sessionID}))
			fmt.Printf("\nAgent: %s\n", response)
		}
	}
}

func runHTTPServer(agentRunner *runner.AgentRunner, mem *memory.SimpleMemory, cfg *config.Config, log *observability.Logger) {
	server := runner.NewHTTPServer(&runner.HTTPServerConfig{
		Host:   cfg.Server.Host,
		Port:   cfg.Server.Port,
		Runner: agentRunner,
		Memory: mem,
		Log:    log,
	})
	log.Info("server", fmt.Sprintf("HTTP server listening on %s:%d", cfg.Server.Host, cfg.Server.Port))
	fmt.Printf("Starting HTTP server on %s:%d\n", cfg.Server.Host, cfg.Server.Port)
	if err := server.Start(); err != nil {
		log.Error("server", fmt.Sprintf("Server error: %v", err))
	}
}

func runDemo(ctx context.Context, agentRunner *runner.AgentRunner, log *observability.Logger) {
	fmt.Println("=== Eino Agent Demo ===")
	demos := []string{
		"What's the weather in Beijing?",
		"Calculate 25 + 37",
	}
	for _, demo := range demos {
		fmt.Printf("\n>>> User: %s\n", demo)
		start := time.Now()
		response, err := agentRunner.Query(ctx, demo, nil)
		duration := time.Since(start)
		if err != nil {
			log.Error("agent", fmt.Sprintf("Demo query error: %v", err))
			fmt.Printf("Error: %v\n", err)
			continue
		}
		log.Info("agent", fmt.Sprintf("Demo completed in %v", duration), observability.WithDuration(duration))
		fmt.Printf("\n<<< Agent: %s\n", response)
	}
	fmt.Println("\n=== Demo Complete ===")
}

func getDefaultConfig() *config.Config {
	return &config.Config{
		Model: config.ModelConfig{
			Provider:    "siliconflow",
			Model:       "Qwen/Qwen3.5-397B-A17B",
			Temperature: 0.7,
			MaxTokens:   2048,
		},
		SiliconFlow: config.SiliconFlowConfig{
			APIKey:  "",
			BaseURL: "https://api.siliconflow.cn/v1",
		},
		Agent:    config.AgentConfig{MaxSteps: 10},
		Memory:   config.MemoryConfig{MaxMessages: 100},
		Server:   config.ServerConfig{Host: "0.0.0.0", Port: 8080},
		DataDir:  "./data",
	}
}
