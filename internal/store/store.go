package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dheerajb/llm-eval-go/internal/eval"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

func New(dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for {
		if err := db.PingContext(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("db ping timeout")
		case <-time.After(500 * time.Millisecond):
		}
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS suites (
			id UUID PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT,
			model TEXT NOT NULL,
			system_prompt TEXT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE TABLE IF NOT EXISTS cases (
			id UUID PRIMARY KEY,
			suite_id UUID NOT NULL REFERENCES suites(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			input TEXT NOT NULL,
			expected TEXT,
			tags JSONB,
			scorers JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cases_suite ON cases(suite_id)`,
		`CREATE TABLE IF NOT EXISTS runs (
			id UUID PRIMARY KEY,
			suite_id UUID NOT NULL REFERENCES suites(id) ON DELETE CASCADE,
			model TEXT NOT NULL,
			started_at TIMESTAMPTZ NOT NULL,
			finished_at TIMESTAMPTZ NOT NULL,
			total_cases INT NOT NULL,
			passed INT NOT NULL,
			failed INT NOT NULL,
			pass_rate DOUBLE PRECISION NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_runs_suite ON runs(suite_id, started_at DESC)`,
		`CREATE TABLE IF NOT EXISTS case_results (
			id BIGSERIAL PRIMARY KEY,
			run_id UUID NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
			case_id UUID,
			case_name TEXT,
			input TEXT,
			expected TEXT,
			output TEXT,
			passed BOOLEAN NOT NULL,
			latency_ms BIGINT,
			tokens_used INT,
			scores JSONB,
			error TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_results_run ON case_results(run_id)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate stmt: %w", err)
		}
	}
	return nil
}

// --- Suites ---

func (s *Store) CreateSuite(ctx context.Context, suite *eval.Suite) error {
	suite.ID = uuid.New().String()
	suite.CreatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO suites (id, name, description, model, system_prompt, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6)`,
		suite.ID, suite.Name, suite.Description, suite.Model, suite.SystemPrompt, suite.CreatedAt)
	if err != nil {
		return err
	}
	// Insert cases if provided.
	for i := range suite.Cases {
		suite.Cases[i].SuiteID = suite.ID
		if err := s.AddCase(ctx, &suite.Cases[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetSuite(ctx context.Context, id string) (*eval.Suite, error) {
	var su eval.Suite
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, COALESCE(description,''), model, COALESCE(system_prompt,''), created_at
		 FROM suites WHERE id=$1`, id).Scan(
		&su.ID, &su.Name, &su.Description, &su.Model, &su.SystemPrompt, &su.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cases, err := s.ListCases(ctx, id)
	if err != nil {
		return nil, err
	}
	su.Cases = cases
	return &su, nil
}

func (s *Store) ListSuites(ctx context.Context) ([]eval.Suite, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, COALESCE(description,''), model, COALESCE(system_prompt,''), created_at
		 FROM suites ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []eval.Suite
	for rows.Next() {
		var su eval.Suite
		if err := rows.Scan(&su.ID, &su.Name, &su.Description, &su.Model, &su.SystemPrompt, &su.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, su)
	}
	return out, rows.Err()
}

// --- Cases ---

func (s *Store) AddCase(ctx context.Context, c *eval.Case) error {
	c.ID = uuid.New().String()
	c.CreatedAt = time.Now().UTC()
	tagsRaw, _ := json.Marshal(c.Tags)
	scorersRaw, _ := json.Marshal(c.Scorers)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO cases (id, suite_id, name, input, expected, tags, scorers, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		c.ID, c.SuiteID, c.Name, c.Input, c.Expected, tagsRaw, scorersRaw, c.CreatedAt)
	return err
}

func (s *Store) ListCases(ctx context.Context, suiteID string) ([]eval.Case, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, suite_id, name, input, COALESCE(expected,''), tags, scorers, created_at
		 FROM cases WHERE suite_id=$1 ORDER BY created_at ASC`, suiteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []eval.Case
	for rows.Next() {
		var c eval.Case
		var tagsRaw, scorersRaw []byte
		if err := rows.Scan(&c.ID, &c.SuiteID, &c.Name, &c.Input, &c.Expected,
			&tagsRaw, &scorersRaw, &c.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(tagsRaw, &c.Tags)
		_ = json.Unmarshal(scorersRaw, &c.Scorers)
		out = append(out, c)
	}
	return out, rows.Err()
}

// --- Runs ---

func (s *Store) SaveRun(ctx context.Context, run eval.Run) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO runs (id, suite_id, model, started_at, finished_at,
		                   total_cases, passed, failed, pass_rate)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		run.ID, run.SuiteID, run.Model, run.StartedAt, run.FinishedAt,
		run.TotalCases, run.Passed, run.Failed, run.PassRate); err != nil {
		return err
	}

	for _, r := range run.Results {
		scoresRaw, _ := json.Marshal(r.Scores)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO case_results (run_id, case_id, case_name, input, expected,
			                            output, passed, latency_ms, tokens_used, scores, error)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			run.ID, r.CaseID, r.CaseName, r.Input, r.Expected,
			r.Output, r.Passed, r.LatencyMs, r.TokensUsed, scoresRaw, r.Error); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GetRun(ctx context.Context, id string) (*eval.Run, error) {
	var run eval.Run
	err := s.db.QueryRowContext(ctx,
		`SELECT id, suite_id, model, started_at, finished_at,
		        total_cases, passed, failed, pass_rate
		 FROM runs WHERE id=$1`, id).Scan(
		&run.ID, &run.SuiteID, &run.Model, &run.StartedAt, &run.FinishedAt,
		&run.TotalCases, &run.Passed, &run.Failed, &run.PassRate)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(case_id::text,''), case_name, input, expected, output, passed,
		        latency_ms, tokens_used, scores, COALESCE(error,'')
		 FROM case_results WHERE run_id=$1 ORDER BY id ASC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r eval.CaseResult
		var scoresRaw []byte
		if err := rows.Scan(&r.CaseID, &r.CaseName, &r.Input, &r.Expected, &r.Output,
			&r.Passed, &r.LatencyMs, &r.TokensUsed, &scoresRaw, &r.Error); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(scoresRaw, &r.Scores)
		run.Results = append(run.Results, r)
	}
	return &run, nil
}

func (s *Store) ListRunsBySuite(ctx context.Context, suiteID string, limit int) ([]eval.Run, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, suite_id, model, started_at, finished_at,
		        total_cases, passed, failed, pass_rate
		 FROM runs WHERE suite_id=$1 ORDER BY started_at DESC LIMIT $2`, suiteID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []eval.Run
	for rows.Next() {
		var r eval.Run
		if err := rows.Scan(&r.ID, &r.SuiteID, &r.Model, &r.StartedAt, &r.FinishedAt,
			&r.TotalCases, &r.Passed, &r.Failed, &r.PassRate); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
