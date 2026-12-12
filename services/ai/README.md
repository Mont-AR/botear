# ai

Conexiones de cada organización a un modelo de IA, y las llamadas a ese modelo. Es dueño del schema `ai`.

## Proveedores

| Proveedor | `provider` | URL por defecto | Clave |
|---|---|---|---|
| Claude (Anthropic) | `anthropic` | `https://api.anthropic.com` | Obligatoria (`x-api-key`) |
| ChatGPT (OpenAI) | `openai` | `https://api.openai.com/v1` | Obligatoria (Bearer) |
| DeepSeek | `deepseek` | `https://api.deepseek.com` | Obligatoria (Bearer) |
| LM Studio (local) | `lmstudio` | Ninguna: hay que cargarla, por ejemplo `http://host.docker.internal:1234/v1` | Opcional |

Claude usa `POST {url}/v1/messages` con `anthropic-version: 2026-10-21`. Los demás usan `POST {url}/chat/completions`, con la forma de OpenAI. Solo se lee el texto de la respuesta; el razonamiento entre `<think>` y `</think>` que devuelven algunos modelos locales se descarta.

## Secretos

- La clave se guarda cifrada con AES-256-GCM y la clave `BOTEAR_SECRET_KEY`, igual que en `integrations`.
- La API nunca devuelve la clave: solo `secretSet` dice si está cargada. Guardar con la clave vacía conserva la anterior.
- Si cambia la URL hay que volver a cargar la clave, para que no termine en otro servidor.
- Los registros nunca incluyen la clave ni lo que se le manda al modelo.

## Llamadas

- La dirección se controla igual que en `integrations`: en modo local se permiten la red privada y http (para LM Studio); nunca loopback ni link-local.
- Tiempo máximo de 60 segundos y respuesta de hasta 2 MB.
- Un error del proveedor se devuelve como 502 con un mensaje para la persona (clave rechazada, modelo desconocido, sin saldo, límite de pedidos, LM Studio apagado).

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/ai-connections` | `{connections}` de la organización. Cualquier miembro. |
| `POST /v1/ai-connections` | Crea con `{name, provider, model, baseUrl, secret}`. Solo el dueño. |
| `PUT /v1/ai-connections/{id}` | Cambia la conexión. Solo el dueño. |
| `DELETE /v1/ai-connections/{id}` | Borra si ningún flujo la usa (409 si alguno la usa). Solo el dueño. |
| `POST /v1/ai-connections/{id}/test` | Pide una respuesta corta al modelo: `{reply}`. Solo el dueño. |
| `GET /internal/orgs/{org}/ai-connections` | Para `flows`: `{ids}` de las conexiones de la organización. |
| `POST /internal/orgs/{org}/ai-connections/{id}/complete` | Para `engine` (paso de IA) y `flows` (crear un flujo): `{system, messages, maxTokens, timeoutSeconds?}` devuelve `{text}`. Espera al proveedor 45 s, o lo que pida `timeoutSeconds` hasta 110 s. |

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_SECRET_KEY`, `BOTEAR_MODE`, `BOTEAR_ALLOW_LOCAL_NETWORK`, `FLOWS_URL` (por defecto `http://flows:8084`) y `PORT` (por defecto 8088).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
