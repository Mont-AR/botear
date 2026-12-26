# ai

Conexiones de cada organización a un modelo de IA, y las llamadas a ese modelo. Es dueño del schema `ai`.

## Proveedores

| Proveedor | `provider` | URL por defecto | Clave |
|---|---|---|---|
| Claude (Anthropic) | `anthropic` | `https://api.anthropic.com` | Obligatoria (`x-api-key`) |
| ChatGPT (OpenAI) | `openai` | `https://api.openai.com/v1` | Obligatoria (Bearer) |
| DeepSeek | `deepseek` | `https://api.deepseek.com` | Obligatoria (Bearer) |
| Gemini (Google) | `gemini` | `https://generativelanguage.googleapis.com/v1beta/openai` | Obligatoria (Bearer) |
| Groq | `groq` | `https://api.groq.com/openai/v1` | Obligatoria (Bearer) |
| OpenRouter | `openrouter` | `https://openrouter.ai/api/v1` | Obligatoria (Bearer) |
| OpenCode | `opencode` | `https://opencode.ai/inference` | Obligatoria (Bearer, o `x-api-key` en la Messages API) |
| LM Studio (local) | `lmstudio` | Ninguna: hay que cargarla, por ejemplo `http://host.docker.internal:1234/v1` | Opcional |

Claude usa `POST {url}/v1/messages` con `anthropic-version: 2026-10-21`. Los demás usan `POST {url}/chat/completions`, con la forma de OpenAI. OpenCode dice en su catálogo público (`GET {url}/v1/models`, sin la clave, guardado una hora) qué API usa cada modelo: con los de la Messages API se usa `{url}/anthropic/v1/messages` y con los demás `{url}/openai/v1/chat/completions`, que OpenCode traduce si hace falta. Si no puede leerlo, decide por el nombre: `claude-…` va por la primera. Con la dirección `https://opencode.ai/zen/v1` se usan `/models`, `/messages` y `/chat/completions` de ahí mismo. Un 403 o un 429 muestra el motivo que da OpenCode, por ejemplo que un modelo gratuito no se puede usar fuera de su app.

Solo se lee el texto de la respuesta; el razonamiento entre `<think>` y `</think>` que devuelven algunos modelos locales se descarta.

## Modelos y opciones avanzadas

- `POST /v1/ai-connections/models` lista los modelos del proveedor: Claude con `GET {url}/v1/models` (la Models API, que dice qué admite cada modelo) y los demás con `GET {url}/models`. La lista se devuelve tal como la da el proveedor, sin sacar ninguno: puede traer modelos que no sirven para chatear (imágenes, audio, embeddings) o que no usan herramientas, y la prueba muestra si el elegido anda. Las listas de OpenRouter y OpenCode son públicas, y la de OpenRouter no revisa la clave: una clave mala recién se ve en la prueba.
- Cada conexión guarda `maxTokens` (256 a 16.000; 0 es automático), `thinking` (solo Claude: `adaptive`, `enabled` u `off`; vacío es lo que haga el modelo) y `effort` (Claude: `low` a `max`; OpenAI, solo en modelos que razonan: `low`, `medium` o `high`). Un PUT reemplaza la conexión entera: si no trae las opciones, quedan en 0 y vacías.
- Con Claude, `thinking` va como `{type: adaptive}`, `{type: enabled, budget_tokens}` (la mitad del máximo, al menos 1.024; pide al menos 2.048 tokens) o apagado (`disabled`, o `between_tools` en Sonnet 5.5). Fable, Mythos y Opus 5.5 no se pueden apagar. El esfuerzo va en `output_config.effort`. Con OpenAI, en `reasoning_effort`.
- `maxTokens` de la conexión reemplaza el que pide quien llama, también en la prueba y en el asistente que arma flujos: puede ser el límite del modelo. El nombre del modelo se reconoce aunque traiga el prefijo de una pasarela (`us.anthropic.claude-…`). Si es automático y el modelo puede pensar, el tope es al menos 4.096, para que no gaste todo pensando. Cuentan como que piensan: Claude cuando se le pide o cuando el modelo piensa por defecto (todos salvo las familias 4 y anteriores de Claude, así que uno nuevo o uno que no se reconoce cuenta), los modelos de OpenAI que razonan, `deepseek-reasoner` y LM Studio, porque no se sabe qué modelo tiene cargado.
- Una respuesta cortada por el máximo de tokens se devuelve igual, con `cut: true` (el paso de IA lo anota en la traza), salvo que quien llama mande `whole: true` (el asistente que arma flujos lo hace, porque un flujo cortado no sirve). Si el modelo gastó todo pensando y no respondió nada, es un error que dice qué ajustar.
- Una conexión de OpenAI guardada con esfuerzo en un modelo que no razona no lo manda al proveedor.

## Secretos

- La clave se guarda cifrada con AES-256-GCM y la clave `BOTEAR_SECRET_KEY`, igual que en `integrations`.
- La API nunca devuelve la clave: solo `secretSet` dice si está cargada. Guardar con la clave vacía conserva la anterior.
- Si cambia la URL hay que volver a cargar la clave, para que no termine en otro servidor.
- Los registros nunca incluyen la clave ni lo que se le manda al modelo. Sí incluyen el mensaje de error del proveedor, sin la clave.

## Llamadas

- La dirección se controla igual que en `integrations`: en modo local se permiten la red privada y http (para LM Studio); nunca loopback ni link-local.
- Tiempo máximo de 60 segundos y respuesta de hasta 2 MB.
- Un error del proveedor se devuelve como 424 (`svc.Upstream`; no 502 ni 504, que Cloudflare reemplaza por su propia página) con un mensaje para la persona (clave rechazada, modelo desconocido, sin saldo, límite de pedidos, LM Studio apagado). Si el proveedor da un motivo al rechazar el pedido (400 o 422), los permisos (403) o el límite de uso (429), se agrega en una línea, hasta 300 caracteres y sin la clave. Si no entra, primero se quitan los enlaces de ayuda.

## Endpoints

| Endpoint | Para qué |
|---|---|
| `GET /v1/ai-connections` | `{connections, tasks}` de la organización. Para quien ve flujos; los demás reciben la lista vacía. |
| `PUT /v1/ai-connections/tasks` | `{tasks: {assistant, flows, setup, replies}}` con el id de la conexión de cada tarea, o vacío. Reemplaza todas. Solo el dueño. |
| `POST /v1/ai-connections` | Crea con `{name, provider, model, baseUrl, secret, maxTokens, thinking, effort}`. Solo el dueño. |
| `PUT /v1/ai-connections/{id}` | Cambia la conexión. Solo el dueño. |
| `DELETE /v1/ai-connections/{id}` | Borra si ningún flujo la usa (409 si alguno la usa). Solo el dueño. |
| `POST /v1/ai-connections/models` | `{id?, provider, baseUrl, secret}` devuelve `{models: [{id, name, maxTokens?, thinking, efforts}]}`. Sin `secret`, usa la clave guardada de `id` solo si la URL y el proveedor son los mismos. Solo el dueño. |
| `POST /v1/ai-connections/test` | Lo mismo que `{id}/test` con los datos del formulario, sin guardarlos: `{id?, …}` y los campos de crear. Sin `secret`, usa la clave guardada de `id` solo si la URL y el proveedor son los mismos. Solo el dueño. |
| `POST /v1/ai-connections/{id}/test` | Pide una respuesta corta al modelo: `{reply}`. Solo el dueño. |
| `POST /v1/ai-connections/{id}/chat` | Un turno del asistente de la barra lateral, con herramientas: `{system, messages, tools}` devuelve `{text, toolCalls, raw?, cut?}`. Solo el dueño. Ver "Asistente". |
| `GET /internal/orgs/{org}/ai-connections` | Para `flows`: `{ids}` de las conexiones de la organización. |
| `POST /internal/orgs/{org}/ai-connections/{id}/complete` | Para `engine` (paso de IA) y `flows` (crear un flujo): `{system, messages, maxTokens, timeoutSeconds?, whole?}` devuelve `{text, cut?}`. Espera al proveedor 45 s, o lo que pida `timeoutSeconds` hasta 110 s. |

## Asistente

La barra lateral del asistente (en `frontend/src/lib/assistant/`) corre el ciclo en el navegador: le pide un turno a `POST /v1/ai-connections/{id}/chat`, corre las herramientas que pidió el modelo con la misma API que usan las pantallas (así el servidor aplica los permisos de la persona) y manda los resultados en el turno siguiente. Este servicio no guarda la conversación.

- `messages` es la conversación completa, que solo crece al final: `user` con `content`; `assistant` con `content`, `toolCalls` y `raw` tal como vinieron; `tool` con `toolCallId`, `content` e `isError`.
- `tools` son hasta 32 herramientas `{name, description, parameters}`, con `parameters` como JSON Schema de objeto.
- Claude recibe `tool_use` y `tool_result`; los demás, `tools` de tipo `function` y mensajes `tool`. `raw` devuelve tal cual el pensamiento de Claude y el `reasoning_content` de DeepSeek y OpenCode, el `extra_content` de Gemini (la firma de cada herramienta) y el `reasoning_details` de OpenRouter, que esos modelos piden de vuelta.
- Con otra conexión en `flows` o `setup`, la IA de la charla no recibe las herramientas de esa tarea sino `delegate_flows` o `delegate_setup`. El navegador corre esa parte como otra charla con la conexión elegida, y su resumen vuelve como resultado de la herramienta (`delegate.ts`).
- Hasta 400 mensajes y 4096 tokens de salida por turno. Si el modelo se corta en medio de una herramienta, o se niega a contestar, devuelve 424 con un mensaje claro.

## Variables

`DATABASE_URL`, `BOTEAR_INTERNAL_TOKEN`, `BOTEAR_SECRET_KEY`, `BOTEAR_MODE`, `BOTEAR_ALLOW_LOCAL_NETWORK`, `FLOWS_URL` (por defecto `http://flows:8084`) y `PORT` (por defecto 8088).

## Pruebas

```sh
BOTEAR_TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
