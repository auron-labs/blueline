package cli

import (
	"blueline/internal/agent"
	"blueline/internal/evalharness"
	"context"
	"os"

	"github.com/spf13/cobra"
)

func newEvalCmd() *cobra.Command { return evalharness.NewCommand(evalAgent{}) }

// evalAgent runs an eval's agents as the agent command does.
type evalAgent struct{}

func (evalAgent) Check(name string) error {
	_, err := selectProvider(name)
	return err
}

func (evalAgent) Run(ctx context.Context, req evalharness.Request, log *os.File) ([]agent.Call, agent.Usage, error) {
	stream := newAgentStream(log)
	_, err := runHeadlessAgent(ctx, agentFlags{out: req.Design, prompt: req.Prompt, agent: req.Agent, model: req.Model}, stream)
	calls, usage := stream.activity()
	return calls, usage, err
}
