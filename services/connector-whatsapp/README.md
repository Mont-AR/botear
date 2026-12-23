# connector-whatsapp

Conector de WhatsApp con la Cloud API de Meta. Cumple el [contrato de canales v1](../../contracts/channel/v1.md). No tiene base de datos ni guarda credenciales.

## Cómo levantarlo

```sh
cd services/connector-whatsapp
go run ./cmd/connector-whatsapp   # escucha en :8089, o en PORT
```

| Variable | Para qué |
|---|---|
| `PORT` | Puerto. Por defecto `8089`. |
| `BOTEAR_CONNECTOR_TOKEN` | Si se define, todos los endpoints salvo `/healthz` exigen `Authorization: Bearer <token>`. |
| `WHATSAPP_API_URL` | Dirección de la Graph API, con la versión. Por defecto `https://graph.facebook.com/v27.0`. |

## Qué hace cada endpoint

- `GET /v1/manifest`: `phoneNumberId`, `wabaId`, `accessToken` y `appSecret`, que carga el usuario, y `verifyToken`, que genera Botear.
- `POST /v1/connect`: lee el número, comprueba que sea de esa cuenta, suscribe la app a la cuenta si no lo estaba y redirige **solo ese número** a `webhookUrl` (`webhook_configuration`). Sin `webhookUrl` falla: WhatsApp no permite consultar mensajes. No cambia nada en Meta hasta validar todo.
- `POST /v1/inbound`: con `GET`, contesta la verificación (`hub.challenge`). Con `POST`, valida `X-Hub-Signature-256` sobre el cuerpo crudo y traduce los mensajes de ese número.
- `POST /v1/send`: envía el texto. Las opciones salen como botones (hasta 3, de 20 caracteres), como lista (hasta 10, de 24) o como texto numerado.

## Decisiones

- **El contacto es el `user_id` de Meta**, no el teléfono: Meta puede no mandar el número de quien usa un nombre de usuario. Se responde con `recipient`. Si la persona cambia de número, Meta le da otro `user_id` y empieza una conversación nueva.
- **Todas las llamadas llevan `appsecret_proof`:** un secreto de otra app falla al probar la conexión, y no recién cuando llegan los webhooks.
- Los errores nunca incluyen el token, aunque Meta lo repita en su mensaje.
- Se ignoran reacciones, avisos del sistema, grupos y estados de entrega. Multimedia llega como `unsupported`.

## Falta

- Guardar los estados de entrega: un rechazo que Meta avisa después del envío no se ve en Botear.
- Templates, y quitar la redirección al borrar el bot.

## Pruebas

```sh
go vet ./... && go test ./...
```
