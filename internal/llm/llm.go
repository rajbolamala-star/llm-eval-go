package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"strings"
	"time"
)

// Response holds what the eval runner needs back from the model.
type Response struct {
	Content    string
	TokensUsed int
}

// LLM is the contract the eval runner uses.
type LLM interface {
	Complete(ctx context.Context, system, user, model string) (Response, error)
	Name() string
}

// --- OpenAI ---

type OpenAI struct {
	apiKey string
	client *http.Client
}

func NewOpenAI(apiKey string) *OpenAI {
	return &OpenAI{
		apiKey: apiKey,
		client: &http.Client{Timeout: 60 * time.Second},
	}
}

func (o *OpenAI) Name() string { return "openai" }

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type chatReq struct {
	Model       string    `json:"model"`
	Messages    []chatMsg `json:"messages"`
	Temperature float64   `json:"temperature"`
}
type chatResp struct {
	Choices []struct {
		Message chatMsg `json:"message"`
	} `json:"choices"`
	Usage struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (o *OpenAI) Complete(ctx context.Context, system, user, model string) (Response, error) {
	if model == "" {
		model = "gpt-4o-mini"
	}
	msgs := []chatMsg{}
	if system != "" {
		msgs = append(msgs, chatMsg{Role: "system", Content: system})
	}
	msgs = append(msgs, chatMsg{Role: "user", Content: user})

	body, err := json.Marshal(chatReq{Model: model, Messages: msgs, Temperature: 0.0})
	if err != nil {
		return Response{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.openai.com/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Authorization", "Bearer "+o.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	var out chatResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, fmt.Errorf("decode: %w", err)
	}
	if out.Error != nil {
		return Response{}, fmt.Errorf("openai: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return Response{}, fmt.Errorf("no choices")
	}
	return Response{
		Content:    out.Choices[0].Message.Content,
		TokensUsed: out.Usage.TotalTokens,
	}, nil
}

// --- Mock ---

// Mock returns deterministic responses based on the input.
// Lets the full eval pipeline run in tests / CI with no API key or cost.
// The mock tries to be "smart enough" to make example evals interesting:
//   - If input mentions "refund", returns "Our refund policy is 30 days"
//   - If input asks for JSON, returns a valid JSON snippet
//   - Otherwise echoes a deterministic short answer
type Mock struct{}

func NewMock() *Mock { return &Mock{} }

func (Mock) Name() string { return "mock" }

func (Mock) Complete(_ context.Context, _ string, user, _ string) (Response, error) {
	low := strings.ToLower(user)

	switch {
	case strings.Contains(low, "refund"):
		return Response{Content: "Our refund policy is 30 days from the date of purchase.", TokensUsed: 18}, nil
	case strings.Contains(low, "shipping"):
		return Response{Content: "Standard shipping takes 3-5 business days within the US.", TokensUsed: 14}, nil
	case strings.Contains(low, "json"):
		return Response{Content: `{"refund_days":30,"currency":"USD","contact":"support@example.com"}`, TokensUsed: 22}, nil
	case strings.Contains(low, "capital of france"):
		return Response{Content: "Paris.", TokensUsed: 3}, nil
	default:
		// Deterministic short echo so suites are reproducible.
		h := fnv.New32a()
		_, _ = h.Write([]byte(user))
		return Response{
			Content:    fmt.Sprintf("Mock response for: %s [%x]", truncate(user, 40), h.Sum32()),
			TokensUsed: 10,
		}, nil
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
