COMPOSE_FILE := deploy/docker-compose.yml
GO_MODULES := $(patsubst %/go.mod,%,$(wildcard services/*/go.mod))

.PHONY: up down test lint

up:
	@if [ -f $(COMPOSE_FILE) ]; then docker compose -f $(COMPOSE_FILE) up -d; \
	else echo "No hay $(COMPOSE_FILE) todavía; no hay nada que levantar."; fi

down:
	@if [ -f $(COMPOSE_FILE) ]; then docker compose -f $(COMPOSE_FILE) down; \
	else echo "No hay $(COMPOSE_FILE) todavía; no hay nada que bajar."; fi

test:
	@if [ -z "$(GO_MODULES)" ]; then echo "No hay servicios Go todavía."; fi
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go test ./...) || exit 1; done

lint:
	@if [ -z "$(GO_MODULES)" ]; then echo "No hay servicios Go todavía."; fi
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go vet ./...) || exit 1; done
