# Botear

Plataforma propia para crear flujos de conversación, probarlos en un chat integrado y conectarlos a WhatsApp mediante un bot. Es un **proyecto público**: cualquiera lo descarga, lo levanta y lo configura, como ComfyUI, y después decide dónde desplegarlo. Su primer objetivo sigue siendo cubrir **el mínimo necesario para registrarse como Tech Provider de Meta** (ver el aviso de la sección 9).

- **Fecha:** 2026-11-04
- **Estado:** el frontend existe como demo, con datos simulados y sin autenticación (ver `frontend/README.md`). Todavía no hay backend.

## 1. Contexto y objetivo

- **Bot del cliente (Rizzo Propiedades):** queda tal cual está. Este proyecto es independiente.
- **Objetivo:** tener una app real, simple y demostrable para pasar el App Review de Meta como Tech Provider.
- **Distribución:** repositorio público, con licencia MIT, que cada usuario instala por su cuenta. No hay una instancia central: cada instalación tiene sus datos y sus credenciales de Meta.
- **Una organización por instalación:** como en Rizzo, cada organización levanta su propio proyecto. Esto evita separar datos entre organizaciones.
- **Criterio de alcance:** el proyecto tiene que ser muy sencillo, también de levantar. Lo que no pida esta lista ni el App Review queda afuera.

## 2. Requisitos funcionales

### Cuentas y organizaciones
- RF-01. Cada instalación tiene una sola organización. La primera cuenta que se crea es la del dueño.
- RF-02. La organización tiene muchos usuarios. El dueño los agrega y les pasa un enlace de invitación de un solo uso, con el que eligen su contraseña. No hay registro abierto ni hace falta un servicio de correo.
- RF-03. La organización tiene su propia configuración (nombre y zona horaria), que solo cambia el dueño.
- RF-04. Cada usuario tiene un rol. La app define los permisos; el dueño crea los roles, les asigna permisos y se los asigna a los usuarios. Hay tres de entrada: Owner, Admin y Agent.
- RF-25. Los permisos sobre conversaciones se definen por cada bot. Por ejemplo, Agent puede responder en Sales y en los demás bots solo leer. Los permisos sobre flujos y bots valen para toda la organización.

### Flujos
- RF-05. Un usuario puede crear muchos flujos.
- RF-06. Un flujo se arma al estilo Mermaid o n8n y representa las posibles respuestas del bot.
- RF-07. Es obligatorio definir el mensaje de inicio y las opciones; cada opción define sus respuestas posibles.
- RF-08. Un usuario puede probar un flujo desde un chat integrado.
- RF-09. La prueba en el chat integrado no se conecta con ningún servicio.
- RF-10. Un usuario puede ver y probar flujos de ejemplo.
- RF-20. Un flujo puede consultar APIs externas y usar la respuesta en sus mensajes, por ejemplo para buscar inmuebles en un catálogo (sección 7).
- RF-21. El dueño administra las conexiones a esas APIs. Sus secretos se pueden reemplazar, pero nunca se muestran ni quedan dentro de un flujo.
- RF-26. Cada conexión muestra sus endpoints y el tipo de dato que devuelve cada uno. Se detectan desde un documento OpenAPI o los agrega el usuario, y se indica el origen.
- RF-22. Un mensaje del flujo puede guardar la respuesta del contacto y derivar la conversación a un asesor.

### Bots
- RF-11. Un usuario puede crear un bot.
- RF-12. Un bot está conectado a un solo servicio, por ejemplo Meta. Se elige al crearlo, no se puede cambiar y queda visible en todas sus pantallas.
- RF-12b. Cada bot tiene su configuración: nombre, flujo y datos de conexión del servicio. Los secretos se pueden reemplazar, pero nunca se muestran.
- RF-13. Un bot está conectado a un solo flujo creado por el usuario.
- RF-14. El dueño de la organización puede pausar y despausar el bot completo.
- RF-15. Un usuario cuyo rol lo permite en ese bot puede responder una conversación, y responder se la quita al bot. Otro permiso le permite tomarla y devolverla al bot sin escribir.
- RF-23. La bandeja muestra quién atiende cada conversación (bot, esperando asesor o asesor) y se filtra por eso, por asesor y por contacto. Cada conversación se puede asignar a un asesor.
- RF-24. En los servicios que los usan, cada bot tiene una vista de templates para listarlos, crearlos, editarlos y eliminarlos. Pertenecen a la cuenta del servicio (en Meta, el WABA), así que los bots de una misma cuenta comparten los mismos.

### Instalación
- RF-18. Se levanta en local con muy pocos comandos, sin Docker ni cuentas de terceros.
- RF-19. Cada usuario elige dónde desplegarlo.

### Requisitos agregados por Meta (no estaban en la lista original)
- RF-16. Página pública de política de privacidad: Meta la pide en la configuración de la app, junto con el ícono y la categoría.
- RF-17. Enviar un mensaje desde la app y que se reciba en WhatsApp: es lo que muestra el primer video. Lo cubre RF-15.

## 3. Restricciones técnicas

| Pieza | Decisión |
|---|---|
| Instalación | Local, con un solo proceso |
| Despliegue | Lo elige el usuario: un servidor propio o Cloudflare (sección 4.3) |
| `sender/meta` y `flows` | TypeScript (ver sección 5) |
| `frontend` | Svelte, sin servidor ni lógica de negocio |
| Base de datos | SQLite en un archivo, con Cloudflare D1 como opción (sección 4.3) |

### Responsabilidad de cada carpeta

Se respetan las carpetas ya creadas en el proyecto. **Son carpetas de código, no servicios:** todo se despliega junto.

```text
Botear/
├── app.ts           Rutas HTTP, iguales para cualquier entorno.
├── runtime/
│   ├── node.ts      Arranque en Node, con SQLite en un archivo.
│   └── worker.ts    Arranque en Cloudflare, con D1.
├── migrations/      Migraciones SQL.
├── sender/
│   └── meta/        Conexión HTTP con Meta y sus respuestas. Nada más.
├── flows/           Creación de flujos y lógica de servicio.
└── frontend/        Solo interfaz: sin servidor ni lógica de negocio.
```

- **`sender/meta`** no usa la base de datos ni conoce flujos, bots u organizaciones. Valida y traduce los webhooks, y llama a la Graph API con las credenciales que recibe.
- **`flows`** contiene los flujos, el motor que los ejecuta y el resto de la lógica de servicio. Eso incluye usuarios, organización, permisos, bots y conversaciones, porque en la definición no hay otra carpeta para eso. Es la única que accede a la base.
- **`frontend`** solo llama a la API. El motor del flujo no corre en el navegador, ni siquiera para el chat de prueba. Puede importar tipos de `flows`, pero no lógica.

## 4. Decisiones técnicas

### 4.1 Un solo servicio para gestionar los mensajes

Un único proceso (o un único Worker, en Cloudflare) recibe los webhooks, ejecuta el flujo, envía las respuestas, atiende la API y sirve los archivos estáticos. No hay un proceso aparte para los mensajes, ni colas ni tablas de trabajos pendientes.

`flows` usa `sender/meta` a través de una interfaz, y `sender/meta` nunca importa `flows`. Así, más adelante se puede sumar otro servicio en `sender/<servicio>` sin tocar `flows`.

```mermaid
flowchart LR
    U[Navegador] -->|estáticos y API| W
    M[Meta] -->|webhook| W
    subgraph W[Proceso único: Node o Worker]
        F[flows]
        S[sender/meta]
        F --> S
        S -->|evento normalizado| F
    end
    F --> D[(SQLite o D1)]
    S -->|Graph API| M
```

**Recorrido de un mensaje, dentro de la misma solicitud:**

1. `flows` busca el bot de la URL y le pasa sus credenciales a `sender/meta`, que valida la firma y traduce el evento.
2. `flows` usa el bot indicado en la URL del webhook y guarda el mensaje con su `external_id`. Si ya estaba procesado, responde 200 sin hacer nada más.
3. Si el bot está activo y la conversación la atiende el bot, el motor calcula la respuesta, con las llamadas a APIs que correspondan, y `sender/meta` la envía.
4. `flows` guarda la respuesta y el nuevo nodo, y marca el mensaje como procesado.
5. El servicio responde 200. Si algo falla, responde 500 para que Meta reintente.

**Limitaciones aceptadas en el MVP:**
- Si el envío llega a Meta pero la respuesta se corta, el reintento puede duplicar el mensaje del bot.
- Dos mensajes muy seguidos del mismo contacto pueden pisar el nodo actual.

Si esto llega a molestar con uso real, se resuelve dentro del mismo servicio, según el entorno de despliegue.

### 4.2 Backend: Hono, Zod y SQL directo

- **Hono:** para las rutas. La misma app corre en Node y en Workers.
- **Zod:** para validar la entrada. Ya se usa en el bot de Rizzo.
- **SQL directo:** sin ORM, detrás de una interfaz mínima (`run` y `all`) con una implementación para cada base.
- **Sin NestJS ni Prisma:** son la base del bot de Rizzo, pero exceden lo que necesita este proyecto.
- **Sin PocketBase:** necesita un proceso continuo con almacenamiento persistente, y eso no encaja en un Worker.

La consecuencia es que autenticación, sesiones y permisos se escriben a mano. Para este alcance, son pocas tablas y unos pocos endpoints. Las contraseñas se protegen con PBKDF2, usando Web Crypto, disponible en Node y en Workers.

### 4.3 Base de datos e instalación

Se levanta con SQLite en un archivo, y Cloudflare queda como opción de despliegue.

| | SQLite en un archivo | D1 con Wrangler | Supabase local |
|---|---|---|---|
| **Qué se necesita en local** | Node | Node y Wrangler | Docker: 10 servicios en el `docker-compose` de Rizzo |
| **Cuenta de terceros en local** | No | No | No |
| **Dónde se puede desplegar** | Cualquier servidor con disco persistente | Solo Cloudflare | Cualquier servidor con Docker, o Supabase |
| **Cambios frente a D1** | Una implementación más de la interfaz | Ninguno | Otro motor (PostgreSQL) y reescribir el SQL |

**Respuesta a "¿D1 sirve como Supabase local?":** sí para desarrollar. `wrangler dev` guarda los datos en local y aplica las migraciones con `--local`, sin iniciar sesión. Pero esa base es una herramienta de desarrollo y, en producción, D1 solo existe en Cloudflare. Usarlo como única opción ataría a todos los usuarios a ese proveedor.

**Prueba realizada (2026-11-04):** la misma app de Hono guardó y leyó datos con D1 local sin sesión de Cloudflare, y con `node:sqlite` en Node 26. Es una prueba mínima fuera del proyecto, sin carga real ni despliegue. Falta decidir si se usa `node:sqlite` o `better-sqlite3`, según la versión de Node que se exija.

**Instalación buscada:**

```bash
git clone <repositorio>
cd botear
npm install
npm start
```

La base y una clave de cifrado se crean solas en la primera ejecución, dentro de una carpeta de datos. Esa carpeta es lo único que hay que respaldar.

**Límite que no depende de la base:** Meta necesita una URL pública con HTTPS para enviar los webhooks. En local, se puede armar y probar todo menos recibir mensajes reales, salvo que se use un túnel o se despliegue.

### 4.4 Frontend: Svelte

**Idioma:** todos los textos de la web están en inglés.

**Estética:** toma de referencia el panel de Cloudflare: fondo neutro, menú con íconos, ruta de navegación arriba y configuración por filas, con tipografía Inter. El color de acción y de selección es violeta, y el principal, `#433597`, sale de los mensajes de WhatsApp de la cuenta de Montar.

**Menú:**

```text
Flows
Bots
  Overview
  <cada bot y su servicio>
    Overview · Conversations · Templates · Settings
Organization
  Team
  Roles and permissions
  API connections
  Settings
```

Se elige Svelte, en lugar de Solid, porque el editor de flujos es la pieza más costosa y Svelte Flow (`@xyflow/svelte`) ya la resuelve con el estilo de n8n. Se compila a una SPA estática, que sirve el mismo servicio.

### 4.4b Servicios: WhatsApp (Meta), Telegram y Slack

El servicio es un dato del bot (`bots.service`), no una suposición del código. Se elige al crear el bot y se muestra en el menú, en la lista y en sus pantallas.

Para sumar un servicio, hacen falta dos piezas:

1. **`frontend/src/lib/services.ts`:** una entrada con su nombre, sus campos de conexión, sus textos de ayuda y su ventana de respuesta. El formulario de configuración sale de ahí.
2. **`sender/<servicio>`:** la conexión HTTP, con la misma interfaz que `sender/meta`.

El frontend ya ofrece los tres. Al crear un bot se elige el servicio en tarjetas, con su ícono, una descripción y lo que conviene saber antes de elegirlo (`description` y `traits`).

- **Telegram:** no tiene ventana de 24 horas (`replyWindowMs: null`), necesita un solo token de @BotFather y no usa templates (`templates: null`), así que sus bots no muestran esa vista. Botear genera el `secret_token` que se pasa a `setWebhook` y que Telegram devuelve en cada solicitud.
- **Slack:** tampoco tiene ventana ni templates. Pide App ID, Bot User OAuth Token y signing secret. Verifica los eventos con el signing secret, así que no usa un token generado por Botear (`webhookTokenLabel: null`).

Del lado del backend faltan `sender/telegram` y `sender/slack`. El formato del contacto y sus webhooks se resuelven en cada carpeta.

### 4.5 Si se despliega en Cloudflare: empezar en el plan gratuito y medir

El plan gratuito permite 10 ms de CPU por solicitud y el pago llega a 5 minutos (30 segundos por defecto). Sin WebAssembly, la mayoría de las solicitudes son principalmente espera de red. El punto a medir es el inicio de sesión, por el hash de contraseñas: si no entra en 10 ms, se pasa al plan pago.

## 5. Elección del lenguaje

**Decisión: TypeScript.** Go se descartó porque agregaba complicaciones, y Rust no compensa su costo en un servicio que casi no consume CPU.

| Criterio | TypeScript | Rust | Go (descartado) |
|---|---|---|---|
| **Ejecución en Workers** | Nativa | WebAssembly con `workers-rs` | WebAssembly con `workers-go` |
| **Madurez según su documentación** | Es el lenguaje principal de la plataforma | "Expect a few rough edges" | "This is an experimental project" |
| **Acceso a D1** | Binding nativo y tipado | Detrás de la feature `d1`, que su README todavía marca como alpha | Documentado, pero no pude confirmar su estabilidad |
| **Código de Meta del bot de Rizzo** | Se adapta | Se reescribe | Se reescribe |
| **Tipos compartidos con el frontend** | Sí | Requiere generarlos | Requiere generarlos |
| **Arranque y tamaño** | Sin paso a WebAssembly | Requiere optimizar el binario | Binario más grande o TinyGo, con límites propios |
| **Fallas en ejecución** | Excepción manejable | Un `panic` termina la instancia por defecto | Sin evaluar |
| **Rendimiento de CPU** | Suficiente | El mejor, pero aquí casi no se aprovecha | No aplica |

**Por qué el rendimiento de Rust no pesa:** cada mensaje consiste en leer de D1, recorrer un JSON chico, llamar a Meta y escribir en D1. Casi todo el tiempo es espera de red.

**Cuándo revisar la decisión:** si aparece un cálculo costoso concreto, se puede sumar un módulo de Rust en WebAssembly para esa parte, sin cambiar el resto.

Esta comparación sale de la documentación de cada proyecto. No se desplegó ninguna de las tres opciones.

## 6. Modelo de datos inicial

| Tabla | Campos principales | Notas |
|---|---|---|
| `users` | `id`, `name`, `email`, `password_hash`, `role` | `email` único; `role` es `owner` o el id de un rol; vacío indica que todavía no tiene |
| `sessions` | `id`, `user_id`, `expires_at` | Sesión por cookie |
| `organization` | `name`, `time_zone` | Una sola fila |
| `roles` | `id`, `name`, `description`, `permissions`, `conversation_default`, `conversation_overrides` | Los crea el dueño; `name` único; permisos en JSON: generales y, para conversaciones, los de todos los bots y los propios de cada bot |
| `flows` | `id`, `name`, `definition`, `is_example`, `created_by` | `definition` en JSON |
| `api_connections` | `id`, `name`, `base_url`, `auth_header`, `secret` | `secret` cifrado; solo los administra el dueño |
| `api_endpoints` | `id`, `connection_id`, `method`, `path`, `description`, `source`, `response` | Único por `connection_id`, `method` y `path`; `source`: `detected` o `manual`; `response`: la forma en JSON, sin datos |
| `templates` | `id`, `account_id`, `external_id`, `name`, `language`, `category`, `content`, `status`, `rejected_reason` | Copia de lo que tiene el servicio; único por `account_id`, `name` y `language` |
| `bots` | `id`, `name`, `service`, `flow_id`, `status`, `connection`, `address`, `webhook_token` | Un servicio y un flujo; `status`: `active` o `paused`, y solo lo cambia el dueño; `connection`: datos del servicio, con los secretos cifrados; `address`: el teléfono que informa el servicio; `webhook_token`: lo genera Botear |
| `conversations` | `id`, `bot_id`, `contact`, `current_node`, `variables`, `handled_by`, `assigned_to` | Única por `bot_id` y `contact`; `handled_by`: `bot`, `waiting` o `agent`; `variables` en JSON, hasta 64 KB |
| `messages` | `id`, `conversation_id`, `direction`, `author`, `body`, `external_id`, `status`, `error`, `processed_at` | `external_id` único para descartar webhooks repetidos; `processed_at` vacío permite reprocesar un reintento de Meta |

### Roles y permisos

Sigue el modelo de la webapp de Rizzo: cada usuario tiene un rol, y una matriz define qué permisos tiene cada rol. Un cambio en la matriz aplica a todos los usuarios con ese rol.

**La app define los permisos y el dueño crea los roles.** Un rol nuevo arranca sin permisos. `admin` y `agent` son solo el punto de partida: se pueden cambiar, renombrar y eliminar. `owner` es fijo. Estos son los valores iniciales:

| Rol | Valores iniciales |
|---|---|
| `owner` (dueño) | Todos, sin posibilidad de quitarlos. Es la primera cuenta de la instalación |
| `admin` | Todos los permisos de la tabla siguiente |
| `agent` | Ve flujos y bots; ve, responde, asigna y toma conversaciones. Cada instalación puede limitarlo por bot |

Cada recurso tiene cuatro permisos separados, que se guardan como `recurso.acción`:

| Acción | Flujos (`flows.*`) | Bots (`bots.*`) | Conversaciones (`conversations.*`) |
|---|---|---|---|
| `view` | Ver y probar | Ver | Ver con su historial |
| `create` | Crear y duplicar | Crear | Responder a mano |
| `edit` | Modificar | Cambiar nombre, flujo, conexión y templates | Asignar, tomar y devolver al bot |
| `delete` | Eliminar, si ningún bot lo usa | Eliminar, con sus conversaciones | Eliminar con su historial |

**Reglas:**
- Cualquier acción incluye `view`. Quitar `view` deja al rol sin ninguna acción sobre ese recurso.
- Sin `view`, el backend no entrega esos datos. Como excepción, quien ve las conversaciones de un bot recibe su nombre y estado, y quien ve bots recibe los nombres de los flujos para poder conectarlos.
- Los flujos de ejemplo se pueden ver y probar sin permisos.
- Un usuario sin rol solo ve los flujos de ejemplo.
- El dueño es el único que gestiona miembros, roles, permisos y conexiones a APIs, y el único que pausa el bot completo. Esas acciones no son permisos configurables.
- Un rol con miembros no se elimina: primero hay que cambiarles el rol.

**Conversaciones por cada bot:** los permisos se dividen en dos grupos.

| Grupo | Permisos | Dónde valen |
|---|---|---|
| Generales | `flows.*` y `bots.*` | En toda la organización y en todos los bots |
| Por bot | `conversations.*` | En cada bot |

- **Todos los bots:** `conversation_default` vale para cualquier bot sin permisos propios, incluidos los que se creen después.
- **Permisos propios:** `conversation_overrides` reemplaza a `conversation_default` en ese bot. Puede dar más o menos permisos, y se puede volver a `conversation_default`.
- **Lectura:** `conversations.view` también es por bot, así que un rol puede no recibir las conversaciones de un bot.
- **Asignación:** una conversación solo se asigna a quien puede responder en ese bot.
- **Pérdida de acceso:** si un asesor pierde el permiso de responder en un bot, cambia de rol o se lo elimina, sus conversaciones de ese bot quedan sin asignar. Las que estaba atendiendo vuelven a `waiting`.
- Todo se valida en el backend.

### Quién atiende una conversación

Sigue el modelo de la webapp de Rizzo. Reemplaza a la pausa por conversación, que obligaba a pausar antes de responder.

| `handled_by` | Cómo se llega | ¿Responde el bot? |
|---|---|---|
| `bot` | Estado inicial, o alguien la devolvió al bot | Sí, salvo que el bot completo esté pausado |
| `waiting` | El flujo llegó a un mensaje que deriva a un asesor | No |
| `agent` | Alguien respondió o la tomó | No |

- **Responder toma la conversación:** el bot deja de contestar. Si no tenía asesor, queda asignada a quien respondió. Un mensaje rechazado por la ventana de 24 horas no cambia nada, porque nunca llegó.
- **Asignar no cambia quién atiende:** una conversación con el bot sigue con el bot, y una en espera sigue en espera hasta que alguien responda o la tome.
- **Devolverla al bot** conserva la asignación. El siguiente mensaje del contacto continúa desde `current_node`, o vuelve al inicio si era un nodo final.
- **Mensajes recibidos sin el bot:** se guardan, pero el bot no los contesta al volver.
- **Eliminar un miembro** deja sus conversaciones sin asignar.
- **Pausa del bot completo:** sigue siendo una acción del dueño e independiente. Al reanudarlo, las conversaciones siguen como estaban.

## 7. Formato y motor de flujos

```json
{
  "start": "inicio",
  "nodes": {
    "inicio": {
      "message": "Hola, ¿en qué te ayudo?",
      "options": [
        { "label": "Horarios", "next": "horarios" },
        { "label": "Hablar con alguien", "next": "contacto" }
      ]
    },
    "horarios": { "message": "Atendemos de 9 a 18.", "options": [] },
    "contacto": { "message": "Escribinos a contacto@ejemplo.com.", "options": [] }
  }
}
```

Cada nodo guarda además su `position` en el editor, que no afecta la ejecución.

**Después de un mensaje** puede pasar una de cuatro cosas:

| Qué pasa | Cómo se define | Uso |
|---|---|---|
| El contacto elige una opción | `options` | Menús. Con `saveAs`, guarda el `value` de la opción o, si no tiene, su texto |
| El contacto escribe | `freeText.next` y `saveAs` | Preguntas como "¿En qué barrio?" |
| Se deriva a un asesor | `handoff: true` | La conversación pasa a `waiting` |
| Termina | Sin nada de lo anterior | El siguiente mensaje vuelve a iniciar el flujo |

### Llamadas a APIs externas

Un nodo `api` consulta una conexión y sigue por una salida. No le escribe al contacto: lo muestra el mensaje siguiente.

```json
{
  "kind": "api",
  "connectionId": "api-catalog",
  "method": "GET",
  "path": "/properties?operation={{operation}}&zone={{zone}}",
  "saveAs": "properties",
  "listPath": "items",
  "itemTemplate": "{{title}} · {{price}}\n{{url}}",
  "maxItems": 3,
  "onSuccess": "results",
  "onEmpty": "none",
  "onError": "failed"
}
```

- **Respuesta:** los mensajes siguientes usan `{{properties.total}}`. Si hay lista, también `{{properties.list}}`, ya formateada, y `{{properties.count}}`.
- **Salidas:** `onSuccess` y `onError` siempre; `onEmpty` solo si hay lista. Una respuesta sin lista donde se esperaba es un fallo, no una búsqueda vacía.
- **Endpoints visibles:** cada conexión lista sus endpoints, con el tipo de dato que devuelven y su origen (`Detected` o `Added by you`).
  - **Detectados:** salen de un documento OpenAPI en JSON que se pega en la pantalla, versiones 2 y 3. Botear no lo descarga de una URL, y así evita otro pedido a una dirección externa. Solo se guardan `GET` y `POST`, que son los que un flujo puede llamar. Un documento nuevo reemplaza a los detectados antes.
  - **Agregados por el usuario:** se cargan con un ejemplo de respuesta en JSON, opcional. Solo se guarda su forma, nunca los valores, porque el ejemplo podría tener datos reales. Editar uno detectado lo pasa a esta categoría, y detectar de nuevo ya no lo pisa.
  - **Límites:** por ahora, los endpoints son informativos y el paso de API del flujo sigue pidiendo la ruta a mano. Las rutas siguen las mismas reglas que en un flujo. El documento admite hasta 1 MB, y se cortan las referencias circulares y externas.
- **Conexión separada del flujo:** la URL base y el secreto viven en `api_connections`. Así un flujo se puede duplicar o mostrar sin exponer claves, y una clave se cambia en un solo lugar.
- **Prueba:** el chat integrado nunca llama a la API, para cumplir RF-09. Usa la `sampleResponse` del nodo y permite simular "sin resultados" y "fallo".

**Reglas de seguridad para el backend real**, porque el servidor hace pedidos con datos que escribe un contacto:

- **Destino:** `https`, salvo `localhost`. La ruta es siempre relativa a la conexión, sin `..` ni `//`, y no se siguen redirecciones.
- **Red interna (SSRF):** se rechazan las direcciones privadas después de resolver el DNS, salvo que quien instala active `ALLOW_PRIVATE_API_HOSTS`, porque su API puede estar en su propia red.
- **Secreto:** cambiar la URL de una conexión exige cargarlo de nuevo, para que no viaje a otro servidor.
- **Valores:** se codifican para la URL y se escapan para el JSON, así que un contacto no puede cambiar el pedido.
- **Plantillas:** se reemplazan en una sola pasada y solo con propiedades propias, así que un dato con `{{...}}` no se vuelve a expandir.
- **Límites:** 5 segundos por llamada, respuestas de hasta 1 MB, 5 llamadas seguidas por mensaje del contacto y 64 KB de variables por conversación. Un mensaje que supera los 4.000 caracteres se recorta.
- **Bloqueo:** la llamada se hace fuera de la transacción del mensaje, para no retener la base de datos mientras responde otro servidor.

**Validación al guardar:**
- El nodo de inicio existe, tiene mensaje y al menos una opción.
- Cada opción tiene texto y apunta a un nodo existente.
- Cada nodo tiene mensaje y se puede alcanzar desde el inicio.
- Cada mensaje, con sus opciones numeradas, no supera los 4.000 caracteres, el límite usado en el bot de Rizzo.

**Un solo motor para los dos usos:**

| | Chat integrado | Bot real |
|---|---|---|
| Motor | El de `flows` | El de `flows` |
| Estado | Lo envía el cliente en cada solicitud; no se guarda | `conversations.current_node` |
| Usa `sender/meta` | **No** | Sí |

Así lo probado en el chat se comporta igual en WhatsApp y se cumple RF-09.

**Comportamiento definido para el MVP:**
- **Respuesta no reconocida:** se repite el mensaje del nodo actual.
- **Nodo final:** el siguiente mensaje del contacto vuelve a iniciar el flujo.
- **Flujo editado con conversaciones abiertas:** si el nodo actual ya no existe, la conversación vuelve al inicio.
- **Flujo conectado a un bot:** no se puede eliminar.
- **Flujos de ejemplo:** son de solo lectura.
- **Opciones en WhatsApp:** se envían como texto numerado, sin mensajes interactivos.

## 8. Integración con Meta

`sender/meta` se adapta del bot de Rizzo (sección 11) y cubre únicamente:

| Operación | Uso | Origen |
|---|---|---|
| `GET` del webhook | Verificación con `hub.verify_token` | Rizzo |
| `POST` del webhook | Validación de `x-hub-signature-256` sobre el cuerpo crudo y traducción a un evento normalizado | Rizzo |
| `POST /{phone-number-id}/messages` | Envío de texto | Rizzo |
| `GET /{waba-id}/phone_numbers` | Lectura de los números de la cuenta | Nuevo |
| `POST /{waba-id}/subscribed_apps` | Suscripción de la app a la cuenta | Nuevo |

Se usa la Graph API `v25.0`, la misma que el bot de Rizzo. Cada bot tiene su propia URL de webhook (`/webhooks/meta/{bot_id}`), porque la firma se valida con el secreto de ese bot antes de interpretar el cuerpo.

**Reglas:**
- Los eventos repetidos se descartan por `external_id`.
- Si el bot está pausado o la conversación no la atiende el bot, se guarda el mensaje entrante y no se responde.
- **Datos por bot, cargados desde Settings:** `phone_number_id`, WABA ID, token de acceso y secreto de la app.
- **Datos que no se cargan:** Botear genera el token de verificación al crear el bot y lo muestra para copiarlo en Meta. El número visible se lee con `GET /{phone-number-id}?fields=display_phone_number` al probar la conexión. La demo todavía no hace ese pedido.
- El token y el secreto de la app van cifrados en `bots.connection`. La API nunca los devuelve. La clave de cifrado se genera en la instalación o, en Cloudflare, queda como secreto del Worker.
- `subscribed_apps` se llama solo si la cuenta no está suscrita: suscribirla de nuevo sin cuerpo elimina el override a nivel de WABA.

**Respuestas fuera de la ventana de 24 horas:** los templates se gestionan, pero todavía no se envían desde una conversación, así que el texto libre no llega y el error se muestra en el panel.
- El panel avisa antes de enviar, según la fecha del último mensaje del contacto.
- El rechazo también puede llegar después, por el webhook de estados. Por eso se guarda `status` y `error` en cada mensaje saliente, y el panel los muestra.

### App de Meta compartida con el bot de Rizzo

Esto aplica solo a la instalación propia. Cada usuario del proyecto público usa su propia app de Meta. La instalación propia usa la misma app que Rizzo, y eso tiene tres efectos:

- **Webhook:** cada app tiene una sola URL por defecto. Para no cambiarle nada a Rizzo, esa URL queda como está y el número de prueba de Botear se redirige con un override propio:

  ```text
  POST /{phone-number-id}
  webhook_configuration: { override_callback_uri, verify_token }
  ```

- **Un número atiende a un solo sistema:** mientras tenga el override, el bot de Rizzo deja de recibir los mensajes de ese número. Para revertirlo, se envía `override_callback_uri` vacío.
- **Eventos que no se redirigen:** Meta envía los webhooks de plantillas y de cuenta siempre a la URL por defecto. Por eso, en la instalación propia los estados de los templates se actualizan con el botón **Sync** (`GET /{waba-id}/message_templates`) y no por webhook.

El secreto de la app también se comparte, así que rotarlo obliga a actualizar los dos despliegues.

## 9. Camino a Tech Provider

> **Aviso: el proyecto público y Tech Provider son dos cosas distintas.** Tech Provider es un estado de la app de Meta de un negocio, no del código. Publicar el repositorio no se lo da a nadie: el App Review se hace con **una instalación propia y la app propia**. Quien descarga Botear usa su propia app y sus propias credenciales, y no pasa por la cuenta de Tech Provider de Montar. Por eso, Embedded Signup solo tendría sentido en una instancia operada por el dueño de esa app, porque el secreto no se puede distribuir.

### Lo que pide Meta
1. **Verificación del negocio:** es obligatoria antes del App Review. Según lo consultado el 2026-11-04, ya figura `verified`.
2. **Configuración de la app:** ícono, política de privacidad y categoría.
3. **Advanced access:** `whatsapp_business_messaging` y `whatsapp_business_management`.
4. **Una descripción escrita y un video por cada permiso:** grabaciones de pantalla, sin capturas ni clips combinados.

### Los dos videos

| Permiso | Qué mostrar | Cómo se cubre |
|---|---|---|
| `whatsapp_business_messaging` | Un mensaje enviado desde la app y recibido en WhatsApp | RF-15: responder desde el panel y mostrar el mensaje en el celular |
| `whatsapp_business_management` | Crear una plantilla | Desde la vista de templates del bot. Meta también acepta grabarlo desde WhatsApp Manager, así que esa es la alternativa si la vista no está lista a tiempo |

**Mostrar la app propia en el primer video:** Meta se contradice. Una página acepta como alternativa grabar el script cURL de API Setup, pero la [guía de App Review](https://developers.facebook.com/documentation/business-messaging/whatsapp/solution-providers/app-review) dice que el cURL no reemplaza mostrar la app. Grabar la app evita ese riesgo.

### Pendientes en el panel de Meta

Se usa la app actual, y su solicitud de revisión **todavía no se envió**.

- **Permisos de la solicitud:** volver a agregar `whatsapp_business_management`, que se había quitado. No agregar `business_management`, porque Botear no lo usa.
- **Nombre de la app:** hoy se llama "Rizzo Propiedades". Conviene definirlo antes de enviarla, porque probablemente los clientes lo vean al conectarse (decisión abierta 1).
- **Descripciones y videos:** tienen que corresponder a Botear, que es lo que se va a mostrar.

### Embedded Signup queda para después

Meta no lo exige para convertirse en Tech Provider: es el paso siguiente, para sumar clientes. Mientras tanto, el bot se conecta cargando a mano los datos del WABA propio.

## 10. Alcance

**Incluye:** RF-01 a RF-24.

**No incluye:**
- Embedded Signup, coexistence y webhooks de sincronización (`history`, `smb_app_state_sync`, `smb_message_echoes`).
- Enviar templates desde una conversación (se gestionan, pero todavía no se envían), campañas, multimedia y templates de autenticación o con encabezado multimedia.
- Inteligencia artificial, RAG y agentes.
- El envío real por Telegram y Slack: el frontend ya los ofrece, pero faltan sus `sender` (sección 4.4b).
- Facturación, recuperación de contraseña por correo y versionado de flujos.

## 11. Código reutilizable del bot de Rizzo

**Conclusión: se aprovecha la conexión con Meta, no la arquitectura.** El código se copia y se adapta; el bot de Rizzo no se modifica y los dos proyectos no comparten paquetes.

Rutas relativas a `bot/src/modules/whatsapp/`:

| Archivo | Qué se toma | Qué cambia |
|---|---|---|
| `infrastructure/meta-cloud-api.adapter.ts` | Verificación, firma, envío de texto, manejo de errores y tiempo límite | Sin NestJS. Las credenciales llegan por bot, no de un único entorno. Firma con Web Crypto en lugar de `node:crypto` |
| `infrastructure/meta-webhook.controller.ts` | Orden de validación y respuestas | Pasa a rutas de Hono, leyendo el cuerpo crudo antes de interpretarlo |
| `infrastructure/meta-webhook-event.extractor.ts` | Recorrido del webhook y claves de cada evento | Sin los ecos de coexistence |
| `domain/meta-inbound-event.normalizer.ts` | Tipos y normalización de mensajes y estados | Tipos propios en lugar de los de Prisma, y sin los ecos de coexistence |
| `domain/whatsapp-errors.ts` | Errores de la API de Meta | Sin los errores de procesamiento del worker |
| `domain/whatsapp-message-limits.ts` | Límite de texto | Sin cambios relevantes |
| Pruebas `.spec.ts` del adaptador, el controlador, el extractor y el normalizador | Casos de firma, webhooks y normalización | Se adaptan a la nueva estructura |

**Queda afuera:**
- **Arquitectura de dos procesos:** `message-worker.ts`, el inbox en Prisma y los casos de uso `process-webhook`, `process-inbound-message` y `send-outbound-message`.
- **Coexistence y envío de plantillas:** quedan disponibles para copiar cuando entren en el alcance.
- **Motor de flujos:** el de Rizzo está definido para un único árbol en código, y Botear necesita flujos creados por cada usuario.
- **Mensajes interactivos:** el adaptador ya tiene botones y listas, así que sumarlos después sería un cambio chico.

## 12. Plan de trabajo

1. **Base:** Hono, SQLite, migraciones, arranque con `npm start`, cuentas con sesión y un primer despliegue. Si se despliega en Cloudflare, se mide la CPU del inicio de sesión (sección 4.5).
2. **Flujos:** motor, validación, API y flujos de ejemplo, con pruebas.
3. **Frontend de flujos:** editor y chat integrado.
4. **Organización, equipo, roles y permisos.**
5. **Bots y `sender/meta`:** adaptar el código de Rizzo, conexión manual, webhook y envío, probado con el número propio.
6. **Bandeja:** quién atiende, asignación y respuesta manual.
7. **Llamadas a APIs:** conexiones, nodo `api` y reglas de seguridad.
8. **Templates:** vista por bot contra la API de Meta.
9. **Publicación:** README de instalación y guía de despliegue.
10. **Preparar la revisión:** política de privacidad, ícono, categoría, descripciones y videos.
11. **Enviar el App Review**, desde la instalación propia.

## 13. Decisiones abiertas

Cada una tiene un valor por defecto, que se aplica salvo que se decida otra cosa.

| # | Pregunta | Valor por defecto | Por qué importa |
|---|---|---|---|
| 1 | ¿Se cambia el nombre de la app antes de la revisión? | Sí, a Botear | Es el nombre que probablemente vean los clientes al conectarse |

## 14. Fuentes

- [Meta: Become a Tech Provider](https://developers.facebook.com/documentation/business-messaging/whatsapp/solution-providers/get-started-for-tech-providers)
- [Meta: WhatsApp App Review](https://developers.facebook.com/documentation/business-messaging/whatsapp/solution-providers/app-review)
- [Meta: Webhook overrides](https://developers.facebook.com/documentation/business-messaging/whatsapp/webhooks/override)
- [Cloudflare: límites de Workers](https://developers.cloudflare.com/workers/platform/limits/)
- [Cloudflare: Rust en Workers](https://developers.cloudflare.com/workers/languages/rust/)
- [Cloudflare: API de D1 para Workers](https://developers.cloudflare.com/d1/worker-api/)
- [Cloudflare: desarrollo local con D1](https://developers.cloudflare.com/d1/best-practices/local-development/)
- [Hono en Node.js](https://hono.dev/docs/getting-started/nodejs)
- [PocketBase: Going to production](https://pocketbase.io/docs/going-to-production/)
- [cloudflare/workers-rs](https://github.com/cloudflare/workers-rs)
- [syumai/workers-go](https://github.com/syumai/workers-go)

