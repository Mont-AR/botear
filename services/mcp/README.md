# mcp

Servidor MCP en modo código: un harness usa Botear escribiendo JavaScript contra la API `botear`. No tiene base de datos; cada llamada va a `flows`, `bots`, `integrations`, `ai` o `conversations` con la identidad del token de quien llama.

- Contrato, autenticación y límites: `contracts/mcp/v1.md`.
- La API que ve el modelo: `app/docs.md` (herramienta `docs`) y `app/prelude.js` (su implementación).
- La lista de rutas que puede usar el código: `routes` en `app/sandbox.go`. Agregar una ruta es darle esa acción a cualquier token.

Variables: `BOTEAR_INTERNAL_TOKEN`, `FLOWS_URL`, `BOTS_URL`, `INTEGRATIONS_URL`, `AI_URL`, `CONVERSATIONS_URL` y `PORT` (8089).
