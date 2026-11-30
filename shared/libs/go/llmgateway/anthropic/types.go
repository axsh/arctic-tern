package anthropic

import (
	"encoding/json"
	"fmt"
)

// --- Anthropic Types ---
// These types define the Anthropic Messages API request/response format.
// They are used by the Bifrost conversion layer (convert.go)
// and the fallback/tool_call_fallback logic.

// FullRequest represents the full Anthropic Messages API request body.
type FullRequest struct {
	Model       string          `json:"model"`
	Messages    []Message       `json:"messages"`
	System      json.RawMessage `json:"system,omitempty"`
	MaxTokens   int             `json:"max_tokens"`
	Temperature *float64        `json:"temperature,omitempty"`
	Stream      *bool           `json:"stream,omitempty"`
	Tools       []Tool          `json:"tools,omitempty"`
}

// Tool represents a tool definition in Anthropic format.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Message represents a message in Anthropic format.
type Message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// ContentBlock represents a content block in Anthropic format.
// It supports text, tool_use, tool_result, and image block types.
type ContentBlock struct {
	Type      string            `json:"type"`
	Text      string            `json:"text,omitempty"`
	ID        string            `json:"id,omitempty"`
	Name      string            `json:"name,omitempty"`
	Input     json.RawMessage   `json:"input,omitempty"`
	ToolUseID string            `json:"tool_use_id,omitempty"`
	Content   ToolResultContent `json:"content,omitzero"`
	Source    *ImageSource      `json:"source,omitempty"` // populated when type="image"
}

// ToolResultContent is tool_result.content: a string or an array of content
// blocks. Arrays are preserved (not flattened) so image blocks can be mapped
// to Bifrost multimodal function-call output.
type ToolResultContent struct {
	Str    *string
	Blocks []ContentBlock
}

// ToolResultString builds a ToolResultContent that holds a plain string.
func ToolResultString(s string) ToolResultContent {
	return ToolResultContent{Str: &s}
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *ToolResultContent) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*c = ToolResultContent{}
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		c.Str = &str
		c.Blocks = nil
		return nil
	}
	var blocks []ContentBlock
	if err := json.Unmarshal(data, &blocks); err != nil {
		return fmt.Errorf("tool_result content must be a string or array of content blocks: %w", err)
	}
	c.Str = nil
	c.Blocks = blocks
	return nil
}

// MarshalJSON implements json.Marshaler.
func (c ToolResultContent) MarshalJSON() ([]byte, error) {
	if c.Str != nil {
		return json.Marshal(*c.Str)
	}
	if c.Blocks != nil {
		return json.Marshal(c.Blocks)
	}
	return []byte("null"), nil
}

// IsZero reports whether content is omitted (enables json omitempty on ContentBlock).
func (c ToolResultContent) IsZero() bool {
	return c.Str == nil && c.Blocks == nil
}

// ImageSource represents the source of an image content block.
type ImageSource struct {
	Type      string `json:"type"`       // "base64"
	MediaType string `json:"media_type"` // e.g., "image/png", "image/jpeg"
	Data      string `json:"data"`       // Base64-encoded image data
}

// Response represents the Anthropic Messages API response.
type Response struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Role       string         `json:"role"`
	Content    []ContentBlock `json:"content"`
	Model      string         `json:"model"`
	StopReason string         `json:"stop_reason"`
	Usage      Usage          `json:"usage"`
}

// Usage represents token usage in Anthropic format.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}
