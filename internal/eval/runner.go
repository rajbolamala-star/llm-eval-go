package eval

import (
	"context"
	"sync"
	"time"

	"github.com/dheerajb/llm-eval-go/internal/llm"
	"github.com/dheerajb/llm-eval-go/internal/scorer"
	"github.com/google/uuid"
)

// Runner executes a suite of cases concurrently and scores each result.
type Runner struct {
	llm         llm.LLM
	workers     int                // parallelism for case execution
	scorerReg   scorer.Registry
}

// NewRunner creates a Runner. workers <= 0 defaults to 4.
func NewRunner(l llm.LLM, workers int) *Runner {
	if workers <= 0 {
		workers = 4
	}
	return &Runner{llm: l, workers: workers}
}

// Run executes every case in the suite, returning a fully-scored Run.
// The Run is in-memory only — the caller persists it.
func (r *Runner) Run(ctx context.Context, suite Suite) Run {
	run := Run{
		ID:         uuid.New().String(),
		SuiteID:    suite.ID,
		Model:      suite.Model,
		StartedAt:  time.Now().UTC(),
		TotalCases: len(suite.Cases),
		Results:    make([]CaseResult, 0, len(suite.Cases)),
	}

	// Fan out cases to workers; collect ordered-by-index results.
	type indexed struct {
		idx int
		res CaseResult
	}
	in := make(chan int, len(suite.Cases))
	out := make(chan indexed, len(suite.Cases))

	var wg sync.WaitGroup
	for w := 0; w < r.workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range in {
				res := r.runCase(ctx, suite, suite.Cases[i])
				out <- indexed{idx: i, res: res}
			}
		}()
	}

	for i := range suite.Cases {
		in <- i
	}
	close(in)

	go func() {
		wg.Wait()
		close(out)
	}()

	// Restore original order.
	ordered := make([]CaseResult, len(suite.Cases))
	for r := range out {
		ordered[r.idx] = r.res
	}

	run.Results = ordered
	for _, res := range ordered {
		if res.Passed {
			run.Passed++
		} else {
			run.Failed++
		}
	}
	if run.TotalCases > 0 {
		run.PassRate = float64(run.Passed) / float64(run.TotalCases)
	}
	run.FinishedAt = time.Now().UTC()
	return run
}

// runCase calls the LLM once, then runs every scorer in the case's pipeline.
// A case passes only if every scorer passes.
func (r *Runner) runCase(ctx context.Context, suite Suite, c Case) CaseResult {
	res := CaseResult{
		CaseID:   c.ID,
		CaseName: c.Name,
		Input:    c.Input,
		Expected: c.Expected,
	}

	start := time.Now()
	resp, err := r.llm.Complete(ctx, suite.SystemPrompt, c.Input, suite.Model)
	res.LatencyMs = time.Since(start).Milliseconds()

	if err != nil {
		res.Error = err.Error()
		res.Passed = false
		return res
	}

	res.Output = resp.Content
	res.TokensUsed = resp.TokensUsed

	overallPass := true
	for _, cfg := range c.Scorers {
		s, err := r.scorerReg.Build(cfg)
		if err != nil {
			res.Scores = append(res.Scores, ScoreDetail{
				Type: cfg.Type, Passed: false, Reason: "scorer build error: " + err.Error(),
			})
			overallPass = false
			continue
		}
		detail := s.Score(c, res.Output, res.LatencyMs)
		res.Scores = append(res.Scores, detail)
		if !detail.Passed {
			overallPass = false
		}
	}
	res.Passed = overallPass
	return res
}
