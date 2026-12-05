# faust — contrato, skill maestra y rebranding

Reemplazo de `my_workspaces.sh`: de launcher humano a contrato de workspace consumible por agentes.
Docs-first: T1 fija el contrato; T2+ lo implementan. Branch: `feat/faust`.

## Specs

- **S1** — "generemos SPEC y skill maestra con la direccion a tomar"
- **S2** — "rename y rebranding"
- **S3** — "mejora absoluta de nuestro tool"
- **S4** — "quiza migrando a tecnologías más adecuadas para hoy día y compatibles"
- **S5** — "pacto del ai-agent del diablo, pero en ingles"
- **S6** — "como expander de ai tool suite a cargar?" (dirección aceptada: expander de capacidades, no loader con daemon)

## Tasks

- **T1** — docs: `SPEC.md` + `skills/faust/SKILL.md` + `MIGRATION.md` + `README.md` puntero | S1 S2 S3 S5 | commit: `feat: seed the faust contract`
- **T2** — módulo Go + `faust validate|ls --json|show --json` leyendo `ws.yml` (v1: contrato) | S1 S4 | —
- **T3** — `faust scan` + índice central + `faust init` (v1: entrada humana) | S1 S3 | —
- **T4** — `faust up|down|status`: supervisor de services con readiness y log (v2) | S3 | —
- **T5** — `faust guard`: deny_paths / deny_commands para pre-commit y pre-push (v2) | S3 | —
- **T6** — `faust suite plan|apply|check` + lockfile de capacidades (v3: expander) | S6 | —
- **T7** — grants locales + `faust grant`: el repo pide, la máquina concede (v4) | S6 | —
- **T8** — `faust mcp`: el índice como tools MCP | S6 | —
- **T9** — tests, CI cross-compile macOS/Linux, release | S4 | —

## Log

- **L1** — "https://github.com/Javi3Code/dotfiles.git / clona en este dir"
- **L2** — "syync witrh remote"
- **L3** — "analiza este repo antiguo que hicimos"
- **L4** — "En tiempos de agent AI a que tendria sentido adaptar esto como herramienta agentic"
- **L5** — "PEro ademas tiene evolucion? tiene sentido como algo mas que su naturaleza de cara a ser usado por agent? como expander de ai tool suite a cargar?"
- **L6** — "Vale, generemos SPEC y skill maestra con la direccion a tomar y rename y rebranding y mejora absoluta de nuestro tool / quiza migrando a tecnologías más adecuadas para hoy día y compatibles"
- **L7** — "pacto del ai-agent del diablo, pero en ingles" → nombre: **faust**. Alias de comando `ws` para memoria muscular.
- **L8** — evidencia y decisiones de diseño aceptadas:
  - El estado del repo viejo se auditó: 12 hallazgos (3 con capacidad de destruir config o borrar archivos). Nada de eso se reimplementa.
  - Se conserva: validar-antes-de-escribir, schema separado de invariantes, config personal fuera del repo, docs generadas desde el código.
  - Go: binario estático por plataforma, sin runtime, apto para macOS y Linux (S4). Deps: `gopkg.in/yaml.v3` y un SDK MCP. "Cero deps" pasa a ser cero deps de *runtime*.
  - El manifest vive en el repo objetivo y se commitea; el índice central es cache reconstruible y desechable.
  - Núcleo no interactivo: flags y `--json` siempre; los prompts son un wrapper opcional (un agente no puede manejar prompts).
  - Sin `envsubst`: rutas literales o `${VAR}` de una whitelist declarada. El archivo es dato, no expresión.
  - Escrituras atómicas: tmp + validación + `mv`. Nunca dos escrituras sobre el original.
  - Exit codes estables 0..5 y `--dry-run` en toda operación con efectos. Idempotencia obligatoria.
  - Confianza: el repo pide capacidades, la máquina concede en `~/.config/faust/grants.yml` (nunca commiteado), con detección de drift y lockfile.
  - No-objetivos: daemon propio, marketplace de skills, orquestador de agentes, y reimplementar `¡cleandw`, `¡zZmv`, `¡open` o los git utils.
- **L9** — "desincronizaremos del repo de github y arrancaremos de 0 con rename de repo y git como nuevo proyecto, en este mismo dir renombrado"
  - Ejecutado: dir `dotfiles` → `faust`; `.git` viejo borrado; repo nuevo en `main` sin `origin`; legado eliminado (`my_*.sh`, `_hide.sh`, `*_completions/`, `resources/`, `README_MY_WORKSPACE_TOOL.md`). La historia vieja sigue intacta en `Javi3Code/dotfiles` en GitHub.
  - `MIGRATION.md` queda como único registro del tool viejo: autocontenido, cita el código viejo inline.
  - Go es dependencia de build, no de runtime: cierra la tensión entre S4 y el "cero deps" previo.
  - Un manifest por repo (no array global). El índice de máquina es cache desechable; la unicidad de `name`/`short` se valida a nivel índice.
  - `guard` es advisory por diseño (match de prefijo sobre la línea de comando normalizada); la frontera real de seguridad es el grant.
