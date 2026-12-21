# AUTO-AUDITORÍA INTERNA — claims públicos contra referencias oficiales

Estado: **auto-auditoría interna**. Este documento NO es una auditoría externa,
NO es una certificación y NO declara validación externa de ningún tipo. No se
contrató auditor externo alguno: la exclusión de la contratación de un auditor
externo es una decisión explícita del owner (el registro de tarea ODD
correspondiente es local y no se publica). El trabajo que aquí se describe
lo hizo el propio proyecto, sobre su propio árbol, con referencias de
documentación oficial en caché.

Fecha: 2026-12-20.
Re-cotejo contra el caché `doc-refs`: 2026-12-20 — 7/7 cache hits, 0 cambios,
exit 0 (§1.1 y §7.1).
Alcance: las claims públicas del repositorio que dependen de documentación
externa (modelo PDP/PEP, fail-closed, semántica de SBOM/firma/attestation,
integridad SHA-256 frente a autenticidad, y el uso por terceros de la sección
10(c) de la licencia).
Superficie de edición: este documento (publicado en el repositorio en
`docs/ai/INTERNAL-AUDIT.md`) y el resumen público en `SECURITY.md`.

---

## 1. Método

Por cada claim público que depende de documentación externa se registra:

1. el **claim** tal como se afirma en la superficie pública
   (`SECURITY.md`, `README.md`, `LICENSE.md`);
2. la **evidencia** en el árbol, con `path:línea` exacta;
3. la **referencia oficial** usada como criterio;
4. un **veredicto**: `supported` (la evidencia sostiene el claim tal como se
   afirma), `needs correction` (el claim afirma de más o de otro modo) u
   `open` (falta evidencia o la decisión no corresponde a este documento).

Las referencias oficiales son el conjunto source-of-truth acordado para esta
auditoría (el registro de tarea ODD correspondiente es local y no se publica):
toolchain/seguridad de Go, attestations/OIDC de GitHub Actions, Sigstore cosign,
guía agentic-AI de OWASP y referencias de licencias SPDX. Ese conjunto lo mantiene el workflow
`doc-refs` (T16), que refresca cada URL, hashea el cuerpo con SHA-256 y lo
compara contra `.github/doc-refs.lock.json`; si un hash cambia, el workflow
falla en voz alta para que un humano re-revise el claim derivado.

Nota de estado del árbol: `README.md` y `bench/results.md` están siendo
editados en paralelo por otra tarea (T18, misma partida de trabajo); las
citas `path:línea` a `README.md` reflejan el árbol de la fecha de esta
auto-auditoría y pueden desplazarse si T18 commitea antes.

**Estado del caché, actualizado:** los artefactos del workflow `doc-refs` ya
existen en el árbol (T16 aterrizó): `.github/doc-refs.json` (lista
source-of-truth de 7 URLs oficiales, cada una con el claim exacto del que
depende), `.github/doc-refs.lock.json` (baseline SHA-256 por ref, con
`status: ok` y `fetched_at: 2026-12-20T18:35:15Z`) y
`.github/workflows/doc-refs.yml`. El cotejo de esta sección se re-ejecutó
contra esos hashes (§1.1); el bucle abierto que esto registró en la redacción
original queda cerrado (§7.1).

### 1.1 Re-cotejo contra el caché (2026-12-20)

Comando ejecutado desde la raíz del repo (el directorio de artefactos se
apunta a un `mktemp -d` fuera del árbol; como las 7 refs son cache hits,
`refresh.sh` no escribe el archivo de conocimiento derivado y
`docs/ai/doc-refs/` no se crea — comportamiento esperado):

```console
$ FAUST_DOCREFS_ARTIFACT_DIR=$(mktemp -d) sh tools/docrefs/refresh.sh
```

Resultado observado: `summary: 7 cache hit(s), 0 changed, 0 fetch failure(s)`,
`result: OK — all refs are cache hits; derived knowledge unchanged`, exit 0.
Las 7 ids del lock y sus hashes SHA-256 (todos `status: ok`,
`fetched_at: 2026-12-20T18:35:15Z`):

| id | sha256 (lock = fetch fresco) | status |
| --- | --- | --- |
| `go-security-policy` | `80b24c4705fc118bda068ad6a6fc179a46f6fa7ce471d1e8b33bc05f737c2657` | ok |
| `owasp-ai-agent-security` | `b66633c0556b39cda89866f404c39cd6f0777590d351956777b15a60b37dc44e` | ok |
| `owasp-mcp-security` | `e09f02c4371afbb72627b241298091b37ee5f0847b658f12e1da9ee0a4867572` | ok |
| `github-oidc` | `b90b51ef68e447b16186fb39e5af640ec3bc36b1c31835e8ae24c61ffe09e9c1` | ok |
| `github-attestations` | `4e11945cd6c9a2d61b2ae4f768dfd8310277db59addf3c4edd59f1adb8c0cd18` | ok |
| `sigstore-cosign` | `491a4209861edec17ed01ed002b5ecc6e68b0ad37a1e15c9eeac19ad3421dc4d` | ok |
| `spdx-spec` | `a905ca11b54700955ba92b4dbdf9d35553852b82bfddf2fabc06cabc194e120a` | ok |

Ninguna referencia oficial cambió respecto del baseline: los claims de §2-§6
siguen apoyándose en documentación oficial vigente y sus veredictos no
requieren corrección. Cada sección de claim cita el id de caché de la(o las)
referencia(s) que usa.

## 2. Claim C1 — «guard no es un sandbox; el guard es PDP y el harness es PEP»

**Claim público.** `SECURITY.md:17-19` («`jai_faust` is a policy decision point
(PDP): the harness is the enforcement point (PEP)») y `SECURITY.md:81-90`
(«Not a sandbox: it confines nothing at runtime — no runtime isolation exists
at any tier, and the harness is the only enforcement point»). La dependencia
del PEP se declara en `SECURITY.md:89-90` («Enforcement depends entirely on
the harness actually routing commands through the gate»).

**Evidencia en el árbol.**

- `SECURITY.md:81-90` — la sección *What guard is NOT* niega sandbox, shell
  parser y monitor de runtime en esos términos.
- `go.mod:5-8` — exactamente dos dependencias directas
  (`modelcontextprotocol/go-sdk`, `yaml.v3`); no hay parser de shell ni
  librería de aislamiento en el árbol de dependencias, consistente con
  `SECURITY.md` (*Guard model*: «There is no shell parser in the dependency
  tree»).
- `internal/guard/pretool.go:3-35` — el gate es léxico y fail-closed por
  diseño: lo que no puede juzgar léxicamente se deniega con regla nombrada
  (`refusalReason`, `internal/guard/pretool.go:75`), nunca se permite.
- `internal/cli/guard.go:300-301, 322-356` — la entrada ilegible o el error de
  lectura fallan cerrados (decisión deny, exit 5, `guard_unreadable_input`);
  el guard sirve veredictos, no envuelve ni mata procesos.
- `SECURITY.md:104-105` — «A harness that ignores the verdict … gets no
  protection»: el propio documento reconoce que la enforcement vive en el PEP.

**Referencia oficial.** Guía agentic-AI de OWASP (AI Agent Security Cheat
Sheet; id de caché `owasp-ai-agent-security`), citada en
`SECURITY.md:128-136`: el patrón de menor privilegio y
verificación centralizada sin aislar el runtime es el que describe el cheat
sheet; el repo no afirma más.

**Veredicto: `supported`.** El claim es una autodescripción negativa
(«no es un sandbox») que el código y las dependencias sostienen: no existe
ningún mecanismo de aislamiento en el árbol y el documento lo dice en los
términos exactos. No hay sobre-afirmación.

## 3. Claim C2 — «el harness es el PEP y debe fallar cerrado ante error/timeout»

**Claim público.** `SECURITY.md:92-105` (*Harness enforcement contract*): una
integración debe tratar «a guard error, a non-zero exit, unreadable input or a
timeout as DENY — fail closed», nunca degradar a allow y nunca reintentar para
pescar otra respuesta.

**Evidencia en el árbol.**

- Lado guard (lo que el repo sí controla): `internal/cli/guard.go:300-301`
  («unreadable input fails closed (decision deny, exit 5,
  guard_unreadable_input); it is never [an allow]») y `internal/cli/guard.go:
  322-356` (el envelope de deny por entrada ilegible). `internal/guard/
  pretool.go:30-35, 75-88` — toda construcción injudgeable se deniega con
  regla nombrada.
- Lado harness (lo que el repo documenta pero no puede imponer):
  `SECURITY.md:92-105` establece la obligación como contrato de integración,
  y `SECURITY.md:104-105` declara explícitamente que un harness que ignora el
  veredicto no recibe protección.
- Cobertura de prueba del lado guard: `e2e/smoke/smoke_test.go:404-407`
  (`TestSmokeS11GuardHookGit`, el generador de hooks aplica el mismo gate
  fail-closed) y `testdata/guard-redteam.json` (87 casos adversariales,
  `internal/guard/redteam_test.go`, referenciado en `SECURITY.md:155-160`).

**Referencia oficial.** Guía agentic-AI de OWASP (fail-closed / deny por
defecto en la capa de enforcement; id de caché `owasp-ai-agent-security`)
más la documentación de exit codes del
propio contrato (`jai_faust schema --json`, servido por el binario).

**Veredicto: `supported`, con el límite declarado.** El lado guard del claim
(entrada ilegible, error y constructos injudgeables → deny, exit 5) está
implementado y probado. El lado harness es una obligación documentada que el
repo no puede ejecutar ni verificar por terceros: `SECURITY.md` lo dice en vez
de ocultarlo, así que el claim tal como está formulado (contrato, no garantía)
se sostiene. No es `open` porque el documento no promete enforcement del PEP;
es `supported` exactamente como contrato.

## 4. Claim C3 — «semántica de SBOM, firma y attestation del release»

**Claim público.** `README.md:396-404`: cada release lleva binarios estáticos
(`CGO_ENABLED=0`), un SBOM SPDX JSON (`sbom.spdx.json`), un `SHA256SUMS` que
cubre binarios y SBOM, un bundle de firma cosign keyless sobre `SHA256SUMS`,
una attestation SLSA build-provenance sobre los subjects del release, y un
GitHub Release que lleva todo. `README.md:406-424` documenta cómo verificar
(`cosign verify-blob`, `gh attestation verify`).

**Evidencia en el árbol.**

- `.github/workflows/release.yml:58-65` — paso *Generate SBOM* con
  `anchore/sbom-action` (SHA completo pineado), formato `spdx-json`, sobre
  `dist/`, antes del paso de checksums.
- `.github/workflows/release.yml:67-77` — `SHA256SUMS` cubre `jai_faust_*` y
  `sbom.spdx.json`.
- `.github/workflows/release.yml:122-133` — instalación de cosign
  (`sigstore/cosign-installer`, SHA pineado) y `cosign sign-blob --bundle`
  sobre `SHA256SUMS`; el comentario declara keyless vía OIDC de GitHub
  (`id-token: write`, `release.yml:10-13`), sin secreto almacenado.
- `.github/workflows/release.yml:135-143` — `actions/attest-build-provenance`
  (SHA pineado) sobre binarios, SBOM, `SHA256SUMS` y la fórmula Homebrew.
- `.github/workflows/release.yml:145-160` — el upload lista explícitamente
  binarios, fórmula, `SHA256SUMS`, SBOM y bundle de firma.

**Referencia oficiales.** Documentación de GitHub Actions attestations/OIDC
(`id-token`/`attestations` permissions; ids de caché `github-oidc` y `github-attestations`), Sigstore cosign (`sign-blob`/`verify-blob`, keyless; id `sigstore-cosign`) y especificación SPDX (formato `spdx-json`; id `spdx-spec`).

**Veredicto: `supported`.** Cada pieza que el README afirma existe como paso
del workflow con acción y versión pineadas, y los comandos de verificación
públicos (`README.md:413-424`) corresponden a los artefactos que el workflow
produce. El claim describe el pipeline, no garantiza que un release dado haya
sido firmado: no afirma eso.

## 5. Claim C4 — «SHA-256 prueba integridad de transferencia, no autenticidad»

**Claim público.** `README.md:406-411` y el comentario del workflow:
`SHA256SUMS` prueba integridad de transferencia únicamente; la autenticidad y
la provenance vienen del bundle cosign y de la attestation de provenance.
`install.sh:16, 88-102` verifica el sha256 del asset contra `SHA256SUMS` antes
de instalar y falla en voz alta ante entrada ausente o discrepancia.

**Evidencia en el árbol.**

- `.github/workflows/release.yml:67-69` — comentario explícito: «It proves
  transfer integrity only; authenticity and provenance come from the cosign
  signature bundle and the build-provenance attestation added below.»
- `.github/workflows/release.yml:124-133` — la firma cosign es la capa de
  autenticidad (bundle ligado a la identidad del workflow de release).
- `install.sh:88-102` — `verify_checksum` compara sha256 esperado/obtenido y
  aborta; no afirma autenticidad, y no debería: el script no verifica la
  firma, y el README sí da el comando de verificación de firma por separado
  (`README.md:413-424`).

**Referencias oficiales.** Documentación de GitHub Actions (integridad de
assets vs. provenance firmada; ids de caché `github-oidc` y
`github-attestations`), Sigstore cosign (qué prueba una firma
keyless; id `sigstore-cosign`) y guía de seguridad de Go (id
`go-security-policy`; `go.sum`/checksum database como control
de integridad de dependencias, no de autenticidad de releases).

**Veredicto: `supported`.** La distinción integridad/autenticidad está
enunciada con precisión en el workflow y en el README, y la separación de
capas (SHA-256 para transferencia, cosign para autenticidad, attestation para
provenance) es la que describe la documentación oficial de cada pieza.

## 6. Claim C5 — «la sección 10(c) de la licencia no restringe el uso por terceros independientes»

**Claim público.** `LICENSE.md:248-258`, sección 10(c) *No Pass-Through;
Independent Users*: ningún licensee puede sublicenciar/transferir/vender o
proporcionar knowingly el Work a una Excluded Party; hosting público no viola
la sección; y «Nothing in Section 10 restricts independent third-party
licensees from using the Work with their own chosen tools or services for
their own non-Anthropic purposes», sin otorgar derecho alguno a Anthropic.

**Evidencia en el árbol.**

- `LICENSE.md:248-258` — el texto de 10(c) es el claim: la cláusula de
  no-pass-through y la de usuarios terceros son la misma cláusula, y el texto
  público es exactamente lo que se afirma.
- `LICENSE.md:260-267` (10(d)) — terminación automática por violación y
  severabilidad: coherente con 10(c) (los recipients compliant downstream no
  se ven afectados).
- `LICENSE.md:1-24` — la licencia se declara `LicenseRef-Apache-2.0-NC`,
  derivada modificada de Apache 2.0, no afiliada a la ASF. No se afirma
  aprobación OSI en ningún punto; Apache 2.0-NC es una decisión explícita del
  owner (registrada en un registro de tarea local, no publicado).

**Referencia oficial.** Referencias de licencias SPDX (id de caché
`spdx-spec`; `LicenseRef-` para
licencias no estándar) y el texto base de Apache License 2.0 del que deriva la
licencia.

**Veredicto: `supported`.** El claim sobre 10(c) es lectura literal del texto
committed. Se registra como hecho no-defecto (no como corrección): la licencia
no es OSI-aprobada y usa un identificador `LicenseRef-`; eso es una decisión
del owner (registrada en un registro de tarea local, no publicado), no una
afirmación falsa del repo.

## 7. Bucles abiertos

1. **Caché `doc-refs` — CERRADO (2026-12-20).** En la redacción original de
   esta auto-auditoría los artefactos de T16 no existían en el árbol y el
   cotejo quedó pendiente. T16 aterrizó (`.github/doc-refs.json`,
   `.github/doc-refs.lock.json`, `.github/workflows/doc-refs.yml`,
   `tools/docrefs/refresh.sh`) y el cotejo se re-ejecutó el mismo día:
   `FAUST_DOCREFS_ARTIFACT_DIR=$(mktemp -d) sh tools/docrefs/refresh.sh`
   produjo 7 cache hits, 0 cambios, 0 fallos de fetch y exit 0 (§1.1).
   Ninguna referencia oficial cambió; ningún veredicto requiere corrección.
2. **Auditoría externa no realizada.** Decisión del owner (registrada en un
   registro de tarea local, no publicado): no se contrata auditor externo. Esta
   auto-auditoría no sustituye ni prepara formalmente esa auditoría; el kit de
   preparación externo vive en `docs/ai/AUDIT-READINESS.md` y sigue siendo
   preparación, no auditoría.
3. **Lado PEP sin enforcement verificable.** El claim C2 es un contrato de
   integración; ningún harness concreto del repo lo implementa ni lo prueba,
   por diseño (`SECURITY.md:104-105`). Si en el futuro existe un harness de
   referencia, el contrato se vuelve verificable y este documento debe
   actualizarse.

## 8. Declaración final

Este documento es una auto-auditoría interna del proyecto `jai_faust`,
redactada por el propio proyecto el 2026-12-20 sobre su árbol committed y sus
referencias oficiales en caché. No es una auditoría externa, no es una
certificación, no implica revisión por tercero independiente y no debe
citarse como validación externa. Los veredictos de arriba son conclusiones
internas con su evidencia `path:línea`; su interpretación y cualquier
veredicto formal corresponden a una auditoría externa si alguna vez ocurre.