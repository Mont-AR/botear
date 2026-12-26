# Botear

Plataforma pública y autoalojada para crear flujos deterministas (grafos de conversación) y conectarlos a bots en servicios de mensajería. Opcionalmente, un bot puede sumar un LLM o un clasificador.

- Requisitos y fases: [`docs/PRD.md`](docs/PRD.md)
- Guía para agentes y reglas de trabajo: [`AGENTS.md`](AGENTS.md)

## Estructura

| Carpeta | Contenido |
|---|---|
| `frontend/` | Interfaz en Svelte 5. Con `VITE_API_MODE=real` usa la API de los servicios; sin esa variable es una demo con backend simulado. |
| `services/` | Servicios en Go. Un módulo (`go.mod`) por servicio, en `services/<nombre>/`. Hoy: `gateway` (puerta de entrada: frontend, API y webhooks), `engine` (motor de flujos), `users` (cuentas y sesiones), `flows` (flujos guardados), `bots` (bots y su conexión a un canal), `conversations` (recibe y responde mensajes), `integrations` (conexiones a APIs externas), `ai` (conexiones a modelos de IA), `mcp` (servidor MCP para usar Botear desde un harness), `connector-telegram` y `connector-whatsapp` (canales). |
| `contracts/` | Contratos entre servicios: formato de flujo (`flow/v1.md`), API del motor y contrato de canales para plugins (`channel/v1.md`). |
| `deploy/` | Archivos de despliegue local, como `docker-compose.yml`. |
| `tools/` | Herramientas de prueba: `fake-telegram` y `fake-whatsapp` (canales simulados), `fake-apis` (APIs externas simuladas) y `e2e` (prueba de punta a punta). |
| `docs/` | Documentación del producto (`PRD.md`). |

## Cómo levantarlo

Necesitás Docker con Compose.

```sh
make up                # crea .env con claves aleatorias (o le agrega las que falten) y levanta todo
make down              # baja los servicios (los datos quedan)
make reset             # borra los datos locales (pide confirmación)
```

Después abrí http://localhost:8080 (o el puerto de `BOTEAR_PORT` en `.env`). La primera vez te pide crear tu cuenta y el nombre de tu negocio.

Para trabajar en el frontend con recarga en caliente, con los servicios levantados:

```sh
cd frontend
VITE_API_MODE=real npm run dev   # pasa /api a http://localhost:8080
```

Sin `VITE_API_MODE=real`, `npm run dev` abre la demo con backend simulado.

## Probar con tu propio bot de Telegram

No hace falta una dirección pública: sin `BOTEAR_PUBLIC_URL`, Botear le pregunta a Telegram por mensajes nuevos cada pocos segundos.

1. En Telegram, abrí @BotFather, mandá `/newbot` y seguí los pasos. Te da el token del bot.
2. `make up` y abrí http://localhost:8080. La primera vez creá tu cuenta y poné el nombre de tu negocio.
3. En **Flows**, tocá **Create flow**, armá el flujo y tocá **Save**.
4. En **Bots**, tocá **Create bot**, elegí **Telegram** y el flujo.
5. En la configuración del bot, pegá el token en **Bot token**, tocá **Save connection** y después **Test connection**. Tiene que decir que se conectó y mostrar el usuario del bot.
6. Escribile al bot desde Telegram. Responde con el flujo, y la charla aparece en **Conversations**.

El token queda cifrado en tu base local (`BOTEAR_SECRET_KEY` en `.env`) y la interfaz nunca lo vuelve a mostrar. Si querés usar webhook en vez de consultas, poné en `BOTEAR_PUBLIC_URL` una dirección https que llegue a tu puerto 8080 y volvé a probar la conexión.

## Conectar un número de WhatsApp

WhatsApp solo entrega mensajes a una dirección pública con HTTPS, así que en tu computadora hace falta un túnel al puerto 8080. Necesitás una app de Meta con WhatsApp y un número (sirve el de prueba).

1. Poné la dirección pública en `BOTEAR_PUBLIC_URL`, en `.env`, y corré `make up`. Los bots de Telegram ya conectados siguen como estaban hasta que vuelvas a probar su conexión.
2. En **Bots**, tocá **Create bot** y elegí **WhatsApp (Meta)**.
3. En la configuración del bot, cargá el **Phone number ID** y el **WhatsApp Business Account ID** (en tu app de Meta, WhatsApp > API Setup), un **Access token** permanente de un usuario del sistema con los permisos `whatsapp_business_messaging` y `whatsapp_business_management`, y el **App secret** (App settings > Basic). Tocá **Save connection**.
4. En la app de Meta, en WhatsApp > Configuration, suscribite al campo **messages**. Si la app todavía no tiene una URL de webhook, usá la que muestra Botear con su **Verify token**.
5. Tocá **Test connection** y escribile al número.

**Un número lo atiende un solo sistema.** Al probar la conexión, Botear redirige a su dirección los mensajes de ese número, sin cambiar la URL de la app ni la de otros números. Si otro bot lo atendía, deja de recibirlos. Para devolverlo, mandá `POST /{phone-number-id}` a la Graph API con `{"webhook_configuration": {"override_callback_uri": ""}}`; borrar el bot en Botear no lo hace.

Pasadas 24 horas del último mensaje del contacto, WhatsApp solo acepta templates, que Botear todavía no envía.

## Conectar una API externa

Un flujo puede consultar una API tuya (por ejemplo, el stock de un producto) con un paso de API.

1. En **API connections**, tocá **Add connection**. Poné la URL base (por ejemplo `https://api.tuempresa.com`) y, si la API pide una clave, el encabezado (por ejemplo `Authorization`) y el valor (por ejemplo `Bearer tu-clave`).
2. Agregá los endpoints que vas a usar: a mano, con un ejemplo de respuesta, o con **Detect from OpenAPI**, que busca el documento desde la URL de la API (o lo pegás).
3. En el flujo, agregá un paso de API, elegí la conexión y el endpoint, y guardá.

El chat de prueba usa la respuesta de ejemplo y nunca llama a la API. Con el bot en Telegram, la llamada es real. La clave queda cifrada en tu base local y la interfaz nunca la vuelve a mostrar.

En modo local (`BOTEAR_MODE=local`) se puede llamar a la red local y a tu computadora. Para un servidor que corre en tu computadora usá `http://host.docker.internal:PUERTO` en lugar de `localhost`. En modo `cloud` solo se permiten direcciones públicas con https.

## Conectar la IA

Botear puede usar Claude, ChatGPT, DeepSeek, Gemini, Groq, OpenRouter, OpenCode o un modelo que corra en tu computadora con LM Studio.

1. En **AI connections**, tocá **Add connection** y elegí el proveedor.
2. Poné la clave de la API. La URL queda vacía, salvo para LM Studio.
3. Elegí el modelo de la lista: Botear le pide al proveedor los modelos que ofrece con esa URL y esa clave. La lista llega tal como la da el proveedor, así que puede traer modelos que no chatean. Si el proveedor no los lista, escribí el modelo tal como lo muestra (por ejemplo `claude-opus-5-5` o `deepseek-chat`).
4. Tocá **Test**: el modelo responde una frase corta si la clave y el modelo están bien.

Con dos conexiones o más, en **What each AI does** elegís cuál hace cada tarea: conversar en la barra (**Assistant**), armar flujos (**Build flows**), conectar APIs y crear bots (**Connect APIs and bots**) y responder a los contactos (**Reply to customers**). Lo que no elijas lo hace la del asistente. Si los flujos o las conexiones tienen otra IA, el asistente le pasa ese trabajo y te cuenta qué hizo. La de responder es la que traen los pasos de IA nuevos; los que ya existen no cambian, y en cada paso podés poner otra.

En **Advanced options** podés fijar el máximo de tokens por respuesta (hasta 16.000, pensamiento incluido; vacío, Botear elige según el uso) y, en los modelos que piensan, si piensa y con cuánto esfuerzo. Solo aparece lo que admite el modelo elegido:

- **Claude:** la lista de modelos dice qué admite cada uno. Algunos (Fable, Mythos, Opus 5.5) siempre piensan, y para que piensen menos se baja el esfuerzo. Sin pensar, el esfuerzo llega hasta High.
- **ChatGPT:** en los modelos que razonan (o1, o3, o4 y gpt-5) se elige el esfuerzo: Low, Medium o High.
- **Gemini, Groq, OpenRouter y OpenCode:** cada modelo piensa como lo hace por defecto; Botear todavía no lo deja cambiar.
- **DeepSeek y LM Studio:** no dejan fijar el pensamiento; depende del modelo (por ejemplo, `deepseek-reasoner` piensa y `deepseek-chat` no).

En **OpenCode**, la clave es la de su [consola](https://opencode.ai/console), y se cobra por uso. OpenCode avisa que los gratuitos son para usar dentro de su app: si no acepta uno, la prueba muestra su motivo y hay que elegir uno pago.

Si el proveedor rechaza una opción, la prueba muestra su motivo.

Para LM Studio: cargá un modelo, prendé el servidor local (pestaña Developer, puerto 1234) y usá la URL `http://host.docker.internal:1234/v1` y el identificador del modelo que muestra LM Studio. No hace falta clave.

La clave queda cifrada en tu base local y la interfaz nunca la vuelve a mostrar. Cada prueba y cada respuesta del modelo se cobran en tu cuenta del proveedor.

### Un paso de IA en el flujo

En el editor, **+ Add AI step** agrega un paso que conversa con el modelo:

- **First message**: lo que el bot dice al llegar al paso.
- **Instructions**: cómo querés que responda (tono, largo, qué no decir).
- **Information for the AI**: datos del negocio que puede usar, como horarios, precios o envíos.
- **Ways out**: opciones para salir del paso, por ejemplo "Hablar con un asesor". Si el contacto la elige o la pide con sus palabras, el flujo sigue por ahí.
- **If the AI doesn't answer**: a dónde va el contacto si el proveedor falla.

Además de esas instrucciones e información, el modelo ve un resumen del flujo, los datos que guardó el contacto y los últimos mensajes de la charla en ese paso. En **Test** del editor, los pasos de IA usan el modelo de verdad, así que también se cobran.

### Volver al inicio o empezar de nuevo

En el editor, **+ Add go back to start** agrega un paso que lleva la conversación al inicio. También aparece como **+ Create go back to start** al elegir el paso siguiente de una opción. En **What happens** elegís:

- **Back to start**: vuelve a enviar el mensaje del inicio y conserva lo que el contacto ya respondió, así que se sigue pudiendo usar con `{{variable}}`.
- **Start over**: borra lo guardado y empieza de cero, como una conversación nueva.

Podés agregar un mensaje que se envía antes, por ejemplo "Volvemos al menú". Para volver a otro paso anterior, conectá la opción directo a ese paso. En el lienzo, las salidas que llevan al inicio no tiran una línea: se marcan con **↩ Start** y el punto toma el color del inicio. Las que vuelven a un paso anterior van punteadas con **↩ Back**.

### Exportar e importar flujos

En el editor de un flujo, el menú **⋯** tiene **Export flow**: descarga un archivo `.botear-flow.json` con lo que ves en el editor, también los cambios sin guardar. En **Flows**, **Import flow** lo carga como un flujo nuevo, sin pisar ninguno. Sirve para pasar un flujo de una instalación a otra.

El archivo guarda el nombre y el tipo de cada conexión a una API o a la IA que usa el flujo, nunca su URL ni su clave. Al importar, cada paso se asocia con una conexión de esta instalación del mismo tipo y con el mismo nombre; si no la hay, el paso queda sin conexión y la elegís en el editor antes de guardar.

### Crear un flujo conversando con la IA

En **Flows**, tocá **Create with AI** y contale a la IA de tu negocio y de lo que tiene que hacer el bot. La IA arma el flujo, Botear lo revisa y, si encuentra problemas, le pide a la IA que los corrija. A la derecha ves cada paso. Podés pedir cambios en la misma charla y, cuando te convenza, tocá **Create flow**: se guarda y se abre en el editor. Nada se guarda antes.

Para cambiar un flujo que ya existe, abrilo y tocá **Edit with AI**. La charla parte del flujo como está, y a la derecha ves cómo queda. Con **Apply changes** los cambios pasan al editor, y se guardan recién con **Save**. Los pasos de API, la conexión de cada paso de IA y la ubicación de los pasos en el lienzo se conservan: la IA puede reconectar los pasos de API, pero no crearlos.

Conviene darle los datos reales (horarios, precios, zonas de envío): la IA tiene indicado no inventarlos. Con un modelo local chico, el flujo puede salir con problemas o tardar; los modelos grandes de Claude, ChatGPT o DeepSeek funcionan mejor para esto.

### El asistente de la barra lateral

Cuando conectás una IA, aparece **Assistant** arriba a la derecha y se abre un chat al costado. El asistente usa Botear por vos: conecta tu API (le pasás la URL), busca sus endpoints, arma y prueba flujos, y crea bots. Mientras trabaja podés cerrar la barra y seguir usando Botear; el botón muestra que sigue trabajando o que necesita tu OK. Lo que cambia aparece en las pantallas, y si estás editando ese flujo con cambios sin guardar, el editor te avisa antes de pisar nada.

El asistente no borra nada, no activa ni pausa bots y no ve claves: cuando una API necesita clave, te muestra un campo para escribirla y se guarda directo en Botear. Antes de cambiar un flujo o un bot que está atendiendo contactos, te pide permiso. Usa la conexión de IA que elijas en la barra y solo lo puede usar el dueño.

**New chat** empieza otra charla y guarda la que estaba: con el botón del reloj volvés a cualquiera de las últimas 20. Se guardan en esa pestaña del navegador, hasta que la cerrás o salís de tu cuenta.

Los endpoints que agrega el asistente muestran qué IA los cargó, con la conexión y el modelo.

## Usar Botear desde tu harness (MCP)

Botear tiene un servidor MCP en modo código: Claude Code, Gemini CLI, Codex, Cursor y otros pueden crear, editar, probar, importar y exportar flujos, manejar bots y agregar endpoints a tus conexiones a APIs escribiendo JavaScript contra una API `botear`, en lugar de llamar a una herramienta por cada cosa.

1. Agregá Botear a tu harness. Por ejemplo, en OpenCode:

   ```sh
   opencode mcp add botear --url http://localhost:8080/mcp --global
   opencode mcp auth botear
   ```

   O en Claude Code, y después `/mcp` adentro para entrar:

   ```sh
   claude mcp add --transport http botear http://localhost:8080/mcp
   ```

2. Se abre el navegador (si no, usá el enlace que muestra el harness): entrá con tu cuenta de Botear y tocá **Approve**. No hay ningún token para copiar.
3. Pedile al harness lo que necesites ("armá un flujo de reservas y probalo"). Primero lee la herramienta `docs` y después corre código con `execute`.

En **Settings → MCP access** está cómo conectar cada harness y la lista de apps conectadas, para desconectar la que ya no uses. Si una herramienta no puede abrir el navegador (un script, un servidor), ahí mismo creás un token personal y lo mandás como `Authorization: Bearer <tu token>`. El token se ve una sola vez.

Una app conectada y un token actúan como vos. El código corre en un sandbox sin red ni archivos, con límites de tiempo, de llamadas y de memoria, y no puede tocar las claves de las conexiones ni el token de Telegram. ChatGPT y Claude en la web necesitan llegar a tu Botear por una dirección pública con HTTPS, puesta en `BOTEAR_PUBLIC_URL`. El detalle está en `contracts/mcp/v1.md`.

## Prueba de punta a punta

```sh
make e2e
```

Levanta una instalación aparte (proyecto `botear-e2e`, con su propia base) y cambia Telegram y las APIs externas por servidores simulados (`tools/fake-telegram`, `tools/fake-apis`). Recorre: instalar, crear el usuario, crear y guardar un flujo, crear un bot, conectarlo a Telegram y que responda a un contacto, conectar una API externa para que el bot responda con sus datos, conectar la IA con modelos simulados con la forma de Claude y de OpenAI, e importar un flujo exportado. Después reinicia los servicios y la base, y comprueba que el flujo, el bot y las conexiones siguen guardados y que el bot sigue respondiendo. Al final borra todo. No toca los datos de `make up`; con `KEEP=1 make e2e` deja los contenedores levantados para mirarlos. Necesita Docker Compose 2.24 o más nuevo.

## Tareas

- `make test`: corre `go test ./...` en cada módulo de `pkg/` y `services/`. Las pruebas con base usan `BOTEAR_TEST_DATABASE_URL`; sin ella, se saltan.
- `make lint`: corre `go vet ./...` y `gofmt` en cada módulo.
- `make e2e`: prueba de punta a punta con Docker y un Telegram simulado.

## Convenciones

- Ramas desde `dev`, PR contra `dev`, un PR por issue.
- Mensajes de commit y documentación en español; textos de la interfaz en inglés.
- Nunca subas secretos ni `.env`; usa `.env.example`.
