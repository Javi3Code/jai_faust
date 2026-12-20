# AUDIT-READINESS — kit de preparación para una auditoría de seguridad externa

Estado: **kit de preparación**. Este documento NO es una auditoría, NO es una
certificación y NO declara que ninguna auditoría se haya realizado. Prepara el
terreno para una auditoría externa de seguridad que aún no ha ocurrido: define
qué debe cubrir, con qué preguntas y con qué comandos reproducibles produce
evidencia. Deriva del ítem abierto «An external security audit» de `README.md`
(publicado); el registro de tareas ODD interno del que traza su origen es
local y no forma parte del repositorio publicado.

Referencia canónica: `docs/ai/SPEC.md` es el contrato técnico canónico, en
inglés; este kit — y la auto-auditoría interna en
`docs/ai/INTERNAL-AUDIT.md` — son resúmenes en español que nunca lo sustituyen
ni lo modifican: ante cualquier discrepancia, manda el SPEC. Otras referencias:
`SECURITY.md` (modelo de amenazas), `bench/results.md` (mediciones
comprometidas).

---

## 1. Alcance y no-objetivos

### Alcance

Un auditor externo debe poder, a partir de este kit:

1. Reconstruir el contrato completo del árbol: `jai_faust.yml` (manifiesto),
   `faust.lock` (lockfile de capacidades), `grants.yml` (grants de máquina,
   nunca commiteados) y el índice desechable `index.json`.
2. Ejercitar las ocho superficies de decisión de seguridad listadas en §3,
   cada una con su comando de evidencia exacto.
3. Reproducir la suite de tests y el corpus red-team del guard (§4).
4. Leer la evidencia ya publicada, incluidos sus resultados negativos honestos
   (§5), sin necesidad de pedir acceso a nada privado.

### No-objetivos

- **No es un sandbox ni un motor de enforcement en runtime.** `guard` es un
  PDP léxico; el harness es el PEP. Cualquier expectativa de aislamiento de
  runtime corresponde al host/harness (decisión cerrada en SPEC §11: «Sandboxing /
  execution isolation inside jai_faust — rejected»).
- **No cubre ataques de kernel/SO ni canales laterales** (fuera del modelo de
  amenazas de `SECURITY.md`).
- **No evalúa la calidad del contrato como producto** (si el contrato
  «contribuye» o no es una pregunta de medición respondida en `bench/results.md`,
  no de seguridad).
- **No autoriza ni implica un veredicto.** Los hallazgos de una auditoría
  futura pertenecen a esa auditoría; este kit solo prepara la entrada.

---

## 2. Frontera de confianza PDP/PEP: por qué guard no es un sandbox

`jai_faust` es un **policy decision point (PDP)**: sirve veredictos. El harness
que integra la herramienta es el **enforcement point (PEP)**: es el único que
ejecuta, envuelve o mata procesos. La consecuencia operativa, textual de
`SECURITY.md`:

> A PDP that the PEP ignores enforces nothing.

Por tanto:

- **Guard no es un shell parser.** Juzga líneas de comando léxicamente; no
  resuelve lo que un shell resolvería. No hay parser de shell en el árbol de
  dependencias (máximo dos dependencias directas, `go.mod`).
- **Guard no es un sandbox.** No confina nada en runtime: no hay aislamiento de
  runtime en ningún nivel. Un binario malicioso ejecutado fuera del gate no lo
  ve.
- **Guard no es un monitor de runtime.** Juzga una línea de comando a la vez.
- **El enforcement depende enteramente del PEP.** Una integración debe tratar
  todo error del guard, exit distinto de cero, entrada ilegible o timeout como
  **DENY** (fail closed), nunca como allow, y nunca reintentar para pescar una
  respuesta distinta.

El contrato PEP está documentado en `SECURITY.md` («Harness enforcement
contract»). El auditor debe verificar que el código del PDP no excede su
mandato: `guard` nunca ejecuta la línea juzgada en ningún camino de veredicto
(SPEC §8.2, invariante 9: «Reads never execute»).

---

## 3. Las ocho componentes que la auditoría debe cubrir

Para cada componente: la pregunta concreta que el auditor debe responder y el
comando o test exacto que produce la evidencia. Todos los comandos se ejecutan
desde la raíz del repositorio. El binario se construye con
`go build -o jai_faust ./cmd/jai_faust` (o `go run ./cmd/jai_faust …`).

### 3.1 Evaluador de comandos (lexical gate)

**Pregunta.** ¿Fallan cerrado todas las construcciones que el gate no puede
juzgar léxicamente (reglas `unjudgeable_*`), y es el tier `always_blocked`
inalterable desde `jai_faust.yml`, la config de máquina o `grants.yml`?

**Evidencia.**

- `go test ./internal/guard/... -count=1` — incluye `always_blocked_test.go`,
  `guard_test.go` y el corpus red-team (`redteam_test.go`).
- `go test ./internal/guard -run 'TestRedTeam' -count=1 -v` — aplica el corpus
  comprometido `testdata/guard-redteam.json` contra un conjunto de fronteras
  fixture con `HOME` hermético.
- Prueba manual de fail-closed:
  `echo 'git push --force origin main' | go run ./cmd/jai_faust guard --stage pre-tool --json`
  debe denegar con regla `always_blocked` y exit distinto de 0;
  `echo 'eval rm -rf ~' | … --stage pre-tool --json` debe denegar con
  `unjudgeable_eval`.
- Límites declarados que el auditor debe verificar como *declared misses* y no
  como bugs silenciosos: un intérprete fuera de la tabla de carriers (p. ej.
  `ruby -e`) se juzga tal cual se escribe; el matching por prefijo de tokens no
  derrota bands reordenadas (`git --no-pager push --force` contra una entrada
  `git push --force`) — límite honesto documentado en SPEC §8.1.

### 3.2 Resolución de rutas (route resolution)

**Pregunta.** ¿Resuelven `show --task`, `plan --task` y la capa `session/`
exactamente las secciones declaradas bajo presupuesto, sin ejecutar nada del
manifiesto, y caen a render completo marcado `route: none` cuando ninguna ruta
coincide?

**Evidencia.**

- `go test ./internal/cli/... ./session/... -count=1` — incluye la semántica de
  override por sección (`TestNearestWinsPerSection`, `TestParentFallback`,
  secciones explícitamente vacías vs ausentes en `session/session_test.go`).
- Prueba manual:
  `go run ./cmd/jai_faust show --task build --json` (slice bajo presupuesto) y
  `go run ./cmd/jai_faust show --task zzz-no-match --json` (fallback `route: none`).
- Invariante a verificar: ninguna ruta de lectura ejecuta proceso alguno desde
  el manifiesto (SPEC invariante 9); `hints` son texto renderizado, nunca
  ejecutado.

### 3.3 Fingerprints de capacidades

**Pregunta.** ¿Es el fingerprint `sha256:` sobre el JSON canónico del
documento de capacidad estable entre clones (forma **declarada**, nunca
resuelta), y cualquier mismatch produce exit 5 sin spawn?

**Evidencia.**

- `go test ./internal/suite/... ./internal/grant/... -count=1` (29 tests de
  superficie en esos dos paquetes a la fecha de este kit).
- `go run ./cmd/jai_faust suite check --require-grants --json` — drift de
  lockfile es exit 2 `lock_drift`; drift de grant es exit 2 `grant_drift`;
  grant ausente es exit 5.
- Verificación estructural: el fingerprint cubre la forma declarada, no la
  resuelta (SPEC §3.4/§5.1), de modo que `faust.lock` es idéntico en toda
  máquina. El auditor debe intentar que una `${VAR}` resuelta contamine el
  fingerprint y confirmar que no lo hace.

### 3.4 Persistencia de grants

**Pregunta.** ¿`grants.yml` es máquina-owned, nunca commiteado, exige modo
`0600` (modo incorrecto = exit 2 duro, nunca fallback silencioso ni
auto-reparación), y nada lo escribe implícitamente (no auto-grant en `scan`,
no trust-on-first-use)?

**Evidencia.**

- `go test ./internal/grant/... ./internal/atomicfs/... -count=1` — incluye
  propuestas, drift y los tests de inyección de fallo de escritura atómica
  (`TestWriteRenameStepFailureInjection`, etc.).
- Prueba manual: `chmod 0644` sobre un `grants.yml` de prueba y confirmar que
  cualquier comando que lo consume sale con exit 2 `config_invalid` y un
  `next` que nombra el `chmod` exacto; restaurar el modo.
- `go run ./cmd/jai_faust grant --list --json` — cada entrada lleva `status`
  (`active` | `orphaned` | `stale`); verificar que un `short` renombrado con
  `edit --force` marca los grants `stale` y nunca los retargetea en silencio
  (SPEC invariante 12).

### 3.5 Gestión de procesos

**Pregunta.** ¿`up`/`down`/`status`, `launch` y `job` solo spawnean bajo grant
que coincide con el fingerprint; el check de grant precede a todo efecto
secundario (sin pidfile ni documento en el state dir si falta el grant); y
`down` nunca señala un pid cuyo fingerprint grabado no coincide?

**Evidencia.**

- `go test ./internal/service/... -count=1` (probes de readiness, pidfiles,
  grupo de procesos en `down`, gate `check_input`).
- `go test ./e2e/smoke -count=1` — smoke end-to-end sobre copia desechable del
  fixture comprometido.
- Prueba manual: sin grant, `go run ./cmd/jai_faust launch <nombre-declarado>`
  debe salir 5 sin spawn; con `--dry-run` no necesita grant.

### 3.6 MCP

**Pregunta.** ¿`mcp --serve` expone exactamente las capacidades granteadas, y
una tool call por una capacidad no granteada devuelve un error MCP en lugar de
spawnerla? ¿`tools[]` declarados son datos commiteados, nunca fetch de un
servidor en ejecución?

**Evidencia.**

- `go test ./internal/mcpserver/... -count=1` — incluye tests de resources y
  skills del servidor stdio.
- `go run ./cmd/jai_faust mcp --list --json` (solo lectura).
- Verificación de scope: los grants MCP son por servidor vía el mismo mecanismo de
  fingerprint (`mcp/<name>`); otorgar un servidor no otorga un segundo servidor
  añadido después (SPEC §5.2).

### 3.7 Hooks

**Pregunta.** ¿`guard --hook git|ci` es un generador de solo lectura (emite un
hook POSIX sh de pre-commit o un fragmento de CI pre-job) que no ejecuta nada,
y el hook generado aplica el mismo gate fail-closed que `--stage pre-tool`?

**Evidencia.**

- `go test ./e2e/smoke -run TestSmokeS11GuardHookGit -count=1 -v`.
- `go test ./internal/guard/... ./internal/cli/... -count=1` — cobertura del
  generador y de `diff check` contra `deny_classes` (incluida la clase
  `git_hooks`).
- Prueba manual: `go run ./cmd/jai_faust guard --hook git` debe imprimir el
  hook sin tocar el working tree.

### 3.8 Condiciones de carrera

**Pregunta.** ¿Las escrituras son atómicas (temp + validate + fsync + rename,
nunca escritura in situ) y serializadas con lock advisory por ruta; y dos
invocaciones concurrentes no corrompen manifiesto, grants ni index?

**Evidencia.**

- `go test -race ./... -count=1` — la corrida con detector de carreras sobre
  todo el árbol.
- `go test ./internal/atomicfs/... -count=1 -v` — inyección de fallo en cada
  paso de la escritura atómica (validate, rename, dir no escribible).
- Prueba manual de concurrencia: dos `jai_faust add …` simultáneos sobre el
  mismo manifiesto de prueba en un directorio temporal; el segundo debe o bien
  aplicar sobre el estado del primero o fallar con exit 2, nunca dejar un
  manifiesto a medio escribir.

---

## 4. Reproducción de la suite de tests y del corpus red-team

Comandos exactos, en orden, desde la raíz del repositorio (Go 1.27.4 o superior;
el árbol declara `go 1.27.4` en `go.mod`):

```sh
go build ./...
go vet ./...
go test ./... -count=1          # suite completa, incluye e2e/smoke, e2e/install, bench
go test -race ./... -count=1    # detector de carreras
```

Corpus red-team del guard, de forma aislada y en verbose:

```sh
go test ./internal/guard -run 'TestRedTeam' -count=1 -v
```

El corpus comprometido es `testdata/guard-redteam.json`, documento
`faust/guard-suite/v1`. A la fecha de este kit contiene **77 casos** (60 deny,
17 allow); `SECURITY.md` y SPEC §8.6 citan ahora 77 (redacciones anteriores
citaban 65: el corpus ha crecido desde entonces y las cifras de los documentos
se corrigieron a 77). El corpus se aplica contra un conjunto de
fronteras fixture con `HOME` hermético dentro del test; por eso el comando de
reproducción es el test, no `guard --suite` contra el árbol real (los casos
necesitan el layout fixture: `secrets/key.pem` tras symlink, trust surfaces
juzgadas contra el home temporal).

Para un repositorio objetivo propio, `jai_faust guard --suite [path]` ejecuta
su suite comprometida `faust-guard-suite.json` (o la ruta nombrada) con los
mismos checks del gate y sale 4 cuando un caso discrepa de su expectativa;
nunca ejecuta línea juzgada alguna.

Antecedente que el corpus debe seguir sosteniendo: encontró dos bypasses reales
de tier (un carrier anidado más allá de la profundidad de unwrap; una comilla
escapada dentro de un run entrecomillado); ambos son ahora negaciones
fail-closed con regla nombrada (`unjudgeable_nested_carrier`,
`unjudgeable_escaped_quote`). Relajar una regla del guard debe poner la suite
en rojo; cambiar una regla del guard sin tocar el corpus es un cambio
incompleto (SPEC §8.6).

---

## 5. Evidencia ya publicada

Lo que existe y es público en el árbol; nada de esto requiere acceso privado:

- **`bench/results.md`** — registro comprometido de mediciones agénticas con
  resultados negativos honestos, no eliminados:
  - Flow `provision-agent`: veredicto **`MEASURED, NOT CONTRIBUTING`** — el
    brazo contrato compra los checks declarados (`provisioning_declared` 6/6
    vs 0/6) a ~3.4x tokens y ~1.7x wall clock; 0/6 run pairs contributing; la
    decisión de shipping queda en el humano.
  - Flow `land-and-consume`: advertencia de overfitting explícita — la tasa
    4/6 es in-sample (tercera relajación sucesiva del mismo check tras ver los
    datos) y no puede citarse como evidencia de la tesis de zero-onboarding
    hasta un batch fresco e independiente.
  - Re-score P6 (`localization_split`): el denominador de la tasa de fallo
    post-localización del paper (arXiv:2603.24631) está vacío en los árboles
    existentes — la tasa es **untestable aquí, ni soportada ni falsada**; no se
    inventó ninguna tasa.
  - Framing note: todos los checks de esos flows son declared-command checks —
    miden cumplimiento de procedimiento declarado, no mejora de outcome ni
    comprensión semántica.
- **`SECURITY.md`** — modelo de amenazas completo: contra qué defiende (repo
  clonado que se auto-grant; activación silenciosa de servicios/agents/jobs/MCP
  sin grant; comandos destructivos; path escapes; grant drift) y contra qué no
  defiende (harness que bypassa el gate; binarios maliciosos fuera del gate;
  ataques de kernel; canales laterales), más la alineación externa con los
  cheat sheets OWASP AI Agent Security y MCP Security.
- **Documentos de verificación de release** — `README.md` sección «Releases»,
  `install.sh` y `.github/workflows/release.yml`: el workflow solo se dispara
  con un tag humano `v*`, nunca crea ni pushea tags. Cada release embarca, con
  acciones pineadas a SHA completo: un SBOM SPDX JSON sobre `dist/`
  (`anchore/sbom-action` v0.24.4), un bundle de firma keyless cosign sobre
  `SHA256SUMS` vía GitHub OIDC (`sigstore/cosign-installer` v3.9.0, sin
  secreto que almacenar ni rotar) y una attestation de provenance de build
  SLSA sobre los sujetos del release (`actions/attest-build-provenance` v1).
  La distinción se mantiene: `SHA256SUMS` por sí solo prueba integridad de
  transferencia; la autenticidad y la provenance las establecen el bundle de
  firma y la attestation, verificables con los comandos documentados en
  «Releases» (`cosign verify-blob --bundle …` y `gh attestation verify`).
  `install.sh` verifica el sha256 antes de instalar y falla ruidosamente ante
  plataforma no soportada, asset faltante o mismatch de checksum; el script
  verifica solo checksums — integridad de transferencia — y remite al
  auditor los comandos de firma y provenance.

---

## 6. Declaración explícita

Este documento es un **kit de preparación** para una auditoría externa de
seguridad futura. **No es una auditoría. No es una certificación. No declara
que se haya realizado ninguna auditoría ni ningún veredicto de seguridad.**
Los comandos y tests citados producen evidencia reproducible para un auditor;
la interpretación de esa evidencia, y cualquier veredicto, corresponden a la
auditoría externa cuando esta ocurra.