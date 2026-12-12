# users

Organización, usuarios y sesiones. Es dueño del schema `users`.

## Modo local

En `BOTEAR_MODE=local`, la primera persona que abre Botear crea la organización y su cuenta de dueño desde la pantalla de inicio (`POST /v1/setup`). No hace falta correo ni registro abierto. Después, `POST /v1/setup` responde 409.

En `cloud`, el registro todavía no está implementado y `POST /v1/setup` responde 403.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/setup` | Si falta crear la primera cuenta. |
| `POST /v1/setup` | Crea la organización y el dueño, y devuelve una sesión. |
| `POST /v1/login` | Inicia sesión con correo y contraseña. |
| `GET /v1/me` | Usuario y organización de la sesión. |
| `GET /v1/members` | Miembros de la organización. |
| `PUT /v1/organization` | Nombre y zona horaria. Solo el dueño. |
| `POST /internal/sessions/resolve` | Lo usa el gateway: convierte un token en identidad. |
| `POST /internal/sessions/revoke` | Cierra una sesión. |

- Contraseñas con PBKDF2-SHA256 (600.000 iteraciones), de la biblioteca estándar.
- Los tokens de sesión se guardan como hash SHA-256 y duran 30 días.
- Todo salvo `/healthz` exige `X-Botear-Internal-Token`; la identidad (`X-Botear-User`, `X-Botear-Org`, `X-Botear-Role`) la agrega el gateway.

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
