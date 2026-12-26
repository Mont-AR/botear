# gateway

Única puerta de entrada de Botear. Sirve el frontend, la API (`/api`) y los webhooks de los canales (`/webhooks`). No tiene base propia.

- **Sesión:** cookie `botear_session` (HttpOnly, SameSite=Strict; Secure si `BOTEAR_PUBLIC_URL` es https). El token nunca vuelve en el cuerpo de una respuesta.
- **CSRF:** los métodos que cambian datos, también los públicos (login, setup, registro), exigen la cabecera `X-Botear-Client`. Un formulario de otro sitio no puede mandarla.
- **Límite por IP:** los `POST` públicos de cuentas (entrar, alta, registro, confirmar, invitaciones) aceptan una ráfaga de 20 pedidos y después 10 por minuto por IP; si no, 429 con `Retry-After`. La cuenta es en memoria y de cada copia del gateway. Las IPv6 se agrupan por su /64. Si hay demasiadas IP a la vez, las nuevas comparten un solo balde. Detrás de proxies, `BOTEAR_TRUST_PROXY` es cuántos hay (por ejemplo `1` con un nginx adelante): se toma de `X-Forwarded-For` la entrada que puso el primero de ellos. La IP también le llega a users, que limita los intentos de entrar por correo e IP.
- **Identidad:** resuelve la sesión con `users` y agrega `X-Botear-User`, `X-Botear-Org`, `X-Botear-Role`, los permisos del rol en `X-Botear-Access` (JSON) y el token interno. Borra cualquier `X-Botear-*` y la cookie que mande el navegador.
- **Cabeceras de seguridad:** CSP sin orígenes externos, `X-Frame-Options: DENY`, `nosniff` y `Referrer-Policy: same-origin`.

## Rutas

| Ruta | Va a |
|---|---|
| `GET/POST /api/setup`, `POST /api/login`, `POST /api/logout`, `POST /api/verify`, `POST /api/password/reset`, `POST /api/invitations/accept` | `users` (crean o borran la cookie) |
| `POST /api/session/organization` | `users`: pasa la sesión de la cookie a otra organización de la persona (`{"orgId"}`) |
| `POST /api/signup`, `POST /api/verify/resend`, `POST /api/password/forgot`, `POST /api/invitations/lookup` | `users` (públicos, sin sesión) |
| `/api/me`, `/api/members`, `/api/organization`, `/api/organizations`, `/api/roles`, `/api/invitations` | `users` |
| `/api/flows/...` | `flows` |
| `/api/bots/...`, `/api/services` | `bots` |
| `/api/conversations/...` | `conversations` |
| `/api/api-connections/...` | `integrations` |
| `/api/ai-connections/...` | `ai` |
| `POST` y `GET /webhooks/{botId}` | `conversations` (público; lo valida el conector) |
| `POST /mcp` | `mcp`, con un token personal o de una app conectada por OAuth como `Authorization: Bearer` |
| `GET /.well-known/oauth-protected-resource[/mcp]`, `GET /.well-known/oauth-authorization-server` | Metadatos de OAuth (RFC 9728 y RFC 8414), los arma el gateway |
| `GET /oauth/authorize` | Lleva a la pantalla de aprobar del frontend (`/#/authorize?…`) con los mismos parámetros |
| `POST /oauth/register`, `POST /oauth/token` | `users` (registro dinámico y tokens; públicos, sin cookie, con CORS abierto) |
| `POST /api/oauth/check`, `/api/oauth/approve`, `/api/oauth/deny` | `users`, con la sesión: la pantalla de aprobar |
| Todo lo demás | archivos de `STATIC_DIR`, con `index.html` como respaldo |

## OAuth del MCP

OpenCode, Claude Code, ChatGPT, Claude web y otras apps se conectan al MCP sin copiar un token: el 401 de `/mcp` trae `resource_metadata` en `WWW-Authenticate`, la app lee los metadatos, se registra sola, manda a la persona a aprobar y usa un token de acceso de una hora que se renueva. El registro tiene su propio límite por IP (ráfaga de 20 y 10 por minuto) y el endpoint de tokens otro más amplio (300 por minuto), porque lo llaman los servidores de cada app por muchas personas.

La dirección de los metadatos tiene que ser la que usa la app. En local, un pedido que entra por `localhost` o una dirección de loopback recibe esa misma, con su puerto, aunque haya una pública. Por cualquier otro nombre, y siempre en la nube, vale solo `BOTEAR_PUBLIC_URL`, porque el `Host` lo elige quien pide; sin ella, estas rutas responden 404. El gateway le pasa la dirección a `users` en `X-Botear-Base-URL`.

## Variables

`BOTEAR_MODE`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_PUBLIC_URL`, `BOTEAR_TRUST_PROXY`, `USERS_URL`, `FLOWS_URL`, `BOTS_URL`, `CONVERSATIONS_URL`, `INTEGRATIONS_URL`, `AI_URL`, `STATIC_DIR` (por defecto `/srv/web`) y `PORT` (por defecto 8080).

La imagen (`deploy/gateway.Dockerfile`) compila el frontend con `VITE_API_MODE=real` y lo copia a `/srv/web`.
