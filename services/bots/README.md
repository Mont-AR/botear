# bots

Bots de cada organización: qué flujo usan y cómo se conectan a un canal. Es dueño del schema `bots`.

## Canales como plugins

Los canales son conectores independientes que cumplen el [contrato de canales v1](../../contracts/channel/v1.md). `bots` los conoce por `BOTEAR_CONNECTORS`, por ejemplo:

```
BOTEAR_CONNECTORS=telegram=http://connector-telegram:8082,slack=http://connector-slack:8090
```

El formulario de conexión sale del manifiesto de cada conector (`GET /v1/services`).

## Secretos

- Los secretos (por ejemplo el token de Telegram) se guardan cifrados con AES-256-GCM y la clave `BOTEAR_SECRET_KEY`. El id del bot va como dato asociado.
- La API nunca los devuelve: solo `secretsSet` dice cuáles están cargados. Guardar con un secreto vacío conserva el anterior.
- Los campos `generated` del manifiesto (el secreto del webhook de Telegram) usan el `webhookToken` que Botear genera al crear el bot.
- Solo `GET /internal/bots…` devuelve la configuración descifrada, para `conversations`, por la red interna.

## Conexión

`POST /v1/bots/{id}/connection/test` llama a `/v1/connect` del conector:

- Con `BOTEAR_PUBLIC_URL` en HTTPS, registra el webhook `BOTEAR_PUBLIC_URL/webhooks/{botId}`.
- Sin URL pública (instalación local), el bot queda en modo consulta y `conversations` le pide los mensajes nuevos cada pocos segundos.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/services` | Manifiestos de los conectores que responden. |
| `GET /v1/bots`, `GET /v1/bots/{id}` | Con `bots.view`, los bots de la organización (el token del webhook, solo con `bots.edit`). Sin él, solo los bots donde puede ver conversaciones, sin los datos de conexión. |
| `POST /v1/bots` | `{name, flowId, service}`. El flujo tiene que ser propio. `bots.create`. |
| `PUT /v1/bots/{id}` | `{name, flowId}`. `bots.edit`. |
| `PUT /v1/bots/{id}/connection` | `{values, secrets}`. `bots.edit`. |
| `POST /v1/bots/{id}/connection/test` | Prueba y deja el bot conectado. `bots.edit`. |
| `PUT /v1/bots/{id}/status` | `active` o `paused`. Solo el dueño. |
| `DELETE /v1/bots/{id}` | Borra el bot y avisa a `conversations`. `bots.delete`. |
| `GET /internal/orgs/{org}/flows/{id}/usage` | Para `flows`: cuántos bots usan un flujo. |
| `GET /internal/bots?mode=polling` | Para `conversations`: bots conectados, con su configuración. Incluye los pausados, para guardar sus mensajes. |
| `GET /internal/bots/{id}` | Para `conversations`: un bot con su configuración. |

Un flujo con problemas no se puede asignar a un bot. Dos bots no pueden quedar conectados a la misma cuenta del servicio (se sacarían los mensajes): la prueba del segundo responde 409.

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_SECRET_KEY`, `BOTEAR_CONNECTORS`, `BOTEAR_CONNECTOR_TOKEN` (por defecto, el token interno), `BOTEAR_PUBLIC_URL`, `FLOWS_URL`, `CONVERSATIONS_URL` y `PORT` (por defecto 8085).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
