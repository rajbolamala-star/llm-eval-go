# LLM Evaluation Service in Go

A production-grade **LLM evaluation framework** built in Go. Define test cases, run them against any LLM, score the responses with multiple strategies, and catch hallucinations, regressions, and drift **before** they hit production.

## The Problem

Putting an LLM into production without evaluation is like deploying a backend service without tests. You won't know when:

- The model **hallucinates** — invents facts that sound real
- Quality **drifts** — same prompt gives different answers over time (model updates, prompt edits)
- Changes **regress** — fixing one case breaks ten others
- Costs **spike** silently from runaway token usage

This service solves all of that.

## What It Does

1. **Define test cases** — input, expected output, scoring strategy, tags
2. **Run evals** — execute test suites against any configured LLM provider
3. **Score responses** — multiple scoring strategies (exact, contains, regex, keyword, JSON schema, length, latency)
4. **Track history** — every run is stored; compare runs to detect regression and drift
5. **Alert on regression** — surface dropped accuracy via Prometheus + JSON API

## Architecture

```
   ┌──────────────────┐
   │   Test Suite     │  (JSON / API-defined)
   │   (cases + tags) │
   └────────┬─────────┘
            │
            ▼
   ┌──────────────────┐     ┌──────────────────┐
   │   Eval Runner    │────▶│   LLM Provider   │
   │  (concurrent)    │     │ (OpenAI / Mock)  │
   └────────┬─────────┘     └──────────────────┘
            │
            ▼
   ┌──────────────────┐
   │   Scorers        │  (exact, contains, regex, keyword,
   │   (pipeline)     │   json_schema, length, latency)
   └────────┬─────────┘
            │
            ▼
   ┌──────────────────┐
   │  Run + Results   │  (Postgres: history, drift, metrics)
   └──────────────────┘
```

## Endpoints

| Method | Path | What it does |
|---|---|---|
| `POST` | `/suites` | Create a test suite |
| `GET`  | `/suites` | List suites |
| `GET`  | `/suites/:id` | Get a suite with its cases |
| `POST` | `/suites/:id/cases` | Add a test case |
| `POST` | `/suites/:id/run` | Run all cases in the suite, return scored results |
| `GET`  | `/runs/:id` | Fetch a run with per-case results |
| `GET`  | `/suites/:id/runs` | History of runs for a suite (drift tracking) |
| `GET`  | `/metrics` | Prometheus metrics |
| `GET`  | `/health` | Health check |

## Scoring Strategies

| Scorer | What it checks | Example |
|---|---|---|
| `exact` | Exact string match | Expected: `"30 days"` Got: `"30 days"` → ✅ |
| `contains` | Substring present | Expected: `"refund"` Got: `"Our refund policy..."` → ✅ |
| `regex` | Pattern match | Pattern: `\d{2,3}-day` → ✅ |
| `keyword` | All keywords present | Keywords: `["30", "days", "refund"]` → ✅ |
| `json_schema` | Valid JSON with required fields | `{"refund_days":30}` → ✅ |
| `length` | Response within token / char range | min 10, max 500 chars |
| `latency` | Response time SLA | < 2000ms |
| `hallucination` | Banned phrases not present | Catches "I don't actually know" type hedges |

Multiple scorers can be combined per case — all must pass.

## Tech Stack

- **Language:** Go 1.21
- **HTTP:** Gin
- **Storage:** PostgreSQL
- **Concurrency:** Worker pool — runs N cases in parallel
- **LLM:** OpenAI (pluggable) + mock for tests / CI
- **Observability:** Prometheus metrics
- **Deploy:** Docker, docker-compose, Kubernetes

## Getting Started

```bash
# With or without an API key — mock provider runs the full pipeline offline
export OPENAI_API_KEY=sk-...  # optional

# Run
make docker-up

# Create a suite
curl -X POST http://localhost:8080/suites \
  -H "Content-Type: application/json" \
  -d @examples/customer_support_suite.json

# Run it
curl -X POST http://localhost:8080/suites/<suite_id>/run
```

## Why This Project

Every senior AI engineering JD in 2026 lists **"evaluation frameworks"** as a required skill. Most candidates have notebook demos. This service is the production-grade infrastructure those JDs are actually asking for — built in Go with patterns that scale.

## License

MIT
