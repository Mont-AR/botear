# mcp

Servidor MCP en modo código: un harness usa Botear escribiendo JavaScript contra la API `botear`. No tiene base de datos; cada llamada va a `flows`, `bots`, `integrations`, `ai` o `conversations` con la identidad del token de quien llama.

- Contrato, autenticación y límites: `contracts/mcp/v1.md`.
- La API que ve el modelo: `app/docs.md` (herramienta `docs`) y `app/prelude.js` (su implementación).
- La lista de rutas que puede usar el código: `routes` en `app/sandbox.go`. Agregar una ruta es darle esa acción a cualquier token.

Variables: `BOTEAR_INTERNAL_TOKEN`, `FLOWS_URL`, `BOTS_URL`, `INTEGRATIONS_URL`, `AI_URL`, `CONVERSATIONS_URL` y `PORT` (8089).

Cada corrida es un proceso aparte: el mismo programa con el argumento `sandbox` (`app/child.go`). Recibe el código por su entrada, pide cada llamada a Botear por su salida y no tiene el token interno ni otras variables de entorno. Si se pasa del tiempo o de la memoria, se mata solo ese proceso.
