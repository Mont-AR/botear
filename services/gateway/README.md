# gateway

Única puerta de entrada de Botear. Sirve el frontend, la API (`/api`) y los webhooks de los canales (`/webhooks`). No tiene base propia.

- **Sesión:** cookie `botear_session` (HttpOnly, SameSite=Strict; Secure si `BOTEAR_PUBLIC_URL` es https). El token nunca vuelve en el cuerpo de una respuesta.
- **CSRF:** los métodos que cambian datos, y login, setup y logout, exigen la cabecera `X-Botear-Client`. Un formulario de otro sitio no puede mandarla.
- **Identidad:** resuelve la sesión con `users` y agrega `X-Botear-User`, `X-Botear-Org`, `X-Botear-Role` y el token interno. Borra cualquier `X-Botear-*` y la cookie que mande el navegador.
- **Cabeceras de seguridad:** CSP sin orígenes externos, `X-Frame-Options: DENY`, `nosniff` y `Referrer-Policy: same-origin`.

## Rutas

| Ruta | Va a |
|---|---|
| `GET/POST /api/setup`, `POST /api/login`, `POST /api/logout` | `users` (crean o borran la cookie) |
| `/api/me`, `/api/members`, `/api/organization` | `users` |
| `/api/flows/...` | `flows` |
| `/api/bots/...`, `/api/services` | `bots` |
| `/api/conversations/...` | `conversations` |
| `/api/api-connections/...` | `integrations` |
| `/api/ai-connections/...` | `ai` |
| `POST /webhooks/{botId}` | `conversations` (público; lo valida el conector) |
| Todo lo demás | archivos de `STATIC_DIR`, con `index.html` como respaldo |

## Variables

`BOTEAR_INTERNAL_TOKEN`, `BOTEAR_PUBLIC_URL`, `USERS_URL`, `FLOWS_URL`, `BOTS_URL`, `CONVERSATIONS_URL`, `INTEGRATIONS_URL`, `AI_URL`, `STATIC_DIR` (por defecto `/srv/web`) y `PORT` (por defecto 8080).

La imagen (`deploy/gateway.Dockerfile`) compila el frontend con `VITE_API_MODE=real` y lo copia a `/srv/web`.
