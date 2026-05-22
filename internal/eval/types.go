package eval

import (
	"encoding/json"
	"time"
)

// Suite is a named collection of test cases.
type Suite struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Model       string    `json:"model"`        // e.g. "gpt-4o-mini" — used at run time
	SystemPrompt string   `json:"system_prompt"` // default system prompt for the suite
	CreatedAt   time.Time `json:"created_at"`
	Cases       []Case    `json:"cases,omitempty"`
}

// Case is one test case in a suite.
type Case struct {
	ID         string          `json:"id"`
	SuiteID    string          `json:"suite_id"`
	Name       string          `json:"name"`
	Input      string          `json:"input"`     // user message sent to the model
	Expected   string          `json:"expected"`  // ground-truth answer (used by some scorers)
	Tags       []string        `json:"tags"`      // e.g. ["billing","critical"]
	Scorers    []ScorerConfig  `json:"scorers"`   // pipeline of scorers; all must pass
	CreatedAt  time.Time       `json:"created_at"`
}

// ScorerConfig describes one scoring step.
// Params is opaque — each scorer reads what it needs (e.g. {"max_ms":2000}).
type ScorerConfig struct {
	Type   string          `json:"type"`            // "exact" | "contains" | "regex" | ...
	Weight float64         `json:"weight,omitempty"` // future: weighted aggregate
	Params json.RawMessage `json:"params,omitempty"`
}

// Run represents one execution of a suite.
type Run struct {
	ID         string         `json:"id"`
	SuiteID    string         `json:"suite_id"`
	Model      string         `json:"model"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	TotalCases int            `json:"total_cases"`
	Passed     int            `json:"passed"`
	Failed     int            `json:"failed"`
	PassRate   float64        `json:"pass_rate"`
	Results    []CaseResult   `json:"results,omitempty"`
}

// CaseResult captures what happened for one case in a run.
type CaseResult struct {
	CaseID     string         `json:"case_id"`
	CaseName   string         `json:"case_name"`
	Input      string         `json:"input"`
	Expected   string         `json:"expected"`
	Output     string         `json:"output"`
	Passed     bool           `json:"passed"`
	LatencyMs  int64          `json:"latency_ms"`
	TokensUsed int            `json:"tokens_used"`
	Scores     []ScoreDetail  `json:"scores"`
	Error      string         `json:"error,omitempty"`
}

// ScoreDetail is the outcome of one scorer on one case.
type ScoreDetail struct {
	Type    string  `json:"type"`
	Passed  bool    `json:"passed"`
	Score   float64 `json:"score"`   // 0.0 - 1.0
	Reason  string  `json:"reason"`
}
