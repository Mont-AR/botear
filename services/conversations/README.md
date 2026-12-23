# conversations

Conversaciones de los bots con sus contactos. Es dueño del schema `conversations`.

## Cómo atiende un mensaje

1. Llega por webhook (`POST /webhooks/{botId}`, el conector valida la firma) o por consulta: cada `BOTEAR_POLL_INTERVAL` (2 s) le pide a cada bot en modo consulta los mensajes nuevos desde su cursor.
2. Guarda el mensaje. Si el `externalId` ya estaba, lo descarta: un webhook reenviado no se responde dos veces.
3. Si la conversación la atiende el bot, pide el flujo a `flows` y la respuesta a `engine`, y la envía con el conector (`/v1/send`), con las opciones como botones.
4. Guarda el paso actual y las variables. Si el flujo pide un asesor, la conversación queda esperando (`waiting`) y el bot deja de responder.

Si `engine` o `flows` no responden, no guarda nada y el cursor no avanza: la próxima consulta lo reintenta. Si el flujo ya no existe, guarda el mensaje sin responder y sigue. Si el envío falla, el mensaje queda como `failed` con el error del servicio.

Los pasos de API todavía no llaman a la API real: salen por su salida de error.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `POST /webhooks/{botId}` | Público (a través del gateway). Lo valida el conector. |
| `GET /webhooks/{botId}` | Público. Verificación de la URL, que valida y contesta el conector. |
| `GET /v1/conversations` | `{conversations, messages}` de la organización. |
| `POST /v1/conversations/{id}/take-over` | Una persona atiende. |
| `POST /v1/conversations/{id}/hand-back` | El bot sigue desde el próximo mensaje. |
| `POST /v1/conversations/{id}/messages` | Responde una persona `{body}`. |
| `DELETE /v1/conversations/{id}` | Solo el dueño. |
| `DELETE /internal/bots/{botId}` | Lo llama `bots` al borrar un bot. |

Por ahora cualquier miembro atiende conversaciones; solo el dueño las borra.

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_CONNECTOR_TOKEN` (por defecto, el token interno), `ENGINE_URL`, `BOTS_URL`, `FLOWS_URL`, `BOTEAR_POLL_INTERVAL` (`0` lo apaga) y `PORT` (por defecto 8086).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
