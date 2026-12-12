# connector-telegram

Conector de Telegram. Cumple el [contrato de canales v1](../../contracts/channel/v1.md) y es la implementación de referencia para sumar canales nuevos como plugins.

No tiene base de datos ni guarda credenciales: Botear le envía el token del bot y el secreto del webhook en cada pedido.

## Cómo levantarlo

```sh
cd services/connector-telegram
go run ./cmd/connector-telegram   # escucha en :8082, o en PORT
```

| Variable | Para qué |
|---|---|
| `PORT` | Puerto. Por defecto `8082`. |
| `BOTEAR_CONNECTOR_TOKEN` | Si se define, todos los endpoints salvo `/healthz` exigen `Authorization: Bearer <token>`. |
| `TELEGRAM_API_URL` | Dirección de la Bot API. Por defecto `https://api.telegram.org`; las pruebas usan un servidor falso. |

## Qué hace cada endpoint

- `GET /v1/manifest`: campos de configuración (`botToken`, que se saca de @BotFather, y `webhookSecret`, que genera Botear) y capacidades.
- `POST /v1/connect`: prueba el token con `getMe` y registra el webhook con `setWebhook`, firmado con `webhookSecret`. Devuelve el `@usuario` del bot.
- `POST /v1/inbound`: compara el encabezado `X-Telegram-Bot-Api-Secret-Token` con `webhookSecret` y traduce el mensaje. Los mensajes sin texto llegan como `unsupported`; las ediciones y otros eventos se ignoran.
- `POST /v1/connect` sin `webhookUrl`: quita el webhook para usar el modo de consulta.
- `POST /v1/poll`: lee los mensajes nuevos con `getUpdates`. Así funciona en local, sin URL pública.
- `POST /v1/send`: envía el texto. Si el paso tiene opciones, las muestra como botones; si no, quita los anteriores.

Los errores de red nunca incluyen el token, aunque la Bot API lo lleve en la URL.

## Pruebas

```sh
go vet ./... && go test ./...
```
