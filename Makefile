COMPOSE := docker compose --env-file .env -f deploy/docker-compose.yml
GO_MODULES := $(patsubst %/go.mod,%,$(wildcard pkg/*/go.mod services/*/go.mod tools/*/go.mod))

.PHONY: up down logs reset test lint e2e

# init-env.sh crea .env la primera vez y después solo agrega las claves de servicios nuevos.
up:
	./scripts/init-env.sh
	$(COMPOSE) up -d --build
	@echo "Botear: http://localhost:$$(grep '^BOTEAR_PORT=' .env | cut -d= -f2)"

down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f

# Borra la base local. Pide confirmación porque no se puede deshacer.
reset:
	@printf "Esto borra todos los datos locales de Botear. Escribí 'borrar' para seguir: "; \
	read answer; [ "$$answer" = "borrar" ] && $(COMPOSE) down -v || echo "Cancelado."

# Las pruebas de servicios con base usan BOTEAR_TEST_DATABASE_URL; sin ella, se saltan.
test:
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go test ./...) || exit 1; done

lint:
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go vet ./... && test -z "$$(gofmt -l .)") || exit 1; done

# Prueba de punta a punta con Docker y un Telegram simulado. No toca los datos de `make up`.
e2e:
	./scripts/e2e.sh
