# flows

Flujos de cada organización y flujos de ejemplo. Es dueño del schema `flows`.

- Valida y simula con el servicio `engine`: un flujo con problemas no se guarda.
- Los flujos de ejemplo (`app/examples.json`) se cargan al arrancar y son de solo lectura. Se pueden duplicar.
- Antes de borrar un flujo pregunta al servicio `bots` si algún bot lo usa (`BOTS_URL`).
- Por ahora solo el dueño crea, edita, duplica y borra. Cualquier miembro ve los flujos y usa el chat de prueba.
- Un paso de API tiene que usar una conexión de la organización (lo pregunta a `integrations`, `INTEGRATIONS_URL`). El chat de prueba nunca llama a la API: usa la respuesta de ejemplo del paso.
- Un paso de IA tiene que usar una conexión a la IA de la organización (lo pregunta a `ai`, `AI_URL`). En el chat de prueba responde el modelo de verdad.
- Crear un flujo conversando: flows le pide el flujo al modelo a través de `ai`, lo valida con `engine` y, si tiene problemas, le pide una corrección una sola vez. Devuelve un borrador que el frontend muestra; no guarda nada.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/flows` | `{flows, options, examples}`. `flows` solo con `flows.view`; `options` (id y nombre) con `bots.view`, para elegir el flujo de un bot. |
| `POST /v1/flows` | Crea un flujo con `{name}` y un flujo inicial de dos pasos. |
| `GET /v1/flows/{id}` | Un flujo propio o de ejemplo. |
| `PUT /v1/flows/{id}` | Guarda `{name, definition, version?}`. Con `version` (el `updatedAt` que se leyó), si el flujo cambió desde entonces responde 409 y no guarda. Cada guardado sube `updatedAt`. |
| `POST /v1/flows/{id}/duplicate` | Copia un flujo propio o de ejemplo. |
| `POST /v1/flows/import` | Crea un flujo nuevo con `{name, description, definition}` de un archivo exportado → `{flow, clearedConnections}`. Rechaza lo que no tiene el formato de un flujo (400). Los pasos que apuntan a una conexión que no es de la organización quedan sin conexión. |
| `DELETE /v1/flows/{id}` | Borra si ningún bot lo usa (409 si alguno lo usa). |
| `POST /v1/flows/validate` | `{definition}` → `{issues}`. |
| `POST /v1/flows/simulate` | Chat de prueba: `{definition, state, input, apiMode}`. No guarda nada. |
| `POST /v1/flows/assistant` | Solo el dueño. `{connectionId, messages, definition}` → `{reply, name, definition, issues}`. `messages` alterna `user` y `assistant`, empieza y termina con `user`, hasta 20. `definition` es el borrador actual o `null`. Espera al modelo hasta 100 s por llamada y 150 s en total. |
| `GET /internal/orgs/{org}/flows/{id}` | Para `bots` y `conversations`. Solo flujos propios de esa organización. |
| `GET /internal/orgs/{org}/flows/{id}/issues` | Para `bots`: `{issues}` con cuántos problemas tiene. |
| `GET /internal/orgs/{org}/api-connections/{id}/usage` | Para `integrations`: `{flow}` con el nombre de un flujo que usa la conexión, o vacío. |
| `GET /internal/orgs/{org}/ai-connections/{id}/usage` | Lo mismo para `ai`, con los pasos de IA. |

Permisos: ver, validar y probar piden `flows.view`; crear, duplicar e importar, `flows.create`; guardar, `flows.edit`; borrar, `flows.delete`. El asistente con IA es solo del dueño.

La definición se guarda tal como la manda el frontend (formato en `contracts/flow/v1.md`).

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `ENGINE_URL` (por defecto `http://engine:8081`), `BOTS_URL`, `INTEGRATIONS_URL`, `AI_URL` y `PORT` (por defecto 8084).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
