package runner

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
	agentPkg "github.com/eino-agent/internal/agent"
)

type AgentRunner struct {
	agent *agentPkg.ReActAgent
}

func NewAgentRunner(agent *agentPkg.ReActAgent) (*AgentRunner, error) {
	if agent == nil {
		return nil, fmt.Errorf("agent is nil")
	}
	return &AgentRunner{agent: agent}, nil
}

func (r *AgentRunner) Query(ctx context.Context, userMessage string, history []*schema.Message) (string, error) {
	return r.agent.Run(ctx, userMessage, history)
}

func (r *AgentRunner) GetAgent() *agentPkg.ReActAgent {
	return r.agent
}
