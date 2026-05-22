package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dheerajb/llm-eval-go/internal/api"
	"github.com/dheerajb/llm-eval-go/internal/eval"
	"github.com/dheerajb/llm-eval-go/internal/llm"
	"github.com/dheerajb/llm-eval-go/internal/middleware"
	"github.com/dheerajb/llm-eval-go/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	port := getEnv("PORT", "8080")
	dbURL := getEnv("DATABASE_URL", "postgres://eval:eval@localhost:5432/eval?sslmode=disable")
	apiKey := os.Getenv("OPENAI_API_KEY")
	workers := getEnvInt("WORKERS", 4)

	st, err := store.New(dbURL)
	if err != nil {
		log.Fatalf("store init: %v", err)
	}
	defer st.Close()

	// Pick provider. Mock works fully offline — useful for local + CI.
	var provider llm.LLM
	if apiKey == "" {
		log.Println("OPENAI_API_KEY not set — using mock LLM provider")
		provider = llm.NewMock()
	} else {
		provider = llm.NewOpenAI(apiKey)
	}

	runner := eval.NewRunner(provider, workers)
	h := api.NewHandler(st, runner)

	gin.SetMode(getEnv("GIN_MODE", "release"))
	r := gin.New()
	r.Use(gin.Recovery(), middleware.StructuredLogger())

	r.GET("/health", h.Health)
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	r.POST("/suites", h.CreateSuite)
	r.GET("/suites", h.ListSuites)
	r.GET("/suites/:id", h.GetSuite)
	r.POST("/suites/:id/cases", h.AddCase)
	r.POST("/suites/:id/run", h.RunSuite)
	r.GET("/suites/:id/runs", h.ListRuns)
	r.GET("/runs/:id", h.GetRun)

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 5 * time.Minute, // runs can be slow
	}

	go func() {
		log.Printf("llm-eval-go listening on :%s (provider=%s, workers=%d)",
			port, provider.Name(), workers)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func getEnv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func getEnvInt(k string, d int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return d
}
