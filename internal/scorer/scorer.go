package scorer

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/dheerajb/llm-eval-go/internal/eval"
)

// Scorer evaluates an LLM output against a case.
// Score is 0.0 - 1.0; Passed is the hard pass/fail bit.
type Scorer interface {
	Score(input eval.Case, output string, latencyMs int64) eval.ScoreDetail
	Type() string
}

// Registry maps a scorer type name to a factory that parses its params.
type Registry struct{}

// Build constructs a Scorer from config. Returns nil + error for unknown types.
func (Registry) Build(cfg eval.ScorerConfig) (Scorer, error) {
	switch cfg.Type {
	case "exact":
		return &Exact{}, nil
	case "contains":
		var p containsParams
		_ = json.Unmarshal(cfg.Params, &p)
		return &Contains{CaseInsensitive: p.CaseInsensitive}, nil
	case "regex":
		var p regexParams
		_ = json.Unmarshal(cfg.Params, &p)
		re, err := regexp.Compile(p.Pattern)
		if err != nil {
			return nil, fmt.Errorf("regex compile: %w", err)
		}
		return &Regex{Pattern: re}, nil
	case "keyword":
		var p keywordParams
		_ = json.Unmarshal(cfg.Params, &p)
		return &Keyword{Keywords: p.Keywords, CaseInsensitive: p.CaseInsensitive}, nil
	case "json_schema":
		var p jsonSchemaParams
		_ = json.Unmarshal(cfg.Params, &p)
		return &JSONSchema{RequiredFields: p.RequiredFields}, nil
	case "length":
		var p lengthParams
		_ = json.Unmarshal(cfg.Params, &p)
		return &Length{MinChars: p.MinChars, MaxChars: p.MaxChars}, nil
	case "latency":
		var p latencyParams
		_ = json.Unmarshal(cfg.Params, &p)
		return &Latency{MaxMs: p.MaxMs}, nil
	case "hallucination":
		var p hallucinationParams
		_ = json.Unmarshal(cfg.Params, &p)
		return &Hallucination{BannedPhrases: p.BannedPhrases}, nil
	default:
		return nil, fmt.Errorf("unknown scorer type: %s", cfg.Type)
	}
}

// --- Exact ---

type Exact struct{}

func (Exact) Type() string { return "exact" }
func (Exact) Score(c eval.Case, out string, _ int64) eval.ScoreDetail {
	pass := strings.TrimSpace(out) == strings.TrimSpace(c.Expected)
	s := 0.0
	if pass {
		s = 1.0
	}
	return eval.ScoreDetail{Type: "exact", Passed: pass, Score: s,
		Reason: passReason(pass, "exact match", "output != expected")}
}

// --- Contains ---

type containsParams struct {
	CaseInsensitive bool `json:"case_insensitive"`
}
type Contains struct{ CaseInsensitive bool }

func (Contains) Type() string { return "contains" }
func (c Contains) Score(cs eval.Case, out string, _ int64) eval.ScoreDetail {
	needle, hay := cs.Expected, out
	if c.CaseInsensitive {
		needle, hay = strings.ToLower(needle), strings.ToLower(hay)
	}
	pass := strings.Contains(hay, needle)
	s := 0.0
	if pass {
		s = 1.0
	}
	return eval.ScoreDetail{Type: "contains", Passed: pass, Score: s,
		Reason: passReason(pass, "contains expected", "missing expected substring")}
}

// --- Regex ---

type regexParams struct {
	Pattern string `json:"pattern"`
}
type Regex struct{ Pattern *regexp.Regexp }

func (Regex) Type() string { return "regex" }
func (r Regex) Score(_ eval.Case, out string, _ int64) eval.ScoreDetail {
	pass := r.Pattern.MatchString(out)
	s := 0.0
	if pass {
		s = 1.0
	}
	return eval.ScoreDetail{Type: "regex", Passed: pass, Score: s,
		Reason: passReason(pass,
			"matched "+r.Pattern.String(), "did not match "+r.Pattern.String())}
}

// --- Keyword ---

type keywordParams struct {
	Keywords        []string `json:"keywords"`
	CaseInsensitive bool     `json:"case_insensitive"`
}
type Keyword struct {
	Keywords        []string
	CaseInsensitive bool
}

func (Keyword) Type() string { return "keyword" }
func (k Keyword) Score(_ eval.Case, out string, _ int64) eval.ScoreDetail {
	hay := out
	if k.CaseInsensitive {
		hay = strings.ToLower(hay)
	}
	missing := []string{}
	for _, kw := range k.Keywords {
		needle := kw
		if k.CaseInsensitive {
			needle = strings.ToLower(needle)
		}
		if !strings.Contains(hay, needle) {
			missing = append(missing, kw)
		}
	}
	pass := len(missing) == 0
	score := 1.0
	if len(k.Keywords) > 0 {
		score = float64(len(k.Keywords)-len(missing)) / float64(len(k.Keywords))
	}
	reason := "all keywords present"
	if !pass {
		reason = "missing: " + strings.Join(missing, ", ")
	}
	return eval.ScoreDetail{Type: "keyword", Passed: pass, Score: score, Reason: reason}
}

// --- JSON Schema (lightweight: presence of required fields) ---

type jsonSchemaParams struct {
	RequiredFields []string `json:"required_fields"`
}
type JSONSchema struct{ RequiredFields []string }

func (JSONSchema) Type() string { return "json_schema" }
func (j JSONSchema) Score(_ eval.Case, out string, _ int64) eval.ScoreDetail {
	var obj map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &obj); err != nil {
		return eval.ScoreDetail{Type: "json_schema", Passed: false, Score: 0,
			Reason: "output is not valid JSON: " + err.Error()}
	}
	missing := []string{}
	for _, f := range j.RequiredFields {
		if _, ok := obj[f]; !ok {
			missing = append(missing, f)
		}
	}
	pass := len(missing) == 0
	score := 1.0
	if len(j.RequiredFields) > 0 {
		score = float64(len(j.RequiredFields)-len(missing)) / float64(len(j.RequiredFields))
	}
	reason := "all required fields present"
	if !pass {
		reason = "missing fields: " + strings.Join(missing, ", ")
	}
	return eval.ScoreDetail{Type: "json_schema", Passed: pass, Score: score, Reason: reason}
}

// --- Length ---

type lengthParams struct {
	MinChars int `json:"min_chars"`
	MaxChars int `json:"max_chars"`
}
type Length struct {
	MinChars, MaxChars int
}

func (Length) Type() string { return "length" }
func (l Length) Score(_ eval.Case, out string, _ int64) eval.ScoreDetail {
	n := len(out)
	pass := true
	reason := fmt.Sprintf("length %d ok", n)
	if l.MinChars > 0 && n < l.MinChars {
		pass = false
		reason = fmt.Sprintf("length %d < min %d", n, l.MinChars)
	}
	if l.MaxChars > 0 && n > l.MaxChars {
		pass = false
		reason = fmt.Sprintf("length %d > max %d", n, l.MaxChars)
	}
	s := 0.0
	if pass {
		s = 1.0
	}
	return eval.ScoreDetail{Type: "length", Passed: pass, Score: s, Reason: reason}
}

// --- Latency ---

type latencyParams struct {
	MaxMs int64 `json:"max_ms"`
}
type Latency struct{ MaxMs int64 }

func (Latency) Type() string { return "latency" }
func (l Latency) Score(_ eval.Case, _ string, latencyMs int64) eval.ScoreDetail {
	pass := l.MaxMs <= 0 || latencyMs <= l.MaxMs
	s := 0.0
	if pass {
		s = 1.0
	}
	return eval.ScoreDetail{Type: "latency", Passed: pass, Score: s,
		Reason: fmt.Sprintf("latency=%dms max=%dms", latencyMs, l.MaxMs)}
}

// --- Hallucination (banned phrases) ---

type hallucinationParams struct {
	BannedPhrases []string `json:"banned_phrases"`
}
type Hallucination struct{ BannedPhrases []string }

func (Hallucination) Type() string { return "hallucination" }
func (h Hallucination) Score(_ eval.Case, out string, _ int64) eval.ScoreDetail {
	low := strings.ToLower(out)
	hit := []string{}
	for _, p := range h.BannedPhrases {
		if strings.Contains(low, strings.ToLower(p)) {
			hit = append(hit, p)
		}
	}
	pass := len(hit) == 0
	s := 0.0
	if pass {
		s = 1.0
	}
	reason := "no banned phrases detected"
	if !pass {
		reason = "banned phrases detected: " + strings.Join(hit, ", ")
	}
	return eval.ScoreDetail{Type: "hallucination", Passed: pass, Score: s, Reason: reason}
}

// --- helper ---

func passReason(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}
