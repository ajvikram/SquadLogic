package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/security"
)

// Client calls LLM APIs (OpenAI-compatible, Azure OpenAI, Ollama).
type Client struct {
	cfg        config.LLMConfig
	apiKey     string
	httpClient *http.Client
}

// ContentPart is a single item in a multi-part message (vision API).
type ContentPart struct {
	Type     string    `json:"type"`                // "text" or "image_url"
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ImageURL holds the image URL for a vision content part.
type ImageURL struct {
	URL    string `json:"url"`              // "data:image/jpeg;base64,..."
	Detail string `json:"detail,omitempty"` // "auto", "low", "high"
}

// ChatMessage represents a single message in a chat completion request.
// Content can be a plain string (text-only) or []ContentPart (multimodal/vision).
type ChatMessage struct {
	Role    string      `json:"role"`    // "system", "user", "assistant"
	Content interface{} `json:"content"` // string or []ContentPart
}

// ChatResponse holds the LLM response.
type ChatResponse struct {
	Content    string `json:"content"`
	TokensUsed int    `json:"tokens_used"`
	Model      string `json:"model"`
}

// NewClient creates an LLM client from config and a resolved API key.
func NewClient(cfg config.LLMConfig, apiKey string) *Client {
	client := security.ProxiedHTTPClient()
	client.Timeout = 120 * time.Second
	return &Client{
		cfg:        cfg,
		apiKey:     apiKey,
		httpClient: client,
	}
}


// Complete sends a chat completion request and returns the response text.
func (c *Client) Complete(ctx context.Context, systemPrompt string, userPrompt string) (*ChatResponse, error) {
	messages := []ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}
	return c.ChatComplete(ctx, messages)
}

// ChatComplete sends arbitrary messages to the LLM.
func (c *Client) ChatComplete(ctx context.Context, messages []ChatMessage) (*ChatResponse, error) {
	baseURL := c.cfg.BaseURL
	if baseURL == "" {
		switch c.cfg.Provider {
		case "ollama":
			baseURL = "http://localhost:11434/v1"
		case "anthropic":
			baseURL = "https://api.anthropic.com/v1"
		default:
			baseURL = "https://api.openai.com/v1"
		}
	}
	baseURL = strings.TrimRight(baseURL, "/")

	body := map[string]interface{}{
		"model":    c.cfg.Model,
		"messages": messages,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/chat/completions", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// Set auth token
	authToken := c.apiKey
	if authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("llm error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
		Model string `json:"model"`
	}

	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("parse llm response: %w", err)
	}

	content := ""
	if len(result.Choices) > 0 {
		content = result.Choices[0].Message.Content
	}

	return &ChatResponse{
		Content:    content,
		TokensUsed: result.Usage.TotalTokens,
		Model:      result.Model,
	}, nil
}

// StreamChatComplete sends messages to the LLM with streaming enabled.
// onChunk is called with each content delta as it arrives.
func (c *Client) StreamChatComplete(ctx context.Context, messages []ChatMessage, onChunk func(string)) (*ChatResponse, error) {
	baseURL := c.cfg.BaseURL
	if baseURL == "" {
		switch c.cfg.Provider {
		case "ollama":
			baseURL = "http://localhost:11434/v1"
		case "anthropic":
			baseURL = "https://api.anthropic.com/v1"
		default:
			baseURL = "https://api.openai.com/v1"
		}
	}
	baseURL = strings.TrimRight(baseURL, "/")

	body := map[string]interface{}{
		"model":    c.cfg.Model,
		"messages": messages,
		"stream":   true,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/chat/completions", bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	authToken := c.apiKey
	if authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("llm error (status %d): %s", resp.StatusCode, string(respBody))
	}

	// Parse SSE stream
	var fullContent strings.Builder
	model := ""
	totalTokens := 0
	buf := make([]byte, 4096)
	remainder := ""

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			remainder += string(buf[:n])
			for {
				idx := strings.Index(remainder, "\n")
				if idx < 0 {
					break
				}
				line := strings.TrimSpace(remainder[:idx])
				remainder = remainder[idx+1:]

				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := strings.TrimPrefix(line, "data: ")
				if data == "[DONE]" {
					goto done
				}
				var chunk struct {
					Choices []struct {
						Delta struct {
							Content string `json:"content"`
						} `json:"delta"`
					} `json:"choices"`
					Model string `json:"model"`
					Usage struct {
						TotalTokens int `json:"total_tokens"`
					} `json:"usage"`
				}
				if json.Unmarshal([]byte(data), &chunk) != nil {
					continue
				}
				if chunk.Model != "" {
					model = chunk.Model
				}
				if chunk.Usage.TotalTokens > 0 {
					totalTokens = chunk.Usage.TotalTokens
				}
				if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
					content := chunk.Choices[0].Delta.Content
					fullContent.WriteString(content)
					if onChunk != nil {
						onChunk(content)
					}
				}
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				return nil, fmt.Errorf("stream read: %w", readErr)
			}
			break
		}
	}
done:

	return &ChatResponse{
		Content:    fullContent.String(),
		TokensUsed: totalTokens,
		Model:      model,
	}, nil
}

// SetModel overrides the model used for subsequent requests.
func (c *Client) SetModel(model string) {
	if model != "" {
		c.cfg.Model = model
	}
}

// Available returns true if the client has enough config to make calls.
func (c *Client) Available() bool {
	if c.cfg.Provider == "ollama" {
		return true // Ollama doesn't need an API key
	}
	return c.apiKey != ""
}
