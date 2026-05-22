package api

import (
	"errors"
	"net/http"

	"github.com/dheerajb/llm-eval-go/internal/eval"
	"github.com/dheerajb/llm-eval-go/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	runTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "eval_runs_total", Help: "Total eval runs",
	}, []string{"status"})

	passRateGauge = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "eval_suite_pass_rate", Help: "Latest pass rate per suite",
	}, []string{"suite"})

	caseLatency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "eval_case_latency_ms", Help: "Per-case latency in ms",
		Buckets: []float64{50, 100, 250, 500, 1000, 2000, 5000, 10000},
	})
)

// Handler bundles store + runner.
type Handler struct {
	store  *store.Store
	runner *eval.Runner
}

func NewHandler(s *store.Store, r *eval.Runner) *Handler {
	return &Handler{store: s, runner: r}
}

// --- Suites ---

type createSuiteRequest struct {
	Name         string      `json:"name" binding:"required"`
	Description  string      `json:"description"`
	Model        string      `json:"model" binding:"required"`
	SystemPrompt string      `json:"system_prompt"`
	Cases        []eval.Case `json:"cases"`
}

func (h *Handler) CreateSuite(c *gin.Context) {
	var req createSuiteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	suite := eval.Suite{
		Name:         req.Name,
		Description:  req.Description,
		Model:        req.Model,
		SystemPrompt: req.SystemPrompt,
		Cases:        req.Cases,
	}
	if err := h.store.CreateSuite(c.Request.Context(), &suite); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, suite)
}

func (h *Handler) ListSuites(c *gin.Context) {
	suites, err := h.store.ListSuites(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"suites": suites})
}

func (h *Handler) GetSuite(c *gin.Context) {
	suite, err := h.store.GetSuite(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "suite not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, suite)
}

// --- Cases ---

func (h *Handler) AddCase(c *gin.Context) {
	var newCase eval.Case
	if err := c.ShouldBindJSON(&newCase); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	newCase.SuiteID = c.Param("id")
	if err := h.store.AddCase(c.Request.Context(), &newCase); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, newCase)
}

// --- Runs ---

// RunSuite loads a suite from storage, executes it, persists the result,
// and returns the run with per-case results.
func (h *Handler) RunSuite(c *gin.Context) {
	suite, err := h.store.GetSuite(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "suite not found"})
			return
		}
		runTotal.WithLabelValues("error").Inc()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if len(suite.Cases) == 0 {
		runTotal.WithLabelValues("empty").Inc()
		c.JSON(http.StatusBadRequest, gin.H{"error": "suite has no cases"})
		return
	}

	run := h.runner.Run(c.Request.Context(), *suite)

	// Observe per-case latency.
	for _, r := range run.Results {
		caseLatency.Observe(float64(r.LatencyMs))
	}

	if err := h.store.SaveRun(c.Request.Context(), run); err != nil {
		runTotal.WithLabelValues("save_error").Inc()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	runTotal.WithLabelValues("success").Inc()
	passRateGauge.WithLabelValues(suite.Name).Set(run.PassRate)
	c.JSON(http.StatusOK, run)
}

func (h *Handler) GetRun(c *gin.Context) {
	run, err := h.store.GetRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, run)
}

// ListRuns shows the run history for a suite — used for drift detection.
func (h *Handler) ListRuns(c *gin.Context) {
	runs, err := h.store.ListRunsBySuite(c.Request.Context(), c.Param("id"), 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"runs": runs})
}

func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
