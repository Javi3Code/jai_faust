# Mapa de vocabulario — dialectos externos frente a los nombres de faust

Registro humano de `odd/tasks/faust-ontological-synergy.md` (S6), 2026-12-18. Es **prosa de
mapeo**: no añade ningún campo al manifiesto, no cambia ningún comportamiento del binario, no
añade ninguna dependencia y no afirma que faust adopte ninguno de estos dialectos. Los nombres
de la columna «Nombre en faust» son nombres que el binario ya sirve hoy en
`faust schema --json`; `internal/cli/vocabulary_map_test.go` los comprueba contra ese documento.

Dialectos comparados (fuentes según `docs/ai/AGENT-ENV.md` §2, etiqueta **documented**): Common
Agent Specification v0.44.1 §12 (5 dic 2026), Microsoft APM con `apm.yml` / `apm.lock.yaml`
(10-15 dic 2026) y `AGENTS.md` bajo la AAIF (abril 2026, propuesta de alcance por ruta abierta).
Los nombres de faust están **verified** contra `faust schema --json` de este árbol.

## Tabla de equivalencias

| Dialecto externo | Concepto del dialecto | Nombre en faust | Qué significa en faust |
| --- | --- | --- | --- |
| Common Agent Specification v0.44.1 §12 | `ceilings[]` — techos declarados por el repositorio | `tools` (`tools.allowed`, `tools.denied`) | Listón declarativo: qué herramientas sanciona el repo, con `why`, `cost` y `when`. Se lee, nunca se ejecuta ni se resuelve a la ruta de un binario; no impone un techo de ejecución. |
| Common Agent Specification v0.44.1 §12 | `job_seconds` — presupuesto de tiempo de un trabajo | `commands` | Cada comando declara su propio `timeout_s` (por defecto 600 s) y `max_output_bytes`; faust no declara un límite por trabajo ni lo hace cumplir en tiempo de ejecución. |
| Microsoft APM | `apm.yml` — manifiesto que compila skills, plugins y MCP en varios harnesses | `tooling` (`tooling.mcp`, `tooling.skills`, `tooling.subagents`, `tooling.permissions`, `tooling.model`) | Peticiones de capacidad del repo: el manifiesto pide, la máquina concede. Cada capacidad necesita huella, entrada de `faust.lock` y una concesión en `grants.yml` antes de activarse (`capability_not_granted`, exit 5). faust no instala nada en ningún harness. |
| Microsoft APM | `apm.yml` — allowlist de herramientas y comprobaciones de verificación | `verification` (`verification.checks`) | `verification.checks` son comprobaciones de estado ligeras; `faust baseline` y `faust delta` las miden solo tras la concesión `checks/declared`, y leerlas nunca las ejecuta. |
| Microsoft APM | `apm.lock.yaml` — lockfile de identidades resueltas | `suite plan` (`suite lock`) | `faust.lock` sigue siendo una petición, no una concesión. `suite plan` sirve lo declarado frente a lo concedido y lo bloqueado; `suite lock` regenera el lockfile; conceder es siempre un acto humano. |
| AAIF | `AGENTS.md` — archivo de instrucciones del repositorio | `show --agents-md` | Bloque de entrega para `AGENTS.md` en dos modos: `compiled` (la copia, por defecto) y `pointer` (nombra el contrato y los comandos que lo expanden, sin copia que se pudra). `init --agents-md` instala el mismo bloque de forma atómica e idempotente y nunca instala una orden de `grant`. |
| AAIF | `AGENTS.md` sin copia — leer el contrato al aterrizar | `schema --json`, `show --task` | `schema --json` sirve el contrato entero (árbol de comandos, códigos de salida y de error, JSON Schema de `faust.yml`) sin leer un manifiesto; `show --task "<tarea>"` devuelve la rebanada medida bajo el presupuesto de tokens de la ruta. |

## Qué no adopta faust

- **Los campos de límite de H2 (`ceilings[]` y `job_seconds`) como campos del manifiesto.** No
  existen en `faust.yml`; añadirlos exigiría una revisión formal de SPEC con huella y concesión
  (patrón `checks/declared`). Hoy un manifiesto que los declare falla con `unknown_field` y
  exit 2. El mapeo de arriba es a los nombres que ya existen, no a campos futuros.
- **La auto-concesión.** El repositorio nunca se concede nada: ni confianza al primer uso, ni
  concesión automática en `scan` o `validate`, ni escritura en la configuración de otro harness.
  Sin una concesión de la máquina cuya huella coincida, la activación sale con código 5
  `capability_not_granted`; `grant --propose` deja una propuesta pendiente y solo el dueño
  concede.
- **El comportamiento de loader.** faust no carga capacidades en una sesión, no inyecta
  servidores MCP, no instala skills ni subagentes y no muta la configuración de otro harness:
  declara lo que existe, lo marca con huella y dicta veredictos deterministas. El harness carga;
  sin daemon, sin vigilante y sin intérprete en tiempo de ejecución.

## Nota de mantenimiento

La columna «Nombre en faust» es la única que se comprueba por máquina
(`internal/cli/vocabulary_map_test.go`): cada nombre encomillado debe resolver a una propiedad
del JSON Schema de `faust.yml`, a un nombre de comando o a una bandera de ese comando en
`faust schema --json`. Renombrar un campo o un comando obliga a actualizar esta tabla en el
mismo cambio.
