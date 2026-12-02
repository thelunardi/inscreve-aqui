-include .env
export

# sqlc fica em um módulo separado (tools/go.mod) para não trazer as
# dependências dele para o go.mod do projeto.
SQLC = go tool -modfile=tools/go.mod sqlc

.PHONY: help db-up db-down db-reset worker migrate-up migrate-status migrate-down migration sqlc-generate sqlc-check fmt-check tidy-check build vet test test-race check

help: ## Lista os comandos disponíveis
	@grep -hE '^[a-z-]+:.*## ' Makefile | awk -F':.*## ' '{printf "  %-16s %s\n", $$1, $$2}'

db-up: ## Sobe o PostgreSQL local e espera ficar pronto
	docker compose up -d --wait postgres

db-down: ## Para o PostgreSQL local (mantém os dados)
	docker compose down

db-reset: ## Apaga os dados do PostgreSQL local e sobe de novo
	docker compose down -v
	docker compose up -d --wait postgres

worker: ## Roda o worker (expiração de pedidos); Ctrl+C para parar
	go run ./cmd/worker

migrate-up: ## Aplica as migrations pendentes
	go run ./cmd/migrate up

migrate-status: ## Mostra as migrations aplicadas e pendentes
	go run ./cmd/migrate status

migrate-down: ## Desfaz a última migration (somente APP_ENV=development)
	go run ./cmd/migrate down

migration: ## Cria uma migration vazia: make migration name=create_x
	@test -n "$(name)" || (echo "uso: make migration name=create_x" && exit 1)
	@n=$$(ls migrations/*.sql 2>/dev/null | sed -E 's|.*/0*([0-9]+)_.*|\1|' | sort -n | tail -1); \
	f=$$(printf "migrations/%05d_%s.sql" $$(( $${n:-0} + 1 )) "$(name)"); \
	printf -- "-- +goose Up\n\n-- +goose Down\n" > $$f; \
	echo "criado $$f"

sqlc-generate: ## Gera o código Go das consultas SQL (rode ao alterar queries ou migrations)
	$(SQLC) generate

sqlc-check: ## Falha se o código gerado pelo sqlc estiver desatualizado
	$(SQLC) diff

fmt-check: ## Falha se algum arquivo não estiver formatado com gofmt
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "arquivos sem gofmt:"; echo "$$out"; exit 1; fi

tidy-check: ## Falha se go.mod ou go.sum precisarem de go mod tidy
	go mod tidy -diff

build: ## Compila todos os pacotes
	go build ./...

vet: ## Roda o go vet
	go vet ./...

# Limite por pacote: um teste travado (ex.: deadlock) falha em 5 minutos, com
# o estado das goroutines, em vez de esperar os 10 minutos padrão do go test.
TEST_TIMEOUT = 5m

test: ## Roda os testes (precisa do banco: make db-up)
	go test -timeout $(TEST_TIMEOUT) ./...

test-race: ## Roda os testes com o detector de condições de corrida
	go test -race -timeout $(TEST_TIMEOUT) ./...

check: fmt-check tidy-check build vet test ## Formatação, go.mod, build, vet e testes
