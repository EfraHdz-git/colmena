// Package llm calls Claude on Amazon Bedrock for bounded, schema-checked steps.
// The model is never asked what to do next; it fills one strict tool call whose
// schema the caller defines, and the caller validates the result.
package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/aws/aws-sdk-go-v2/config"
)

// DefaultModel is Claude Haiku 4.5 through a Bedrock US inference profile.
const DefaultModel = "us.anthropic.claude-haiku-4-5-20251001-v1:0"

// Prices in USD per million tokens (Claude Haiku 4.5), used for the cost ledger.
const (
	InputPerMTok  = 1.00
	OutputPerMTok = 5.00
)

// Client wraps an Anthropic SDK client configured for Bedrock.
type Client struct {
	sdk   anthropic.Client
	Model string
}

// New loads AWS credentials from the default chain (profile, env or role).
func New(ctx context.Context, region, model string) *Client {
	if model == "" {
		model = DefaultModel
	}
	sdk := anthropic.NewClient(bedrock.WithLoadDefaultConfig(ctx, config.WithRegion(region)))
	return &Client{sdk: sdk, Model: model}
}

// Tool describes the single structured output the step expects.
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any
	Required    []string
}

// Call records what happened, for the audit log and the cost ledger.
type Call struct {
	Model        string  `json:"model"`
	PromptHash   string  `json:"prompt_hash"`
	InputHash    string  `json:"input_hash"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
	StopReason   string  `json:"stop_reason"`
}

// ErrNoToolCall means the model answered without filling the tool.
var ErrNoToolCall = errors.New("llm: model did not return the tool call")

// Extract sends system + input and returns the tool input as raw JSON.
func (c *Client) Extract(ctx context.Context, system, input string, tool Tool, maxTokens int64) (json.RawMessage, Call, error) {
	call := Call{Model: c.Model, PromptHash: Hash(system + "\x1f" + tool.Name), InputHash: Hash(input)}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(c.Model),
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: system}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(input))},
		Tools: []anthropic.ToolUnionParam{{OfTool: &anthropic.ToolParam{
			Name:        tool.Name,
			Description: anthropic.String(tool.Description),
			Strict:      anthropic.Bool(true),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties:  tool.Properties,
				Required:    tool.Required,
				ExtraFields: map[string]any{"additionalProperties": false},
			},
		}}},
		ToolChoice: anthropic.ToolChoiceParamOfTool(tool.Name),
	}
	msg, err := c.sdk.Messages.New(ctx, params)
	if err != nil {
		return nil, call, fmt.Errorf("llm: %w", err)
	}
	call.InputTokens, call.OutputTokens = msg.Usage.InputTokens, msg.Usage.OutputTokens
	call.CostUSD = float64(call.InputTokens)*InputPerMTok/1e6 + float64(call.OutputTokens)*OutputPerMTok/1e6
	call.StopReason = string(msg.StopReason)
	if msg.StopReason == anthropic.StopReasonMaxTokens {
		return nil, call, fmt.Errorf("llm: output hit max_tokens (%d)", maxTokens)
	}
	for _, block := range msg.Content {
		if block.Type == "tool_use" && block.Name == tool.Name {
			return block.Input, call, nil
		}
	}
	return nil, call, ErrNoToolCall
}

// Hash is a short content hash used to identify prompt and input versions.
func Hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}
