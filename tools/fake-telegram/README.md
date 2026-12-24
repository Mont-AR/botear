# fake-telegram

Imita la parte de la API de Telegram Bot que usa `connector-telegram`: `getMe`, `setWebhook`, `deleteWebhook`, `getUpdates` y `sendMessage`. Sirve para la prueba de punta a punta (`make e2e`); no se usa en una instalación normal.

- Acepta un solo token (`FAKE_TELEGRAM_TOKEN`, por defecto `123456:TEST-TOKEN`). Otro token recibe 401, como en Telegram.
- `POST /test/messages` con `{"chatId", "name", "username", "text"}` simula que un contacto le escribe al bot.
- `GET /test/sent` devuelve lo que mandó el bot.
- Guarda todo en memoria: al reiniciarlo se pierde.

Para apuntar el conector a este servidor: `TELEGRAM_API_URL=http://fake-telegram:8090`.
