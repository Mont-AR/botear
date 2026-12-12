# users

Cuenta local, ajustes del negocio y sesiones. Es dueño del schema `users`.

Botear local es para una sola persona. Los datos del negocio se guardan en la tabla `organizations`, que acá es un único espacio de trabajo interno (`org_id`). Organizaciones con miembros y roles están en la versión en la nube (`Mont-AR/botear-cloud`).

## Modo local

En `BOTEAR_MODE=local`, la primera persona que abre Botear crea su cuenta y el nombre del negocio desde la pantalla de inicio (`POST /v1/setup`). No hace falta correo ni registro abierto. Después, `POST /v1/setup` responde 409.

En `cloud`, el registro todavía no está implementado y `POST /v1/setup` responde 403.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/setup` | Si falta crear la primera cuenta. |
| `POST /v1/setup` | Crea la cuenta (`name`, `email`, `password`, `businessName`, `timeZone`) y devuelve una sesión. |
| `POST /v1/login` | Inicia sesión con correo y contraseña. |
| `GET /v1/me` | Usuario y ajustes (`settings`) de la sesión. |
| `PUT /v1/settings` | Nombre del negocio y zona horaria. |
| `POST /internal/sessions/resolve` | Lo usa el gateway: convierte un token en identidad. |
| `POST /internal/sessions/revoke` | Cierra una sesión. |

- Contraseñas con PBKDF2-SHA256 (600.000 iteraciones), de la biblioteca estándar.
- Los tokens de sesión se guardan como hash SHA-256 y duran 30 días.
- Todo salvo `/healthz` exige `X-Botear-Internal-Token`; la identidad (`X-Botear-User`, `X-Botear-Org`, `X-Botear-Role`) la agrega el gateway.

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
