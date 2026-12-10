DEPLOY := deploy
COMPOSE := docker compose -f $(DEPLOY)/docker-compose.yml --env-file $(DEPLOY)/.env

.PHONY: up down reset test-db

up:
	@test -f $(DEPLOY)/.env || cp $(DEPLOY)/.env.example $(DEPLOY)/.env
	$(COMPOSE) up -d --wait

down:
	$(COMPOSE) down

reset:
	$(COMPOSE) down -v
	$(MAKE) up

test-db:
	$(DEPLOY)/tests/isolation.sh
