# flows

Flujos de cada organización y flujos de ejemplo. Es dueño del schema `flows`.

- Valida y simula con el servicio `engine`: un flujo con problemas no se guarda.
- Los flujos de ejemplo (`app/examples.json`) se cargan al arrancar y son de solo lectura. Se pueden duplicar.
- Antes de borrar un flujo pregunta al servicio `bots` si algún bot lo usa (`BOTS_URL`).
- Por ahora solo el dueño crea, edita, duplica y borra. Cualquier miembro ve los flujos y usa el chat de prueba.
- Un paso de API tiene que usar una conexión de la organización (lo pregunta a `integrations`, `INTEGRATIONS_URL`). El chat de prueba nunca llama a la API: usa la respuesta de ejemplo del paso.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/flows` | `{flows, examples}` de la organización. |
| `POST /v1/flows` | Crea un flujo con `{name}` y un flujo inicial de dos pasos. |
| `GET /v1/flows/{id}` | Un flujo propio o de ejemplo. |
| `PUT /v1/flows/{id}` | Guarda `{name, definition}`. |
| `POST /v1/flows/{id}/duplicate` | Copia un flujo propio o de ejemplo. |
| `DELETE /v1/flows/{id}` | Borra si ningún bot lo usa (409 si alguno lo usa). |
| `POST /v1/flows/validate` | `{definition}` → `{issues}`. |
| `POST /v1/flows/simulate` | Chat de prueba: `{definition, state, input, apiMode}`. No guarda nada. |
| `GET /internal/orgs/{org}/flows/{id}` | Para `bots` y `conversations`. Solo flujos propios de esa organización. |
| `GET /internal/orgs/{org}/api-connections/{id}/usage` | Para `integrations`: `{flow}` con el nombre de un flujo que usa la conexión, o vacío. |
| `GET /internal/orgs/{org}/ai-connections/{id}/usage` | Lo mismo para `ai`, con los pasos de IA. |

La definición se guarda tal como la manda el frontend (formato en `contracts/flow/v1.md`).

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `ENGINE_URL` (por defecto `http://engine:8081`), `BOTS_URL`, `INTEGRATIONS_URL` y `PORT` (por defecto 8084).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
