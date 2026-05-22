.PHONY: help build test run docker-up docker-down k8s-deploy clean

help:
	@echo "LLM Eval - Available targets:"
	@echo "  build        - Build the binary"
	@echo "  test         - Run unit tests"
	@echo "  run          - Run locally (requires Postgres)"
	@echo "  docker-up    - Run via docker-compose"
	@echo "  docker-down  - Stop docker-compose"
	@echo "  k8s-deploy   - Deploy to Kubernetes"

build:
	go build -o bin/eval-server ./cmd/server

test:
	go test ./... -race -cover

run: build
	./bin/eval-server

docker-up:
	cd deploy/docker && docker-compose up --build

docker-down:
	cd deploy/docker && docker-compose down

k8s-deploy:
	kubectl apply -f deploy/k8s/

clean:
	rm -rf bin/
