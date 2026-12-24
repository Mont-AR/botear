# Botear: PRD

- **Estado:** borrador con las decisiones de producto ya confirmadas (sección 2)
- **Reemplaza en parte a:** `PROYECTO.md` (ver sección 2)

## 1. Resumen

Botear es una plataforma para crear **flujos deterministas** (grafos de conversación) y conectarlos a **bots** en servicios de mensajería. El flujo manda: las respuestas son predecibles. Opcionalmente, un bot puede sumar **interpretación general**: un LLM para respuestas más naturales o un clasificador (por ejemplo JEV) para elegir la opción correcta a partir de texto libre.

Principios:
- Determinista por defecto. La IA es opcional y se activa por nodo y por bot.
- Sin monolito: cada servicio hace una sola cosa y es dueño de su schema.
- Se puede usar sin cuenta (crear y descargar flujos) y se gana poder con cuenta (guardar, bots, conexiones).

## 2. Decisiones que cambian respecto de `PROYECTO.md`

`PROYECTO.md` describe un único proceso, SQLite, una organización por instalación y sin Docker. Este PRD pide otra cosa. Hay que confirmar cada punto antes de implementar.

| Tema | `PROYECTO.md` | Este PRD | Acción |
|---|---|---|---|
| Arquitectura | Un proceso, carpetas de código | Varios servicios independientes | Reemplaza la sección 3 y 4.1 |
| Base de datos | SQLite o D1 | PostgreSQL (Supabase local en Docker), un schema por servicio | Reemplaza 4.3 y 6; el SQL se reescribe |
| Instalación | Sin Docker | Docker obligatorio en desarrollo | Reemplaza RF-18 |
| Registro | Solo por invitación, sin registro abierto | El usuario crea su propia cuenta | Reemplaza RF-01 y RF-02 |
| Organización | Una por instalación, con roles y permisos | Se mantienen organizaciones, roles y permisos. Como puede haber instancia en la nube, una instalación admite varias organizaciones | Ajustar 6 y RF-01 |
| Primer servicio | WhatsApp (Meta) | Telegram primero, WhatsApp después | Confirmado |
| Lenguaje | TypeScript | Go en todos los servicios; el frontend sigue en Svelte | Reemplaza la sección 5 |
| Distribución | Local, un usuario por instalación | Público y autoalojado, con usuarios locales o en la nube, como ComfyUI. Por ahora, todo el desarrollo es local | Reemplaza 4.3 |
| IA | No existe | LLM y clasificador opcionales | Nuevo |

## 3. Usuarios

- **Visitante:** sin cuenta. Crea, prueba y descarga flujos en el navegador.
- **Usuario:** con cuenta. Guarda flujos, crea y administra bots.
- **Dueño de organización:** crea la organización, invita miembros y define roles y permisos, como describe `PROYECTO.md` (secciones 2 y 6).

## 4. Historias de usuario

Cada historia tiene criterios de aceptación verificables.

### Flujos
- **H1. Crear un flujo sin lógica.** Un visitante arma un flujo de mensajes y opciones sin condiciones ni código.
  - Puede agregar, mover, conectar y borrar nodos.
  - Un flujo inválido (sin inicio, nodo inalcanzable, opción sin destino) muestra el problema.
- **H2. Descargar el flujo en JSON sin login.**
  - El botón de descarga funciona sin cuenta.
  - La exportación se hace en el navegador y no requiere ningún servicio.
  - Se puede volver a importar el mismo archivo y queda idéntico.
- **H3. El flujo es un grafo.**
  - Nodos y aristas, con un nodo de inicio.
  - El formato JSON tiene versión (`schemaVersion`) y está documentado.
  - Se admiten ciclos (por ejemplo volver al menú).
- **H4. Probar el chat simulado.**
  - Un chat integrado ejecuta el flujo con el mismo motor que un bot real.
  - No envía nada a ningún servicio externo ni llama a APIs reales (usa respuestas de ejemplo).

### Cuentas
- **H5. Crear una cuenta.** Registro con correo y contraseña, inicio y cierre de sesión.
- **H6. Guardar flujos.** Un usuario con cuenta guarda, lista, edita, duplica y elimina sus flujos. Solo ve los suyos.
- **H5b. Organizaciones.** Al crear una cuenta se crea una organización de la que el usuario es dueño. Los flujos, bots y conexiones pertenecen a la organización. El dueño invita miembros y asigna roles (Owner, Admin y Agent de inicio), con las reglas de permisos de `PROYECTO.md`. Todo se valida en el backend.
- **H7. Importar al iniciar sesión.** Un flujo creado como visitante puede guardarse en la cuenta sin perderlo.

### Bots
- **H8. Crear un bot.** Un bot tiene nombre y un servicio (por ejemplo Telegram), que se elige al crearlo y no cambia.
- **H9. Conectar el bot a un flujo.** Un bot tiene un solo flujo conectado. Un flujo en uso por un bot no se puede eliminar.
- **H10. Conectar el bot a un servicio.** El usuario carga las credenciales del servicio. Los secretos se guardan cifrados y nunca se muestran de nuevo.
- **H11. Administrar el bot.** Pausar y reanudar, editar nombre, flujo y credenciales, eliminar.
- **H12. El bot responde.** Un mensaje real en Telegram recibe la respuesta que define el flujo.

### Interpretación general
- **H13. Nodo de IA con LLM.** El usuario conecta un proveedor de LLM al bot y agrega un nodo que redacta la respuesta de forma más natural, dentro de los límites que define el nodo.
  - Si el LLM falla o tarda demasiado, el flujo sigue por una salida de error definida.
- **H14. Clasificador de selección.** El usuario conecta un clasificador (por ejemplo JEV). Un nodo toma texto libre del contacto y elige una de las opciones del flujo.
  - Si la confianza está por debajo de un umbral, el flujo repite la pregunta o sigue por una salida alternativa.
- **H15. APIs externas.** El usuario registra una conexión a una API y un nodo obtiene opciones desde ella.
  - La URL base y el secreto viven en la conexión, no en el flujo.
  - Protección contra pedidos a direcciones privadas, con tiempo y tamaño máximos.

## 5. Arquitectura

Cada servicio tiene su código, su despliegue y su **schema propio** en PostgreSQL. Ningún servicio lee ni escribe el schema de otro, ni hay claves foráneas entre schemas: se referencian por id. Cada servicio se conecta con un rol de base de datos que solo accede a su schema.

| Servicio | Responsabilidad | Schema |
|---|---|---|
| `gateway` | Punto de entrada. Valida el token y enruta | no tiene |
| `users` | Perfil, organizaciones, miembros, roles y permisos. Las credenciales las maneja Supabase Auth | `users` |
| `flows` | Guarda, valida y versiona flujos. Valida el formato | `flows` |
| `bots` | Bots, su servicio, su flujo, su estado y credenciales cifradas | `bots` |
| `engine` | Ejecuta flujos: calcula la respuesta a un mensaje. Sin acceso a servicios externos de mensajería | `engine` |
| `conversations` | Conversaciones y mensajes, y estado de cada una | `conversations` |
| `connector-telegram` | Webhook y envío de Telegram. No conoce flujos ni usuarios | `connector_telegram` |
| `connector-whatsapp` | Lo mismo para WhatsApp (fase posterior) | `connector_whatsapp` |
| `integrations` | Conexiones a APIs externas y llamadas seguras | `integrations` |
| `ai` | Adaptadores de LLM y de clasificadores (JEV y otros) | `ai` |
| `frontend` | Interfaz. Sin lógica de negocio | no tiene |

**Recorrido de un mensaje real:**
1. Telegram llama al webhook de `connector-telegram`, que valida el origen y normaliza el evento.
2. El conector pide a `conversations` registrar el mensaje y obtener el estado de la conversación.
3. `conversations` pide a `engine` la respuesta con el flujo y el nodo actual. `engine` llama a `integrations` o `ai` cuando el nodo lo requiere.
4. El conector envía la respuesta y `conversations` guarda el nuevo estado.

**Reglas:**
- Los conectores nunca importan lógica de flujos. Agregar un servicio de mensajería es agregar un conector con la misma interfaz.
- El chat simulado usa `engine` sin pasar por ningún conector y sin guardar estado.
- Los servicios se comunican por HTTP con contratos escritos (OpenAPI). Los contratos viven en `contracts/` y se prueban.
- La descarga de JSON no depende de ningún servicio.

## 6. Base de datos

- Desarrollo: **Supabase local** con Docker (`supabase start`). Un solo PostgreSQL con un schema por servicio.
- Cada servicio trae sus migraciones, y las aplica solo sobre su schema.
- Autenticación: **Supabase Auth** maneja credenciales y sesiones. `users` guarda perfil, organizaciones y roles. Cada servicio Go valida el JWT y recibe el `org_id` y el usuario; los permisos se consultan a `users`.
- Toda tabla de negocio lleva `org_id`, y cada consulta filtra por él.
- Los secretos (tokens de bots, claves de APIs y de LLM) se guardan cifrados. La clave de cifrado nunca está en la base.
- Si más adelante hace falta separar físicamente la base de algún servicio, el límite por schema lo permite sin cambiar el código.

## 6b. Lenguaje y herramientas

- **Servicios: Go**, con un módulo por servicio y la biblioteca estándar (`net/http`) o un router mínimo. SQL directo con `pgx` y migraciones con una herramienta como `goose`. Sin ORM.
- **Frontend: Svelte 5**, ya existente. La exportación e importación de flujos y el chat sin cuenta no necesitan lógica en el navegador más allá de validar el JSON.
- **Motor de flujos:** se reescribe en Go dentro de `engine`, usando como especificación las pruebas del motor actual en TypeScript (`frontend/src/lib/mock/engine.test.ts`). El chat simulado llama a `engine` por la API, como ya dice `PROYECTO.md`.
- **Contratos:** OpenAPI por servicio. El cliente TypeScript del frontend se genera desde ahí.
- **Salvedad:** si alguna biblioteca necesaria (por ejemplo el cliente de un clasificador) no tiene SDK en Go, se usa su API HTTP.

## 7. Requisitos no funcionales

- **Seguridad:** secretos cifrados y ocultos en la interfaz y los registros; validación de la firma de webhooks; protección SSRF en `integrations`; límites de tamaño y de tiempo.
- **Privacidad:** el contenido de las conversaciones solo se envía a un LLM si el usuario lo conectó, y el flujo lo indica en el nodo.
- **Pruebas:** cada servicio con pruebas propias y pruebas de contrato. El motor de flujos con pruebas unitarias (ya hay una base en el frontend).
- **Desarrollo local:** un comando levanta Supabase y los servicios (`docker compose`). Un README explica los pasos. Por ahora no se despliega nada en la nube; el diseño no debe impedirlo (configuración por variables de entorno, sin rutas locales fijas).
- **Observabilidad:** registros estructurados con un id de correlación entre servicios.

## 8. Fases (cada una es un conjunto de issues)

1. **Base:** estructura del repositorio, Supabase local, `docker compose`, CI, contratos y convenciones (incluye el archivo con la información del proyecto que hoy falta, para que los agentes se orienten).
2. **Flujos sin cuenta:** el formato JSON versionado, el editor, la validación y la descarga e importación (H1 a H4). Sale del frontend existente.
3. **Cuentas, organizaciones y flujos guardados:** `users` (con roles y permisos), `flows`, `gateway` y el frontend conectado (H5 a H7).
4. **Bots y Telegram (primer servicio):** `bots`, `conversations`, `engine`, `connector-telegram` (H8 a H12).
5. **APIs externas:** `integrations` (H15).
6. **IA:** `ai` con el LLM y el clasificador (H13 y H14).
7. **WhatsApp** (`connector-whatsapp`), después de Telegram.

## 9. Fuera de alcance por ahora

Templates de WhatsApp, facturación y planes, despliegue en producción y en la nube.
La bandeja con asesores humanos del frontend actual queda para una fase posterior; roles y permisos de organización sí entran (fase 3).

## 10. Modos de uso

- **Usuario local:** en una instalación local no hay invitaciones ni registro abierto. Solo se crea el usuario que usa el servicio, que es dueño de su organización. Sin correo obligatorio.
- **Nube:** el mismo código con otra configuración. Registro abierto, varias organizaciones y miembros por invitación.
- El modo se elige por configuración (`BOTEAR_MODE=local|cloud`), no por código distinto.
- **Decisión del 12/12/2026:** organizaciones y equipos (miembros, roles y permisos) pasan a la versión en la nube, en el repositorio `Mont-AR/botear-cloud`. Botear local es para una sola persona: sin pantallas de equipo ni roles, y "Organización" pasa a "Ajustes" (nombre del negocio y zona horaria). `org_id` sigue en la base como clave interna para compartir el esquema con la nube. Esta decisión reemplaza lo dicho sobre roles y permisos en las secciones 3, 4 y 9 para la versión local.
- **Decisión del 23/12/2026:** las dos versiones usan el mismo código, que vive acá. Este repositorio tiene todo lo común, incluidos el control de permisos, los límites del gateway y el OAuth del MCP. `Mont-AR/botear-cloud` tiene solo su servicio de cuentas (registro, equipos, administración de roles), sus pantallas y su despliegue, e incluye este repositorio como submódulo. Los contratos entre las dos partes son `contracts/accounts/v1.md` (backend) y `frontend/src/edition/types.ts` (interfaz). La versión local no cambia para quien la usa: sigue siendo para una sola persona.

## 11. Preguntas abiertas

- **P5.** ¿Qué proveedores de LLM se soportan primero?

Resueltas: organizaciones (se mantienen), Telegram primero, Supabase Auth, Go, proyecto público y autoalojado, y modos local y nube (sección 10).
