# Botear: PRD

- **Estado:** borrador para revisión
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
| Organización | Una por instalación, con roles y permisos | Pendiente: ver pregunta P1 | Abierto |
| Primer servicio | WhatsApp (Meta) | Telegram primero, WhatsApp después | Ver pregunta P2 |
| IA | No existe | LLM y clasificador opcionales | Nuevo |

## 3. Usuarios

- **Visitante:** sin cuenta. Crea, prueba y descarga flujos en el navegador.
- **Usuario:** con cuenta. Guarda flujos, crea y administra bots.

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
| `users` | Cuentas, sesiones y perfil | `users` |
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
- Autenticación: se propone usar Supabase Auth para credenciales y que `users` guarde el perfil. Los servicios validan el JWT. Ver P3.
- Los secretos (tokens de bots, claves de APIs y de LLM) se guardan cifrados. La clave de cifrado nunca está en la base.
- Si más adelante hace falta separar físicamente la base de algún servicio, el límite por schema lo permite sin cambiar el código.

## 7. Requisitos no funcionales

- **Seguridad:** secretos cifrados y ocultos en la interfaz y los registros; validación de la firma de webhooks; protección SSRF en `integrations`; límites de tamaño y de tiempo.
- **Privacidad:** el contenido de las conversaciones solo se envía a un LLM si el usuario lo conectó, y el flujo lo indica en el nodo.
- **Pruebas:** cada servicio con pruebas propias y pruebas de contrato. El motor de flujos con pruebas unitarias (ya hay una base en el frontend).
- **Desarrollo local:** un comando levanta Supabase y los servicios (`docker compose`). Un README explica los pasos.
- **Observabilidad:** registros estructurados con un id de correlación entre servicios.

## 8. Fases (cada una es un conjunto de issues)

1. **Base:** estructura del repositorio, Supabase local, `docker compose`, CI, contratos y convenciones (incluye el archivo con la información del proyecto que hoy falta, para que los agentes se orienten).
2. **Flujos sin cuenta:** el formato JSON versionado, el editor, la validación y la descarga e importación (H1 a H4). Sale del frontend existente.
3. **Cuentas y flujos guardados:** `users`, `flows`, `gateway` y el frontend conectado (H5 a H7).
4. **Bots y Telegram:** `bots`, `conversations`, `engine`, `connector-telegram` (H8 a H12).
5. **APIs externas:** `integrations` (H15).
6. **IA:** `ai` con el LLM y el clasificador (H13 y H14).
7. **WhatsApp**, si se confirma.

## 9. Fuera de alcance por ahora

Equipos, roles y permisos, bandeja con asesores humanos, templates de WhatsApp, facturación, despliegue en producción.
Lo que ya existe en el frontend sobre eso queda sin conectar hasta decidir P1.

## 10. Preguntas abiertas

- **P1.** ¿Se mantienen organizaciones, roles y bandeja de asesores del frontend actual, o se simplifica a un usuario con sus bots?
- **P2.** ¿Qué servicio va primero: Telegram o WhatsApp (Meta)? `PROYECTO.md` apunta a WhatsApp por el App Review.
- **P3.** ¿Supabase Auth para las credenciales, o `users` implementa su propia autenticación?
- **P4.** ¿Lenguaje de los servicios? Se propone TypeScript, para compartir tipos con el frontend y reutilizar el motor.
- **P5.** ¿Qué proveedores de LLM se soportan primero?
- **P6.** ¿El proyecto sigue siendo público y autoalojado, o hay una instancia central con cuentas?
