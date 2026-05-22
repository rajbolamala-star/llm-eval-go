package scorer

import (
	"encoding/json"
	"testing"

	"github.com/dheerajb/llm-eval-go/internal/eval"
)

func mustBuild(t *testing.T, typ string, params interface{}) Scorer {
	t.Helper()
	raw, _ := json.Marshal(params)
	s, err := Registry{}.Build(eval.ScorerConfig{Type: typ, Params: raw})
	if err != nil {
		t.Fatalf("build %s: %v", typ, err)
	}
	return s
}

func TestExact(t *testing.T) {
	s := mustBuild(t, "exact", nil)
	res := s.Score(eval.Case{Expected: "hello"}, "hello", 0)
	if !res.Passed {
		t.Errorf("expected pass, got %v", res)
	}
	res = s.Score(eval.Case{Expected: "hello"}, "world", 0)
	if res.Passed {
		t.Errorf("expected fail, got %v", res)
	}
}

func TestContainsCaseInsensitive(t *testing.T) {
	s := mustBuild(t, "contains", map[string]bool{"case_insensitive": true})
	res := s.Score(eval.Case{Expected: "REFUND"}, "Our refund policy is 30 days", 0)
	if !res.Passed {
		t.Errorf("expected pass, got %v", res)
	}
}

func TestKeyword(t *testing.T) {
	s := mustBuild(t, "keyword", map[string]interface{}{
		"keywords": []string{"30", "days", "refund"},
	})
	res := s.Score(eval.Case{}, "We offer refund within 30 days", 0)
	if !res.Passed {
		t.Errorf("expected pass, got %v", res)
	}
	res = s.Score(eval.Case{}, "We offer money back", 0)
	if res.Passed {
		t.Errorf("expected fail, got %v", res)
	}
}

func TestJSONSchema(t *testing.T) {
	s := mustBuild(t, "json_schema", map[string]interface{}{
		"required_fields": []string{"refund_days", "currency"},
	})
	res := s.Score(eval.Case{}, `{"refund_days":30,"currency":"USD"}`, 0)
	if !res.Passed {
		t.Errorf("expected pass, got %v", res)
	}
	res = s.Score(eval.Case{}, `not json`, 0)
	if res.Passed {
		t.Errorf("expected fail, got %v", res)
	}
}

func TestLength(t *testing.T) {
	s := mustBuild(t, "length", map[string]int{"min_chars": 5, "max_chars": 20})
	if !s.Score(eval.Case{}, "hello world", 0).Passed {
		t.Error("expected pass for 11 chars")
	}
	if s.Score(eval.Case{}, "hi", 0).Passed {
		t.Error("expected fail for 2 chars")
	}
	if s.Score(eval.Case{}, "this string is way too long for the limit", 0).Passed {
		t.Error("expected fail for >20 chars")
	}
}

func TestLatency(t *testing.T) {
	s := mustBuild(t, "latency", map[string]int64{"max_ms": 1000})
	if !s.Score(eval.Case{}, "ok", 500).Passed {
		t.Error("expected pass for 500ms")
	}
	if s.Score(eval.Case{}, "ok", 2000).Passed {
		t.Error("expected fail for 2000ms")
	}
}

func TestHallucination(t *testing.T) {
	s := mustBuild(t, "hallucination", map[string]interface{}{
		"banned_phrases": []string{"as an AI", "I cannot"},
	})
	if s.Score(eval.Case{}, "As an AI, I cannot help with that.", 0).Passed {
		t.Error("expected fail when banned phrase present")
	}
	if !s.Score(eval.Case{}, "30 days return policy.", 0).Passed {
		t.Error("expected pass when no banned phrase")
	}
}
