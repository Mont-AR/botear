# users

Cuenta local, ajustes del negocio y sesiones. Es dueño del schema `users`.

Botear local es para una sola persona. Los datos del negocio se guardan en la tabla `organizations`, que acá es un único espacio de trabajo interno (`org_id`). Organizaciones con miembros y roles están en la versión en la nube (`Mont-AR/botear-cloud`).

## Modo local

En `BOTEAR_MODE=local`, la primera persona que abre Botear crea su cuenta y el nombre del negocio desde la pantalla de inicio (`POST /v1/setup`). No hace falta correo ni registro abierto. Después, `POST /v1/setup` responde 409.

Este servicio cumple el [contrato de cuentas](../../contracts/accounts/v1.md). La nube usa otro, con registro, equipos y roles: es lo único del backend que cambia entre las dos versiones. Acá, `POST /v1/setup` responde 403 con `BOTEAR_MODE=cloud` y las rutas que solo tiene la nube responden 404.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/setup` | Si falta crear la primera cuenta. |
| `POST /v1/setup` | Crea la cuenta (`name`, `email`, `password`, `organization`, `timeZone`) y devuelve una sesión. |
| `POST /v1/login` | Inicia sesión con correo y contraseña. |
| `GET /v1/me` | Usuario y negocio (`organization`) de la sesión. |
| `PUT /v1/organization` | Nombre del negocio y zona horaria. |
| `GET /v1/members`, `GET /v1/roles` | La única persona y ningún rol: el de dueño es fijo. La interfaz es la misma que con equipo. |
| `POST /internal/sessions/resolve` | Lo usa el gateway: convierte un token en identidad. |
| `POST /internal/sessions/revoke` | Cierra una sesión. |
| `GET`, `POST /v1/me/tokens`, `DELETE /v1/me/tokens/{id}` | Tokens personales para el MCP. |
| `POST /internal/tokens/resolve` | Lo usa el gateway: convierte un token personal o de una app conectada en identidad. |
| `POST /v1/oauth/register`, `POST /v1/oauth/token` | OAuth del MCP (`pkg/svc/oauth`): registro de apps y tokens. |
| `POST /v1/oauth/check`, `/v1/oauth/approve`, `/v1/oauth/deny` | La pantalla de aprobar una app, con la sesión. |
| `GET /v1/me/apps`, `DELETE /v1/me/apps/{id}` | Apps conectadas y desconectar una. |
| `GET /internal/orgs/{org}/members/{id}` | Lo usa `conversations` al asignar: qué puede hacer esa persona. |

- Contraseñas con PBKDF2-SHA256 (600.000 iteraciones), de la biblioteca estándar.
- Los tokens de sesión se guardan como hash SHA-256 y duran 30 días.
- Todo salvo `/healthz` exige `X-Botear-Internal-Token`; la identidad (`X-Botear-User`, `X-Botear-Org`, `X-Botear-Role`) la agrega el gateway.

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
