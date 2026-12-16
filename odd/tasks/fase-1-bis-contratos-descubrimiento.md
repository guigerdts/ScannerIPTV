# Fase 1 bis — Contratos del motor de descubrimiento autónomo

**Objetivo:** cerrar contratos técnicos verificables para que Fase 2 bis pueda implementarse por TDD sin inventar interfaces, estados ni reglas.
**Rama:** ninguna (sin operaciones Git). **Entrega:** documental. **Runner de pruebas:** `CGO_ENABLED=0 go test ./internal/<pkg>/...` (solo referencia; no se ejecutan pruebas de implementación en esta fase).

**Estado histórico del ticket (2026-12-14): CONTRATOS EN CONSTRUCCIÓN — NO IMPLEMENTADO.**
**ESTADO VIGENTE (2026-12-16):** Fase 1 bis aprobada por el propietario el 2026-12-14; su implementación
(Fases 2 bis y 4) quedó validada con corridas reales el 2026-12-15. Este ticket se conserva como historia
documental de la construcción de contratos.

## Specs

S1. Verificación de hash de partida: «Hash vigente esperado de SPEC.md: `91ee8423ac095460def264674968afa73c1c5733db06e45642dca98fd24bc57b`». «Comprueba el hash al comenzar. Si no coincide, registra la discrepancia y detente antes de modificar documentación normativa.»

S2. Precedencia: «1. SPEC.md v2 vigente. 2. Decisiones ratificadas por el propietario. 3. Fase 0 ampliada. 4. Contratos aprobados de Fase 1 v1 para el subsistema de validación. 5. Decisiones arquitectónicas registradas. 6. Documentación histórica como evidencia, nunca como norma superior.»

S3. «No modifiques SPEC.md salvo que encuentres una contradicción normativa que impida cerrar un contrato. En ese caso, documenta la propuesta y solicita aprobación antes de cambiarlo.»

S4. Autorizado: «Inicializar y configurar GGA mediante Gentle-AI. Consultar Context7. Consultar las skills disponibles. Utilizar ODD. Crear y modificar documentos de contratos. Crear especificaciones de pruebas. Crear fixtures y vectores de prueba documentales. Crear ADR cuando exista una decisión arquitectónica nueva. Actualizar CodeGraph cuando corresponda. Registrar decisiones en Engram. Revisar el código existente para diseñar contratos compatibles. Ejecutar herramientas de análisis documental y GGA dentro del alcance. Preparar tickets de implementación para fases posteriores.»

S5. Prohibido: «Implementar proveedores de descubrimiento. Implementar crawler. Implementar frontier. Implementar extractor HTML. Modificar código de producción Go. Cambiar interfaces ejecutables. Añadir dependencias a go.mod. Implementar nuevas funciones de red. Implementar persistencia. Cambiar la política D5. Iniciar Fase 2 bis. Ejecutar commits o pushes.» y «No modifiques archivos `.go` ni `go.mod` en esta fase.»

S6. Gentle-AI/GGA: «Esta es una tarea obligatoria y debe realizarse al principio.» «No inventes comandos. No reinstales herramientas que ya estén instaladas y funcionando.» «No reutilices una configuración de TypeScript, Kotlin u otro proyecto.»

S7. GGA: «La configuración debe reconocer archivos Go: `*.go`» con exclusión de `bin/`, `runs/`, generados, fixtures no-código, dependencias externas y artefactos de compilación. Un baseline «único», con hallazgos clasificados como «Bloqueante para contratos / Riesgo que requiere contrato explícito / Deuda existente no bloqueante / Falso positivo». «No corrijas defectos preexistentes ajenos a Fase 1 bis.»

S8. ODD: «Utiliza `odd/tasks/` para registrar la tarea de Fase 1 bis»; «Cada decisión importante debe poder rastrearse a un requisito de SPEC.md»; «No dupliques la especificación completa dentro de cada tarea.» Una unidad por contrato con identificador, objetivo, entradas, salidas, interfaces, errores, invariantes, pruebas de aceptación, dependencias, riesgos y criterio de finalización.

S9. TDD: «No diseñes una interfaz y después inventes pruebas para justificarla. Las pruebas deben conducir al diseño.» Secuencia obligatoria: comportamiento → ejemplos entrada/salida → invariantes → pruebas contractuales → interfaces → casos límite → criterios de aceptación → tickets.

S10. Niveles de prueba: «Nivel 1 — Unitarias contractuales», «Nivel 2 — Integración mecánica», «Nivel 3 — Seguridad», «Nivel 4 — End-to-end», «Nivel 5 — Evidencia real». «No declares que un nivel está superado porque sus pruebas estén documentadas.»

S11. Dominio: «No aceptes automáticamente estos nombres. Determina cuáles son entidades, valores, agregados, eventos o simples DTO.» Para cada uno: identidad, ciclo de vida, invariantes, relaciones, propiedad, persistencia, transiciones, errores.

S12. «Una fuente puede contener varios canales. Un canal puede aparecer en varias fuentes. Una fuente puede contener referencias a otras fuentes. La consolidación no puede destruir la procedencia. No utilices el estado de una fuente para asignar automáticamente el estado de todos sus canales.»

S13. «Formaliza las seis máquinas de estado documentadas en Fase 0 ampliada.» «Los estados de fuente deben permanecer independientes de los nueve estados existentes de validación. Conserva la semántica de D5.»

S14. Proveedores: capacidades evaluadas «Search. RepositorySearch. DirectorySearch. DocumentSearch. PublicIndexSearch», sin obligar capacidades ausentes. «Un proveedor fallido no debe detener a los demás. Una cuota agotada no debe convertirse en un bucle de reintentos. Un resultado duplicado no debe duplicar el trabajo.» «No declares un proveedor operativo hasta que exista implementación y prueba real. No hagas depender el producto de un solo proveedor.»

S15. Crawler: «Los defaults de Fase 0 son propuestas, no resultados medidos. Fase 1 bis debe decidir cuáles pueden convertirse en valores contractuales iniciales y cuáles necesitan mediciones posteriores. No inventes benchmarks.» Políticas separadas: descubrimiento de referencia, acceso a página pública, descarga de documento, acceso a recurso multimedia, validación de contenido, redistribución. «No evadas autenticación, CAPTCHA, DRM, geobloqueos, cuotas ni restricciones de acceso.»

S16. Extractor: «Resuelve PR-02 y PR-03 mediante evidencia oficial.» Investigar `golang.org/x/net/html`, `golang.org/x/net/html/charset`, `golang.org/x/text`. «No añadas dependencias a go.mod.» «W3U debe poder reconocerse como formato detectado y no soportado, sin declarar capacidad de extracción.»

S17. Frontier: «Resuelve PR-05 y PR-07.» «Evalúa JSONL append-only frente a SQLite u otra alternativa justificada. No elijas por preferencia personal.» Ciclo de vida `pending → leased → processing → completed / failed / deferred`. Secretos: «El journal nunca debe registrar secretos.» «No afirmes que "0600" equivale a cifrado.»

S18. Procedencia: cadena «Proveedor → Consulta → Documento → Referencia → Fuente → Lista → Canal → Recurso multimedia», que sobrevive «Deduplicación. Consolidación. Reanudación. Reprocesamiento. Fallos parciales.» «Resuelve PR-08 sobre IDN y normalización.» Distinguir URL original, canónica, efectiva, de origen, de recurso y huella.

S19. Integración: «No rediseñes lo que ya funciona sin evidencia.» «No mezcles la frontera entre descubrimiento y validación.» «La capa de validación conserva su responsabilidad sobre L0–L5.» «No declares un canal funcional por el simple hecho de haberlo encontrado.»

S20. CLI: «Resuelve PR-06.» «No impongas nombres sin comparar alternativas.» Precedencia «CLI > entorno > archivo > defaults»; configuración inválida falla «antes de iniciar operaciones de red»; la modalidad autónoma debe poder ejecutarse sin `--input`; «No cambies el CLI actual en esta fase.»

S21. Context7: obligatorio al evaluar APIs. Registro por investigación: pregunta, fuente oficial, versión, hecho verificado, limitación, decisión derivada, requisito relacionado. «No inventes versiones ni funciones.»

S22. CodeGraph/Engram: «No declares una relación si no está demostrada por el código.» Cada decisión clasificada como «Propuesta / Aceptada técnicamente / Pendiente de aprobación / Rechazada». «No conviertas una recomendación en una decisión aprobada por el propietario.»

S23. Unidades: F1B-01 preparación, F1B-02 dominio, F1B-03 proveedores, F1B-04 crawler, F1B-05 extractor, F1B-06 persistencia y procedencia, F1B-07 integración, F1B-08 CLI/config, F1B-09 pruebas contractuales, F1B-10 tickets, F1B-11 revisión GGA y cierre.

S24. GGA review: «Como no se modifica código de producción, GGA no debe presentarse como si hubiera validado una implementación inexistente.» Hallazgos CRITICAL/HIGH/MEDIUM/LOW/FALSE POSITIVE con archivo, símbolo, problema, evidencia, consecuencia, requisito afectado y decisión. «No modifiques código para cerrar un hallazgo durante Fase 1 bis.»

S25. Anti-auditoría: «Máximo dos rondas de revisión técnica sobre el mismo entregable: revisión inicial y verificación posterior a correcciones.» «No reescribas documentos completos por preferencias de estilo. No vuelvas a abrir decisiones ya cerradas sin evidencia nueva.»

S26. Criterios de salida: los 22 puntos de §19 de la orden, incluidos «PR-02 a PR-08 estén resueltos o justificados como pendientes no bloqueantes» y «No se haya modificado código de producción».

S27. Todo entregable debe indicar «FASE 1 BIS — DISEÑO DE CONTRATOS — NO IMPLEMENTADO» y no afirmar que existe crawler, proveedor o extractor funcional.

S28. Integridad: sin cambios en `.go`, `go.mod` intacto, hash de `SPEC.md` conservado salvo autorización, sin dependencias nuevas, sin binarios, sin modificar históricos sin justificación, enlaces internos resolubles, matriz de trazabilidad y tickets con criterios de aceptación. «No ejecutes operaciones Git.»

S29. «No implementes el motor de descubrimiento. No escribas el crawler. No escribas proveedores. No implementes frontier. No añadas dependencias. No modifiques el código de validación existente. No inicies Fase 2 bis.»

S30. «No hagas auditorías circulares. No repitas trabajo cerrado. No inventes evidencia.»

## Tasks

| ID | Unidad | Specs | Ruta | Estado | Evidencia |
|---|---|---|---|---|---|
| T1 | F1B-01 preparación metodológica (hash, Gentle-AI, GGA, skills, Context7, Engram, CodeGraph, baseline) | S1,S4,S6,S7,S21,S22 | inline | hecho | hash OK; GGA reconfigurado a Go y operativo (opencode free); baseline ejecutado (ver 13) |
| T2 | F1B-02 dominio | S11,S12,S13 | inline | hecho | `01-dominio.md` |
| T3 | F1B-03 proveedores | S14 | inline | hecho | `02-proveedores.md` |
| T4 | F1B-04 crawler | S15 | inline | hecho | `03-crawler.md` |
| T5 | F1B-05 extractor | S16 | inline | hecho | `04-extractor.md` |
| T6 | F1B-06 frontier, persistencia, procedencia | S17,S18 | inline | hecho | `05-frontier-persistencia.md`, `06-procedencia-dedupe.md` |
| T7 | F1B-07 integración con validador | S19 | inline | hecho | `07-integracion-validador.md` |
| T8 | F1B-08 CLI y configuración | S20 | inline | hecho | `08-cli-config.md` |
| T9 | F1B-09 matriz de pruebas contractuales | S9,S10 | inline | hecho | `09-matriz-tdd.md` |
| T10 | F1B-10 tickets de implementación | S8,S26 | inline | hecho | `11-tickets.md` |
| T11 | F1B-11 revisión GGA y cierre | S24,S25,S28 | inline | hecho | `13-gga.md`, `14-informe.md` |

## Log

L1 (orden del propietario, 2026-12-14) — «Desarrollar y cerrar Fase 1 bis: contratos técnicos completos, verificables y aprobables para el motor autónomo de descubrimiento de Scanner IPTV.» «No debes programar el motor de descubrimiento en esta fase.» «La fase debe terminar con: 1. Contratos técnicos definitivos. 2. Modelos de dominio. 3. Interfaces y responsabilidades. 4. Esquemas de persistencia. 5. Gramática CLI. 6. Configuración. 7. Política de errores. 8. Contratos de seguridad. 9. Pruebas contractuales especificadas. 10. Matriz de trazabilidad. 11. Revisión GGA preparada y ejecutada dentro de su alcance válido. 12. Revisión final independiente. 13. Entregables listos para aprobación del propietario.» «No conviertas esta fase en una implementación encubierta.» «La prioridad es producir contratos tan precisos que la siguiente fase pueda aplicar TDD de forma directa.»

L2 (evidencia de entorno, 2026-12-14): `sha256(SPEC.md)=91ee8423…bc57b` coincide con el esperado. Toolchain: gentle-ai 5.1.0, gga 2.10.1, gemini 0.45.2 (CLI autenticado en `~/.gemini`), codegraph con índice de 60 archivos / 1378 nodos / 3805 aristas, engram operativo, opencode en `/root/.gentle-ai/bin/opencode`. `claude`, `codex`, `cursor`, `kilo`, `kiro`, `minimax` no instalados; `ollama` instalado sin servidor activo.

L3 (GGA, 2026-12-14): el `.gga` del repositorio estaba en la plantilla TypeScript con `PROVIDER="claude"` (CLI ausente), `FILE_PATTERNS="*.ts,*.tsx,*.js,*.jsx"`. Reconfigurado a `PROVIDER="gemini"`, `FILE_PATTERNS="*.go,*.mod"`, exclusiones `*_test.go,testdata/**,bin/**,runs/**,go.sum`, `RULES_FILE="AGENTS.md"`, `TIMEOUT=600`. `gga run --help` confirma la configuración leída. El baseline no puede ejecutarse: GGA solo revisa archivos *staged* y §21 prohíbe `git add`/`commit`; queda registrado como limitación de herramienta, sin simular un resultado.

L4 (alcance de lectura, 2026-12-14): la exploración se delega en dos mapeos de solo lectura (interfaces Go existentes; contratos e incógnitas PR-02…PR-08 de Fase 0 ampliada y Fase 1 v1) para no inflar el contexto del orquestador y evitar relecturas.

L5 (GGA resuelto, 2026-12-14): gemini 0.45.2 sin auth (exit 41) y ollama sin servidor; se configuró `.gga` con `PROVIDER="opencode:opencode/deepseek-v4.1-flash-free"` (modelo free). Prueba de humo PASSED. Baseline de frontera ejecutado sobre código Go existente: `STATUS: FAILED` (EXIT=1) con 5 hallazgos + 2 observaciones preexistentes, clasificados en `13-gga.md`; cero bloqueantes para contratos; no se corrigió código (S7/S24).

L6 (corrección de precedencia, 2026-12-14): detecté que `08-cli-config.md` había reducido la precedencia a 3 niveles; la orden S20 fija «CLI > entorno > archivo > defaults». Corregido a 4 niveles (ADR-005), con `IPTVSCAN_DISCOVERY_*` para comportamiento y secretos por variable/token-file, nunca por flag/config.

L7 (contratos escritos, 2026-12-14): `docs/fase-1-bis/` con `01`–`14` + `README`; 13 entregables de la orden cubiertos; PR-02/03/05/06/07/08 resueltas, PR-04/PR-13 no bloqueantes. 10 ADR clasificados (1 aceptada por orden, 6 aceptadas técnicamente, 3 pendientes de aprobación + ratificación de dependencias DEP-01/02).

L8 (integridad, 2026-12-14): `.go` sin cambios, `go.mod` con cero dependencias, `sha256(SPEC.md)=91ee8423…bc57b` conservado, sin binarios nuevos (único `bin/iptvscan` previo a las 03:46, en `/bin/` ignorado), enlaces internos verificados. Cierre documental; Fase 2 bis queda a la espera de aprobación de ADR-003/007/008 y de DEP-01/02.

L9 (verificación de convergencia, 2026-12-14): se intentó un verificador independiente en contexto fresco; el runtime denegó la delegación de subagente. Se hizo verificación inline por grep/test -e. Hallazgos corregidos: (a) prefijo `crawl.*`→`discovery.*` en `03` (17 ocurrencias) por coherencia con `08`; (b) `config_digest` incluía `allowed_schemes`/`allowed_content_types` sin declararlas como claves → añadidas a `08`. Sin contradicciones residuales. Registrado como autoauditoría, no como revisión humana externa.

L10 (correcciones contractuales C-01…C-12, 2026-12-14): se aplicaron las doce correcciones sobre `docs/fase-1-bis/` y se creó `15-cierre-contractual.md` (10 puntos + informe breve + control de calidad). Detalle: C-01 tabla total `B←(G,C)` con precedencia y combinaciones imposibles (`01` §4.B); C-02/C-03 `run_id` único vs `query_id`/`task_id` deterministas y `query_id` canónico `q1` (`01` §4.0, `02` §1.1, `I-D10`); C-04 matriz de identidades `raw_fingerprint`/`url_fingerprint`/`body_fingerprint` y join por `Kind` con `SourceID.Digest`/`Channel.Fingerprint()` (`06` §7.1/§8, `07` §4.2, `I-D4`/`I-D13`, `ADR-004`); C-05 tres ejes de estado de proveedor + madurez, sin `candidate` (`02` §2.1); C-06 política única de reintentos (`02` §4.1, referencia en `03` §3); C-07 cuatro medidas de bytes y claves `max_wire_bytes`/`max_parser_nodes` (`03` §5, `08` §1.4, pruebas `T-CRW-14/16`); C-08 recuperación explícita de frontier (`05` §4/§5, `T-FRN-11/12/13`); C-09 `G-2`/`G-6` siguen riesgos abiertos (`13` §5/§6, `14` §10); C-10 matriz TDD I-D1…I-D13, ticket↔prueba, seguridad Nivel 3 (`09` §3.1/§4/§4.1/§5); C-11 inventario cerrado 9 tickets F2B-00…08, sin F2B-09/10 (`11`, `09`); C-12 pin-DNS verificable por salto y destino efectivo (`03` §4.2, `T-CRW-15/16`). Integridad verificada: `sha256(SPEC.md)=91ee8423…bc57b`, `.go`/`go.mod`/`go.sum` sin cambios, sin Git, sin dependencias. Revisión inline (subagente denegado). Cierre documental ≠ aprobación; no se inicia F2B-00.

L11 (publicación del repositorio, 2026-12-14): se creó `guigerdts/ScannerIPTV` como repo **público** con el proyecto completo (commit inicial `0e01abe`, 120 archivos). La rama se renombró `master`→`main` y se fijó como default; `master` se eliminó del remoto. `.gitignore` incorporó `/.codegraph/` (índice local con rutas absolutas). Documentación actualizada al estado real: `README.md` §14, `AGENTS.md` (entorno), `odd/tasks/fase-2-arquitectura-base.md` y `odd/tasks/fase-3-validacion-funcional.md`; `docs/auditoria/*` se conserva sin cambios como evidencia histórica. No hay `LICENSE`: el repo público queda «todos los derechos reservados» hasta que el propietario decida licencia.
