# AGENTS.md

Guía para agentes que trabajan en Botear. Léela completa antes de cambiar código.

## Qué es

Plataforma pública y autoalojada para crear flujos deterministas (grafos de conversación) y conectarlos a bots en servicios de mensajería. La definición está en `docs/PRD.md`. `PROYECTO.md` es anterior: donde se contradicen, manda el PRD (sección 2 lista las diferencias).

## Estado actual

- `frontend/` (Svelte 5, Svelte Flow) tiene dos modos: demo con backend simulado (`frontend/src/lib/mock/`) y API real con `VITE_API_MODE=real` (`frontend/src/lib/realApi.ts`).
- Servicios Go: `services/gateway` (puerta de entrada: frontend, `/api` con cookie de sesión y `/webhooks`), `services/engine` (valida y ejecuta flujos, sin estado), `services/users` (cuentas y sesiones), `services/flows` (flujos guardados), `services/bots` (bots y su conexión a un canal), `services/conversations` (recibe y responde mensajes), `services/integrations` (conexiones a APIs externas, con el secreto cifrado), `services/ai` (conexiones a Claude, ChatGPT, DeepSeek, Gemini, Groq, OpenRouter, OpenCode o LM Studio, con la clave cifrada), `services/mcp` (servidor MCP en modo código: corre el JavaScript del harness en un sandbox, sin base propia), `services/connector-telegram` (primer canal) y `services/connector-whatsapp` (Cloud API de Meta). Cada servicio con base tiene su propio schema en PostgreSQL. Se construyen por fases (PRD, sección 8).
- Prueba de punta a punta: `make e2e` (Docker, con `tools/fake-telegram` y `tools/fake-whatsapp` en lugar de los canales y `tools/e2e` como recorrido). Córrela si tocas un servicio o el contrato de canales.
- Formato de flujo: `contracts/flow/v1.md`. Contrato de canales (plugins): `contracts/channel/v1.md`.

## Arquitectura objetivo

- Servicios independientes en **Go**, cada uno con su módulo y su propio schema de PostgreSQL (Supabase local en Docker).
- Un servicio nunca lee ni escribe el schema de otro, y no hay claves foráneas entre schemas. Se referencian por id.
- Los servicios hablan por HTTP con contratos OpenAPI en `contracts/`.
- Los conectores de mensajería (`connector-telegram`, `connector-whatsapp`) no conocen flujos, bots ni usuarios.
- Autenticación con Supabase Auth según el PRD. Hoy la instalación local usa PostgreSQL 16 sin Supabase y `users` maneja credenciales (PBKDF2) y sesiones propias; queda por decidir si se pasa a Supabase. Toda tabla de negocio lleva `org_id` y toda consulta filtra por él.
- **Este repositorio es el core de las dos versiones.** `Mont-AR/botear-cloud` lo incluye como submódulo y solo agrega cuentas: su servicio `users`, sus pantallas y su despliegue. Lo común se cambia acá y nunca se copia allá. En el backend, los servicios preguntan por permisos (`svc.Identity.Can`, `CanOnBot`, `OwnerOnly`) y no por la versión; el servicio de cuentas cumple `contracts/accounts/v1.md`. En la interfaz, lo que cambia entra por `$edition` (`frontend/src/edition/types.ts`).
- Los modos `local` y `cloud` se eligen por configuración (`BOTEAR_MODE`), no por código distinto.

## Comandos del frontend

Desde `frontend/`:

```sh
npm install
npm run dev      # demo en modo desarrollo
VITE_API_MODE=real npm run dev   # contra los servicios en http://localhost:8080
npm run build    # estáticos en dist/
npm test         # vitest
npm run check    # svelte-check
```

Antes de abrir un PR, corre `npm test` y `npm run check` si tocaste el frontend. Para Go, `go vet ./...` y `go test ./...` en cada módulo cambiado.

## Reglas de trabajo

- **Ramas:** no trabajes directo sobre `main` ni `dev`. Crea una rama desde `dev` (`feat/...`, `fix/...`, `docs/...`) y abre el PR contra `dev`. `dev` solo consolida; `main` queda protegida.
- **Un PR por issue.** Pequeño y con una sola intención. Referencia el issue con `Closes #N`.
- **No inventes alcance.** Lo que no está en el issue ni en el PRD queda fuera. Si falta información, déjalo anotado en el PR.
- **Pruebas:** todo comportamiento nuevo trae su prueba. El motor de flujos en Go usa como especificación `frontend/src/lib/mock/engine.test.ts`.
- **Commits y código:** en español los mensajes y la documentación. Textos de la interfaz en inglés. Sin comentarios que repitan lo que hace el código.

## Seguridad

- Nunca subas secretos, tokens ni archivos `.env`. Usa `.env.example` con valores de ejemplo.
- Los secretos de bots y de APIs se guardan cifrados y nunca se devuelven en una respuesta ni en un registro.
- `integrations` y `ai` controlan la dirección después de resolver el DNS (SSRF), con límites de tiempo y de tamaño y sin seguir redirecciones. Nunca llama a loopback ni a link-local (metadatos de la nube). La red privada y http solo se permiten en modo local (`svc.Outbound`).
- Valida los permisos en el backend, nunca solo en la interfaz.
- `/mcp` solo acepta como Bearer un token de acceso de OAuth (`boa_…`, de una app que la persona aprobó en el navegador) o un token personal (`btr_…`), nunca la cookie. `users` guarda solo el hash. OAuth (`pkg/svc/oauth`, común a las dos versiones) exige PKCE S256 y direcciones de vuelta registradas. La dirección que publica sale del `Host` solo si es loopback y en local; si no, de `BOTEAR_PUBLIC_URL`. El servicio `mcp` llama a los otros servicios con la identidad del token y solo por las rutas de su lista: nada de conexiones nuevas, claves ni el token de un canal.

## Dónde mirar

| Qué | Dónde |
|---|---|
| Requisitos e historias | `docs/PRD.md` |
| Formato de flujo | `PROYECTO.md`, sección 7 |
| Permisos por rol | `pkg/svc/access.go` y `frontend/src/lib/permissions.ts` |
| Qué cambia entre local y nube | `contracts/accounts/v1.md` y `frontend/src/edition/types.ts` |
| Llamadas del frontend al backend | `frontend/src/lib/api.ts` |
| Motor de flujos actual (referencia) | `frontend/src/lib/mock/engine.ts` |
| Tipos del dominio | `frontend/src/lib/types.ts` |
