# Botear

Plataforma pública y autoalojada para crear flujos deterministas (grafos de conversación) y conectarlos a bots en servicios de mensajería. Opcionalmente, un bot puede sumar un LLM o un clasificador.

- Requisitos y fases: [`docs/PRD.md`](docs/PRD.md)
- Guía para agentes y reglas de trabajo: [`AGENTS.md`](AGENTS.md)

## Estructura

| Carpeta | Contenido |
|---|---|
| `frontend/` | Interfaz en Svelte 5. Hoy es una demo con backend simulado. |
| `services/` | Servicios en Go. Un módulo (`go.mod`) por servicio, en `services/<nombre>/`. Hoy: `engine` (motor de flujos), `users` (cuentas y sesiones), `flows` (flujos guardados), `bots` (bots y su conexión a un canal), `conversations` (recibe y responde mensajes) y `connector-telegram` (primer canal). |
| `contracts/` | Contratos entre servicios: formato de flujo (`flow/v1.md`), API del motor y contrato de canales para plugins (`channel/v1.md`). |
| `deploy/` | Archivos de despliegue local, como `docker-compose.yml`. |
| `docs/` | Documentación del producto (`PRD.md`). |

## Cómo levantarlo

```sh
cp .env.example .env   # BOTEAR_MODE=local
make up                # levanta los servicios con Docker
make down              # los baja
```

Todavía no hay servicios ni `deploy/docker-compose.yml`: `make up` y `make down` avisan y terminan sin error. El frontend se ejecuta aparte; ver [`frontend/README.md`](frontend/README.md).

## Tareas

- `make test`: corre `go test ./...` en cada módulo de `services/`.
- `make lint`: corre `go vet ./...` en cada módulo de `services/`.

## Convenciones

- Ramas desde `dev`, PR contra `dev`, un PR por issue.
- Mensajes de commit y documentación en español; textos de la interfaz en inglés.
- Nunca subas secretos ni `.env`; usa `.env.example`.
