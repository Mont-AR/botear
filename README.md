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
| `tools/` | Herramientas de prueba: `fake-telegram` (Telegram simulado) y `e2e` (prueba de punta a punta). |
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

## Probar con tu propio bot de Telegram

No hace falta una dirección pública: sin `BOTEAR_PUBLIC_URL`, Botear le pregunta a Telegram por mensajes nuevos cada pocos segundos.

1. En Telegram, abrí @BotFather, mandá `/newbot` y seguí los pasos. Te da el token del bot.
2. `make up` y abrí http://localhost:8080. La primera vez creá tu cuenta y la organización.
3. En **Flows**, tocá **Create flow**, armá el flujo y tocá **Save**.
4. En **Bots**, tocá **Create bot**, elegí **Telegram** y el flujo.
5. En la configuración del bot, pegá el token en **Bot token**, tocá **Save connection** y después **Test connection**. Tiene que decir que se conectó y mostrar el usuario del bot.
6. Escribile al bot desde Telegram. Responde con el flujo, y la charla aparece en **Conversations**.

El token queda cifrado en tu base local (`BOTEAR_SECRET_KEY` en `.env`) y la interfaz nunca lo vuelve a mostrar. Si querés usar webhook en vez de consultas, poné en `BOTEAR_PUBLIC_URL` una dirección https que llegue a tu puerto 8080 y volvé a probar la conexión.

## Prueba de punta a punta

```sh
make e2e
```

Levanta una instalación aparte (proyecto `botear-e2e`, con su propia base) y cambia Telegram por un servidor simulado (`tools/fake-telegram`). Recorre: instalar, crear el usuario, crear y guardar un flujo, crear un bot, conectarlo a Telegram y que responda a un contacto. Después reinicia los servicios y la base, y comprueba que el flujo y el bot siguen guardados y que el bot sigue respondiendo. Al final borra todo. No toca los datos de `make up`; con `KEEP=1 make e2e` deja los contenedores levantados para mirarlos. Necesita Docker Compose 2.24 o más nuevo.

## Tareas

- `make test`: corre `go test ./...` en cada módulo de `pkg/` y `services/`. Las pruebas con base usan `BOTEAR_TEST_DATABASE_URL`; sin ella, se saltan.
- `make lint`: corre `go vet ./...` y `gofmt` en cada módulo.
- `make e2e`: prueba de punta a punta con Docker y un Telegram simulado.

## Convenciones

- Ramas desde `dev`, PR contra `dev`, un PR por issue.
- Mensajes de commit y documentación en español; textos de la interfaz en inglés.
- Nunca subas secretos ni `.env`; usa `.env.example`.
