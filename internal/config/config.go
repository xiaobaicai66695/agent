package config

import (
	"os"
	"strings"

	"github.com/mitchellh/mapstructure"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Model         ModelConfig         `yaml:"model"`
	OpenAI        OpenAIConfig        `yaml:"openai"`
	Ollama        OllamaConfig        `yaml:"ollama"`
	SiliconFlow   SiliconFlowConfig   `yaml:"siliconflow"`
	MCP           MCPConfig           `yaml:"mcp"`
	Agent         AgentConfig         `yaml:"agent"`
	Memory        MemoryConfig        `yaml:"memory"`
	HumanInLoop   HumanInLoopConfig   `yaml:"human_in_loop"`
	Server        ServerConfig        `yaml:"server"`
	Observability ObservabilityConfig `yaml:"observability"`
	DataDir       string              `yaml:"data_dir"`
}

type SiliconFlowConfig struct {
	APIKey  string `yaml:"api_key"`
	BaseURL string `yaml:"base_url"`
}

type ModelConfig struct {
	Provider    string  `yaml:"provider"`
	Model       string  `yaml:"model"`
	Temperature float64 `yaml:"temperature"`
	MaxTokens   int     `yaml:"max_tokens"`
}

type OpenAIConfig struct {
	APIKey  string `yaml:"api_key"`
	BaseURL string `yaml:"base_url"`
}

type OllamaConfig struct {
	BaseURL string `yaml:"base_url"`
	Model   string `yaml:"model"`
}

type MCPConfig struct {
	Servers []MCPServerConfig `yaml:"servers"`
}

type MCPServerConfig struct {
	Name    string            `yaml:"name"`
	Command string            `yaml:"command"`
	Args    []string          `yaml:"args"`
	Env     map[string]string `yaml:"env"`
}

type AgentConfig struct {
	MaxSteps int  `yaml:"max_steps"`
	Verbose bool `yaml:"verbose"`
}

type MemoryConfig struct {
	Type        string `yaml:"type"`
	MaxMessages int    `yaml:"max_messages"`
}

type HumanInLoopConfig struct {
	Enabled               bool     `yaml:"enabled"`
	ApprovalRequiredTools []string `yaml:"approval_required_tools"`
}

type ServerConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

type ObservabilityConfig struct {
	Langfuse LangfuseConfig `yaml:"langfuse"`
}

type LangfuseConfig struct {
	Enabled   bool   `yaml:"enabled"`
	PublicKey string `yaml:"public_key"`
	SecretKey string `yaml:"secret_key"`
	Host      string `yaml:"host"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	expanded := os.ExpandEnv(string(data))
	expanded = expandEnvVariables(expanded)

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, err
	}

	if err := mapstructure.Decode(cfg.Model, &cfg.Model); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func expandEnvVariables(s string) string {
	for {
		start := strings.Index(s, "${")
		if start == -1 {
			break
		}
		end := strings.Index(s[start:], "}")
		if end == -1 {
			break
		}
		end += start
		envVar := s[start+2 : end]
		envVal := os.Getenv(envVar)
		s = s[:start] + envVal + s[end+1:]
	}
	return s
}
