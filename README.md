# Botear

Plataforma pública y autoalojada para crear flujos deterministas (grafos de conversación) y conectarlos a bots en servicios de mensajería. Opcionalmente, un bot puede sumar un LLM o un clasificador.

- Requisitos y fases: [`docs/PRD.md`](docs/PRD.md)
- Guía para agentes y reglas de trabajo: [`AGENTS.md`](AGENTS.md)

## Estructura

| Carpeta | Contenido |
|---|---|
| `frontend/` | Interfaz en Svelte 5. Con `VITE_API_MODE=real` usa la API de los servicios; sin esa variable es una demo con backend simulado. |
| `services/` | Servicios en Go. Un módulo (`go.mod`) por servicio, en `services/<nombre>/`. Hoy: `gateway` (puerta de entrada: frontend, API y webhooks), `engine` (motor de flujos), `users` (cuentas y sesiones), `flows` (flujos guardados), `bots` (bots y su conexión a un canal), `conversations` (recibe y responde mensajes) y `connector-telegram` (primer canal). |
| `contracts/` | Contratos entre servicios: formato de flujo (`flow/v1.md`), API del motor y contrato de canales para plugins (`channel/v1.md`). |
| `deploy/` | Archivos de despliegue local, como `docker-compose.yml`. |
| `docs/` | Documentación del producto (`PRD.md`). |

## Cómo levantarlo

Necesitás Docker con Compose.

```sh
make up                # crea .env con claves aleatorias si no existe y levanta todo
make down              # baja los servicios (los datos quedan)
make reset             # borra los datos locales (pide confirmación)
```

Después abrí http://localhost:8080 (o el puerto de `BOTEAR_PORT` en `.env`). La primera vez te pide crear la cuenta del dueño y la organización.

Para trabajar en el frontend con recarga en caliente, con los servicios levantados:

```sh
cd frontend
VITE_API_MODE=real npm run dev   # pasa /api a http://localhost:8080
```

Sin `VITE_API_MODE=real`, `npm run dev` abre la demo con backend simulado.

## Tareas

- `make test`: corre `go test ./...` en cada módulo de `pkg/` y `services/`. Las pruebas con base usan `BOTEAR_TEST_DATABASE_URL`; sin ella, se saltan.
- `make lint`: corre `go vet ./...` y `gofmt` en cada módulo.

## Convenciones

- Ramas desde `dev`, PR contra `dev`, un PR por issue.
- Mensajes de commit y documentación en español; textos de la interfaz en inglés.
- Nunca subas secretos ni `.env`; usa `.env.example`.
