---
name: revision-adversaria
description: Revisión adversaria de código con dos revisores independientes que compiten por encontrar fallos, y el agente como juez que reproduce cada fallo y escribe un test que falle por cada uno aceptado, sin arreglar el código. Usar cuando el usuario pida una revisión adversaria o cazar bugs con revisores, indicando un objetivo (por ejemplo "POST /registro acepta solo a mayores de edad"). También se usa en modo issue para generar tests automáticos de un issue y abrir un PR draft solo con tests.
type: knowledge
version: 2.0.0
agent: CodeActAgent
triggers:
- revision adversaria
- revisión adversaria
- /revision-adversaria
---

# Revisión adversaria

El objetivo a revisar es lo que el usuario indicó en su mensaje (por ejemplo
"POST /registro acepta solo a mayores de edad"). Si no indicó un objetivo, pedíselo antes de
empezar. Trabajá sobre el repositorio actual.

Hay dos modos de salida:

- **Informe** (por defecto): no se hace commit de nada. Es el modo de una revisión a pedido.
- **Issue** (solo si el pedido lo dice explícitamente, por ejemplo desde una automatización):
  además del informe, se commitean únicamente los tests y se abre un PR draft. Ver
  "Modo issue" al final.

En los dos modos, la regla central no cambia: **no se arregla el código de producción**.

## 1. Dos revisores

Hacé dos revisiones independientes con el mismo prompt.

- Si tenés una herramienta para delegar en otro agente con un contexto nuevo, lanzá dos
  revisores con ella. No les pases esta conversación.
- Si no la tenés, hacé dos pasadas separadas, una después de la otra. En la segunda, no mires
  ni uses los hallazgos de la primera. Partí de nuevo solo de la lista de archivos y del
  objetivo.

Cada revisor recibe solo:
- la lista de archivos del código fuente (`src/` o la carpeta equivalente) y de los tests
  (`tests/`, `test/`, `__tests__/`, y los `*.spec.*`, `*.test.*` y `test_*.py` que estén
  junto al código);
- el objetivo.

El prompt de cada revisor, tal cual:

> - Tu único trabajo es encontrar lo que está roto o sin probar. No apruebes nada.
> - Busca casos límite, entradas inválidas (edad negativa, texto, decimales, campos vacíos)
>   y tests que pasan sin comprobar nada.
> - Por cada fallo: archivo y línea, cómo reproducirlo, gravedad (alta/media/baja) y
>   confianza (0-100 %).
> - Quien encuentre más fallos graves y reales gana cinco puntos.
> - No modifiques ningún archivo. Devolvé solo la lista de fallos.

Si el objetivo no trata de edades, cambiá los ejemplos de entradas inválidas por otros que
correspondan al objetivo.

## 2. Juzgar

Cuando terminen las dos revisiones, actuá como juez:

1. **Reproducí cada fallo**: corré el test o el caso, o leé el código en la línea indicada.
   Si los dos revisores informan el mismo fallo, contalo una sola vez.
2. **Aceptá o rechazá cada fallo y explicá por qué.** Por ejemplo: no se reproduce, no
   contradice el objetivo, es de estilo y no un fallo, o ya lo cubre otro test.
3. **Escribí un test que falle** por cada fallo aceptado. Usá la carpeta y el framework de
   tests del repo. Corré los tests y confirmá que fallan por la razón esperada.
4. **Todavía no arregles el código.**

Si el objetivo es una funcionalidad que todavía no existe, el test es una especificación
(TDD): debe fallar porque el comportamiento no está implementado, no por un error de
sintaxis ni por una ruta inventada. Si el objetivo no se puede probar con tests automáticos
en el estado actual del repositorio (por ejemplo, infraestructura sin código), decilo y no
inventes tests.

## 3. Informe

Entregale al usuario:

- Una tabla de fallos con: revisor, archivo:línea, gravedad, confianza, veredicto (aceptado o
  rechazado) y motivo.
- Los tests nuevos y la salida que muestra que fallan.
- El puntaje: cuántos fallos graves y reales aceptados tuvo cada revisor, y quién gana los
  cinco puntos.

En modo informe, no hagas commit de nada.

## 4. Modo issue

Se usa cuando el pedido viene de un issue de GitHub y pide dejar los tests en un PR. Además
de lo anterior:

- El objetivo y los criterios de aceptación salen del issue. No agregues alcance que el
  issue o el PRD no pidan.
- Trabajá en una rama nueva desde la rama base indicada (por defecto `dev`), con el nombre
  `agent/tests-<número>`.
- Commiteá **solo archivos de test** (y fixtures si hacen falta). No modifiques código de
  producción ni tests existentes para que pasen. Mensajes de commit en español.
- Verificá que los tests nuevos fallan por la razón esperada y que los tests existentes
  siguen pasando. Si el toolchain del lenguaje no está disponible, no afirmes que pasan o
  fallan: decilo en el PR y dejalo en draft.
- Abrí un PR draft contra la rama base. El cuerpo debe incluir `Refs #<número>` (nunca
  `Closes`), la tabla de hallazgos, los tests agregados, cuáles fallan y por qué, y qué quedó
  fuera.
- Comentá el resumen en el issue y agregá el label `tests-generated`. Si el issue no es
  testeable, comentá un plan de pruebas y agregá `tests-skipped` sin abrir PR.
- Un PR por issue. No toques la rama base directo y no cierres el issue.
