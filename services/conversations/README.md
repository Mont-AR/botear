# conversations

Conversaciones de los bots con sus contactos. Es dueño del schema `conversations`.

## Cómo atiende un mensaje

1. Llega por webhook (`POST /webhooks/{botId}`, el conector valida la firma) o por consulta: cada `BOTEAR_POLL_INTERVAL` (2 s) le pide a cada bot en modo consulta los mensajes nuevos desde su cursor.
2. Guarda el mensaje. Si le toca al bot, queda pendiente (`pending_at`). Si el `externalId` ya estaba, lo descarta: un webhook reenviado no se responde dos veces.
3. Responde los pendientes de cada conversación en orden y de a uno: pide el flujo a `flows` y la respuesta a `engine`. Mientras espera no retiene la base, y una conversación o un bot lentos no demoran a los demás.
4. Guarda el paso actual, las variables y las respuestas, y recién después las envía con el conector (`/v1/send`), con las opciones como botones. Si el flujo pide un asesor, la conversación queda esperando (`waiting`) y el bot deja de responder. Si mientras tanto la tomó una persona o pausaron el bot, no responde.

Qué pasa cuando algo falla:

- `flows` no responde o no se llega a `engine`: el mensaje sigue pendiente y se reintenta, hasta una hora.
- `engine` recibió el pedido y no contestó, o Botear se detuvo en el medio: no se repite, porque el paso pudo llamar a una API. El mensaje queda sin responder.
- Lo guardado de la conversación no entra en un pedido a `engine`: la conversación empieza de nuevo.
- El flujo ya no existe: el mensaje queda sin responder.
- El envío falla por algo pasajero que avisa el conector (`retryable`): se reintenta dos veces. Si no sale, queda como `failed` con el error del servicio.
- Se corta entre guardar una respuesta y saber si salió: queda en `sending` y a los pocos minutos pasa a `failed`. No se manda otra vez.

Los pasos de API y de IA usan de verdad las conexiones de la organización del bot.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `POST /webhooks/{botId}` | Público (a través del gateway). Lo valida el conector. |
| `GET /webhooks/{botId}` | Público. Verificación de la URL, que valida y contesta el conector. |
| `GET /v1/conversations` | `{conversations, messages, hidden}` de los bots donde puede ver conversaciones: las 200 más recientes y hasta 200 que esperan o atiende una persona. `hidden` es cuántas más hay. |
| `POST /v1/conversations/{id}/take-over` | Una persona atiende (`conversations.edit` en ese bot). Si además puede responder y nadie la tiene, queda asignada a ella; si no puede responder y nadie la tiene, queda esperando a alguien que pueda. |
| `POST /v1/conversations/{id}/hand-back` | El bot sigue desde el próximo mensaje (`conversations.edit`). |
| `PUT /v1/conversations/{id}/assignee` | Asigna la conversación con `{assignee}` (`null` la deja sin asignar), con `conversations.edit` en ese bot. Solo a un miembro que pueda responder ahí (lo confirma `users`). Con el bot sigue con el bot; si esperaba, la atiende quien la tiene; si la atendía una persona y queda sin nadie, vuelve a esperar. |
| `POST /v1/conversations/{id}/messages` | Responde una persona `{body}` (`conversations.create`). |
| `DELETE /v1/conversations/{id}` | Borra la conversación (`conversations.delete`). |
| `DELETE /internal/bots/{botId}` | Lo llama `bots` al borrar un bot. |
| `POST /internal/orgs/{org}/assignments/release` | Lo llama `users` cuando cambian roles o miembros: suelta las conversaciones asignadas a quien ya no puede responder en ese bot, que vuelven a esperar a alguien. Recibe `{members: {usuario: rol}, roles: {rol: {byDefault, bots}}}`: por cada rol, solo dónde puede responder. |

Los permisos de conversaciones son por bot. Una conversación de un bot donde la persona no puede ver conversaciones responde 404, como si no existiera.

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_CONNECTOR_TOKEN` (por defecto, el token interno), `ENGINE_URL`, `BOTS_URL`, `FLOWS_URL`, `USERS_URL` (por defecto `http://users:8083`), `BOTEAR_POLL_INTERVAL` (`0` no consulta a los bots; lo pendiente se retoma igual) y `PORT` (por defecto 8086).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
