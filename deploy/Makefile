COMPOSE = docker compose -f docker-compose.yml

.PHONY: up down smoke logs

up:
	$(COMPOSE) up -d --build --wait --wait-timeout 120

down:
	$(COMPOSE) down

smoke:
	sh ./smoke.sh

logs:
	$(COMPOSE) logs -f
