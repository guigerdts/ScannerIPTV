# AGENTS.md

Greenfield repo. Read `README.md` (operational source of truth: decisions, contracts, roadmap),
`SPEC.md` (normative spec; dated corrections are recorded in its text), `docs/fase-0/` (environment, tech comparison, ratified
D1–D8, architecture, traceability, test plan) and `docs/fase-1/` (contracts, states and warnings, operating
rules — **approved by the owner on 2026-12-13**) before planning. This file records only what an agent would otherwise
get wrong.

## Project

Autonomous IPTV source discovery and validation system (`SPEC.md` v2): discover public IPTV sources on the
Internet by itself (providers, bounded crawler, persistent frontier, provenance), extract channels, validate
actual media, and emit a cleaned M3U. Manual file/URL/Xtream input is a complementary seed, never a
prerequisite. The discovery layer is **implemented and validated with real runs** (2026-12-15 report):
A-D1, A-D7 and A-D8 are met — real provider queries, 2291 channels extracted, and L5 `advance.ok` on
discovered sources. Public-source liveness varies between runs, which is a domain limitation, not a product
failure. Its contracts live in `docs/fase-1-bis/` and its engine in `internal/discovery/` + `iptvscan
discover`; the validation/consolidation/export half is implemented and tested locally. It is not a player,
not an HTTP availability checker, and not a module of any external IPTV app. Must run on Ubuntu/aarch64
inside Termux with no cloud backend of our own.

## Hard rules (a violation here is a failed task, not a nitpick)

- Never report a channel as working from DNS resolution, TCP connect, or HTTP 200 alone. `FUNCIONAL` and
  `FUNCIONAL CON ADVERTENCIAS` require **L5**: media time must actually advance over real bytes, measured by
  our own parser. L4 (ffprobe found tracks) alone is `INDETERMINADO`, never functional. ffprobe runs only
  at L4, never as a network probe and never again for L5. It receives a **local file** written by our
  transport, never a URL or headers: it must never do network I/O, follow redirects or fetch secondary
  manifest resources (SSRF barrier; `probe.remote_input_rejected`).
- Detect format from content, structure, and response headers. The extension is a hint only — wrong and
  missing extensions are normal input.
- Distinguish playlist vs. HLS manifest (master/media) vs. DASH MPD vs. TS container vs. XMLTV. A
  single-stream manifest is never a channel list. A valid MPD only enables L3; it never authorises a
  functional verdict. A direct stream is not invalid merely because it has no manifest.
- Preserve streaming URLs byte-for-byte: tokens, query params, paths, headers, embedded credentials. Keep
  `RawURL` and the effective `URL`; resolve only relative URLs, always against the right base (playlist
  after redirects, local playlist directory, or parent manifest).
- Preserve per-entry M3U directives (`#EXTVLCOPT`, `#EXTHTTP`, `#EXTGRP`) and re-emit them before the URL.
  Never export DRM/decryption directives (`#KODIPROP` licence keys): that entry is `NO COMPATIBLE`.
- Redact by default, not by allowlist: hide userinfo, every query value, the fragment, and all path
  segments except a harmless-looking last one. Never log Xtream passwords or header values. The output M3U
  keeps full URLs — that is what the player needs.
- Never declare a format, protocol, or portal (e.g. Stalker/MAG, W3U) supported without an implemented
  adapter **plus** a passing real test. Unsupported must be named precisely, not reported as a dead channel.
- W3U is classified as an **unsupported format** with an explicit reason: it never blocks product closure and
  requires no adapter, samples or external documentation to close. Never claim it supported or delete the
  precise rejection. A JSON catalogue adapter is a different requirement and is never confused with W3U.
- ScannerIPTV informs and validates technically; it does **not** certify ownership, licensing or legal
  authorization of sources. Never require manual per-source rights declarations and never block export for
  their absence: export follows D5/L5 only. The user alone is responsible for lawful use, and the official
  responsibility notice (`internal/cli/notice.go`, README) must stay in the CLI help and user docs.
- Never reduce scope downward (basic URL checker) or sideways (GUI, channel admin panel, player).
- No DRM, geoblock, auth, rate-limit, or access-control evasion. Only sources and credentials the user is
  authorized to use.
- The SQLite catalog is a rebuildable projection, not evidence authority. D6 redaction remains mandatory in
  journal, provenance, queries and manifests; the only ratified exception is `channel_endpoints.url` (0600)
  approved as D-A4. Health and EPG never rewrite `contract.State` or D5; catalog export is opt-in.
- Do not import, depend on, or modify any external IPTV player project. Output validation is governed by
  the project's own M3U output contract; an operator's optional check in an external player is never a
  requirement or acceptance criterion.
- Mocks and local mock servers prove pipeline mechanics and unit behavior; they never substitute for
  integration evidence from real authorized sources, and never count as acceptance proof. Never fabricate,
  extrapolate, or hand-wave a pass.
- Cross-origin headers: origin = scheme + normalized host + effective port. Never forward credentials,
  cookies, or custom `#EXTHTTP` headers when the origin changes. Strip `Authorization`,
  `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `Referer`, and every custom header; keep only a minimal
  allowlist (`User-Agent`, `Accept`, `Accept-Language`). Apply this to channel URLs, HTTP redirects, HLS
  variants/media playlists/segments/`EXT-X-MAP`, DASH init/media segments, and any secondary request. Never
  trust headers supplied by a remote manifest across origins. Tests must assert the effective received
  headers on two local origins, not merely that a sanitizer was called.
- Publish/cancel semantics: the successful atomic `rename` is the commit point. A cancellation before it
  must delete the temp file, return the cancellation, and publish nothing; after it, report publication
  confirmed. Never leave an ambiguous state between return value, final file, and journal.
- Randomness: an identifier with security implications must propagate `crypto/rand` failure as an explicit
  error; never fall back to a constant or `math/rand`. Tests inject a controllable reader (normal, error,
  short read, distinct IDs).
- Discovery scope: `SPEC.md` v2 (§1, §5, §9) defines autonomous discovery as the product's core. The engine
  exists in `internal/discovery/` and `iptvscan discover` (tickets `F2B-00`…`F2B-09`, `docs/fase-1-bis/`),
  with local tests and a documented CLI/config contract, validated by authorized real runs on 2026-12-15
  (A-D1, A-D7, A-D8 met; see `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`). On
  2026-12-23 the provider model was replaced and released in v0.5.0 (2026-12-24) by an autonomous
  capability registry: `internal/discovery/registry.go` `BuildAll` is the sole source of the provider
  universe, there is no fixed provider list, the six registered adapters are `github`, `gitlab`, `hn`,
  `iptvindex` (`ready`) and `webindex`/`websearch` (`configuration_required` until their config is declared),
  and each run reports availability, exact requirements, per-provider metrics and the eight aggregate
  metrics while `WebIndex` deduplicates index download/parse per URL. Real-run evidence for this change is
  `docs/operatividad/2026-12-23-registro-autonomo-capacidades.md`. Las correcciones forenses F-01–F-10
  (v0.5.1, 2026-12-25) están implementadas con pruebas de regresión y documentadas en
  `docs/operatividad/2026-12-25-correcciones-forenses-f01-f10.md`. An
  authorized real-provider run is still the only valid integration evidence; mock/local servers never count
  as acceptance proof. Public-source liveness varies between runs, so never present a `FUNCIONAL` observation
  as permanent availability. Do not add new dependencies, change executable interfaces, or widen
  discovery scope without a separate owner order. The implemented product still validates user-supplied
  sources (file, URL, Xtream) for the manual mode. Treat "autonomous" in execution contexts as *local
  execution without our own backend*, and in product contexts as *autonomous discovery*; always state which
  one you mean.

## Output contract

Full contract and manifest invariants live in `README.md` §11. The non-obvious part: publish atomically —
temp file → independent re-parse → verify every `#EXTINF`/URL pairing → only then move into place. Never
present a truncated or invalid list as success. Keep the nine classification states in one enum with one
source of truth.

## Environment (measured 2026-12-13, Ubuntu 25.10 PRoot on Termux, aarch64)

- 8 cores, 7.4 GB RAM **with swap in use** — keep RSS bounded; `/` is 97 % full (≈8 GB free), so fixtures and
  segment captures must be small and deleted after each run. Use `/tmp/opencode` for scratch.
- Available: python3.13 (`EXTERNALLY-MANAGED`, use `uv venv`), Node 22, Go 1.27 (`go version`; `go --version`
  is invalid syntax), gcc 15, clang 21, `uv` 0.11, curl, git, jq, sqlite3.
- `ffmpeg`/`ffprobe` 9.0.2 (Termux build) with `hls`, `dash`, `mpegts`, `rtmp` demuxers and `https`.
  **One ffprobe costs ~240 ms and 30 MB** — it is the most expensive operation in the system; use it only at
  the decode level, never as a connectivity probe. Measured 8× parallelism yields only 1.85× speedup.
- No local player (mpv/vlc/mediainfo absent). Loopback `127.0.0.1` bind works, so mock servers are viable.
- Repo Git en la rama `main`, publicado como `guigerdts/ScannerIPTV` (público desde 2026-12-14; visibilidad
  revisable). Fase 2 implementada (`cmd/iptvscan`, `internal/...`, `Makefile`); estado y evidencia en
  `README.md` §14 y §19.

## Tooling workflow (mandatory)

- **Context7** — consult official docs before adopting a library, API, protocol, or version, and record the
  reference in the decision. Do not rely on training data for library APIs.
- **Engram** — save decisions, discoveries, constraints, and fixes; recall at session start and on resume.
- **Codegraph** — once code exists, index it (`gentle-ai codegraph init --cwd .`) and use it for structure,
  dependency, and impact questions before refactoring. It is not applicable while the repo has no source.
- **GGA (obligatorio antes de cada commit)** — todo cambio revisable debe pasar por la auditoría de
  **Gentleman Guardian Angel (`gga run --no-cache`, configurado en `.gga` con
  `PROVIDER="opencode:opencode/hy4-flash-free"` y `RULES_FILE="AGENTS.md"`; el hook pre-commit opcional se
  instala con `gga install`)** **antes de ejecutar
  `git commit`**. La revisión nativa de Gentle AI (`gentle-ai review assess` / `review-integration/v2`) es
  complementaria cuando esté disponible, pero no sustituye al gate `gga`. No se crea el commit si `gga`
  bloquea o falla: se informa el bloqueo y se espera decisión expresa del propietario. La validación
  `go test -race` en CI Linux quedó superada para v0.5.1 (run 51820480018 sobre `1bf9eb6`); cada
  candidato nuevo requiere su propia corrida `-race`.
- If a tool is unavailable, say so and continue within verified evidence. Never simulate a tool result.

## Working rules

- Phase 0 is **ratified** (D1–D8). Phase 1 is **delivered, corrected (B1–B12) and approved by the owner on
  2026-12-13** (primary evidence: `SPEC.md` §24). Phases 2–3 are implemented and tested locally as a
  validator of supplied sources. The discovery layer is **implemented and validated with real runs**
  (see the Discovery scope hard rule and `docs/operatividad/2026-12-15-informe-operatividad-descubrimiento.md`):
  do not widen its scope, change executable interfaces or add dependencies without a separate owner order.
- D5 is inverted from what you may expect: the default export is **`FUNCIONAL` only**;
  `--include-warnings` adds `FUNCIONAL CON ADVERTENCIAS`; `--strict` cancels a config that enabled warnings.
  Never treat a warning as exported by default.
- Only `playback` warnings may downgrade a channel. Missing logo, EPG, group, or `tvg-name` are `metadata`
  warnings: they never change the state and never count as a playback problem.
- Build module by module, each with tests before it is wired to the next. A known failure is either fixed or
  turned into an explicit documented decision — never carried forward silently.
- Every defect gets root-cause diagnosis, a minimal fix, and a regression test that reproduces it. No
  speculative changes.
- Timeouts (DNS/connect/read/media), retries with backoff+jitter, concurrency, per-host connection caps,
  download limits, and classification thresholds are configuration with documented defaults — not hardcoded.
- Never persist full channel URLs in run history: store a fingerprint plus a redacted form (D6,
  `fase-1/03` §6). The redaction also covers path segments and query values.
- Build/test/lint commands: `make build`, `make test`, `make lint`, `make cover`, `make race` (localmente
  bloqueado por entorno en `android/arm64`; el CI Linux `.github/workflows/race.yml` ejecuta
  `CGO_ENABLED=1 go test -race ./... -count=1`). Una prueba:
  `CGO_ENABLED=0 go test ./internal/<pkg>/... -run <Test> -count=1 -v`.
  Todo se compila con `CGO_ENABLED=0`; detalle en `README.md` §19.1.
- Product status lives only in `README.md`: update its roadmap checkboxes and acceptance criteria when a
  phase or milestone closes, citing the evidence. Never tick an item without reproducible proof.
