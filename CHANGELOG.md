# Changelog

All notable changes to this project will be documented in this file.

## Unreleased

- REF-018/023: update the pure Go SQLite driver to v1.42.2, with its matching
  libc. Fix leaked WAL readers during query cancellation and late interrupts
  affecting later queries. Add real-SQLite cancellation/checkpoint regressions;
  preserve purge deadlines and conservative handling of uncertain transactions.


- REF-023: automatic SQLite history cleanup after migrations at startup and at
  01:00 local: audit 14 days, unreferenced retired sessions and definitively
  released leases 7 days. Verified online pre-purge backups are kept 7 days.
  SQLite schema 2 records definitive release timestamps and adds retention
  indexes. Safety obligations and live references remain protected. HTTP 1.36.0
  and administrator `dccctl maintenance purge` provide diagnostic/default and
  explicit apply modes, configurable categories/ages and partial reports.
  Added storage inventories, bounded batches and maintenance alerts.

- REF-015a: configurable login failure limits (3/account+IP/minute, 3/IP/minute)
  and two concurrent password checks by default. IP failures aggregate all
  account names; one source no longer exhausts an account's quota on another
  source. Retain the JSON configuration keys, with NAT-adjustable thresholds
  and a sliding 60-second window. HTTP 1.35.0 documents 429 with
  Retry-After. Existing sessions and safety commands keep their normal paths.

- REF-020: replace the WebSocket wire implementation with pinned coder/websocket.
  Preserve JSON events and native clients; accept fragmented text messages with
  a 1 MiB aggregate limit, reject malformed frames and enforce bounded shutdown.
  Browser origins must match the server host; native clients without Origin
  remain supported. Snapshot payloads above 1 MiB remain unsupported.

- REL-007: file logs with a preserved logrotate policy (14 archives, daily or
  100 MB at the next check) and service-aware SIGHUP reopening. Installation
  supports SysVinit, OpenRC and systemd; systemd can write its protected log
  directory. Fixed monitoring template names and per-platform collector paths.
  Added Linux service/rotation checks and real Prometheus/Grafana provisioning
  checks to snapshot and pre-publication CI; hardware/endurance remain separate.

- REL-006: publication now requires tests, race checks and vet on the tagged
  commit, dated changelog notes, checked archives and a simulator smoke test
  covering bootstrap, versions, log reopening and backup/restore. Assets are
  built without publishing, then uploaded only after these checks pass.

Planned server release: 2.0.0.

### Fixed

- Align current contract and archive versions across operator/client guides,
  the README and Markdown/HTML examples. Preserve frozen contracts and dated
  validation results, clarify the SQLite compatibility boundary, and document
  HTTP 1.36.0 maintenance. Pin the monitoring Compose images to the versions
  used by validation: Prometheus v3.5.0 and Grafana 11.6.0.

- REL-001: release archives now include top-level guides, deployment files,
  benchmark profiles and their README. Post-build inventory and SHA-512 checks
  reject missing, altered or unsafe archive members. CI checks actual archives;
  GoReleaser is constrained to v2 in CI and publication.

- Reconcile the remaining-work checklist with delivered server features and
  separate DCC-EX, z21/R-BUS and signal bench acceptance from deferred client
  work and future extensions.

- Refresh deterministic benchmark layout archives for format 12 and explicit
  turnout initialization sequences, restoring generator consistency checks
  after DEX-TURN-007.

- Accept fresh z21 system status without waiting for a secondary X reply,
  preventing repeated two-second disconnects and R-BUS rescans after recovery.
  An X-only response retains the transport with track power unknown; missing
  status still invalidates occupancy at degraded. Concurrent probes follow
  network/power epochs and reject retired replies. Obsolete feedback frames
  have a separate resynchronization log/metric with received/current generations
  and never update the occupied-address logging cache.

### Added

- Hardware bench description templates for DCC-EX/Mega/OKKIE and z21/R-BUS.
  Record component hardware revisions, embedded firmware/build versions,
  wiring, detection coverage, address mappings and reference configuration.
  TrainPilot executable/API versions and the actual software environment belong
  to each dated test campaign, independently of the bench description.

- Record the reported z21 start/R-BUS bench configuration, firmware 1.43,
  supply readings and 10819 addresses/used inputs. Extend the generic bench
  template with serial number, voltage, RailCom and detector-input fields.

- Track-relative signal anchors follow line and cubic paths using arc length.
  Added administrator drawing PUT with atomic ETag checks, context revisions
  and layout.presentation.changed events. Drawing-only edits preserve running
  signals and occupancy. Section deletion cascades to signals and retires old
  endpoints before publication; dry-run exposes deletion effects. Legacy imports
  cannot erase anchors. HTTP 1.34.0, Events 1.26.0 and layout 16. Shared geometry
  fixtures cover client parity; macOS changes and hardware acceptance are separate.

- Custom business aspects and server-side declarative selection rules, including
  N+1/N+2 occupancy, route/turnout guards, signal dependencies and stable-time
  conditions. Signal API writes copy presets into exclusive instances and can
  update aspects and DCC mappings atomically. Opaque client presentation metadata
  is persisted and synchronized without affecting DCC when edited alone.
  HTTP 1.33.0, Events 1.25.0 and layout 15; legacy rules remain compatible.

- SIG-023: SNCF_BAL_4 separates the protective two-red C from block-stop S.
  Established routes, fresh turnout states and free turnout protection zones
  gate less restrictive aspects, including queued S commands. Conflicting route
  reservations are tested concurrently; cancellation restores C. Downstream
  warning propagation, manual limits, API and archives are covered. HTTP 1.32.0,
  Events 1.24.0, layout 14; physical turnout/signal acceptance remains pending.

- SIG-022: cumulative SNCF_TID_3 direction indications follow explicit route
  mappings and fresh turnout observations. Ambiguous or unavailable directions
  go dark. Indicators may share a mast with an explicitly associated main signal
  but cannot authorize movement or act as its downstream signal. HTTP 1.31.0,
  Events 1.23.0, layout 14; three-LED bench acceptance remains pending.

- SIG-021: SNCF_MANOEUVRE_2 (Cv/M), using the existing manual aspect command
  and permissions. M requires an explicit request; routed shunting also checks
  the established path and every route block continuously and before dispatch.
  Restrictions and recovery discard old requests. HTTP 1.30.0, Events 1.22.0.
  Two-LED bench acceptance remains pending; flashing white is deferred.

- SIG-024: configurable nine-light decorative preset, local lamp positions and
  optional decoder light/target/flashing capabilities. Reject incompatible
  bindings and changes to capabilities of in-use decoders. Complex profiles
  round-trip through SQLite, API and layout archives; decorative profiles remain
  manual and grant no movement authority. HTTP 1.29.0, Events 1.21.0, layout 13.
  Hardware flashing is driven by configured decoder codes; no bench is claimed.

- REL-005: prepared 2.0.0 release notes and coherent installation, backup,
  command and compatibility guides. Current summaries identify HTTP 1.28.0,
  Events 1.20.0, layout 12 and rolling-stock 7 while preserving delivery history
  and outstanding physical acceptance limits.

- REL-004: offline checksummed backups through `dccd backup create`, with
  configuration, SQLite/WAL files and configured TLS material. Database instance
  locks reject maintenance while the server runs. Restore verifies checksums,
  archive limits and SQLite integrity into a new private directory, preserves
  original configuration and rewrites local paths without starting any hardware.

- REL-003: production configuration with persistent paths and demo/test APIs
  disabled, explicit Linux installation and systemd, SysVinit and OpenRC services.
  Installation preserves existing configuration and never starts a central.
  The administration socket uses /run/dccd outside private /tmp namespaces.
  Optional file logging supports lossless writer reopen on SIGHUP; service
  reload reopens logs without reloading configuration or moving hardware.

- REL-002: shared application version, commit and build date injected into all
  four binaries, available through `--version` and `system/info.build`.
  `serverVersion` now identifies the actual build. HTTP 1.28.0 is additive;
  event/archive formats and minimum client versions are unchanged.

- Release-readiness audit excluding endurance: snapshot archive inventory,
  native simulator startup and version checks, with prioritized follow-ups for
  missing distribution files, build identification, production configuration,
  data recovery, publication checks and operations documentation.

- DEX-TURN-010 preparation: declared-mode bench procedure and report template
  covering recovery, missing/restored objects, conflicts, explicit initialization,
  occupancy/route guards and safety priority. Protocol and mechanical observations
  and recovery timing are recorded separately. Every physical result remains
  NOT_TESTED; the hardware acceptance ticket stays open pending bench execution.

- DEX-TURN-009: complete declared DCC-EX server lifecycle scenarios with a
  persistent SQLite database and loopback TCP central, covering explicit safety
  initialization, route/signal decisions, connected/reconnected clients, server
  restart and targeted recreation of missing objects. Interrupted creation never
  acquires ownership; interrupted output commands are not replayed. Power-off
  priority over silent reads and the required regression matrix are verified
  independently. Full race and CGO-disabled suites pass 1,478 tests; vet and
  Linux ARM64 compilation of all four binaries pass. Hardware qualification
  remains pending.

- DEX-TURN-008: read-only declared turnout diagnostics through GET
  `/turnouts/diagnostics`, the Go client and `dccctl turnouts --diagnostics`.
  Cached preparation stages, local associations and stable reason codes explain
  conflicts, refusals, timeouts and initialization requirements. Opt-in logs
  deduplicate per-output failures/recovery; bounded metrics cover preparation.
  Identical turnout readback no longer duplicates state events. Operation and
  maintenance procedures are documented. HTTP 1.27.0; Events/layout unchanged.

- DEX-TURN-007: explicit guarded turnout initialization through POST
  `/turnouts/{id}/initialize`, the Go client and `dccctl turnout ID POSITION
  --initialize`. Configurable endpoint sequences are universally checked against
  valid vectors and persisted/exported; optional per-step waits use milliseconds.
  Initialization requires current power, known free turnout blocks, idle routes,
  prepared outputs and a completed restrictive signal barrier. It is cancelable,
  never automatic, reissues matching targets and invalidates uncertain partial
  results. HTTP 1.26.0, Events 1.20.0 and layout format 12 preserve legacy reads.

- DEX-TURN-006: route turnout query caches now retain per-output connection,
  power, binding and observation tokens. Complete compound rounds and final
  opening checks reject changed or uninitialized outputs while independent
  routes remain usable. Declared DCC-EX disconnects, power interruptions and
  repeated identity frames invalidate readiness; full report queues retain the
  invalidation boundary. REST, topology and WebSocket snapshots project current
  usable station observations instead of reviving stored positions. Unknown
  notifications invalidate runtime caches and pending commands. Sensor refresh
  on an existing TCP stream no longer repeats discovery or resets initialization.
  Existing occupancy policies, opening stability and safety priority are retained.

- DEX-TURN-005: prepared DCC-EX turnout objects now use native `<T id state>`
  commands with targeted definition/state readback. A write, missing reply or
  refused same-target command never confirms state. Declared outputs require
  explicit initialization and current MAIN power; native initialization is a
  separate driver operation pending its guarded public action in 007. Initialized
  external state changes have `station` quality and carry internal epoch fences.
  Power loss invalidates initialization. REST/WebSocket compound-turnout tests
  cover declared mode alongside raw DCC-EX and z21. HTTP advances to 1.25.0 with
  the `turnout_initialization_required` conflict; event/archive versions remain unchanged.

- DEX-TURN-004: declared-mode startup/reconnect/layout reconciliation now runs
  independently of safety command dispatch. It reserves stable object IDs,
  preserves conforming owned objects, creates missing DCC definitions and only
  corrects an address when the previous locally created definition still matches.
  Foreign or incompatible objects remain intact. Configuration leases cancel
  obsolete preparation; creation requires acceptance plus definition readback
  before provenance is persisted. Prepared objects remain uninitialized and
  runtime positions are invalidated. No position, global flush, deletion or
  EEPROM save/erase command is issued; native turnout control remains disabled.

- DEX-TURN-003: bounded DCC-EX 5.6.6 turnout inventory and targeted definition/
  state reads, including hidden objects, typed/legacy `H` replies and distinct
  state broadcasts. Serialized rounds use a targeted `JT` terminal response;
  expired or ambiguous streams are retired so late frames cannot satisfy new
  requests. Binding, connection and power changes invalidate pending reads.
  Binary queries retain unknown state until explicit initialization. Raw mode
  remains unsupported for turnout queries and safety commands do not wait for
  read replies. No provisioning or native turnout writes are enabled yet.

- DEX-TURN-002: deployment-local SQLite associations between turnout endpoints
  and DCC-EX objects, with stable IDs, inventory-aware reservations, revisions,
  retained retired IDs and explicit creation provenance. Declared mode requires
  `station.dccexTurnoutIdentity`; changing central installations requires a new
  identity. Layout archives preserve local associations on reimport but never
  export ownership to another installation. Existing public schemas and archive
  versions remain unchanged. Allocation performs no hardware I/O and establishes
  neither a fresh observation nor initialized state.

- DEX-TURN-001: opt-in `station.dccexTurnoutMode` (`raw` by default, or
  `declared`), with configuration validation and fail-closed driver wiring.
  Declared binary control remains unavailable until object preparation is
  implemented; it never falls back to raw commands. The protocol review and
  layer contract document strict initialization after uncertain state continuity,
  object ownership, firmware 5.6.6 limits and the absence of implicit movement
  or EEPROM save/erase commands. No hardware qualification is claimed.

- `trainpilot_tickets/Lot_D/AUTO-005`: bounded per-signal causal journals via
  `GET /signals/{id}/journal`, with occupancy, route, wire aspect, synchronization
  generations and computed/desired/commanded/reported state. Context-only
  changes do not duplicate WebSocket events. Dedicated bounded metrics distinguish
  recovery, refresh, failed and preempted dispatches and unknown states. HTTP
  advances to 1.24.0; reproducible software scenarios and physical bench steps
  are documented. Final scenarios also reject a route that bypasses its oriented
  signal and keep conflicting-route selection deterministic. No physical
  acceptance is claimed.

- `trainpilot_tickets/Lot_D/AUTO-004`: recovery revalidates route turnout
  positions using fresh read-only endpoint queries, fenced by synchronization
  epochs. Compound turnouts require a complete query round. z21 and simulator
  support querying; unsupported/unknown route observations retain STOP.
  Automatic recovery openings are paced by `signalling.resyncInterval` (50 ms
  default); STOP bypasses pacing and queue waits do not consume I/O timeouts.
  Physical z21/R-BUS/ATtiny acceptance remains pending.

- `trainpilot_tickets/Lot_D/AUTO-003`: manual openings obey established route
  direction, conflicts and turnout locks, with continuous and final dispatch
  checks. Route/turnout mutations preempt in-flight openings; atomic reservation
  checks prevent concurrent claims on shared resources. Mode changes remain
  explicit and audited; restart/release never replay a manual opening.

- `trainpilot_tickets/Lot_D/AUTO-002`: automatic BAL selects the unique active
  signal route and rejects route conflicts or unconfirmed turnout positions.
  Configurable real-time `signalling.openingDelay` defaults to 500 ms; less
  restrictive aspects wait for stability, restrictions are immediate. Protected
  UNKNOWN stays STOP; only the following block UNKNOWN retains WARNING.

- `trainpilot_tickets/Lot_D/AUTO-001`: multiple explicit route bindings per
  signal, each with a next signal or terminal limit. Dependencies follow oriented
  track and route turnout positions; invalid references and dangling deletions
  roll back. Legacy fixed downstream definitions remain supported. Layout format
  11, HTTP 1.23.0 and Events 1.19.0 carry the configuration.

- `trainpilot_tickets/Lot_B/SIG-007` server-side configuration notifications
  with stable resource IDs, emitted only after committed CRUD changes and
  suppressed for identical PUTs. Snapshots include decoder profiles and share
  a configuration boundary with imports, mode changes and runtime reloads.
  WebSocket tests cover CRUD, failures, reconnect, empty arrays and concurrent
  configuration changes; existing sequence-gap recovery stays in place.
  Events advance to 1.18.0. The macOS part remains deferred by user request.
- `trainpilot_tickets/Lot_B/SIG-006` administrator CRUD for signal definitions,
  signalling profiles and decoder profiles, plus read-only preset catalogs and
  typed Go client methods. Creation cannot overwrite an existing ID. Referenced
  resources, invalid mappings and address conflicts are rejected transactionally.
  Removed/remapped endpoints receive their old stop before commit; failed or
  preempted writes retain configuration. Runtime and occupancy are invalidated
  before acknowledgment. Existing manual-command protections and report quality
  remain authoritative. HTTP advances to 1.22.0; macOS work remains deferred.
- `trainpilot_tickets/Lot_B/SIG-005` reusable decoder profiles and explicit
  logical-to-hardware aspect bindings, with the ATtiny85 target-A preset.
  Referenced mappings require cloning before code changes; profile switches
  preserve placement and legacy inline mappings remain supported. Manual-only
  DARK coexists with the three automatic BAL roles. SQLite migration and layout
  format 10 preserve configuration across restart; HTTP advances to 1.21.0.
- `trainpilot_tickets/Lot_A/SIG-004` extended-accessory diagnostics for z21,
  DCC-EX and simulator: standalone `dccd diagnostic extended-accessory` and
  authenticated `dccctl diagnostic extended-accessory` through configured
  signals and existing server safety checks. Dry-run reuses driver encoders
  and shows z21 LAN bytes, binary, converted address and XOR, or DCC-EX text.
  One-shot dispatch has bounded discovery, explicit hardware targets and JSON
  results without physical acknowledgment. Loopback transport/API tests and a
  four-aspect address-10 bench procedure complement the pending SIG-019 recipe.
- SIG-018 end-to-end automatic BAL scenarios through REST/WebSocket, simulator
  feedback and a UDP z21 fixture using the real driver. They verify stop-first
  startup/recovery, partial R-BUS snapshots, recovery without train movement,
  import invalidation and connected/reconnected clients. Live API versions are
  checked against OpenAPI/AsyncAPI; conformance and legacy regression coverage
  are documented. Physical acceptance remains pending in SIG-019 and SIG-020.
- SIG-017 bounded signal queue (64 pending, one worker), per-signal coalescence,
  stop priority and generation checks immediately before transport. Emergency
  stop/power-off preempt signal I/O through the shared gate; feedback reception
  stays independent. Emergency stop latches opening inhibition. The configurable
  `signalling.safetyDispatchBudget` defaults to 100 ms; private metrics measure
  server dispatch and overruns without dropping overdue safety commands.
- SIG-016 restrictive recovery with bounded stop retries (250 ms to 2 s), fresh
  occupancy after layout import and stop-first resynchronization on detectable
  decoder reset. Optional `signalling.refreshInterval` defaults to `0s` (off);
  repeated aspects still cross current safety checks. Failed commands leave
  physical state unknown. A decoder-local watchdog remains a hardware requirement.
- SIG-015 automatic BAL control from atomic occupancy snapshots, with bounded
  cycle propagation, coalesced recalculation and validation before dispatch.
  REST and WebSocket expose calculation/occupancy revisions; HTTP advances to
  1.20.0 and events to 1.17.0. Unsupported rulesets remain unavailable.
- SIG-014 pure BAL three-aspect calculation using configurable profile roles,
  explicit terminal limits and current-generation downstream command validity.
  Unknown/occupied protection remains restrictive; cycles are deterministic
  without recursion. The calculator performs no I/O; automatic dispatch is
  integrated by SIG-015 through SIG-017.
- SIG-013 DCC-EX extended signal commands for the observed, verified 5.6.6
  firmware. Advertised limits are addresses 1..2040 and aspects 0..31; wider
  codes are rejected without truncation. Startup/reconnection queries identity
  and power without replaying commands. Writes are bounded and cancelable;
  successful transport never manufactures a signal report. Power-stream epochs
  reset signal targets and protected-block observations before new openings.
- SIG-012 z21 extended-accessory packets with independent RCN-213 addressing,
  firmware discovery (1.40 minimum), explicit capabilities and last-command
  observations marked as station reports. Network/power recovery discards old
  reports and firmware knowledge without replaying openings. UDP reference
  vectors, limits and cancellation are covered; physical acceptance is SIG-019.
- SIG-011 sequenced signal state, command/result and mode events, plus signal
  definitions/runtime and profiles in WebSocket snapshots. Identical runtime
  states are deduplicated; real repeated writes retain their command events.
  Events advance to 1.16.0 with live snapshot recovery after queue overflow.
  Internal filtered subscriptions prevent signal traffic from triggering reloads.
- SIG-010 authenticated REST signal/profile reads, aspect/mode commands, typed
  Go client methods and conformance inventory/checks. HTTP advances to 1.19.0
  with optional server signalling capabilities. Layout imports cancel pending
  signal commands and reload restrictive runtime state before acknowledging.
- SIG-009 manual signal aspect/mode commands for dispatchers and administrators,
  with actor/result auditing, protected-block checks and priority cancellation
  of pending openings by stop commands. Manual openings are not replayed after
  occupancy or availability changes. Automatic activation is explicitly rejected
  until SIG-014; returning to manual persists the mode and resets the target.
- SIG-008 client-independent signal runtime service with coherent snapshots,
  cancellation, configuration reload and restrictive commands at startup and
  after recovery. Driver observations retain their reported quality; transport
  errors never confirm an aspect. Unsupported drivers remain readable and
  automatic definitions stay inhibited until the lot D rules engine is available.
- SIG-007 layout archives version 9 with configurable signal profiles,
  definitions and independent graphical symbols. Older layouts remain importable,
  invalid references roll back atomically and runtime aspects are excluded.
  Rolling-stock archives remain version 7; HTTP advances to 1.18.0 and events
  to 1.15.0. An optional signallingRevision separates signal metadata from the
  historical topology checksum, preserving existing graph clients.
- SIG-006 signal definitions in the revisioned topology, with oriented block
  membership, explicit downstream continuity, cycle-safe validation, endpoint
  ownership and atomic layout replacement. Legacy layouts remain compatible;
  HTTP advances to 1.17.0 with optional signal/profile definitions.
- SIG-005 transactional SQLite persistence for signal profiles, definitions,
  oriented references and unique extended endpoints. Existing databases migrate
  without restoring runtime observations; conflicting edits roll back atomically.
- SIG-004 extended-accessory simulation with independent addresses, command
  history, assumed reports, deterministic delays/errors, reset/reconnection
  fencing and replayable scenario actions. Binary accessory state is separate.
- SIG-003 optional DCC extended-accessory controller and observation contracts,
  portable validation, explicit capabilities/limits and dispatch without implied
  physical confirmation. Existing station drivers retain binary control.
  HTTP and event contracts advance to 1.16.0 and 1.14.0 respectively.
- SIG-002 manufacturer-independent signal definitions and configurable
  profiles, with semantic aspect roles, multiple targets, up to nine lights,
  dark/combined indications and a representation for future flashing aspects.
  Includes an isolated SNCF BAL preset, explicit ruleset selection, validated
  DCC aspect mappings and runtime initialization without physical confirmation.
- SIG-001 signalling specification for the 2.0.0 work: explicit downstream
  signals or terminal limits, configurable signalling profiles and semantic
  roles, separate logical and reported states, and manufacturer-independent
  DCC extended-accessory aspect mappings. The ATtiny decoder is the initial
  test bench. Includes compatibility planning and acceptance criteria. ABC braking
  remains a separate future hardware study.

### Changed

- Reconcile `trainpilot_tickets/Lot_A/SIG-003` (2026-11-25) with existing z21
  GET/INFO handling and qualified station reports. Verify the current broadcast
  mask against the protocol and add unsolicited known/unknown UDP fixtures.
  Real station captures remain part of SIG-019; the new CLI ticket stays open.
- Reconcile `trainpilot_tickets/Lot_A/SIG-002` (2026-11-25) with the existing
  z21 driver. Add exact address-10 packets for prototype codes 0..3 and a basic
  versus extended addressing regression. Record the working ATtiny85 breadboard
  and its configurable mapping; full SIG-019 hardware acceptance remains open.
- Reconcile `trainpilot_tickets/Lot_A/SIG-001` (2026-11-25) with the delivered
  extended-accessory contract and signal service/API guards. Document existing
  coverage and the shared signal-unavailable error without introducing duplicate
  APIs or confusing the new ticket identifiers with the original backlog.
- Record the approved lot D plan: a configurable server-side emergency-stop
  latency target, defaulting to 100 ms, and optional aspect refresh disabled by
  default. SIG-019 awaits the decoder prototype and post-fix R-BUS bench tests;
  SIG-020 is deferred until DCC-EX occupancy detection is available. These are
  planned requirements; no runtime configuration is introduced by this update.
- Document the approved lot C signalling behavior for 2.0.0: send the configured
  stop fallback without a connected client at startup, after layout import and
  after communication or track-power recovery, once transmission is available.
  Automatic activation remains unavailable until the lot D rules engine ships.
  Extended z21 accessories require firmware 1.40 or newer; the declared DCC-EX
  bench firmware is 5.6.6. Implementation is covered by SIG-008 through SIG-013 above.

## v1.1.1 - 2026-11-18

Documentation-only release; no functional changes from v1.1.0.

### Fixed

- Move the changes shipped in v1.1.0 out of `Unreleased` into a dated release
  section so distribution archives include the corrected release history.

## v1.1.0 - 2026-11-18

Physical railway topology, integrated z21 R-BUS block occupancy, and momentary
locomotive functions.

### Added

- Per-locomotive function definitions with a `momentary` setting, defaulting
  to `false`. Momentary functions stay active while pressed and turn off on
  release. Missing definitions preserve existing settings on update.
- Server-side tracking of held momentary functions, with OFF commands after
  client disconnection, lease release, expiration or takeover, and session
  invalidation. Failed OFF commands are retained for retry.
- Physical railway topology with validated nodes, track sections, turnout
  ports and conditional connections, normalized SQLite persistence, and
  deterministic export.
- Indexed static topology graph with connected components, cycles and
  structural diagnostics, plus conservative active views based on confirmed
  reported turnout positions.
- Topology queries and deterministic pathfinding with oriented traversals,
  turnout requirements, and exclusions for sections, turnouts and blocks.
- Authenticated topology REST reads, revision-based WebSocket synchronization,
  and `dccctl topology` inspection and validation commands.
- Physical block membership for track sections and turnouts, with ownership
  and connectivity validation kept separate from detector mappings.
- Optional entry and exit nodes on route definitions, physical-path validation,
  and diagnostics for inconsistent routes or undeclared shared resources.
- Integrated z21 R-BUS occupancy through persisted provider, sensor and block
  mappings, with explicit `unknown`, `free` and `occupied` states.
- Conservative multi-source occupancy aggregation, including source priority,
  required observations, freshness and command-station availability. REST,
  WebSocket snapshots and change events expose the same aggregated state.
- Authenticated single and batch external occupancy observations through the
  restricted `sensor` role, and per-source diagnostics for dispatchers.
- Graphical layout presentation stored and imported atomically, with an
  authenticated read API and a revision independent from physical topology.
- Administrator-only layout archive dry-run validation with structured
  diagnostics and rollback before publication.
- Editor diagnostics for turnout endpoint vectors, duplicate addresses,
  simple-turnout shape and topology position mismatches.
- Optional feedback logging to STDOUT through `--log-feedback` or
  `diagnostics.logFeedback`. R-BUS logs report state transitions and the
  complete sorted list of occupied addresses, including unmapped detectors.
- Linux `386` release archives alongside the existing macOS and Linux
  `amd64` and `arm64` targets.

### Changed

- The HTTP contract advances from `1.7.0` to `1.15.0`, and the event
  contract from `1.9.1` to `1.13.0`, including locomotive function definitions.
- Layout archives advance to version 8, including physical topology, block
  resource membership, occupancy provider configuration, graphical
  presentation and provider track-power dependencies. Versions 1 through 7
  remain importable.
- Rolling-stock archives advance to version 7 to retain function definitions,
  with support for importing older libraries.
- Runtime occupancy observations are excluded from layout archives and are
  not restored after a server restart.
- Legacy feedback mappings migrate to the generic occupancy provider and
  sensor model. Configuration alone never implies that a block is free.
- Route reservation and activation reject both occupied blocks and blocks
  with unknown occupancy. Activation rechecks occupancy before turnout commands.
- WebSocket snapshots expose `topologyRevision` and
  `layoutPresentationRevision` so clients can refresh the corresponding
  definitions independently.

### Fixed

- R-BUS recovery integration tests select scan requests for the renewed UDP
  endpoint, ignoring startup retries left queued on slower CI runners. Both
  network and track-power recovery tests now exercise this case explicitly.
- RBUS-003: declare provider track-power dependencies, invalidate dependent
  observations during OFF, unknown power or electrical faults, and acquire
  fresh sensor states on recovery. Power generations reject queued old reports
  while preserving independent providers. z21 and DCC-EX refresh sensor state
  without replaying driving commands; source diagnostics expose the dependency.
- RBUS-002: apply each 80-input R-BUS frame as one occupancy batch, ignoring
  unmapped inputs while preserving explicit-source and wildcard precedence.
  Same-block transfers no longer publish a false free state, and transition
  logs report the final occupied-address set for the frame.
- RBUS-001: invalidate station occupancy from `degraded`, fence queued feedback
  by generation, and reacquire both R-BUS groups after network loss using a
  renewed UDP endpoint. Wildcard mappings are included and partial replies
  never restore unobserved sensors.
- Server startup explicitly queries both R-BUS groups, covering inputs 1
  through 160. Already occupied detectors update blocks and connected clients
  without requiring a new physical transition.
- Missing R-BUS group replies are retried. The driver retains a complete
  startup snapshot and no longer discards observations when its feedback
  queue fills.
- Empty locomotive lists serialize as `[]` instead of `null`, allowing
  clients to connect to a server with an empty rolling-stock database.
- Benchmark feedback injections start from the simulator's current sensor
  states, are serialized per sensor, and advance local state only after
  success, preventing false missing-event failures across successive runs
  or when concurrent requests are reordered or rejected.

## v1.0.0 - 2026-09-28

### Fixed

- Benchmark profiles can set a dedicated login timeout without relaxing
  command and WebSocket deadlines.
- Simulator scenarios that miss the measurement deadline now fail explicitly instead of producing an empty summary.

- Concurrent event publishers now preserve sequence order for every subscriber.
- Benchmark resynchronization snapshots supersede pending action expectations
  that can no longer be proven by an incremental event.
- Benchmark reports retain bounded, sanitized classifications for unexpected
  operation errors without storing raw messages or credentials.
- WebSocket snapshots now use the current event bus sequence instead of a constant value.
- Client WebSocket heartbeats no longer consume server event sequence numbers.
- Emergency stops, track power cuts, and zero-speed commands now preempt queued throttle or function commands.
- Driving commands are explicitly inhibited while the emergency stop remains active or track power is off or unknown.
- A lease heartbeat sent exactly at its expiration time can no longer reactivate an expired lease.
- Revoked tokens are distinguished from naturally expired tokens without exposing internal details.
- Old or duplicate WebSocket events are filtered without losing events published while a snapshot is being generated.
- WebSocket queue overflows now evict the oldest queued event and preserve the
  newest one, allowing resynchronization on the same connection. A write
  deadline still closes the connection.
- Layout imports now atomically reject changes to or deletion of a `pending` turnout, as well as sharing one accessory address across multiple turnouts.
- The Unix-socket administration integration test now uses a short temporary path compatible with the macOS socket path limit.
- Late accessory feedback can no longer restore a stale `pending` command state after a turnout command has failed or timed out.
- Accessory feedback now loads only the turnout associated with its address, avoiding quadratic SQLite work under concurrent reports.
- Multi-driver accessory contract tests now use a load-tolerant confirmation deadline on CI runners.
- Deterministic fixture tests now compare logical ZIP entries instead of
  platform-dependent compressed bytes.
- The 50-WebSocket benchmark integration test now scales its scenario windows
  and operation timeout under the race detector.
- Long-running benchmarks now refresh virtual-user sessions before access-token
  expiry and recover authenticated WebSocket handshakes with bounded retry.

### Added

- Typed station contract for binary DCC accessories, portable linear-address range validation, and a generic provider for qualified feedback.
- z21 `LAN_X_SET_TURNOUT` accessory commands, configurable pulse and safe deactivation, correlated `LAN_X_GET_TURNOUT_INFO` queries, and state broadcasts without invented positions.
- DCC-EX accessories aligned with `<a linear 0|1>`, including portable-range validation, `assumed` feedback, concurrent TCP tests, and no replay after reconnection.
- Simple and compound turnout model with binary endpoints, explicit logical positions, inversion, physical-state resolution, SQLite migration, and backward-compatible archives.
- Persistent authentication with revocable access and refresh tokens.
- User administration through a local Unix socket only.
- Locomotive CRUD with DCC address validation and role-based access control.
- Exclusive control leases with heartbeats, expiration, and a controlled stop before release.
- Track power, emergency stop, speed, and function control.
- Blocks, turnouts, routes, and feedback-to-block mappings.
- Simulator, Z21 UDP, and DCC-EX TCP drivers behind a common abstraction.
- Z21 `online`, `degraded`, and `offline` states, with active commands rejected while offline.
- Versioned rolling-stock and layout import/export using ZIP archives.
- `dccctl` and `dcc-api-conformance` tools.
- OpenAPI and AsyncAPI contracts, plus reusable client contract scenarios.
- WebSocket snapshot on connection and resynchronization through `client.snapshot_request`.
- CGO-free macOS/Linux builds and GoReleaser v2 archives.
- Example systemd service and Linux configuration.
- Complete session-filtered WebSocket snapshots, with sequence-gap, resynchronization, reconnection, and token-expiration tests.
- Stable error categories and codes for authentication, authorization, validation, safety, and command-station unavailability.
- Verified inventory of public endpoints and passive, active, and configuration-mutation conformance scenarios.
- Separate compatibility and migration policies for HTTP and WebSocket.
- Public `locomotiveControlStates` snapshot state to distinguish free locomotives from locomotives controlled by the current session, another session of the same user, or another user.
- Explicit lease takeover endpoint between sessions of the same user, with a zero-speed stop, atomic lease transfer, and `locomotive.control.transferred` event.
- Deterministic simulator foundation with explicit state, injectable clock, deeply copied snapshots, accessory introspection, and reset without disconnection.
- Deterministic accessory simulation with desired and reported states, immediate or delayed confirmation, missing confirmation, and inconsistent feedback.
- Binary `position1`/`position2` endpoint simulation, qualified position events, external reports, address-specific faults, and simple, three-way, double-slip, partial-failure, and stale-confirmation scenarios.
- Injectable simulator electrical telemetry covering currents, voltages, temperature, programming mode, power loss, overheating, and short circuits.
- Deterministic injection of `online/degraded/offline` connectivity, context-aware delays, and operation-specific errors with occurrence limits in the simulator.
- Simulated feedback with observable physical state, repeated events, deterministic bouncing, intentional event loss, explicit saturation, and multi-block integration.
- Strict and deterministic JSON v2 scenario engine, with backward-compatible
  v1 loading, manual advancement without real sleeps, cancelable real-time
  execution, observable control state, and versioned reference scenarios.
- Authenticated simulator test API for snapshots, reset, connectivity, telemetry, feedback, accessories, faults, and scenarios, entirely absent with hardware drivers or when `testAPI=false`.
- Twelve reference simulator scenarios executed in logical time by the HTTP/WebSocket integration suite and CI, covering no replay after an outage, telemetry, feedback, and accessory confirmation.
- Generic publication of simulator-injected status changes through `station.StatusEventProvider`.
- Comprehensive virtual test-bench guide for client development, with HTTP/WebSocket examples, scenarios, and PlantUML diagrams, included in release archives.
- Turnout controller with safe multi-endpoint transitions, qualified confirmation, configurable timeout, per-device serialization, partial-failure handling, and external changes.
- REST commands using `position`, compound state in snapshots, stable error codes, and `dccctl turnouts` / `dccctl turnout` commands.
- Common accessory conformance suite for Simulator, z21, and DCC-EX, with simple and compound fixtures, a capability matrix, and opt-in external control through `--check-turnouts`.
- Reproducible AIG-009 hardware campaign with a protected interactive script, dry-run mode, reconnection tests without replay, and z21/DCC-EX report templates.
- AIG-010 review of motor types, compound devices, confirmations, unknown state after restart, and explicitly unsupported equipment, with representability tests.
- Optional private Prometheus metrics and Go `pprof` diagnostics on a listener
  separate from the public API, disabled by default and using bounded labels.
- Safety-gated `trainpilot-bench` load generator with versioned YAML profiles,
  deterministic scheduling, HTTP/WebSocket workers, invariants, and atomic
  secret-free reports.
- Deterministic `small`, `medium`, `large`, and `xlarge` benchmark fixtures,
  contention, ramp, reconnect, resynchronization, and soak profiles.
- Versioned report enrichment, publication validation, median comparison of
  repeated runs, and PASS/WARN/FAIL policies.
- Prometheus and Grafana configuration, dashboards, host textfile collectors,
  and systemd collector units for external monitoring.
- Fault and recovery orchestration, planned-outage handling, report schema v3,
  Prometheus recording and alerting rules, and `analyze-soak` output.
- Ubuntu simulator smoke benchmark in CI with separate active, reconnect, and
  resynchronization phases.
- Optional phase-aware live Prometheus metrics from `trainpilot-bench`, exposed
  by `--metrics-listen` on a dedicated listener.

### Changed

- Drivers now receive `position1` or `position2` through `SetBasicAccessory`, without geometric `straight`/`diverging` strings.
- The OpenAPI contract is now version `1.7.0` and AsyncAPI is now `1.9.1`.
  Turnouts expose `reportQuality`, use `position` for commands, and retain the
  `turnout.commanded`, `turnout.state.changed`, and
  `turnout.command.failed` events.
- Layout archives are now version 3 and separate turnout configuration from runtime state.
- SQLite now uses the pure-Go `modernc.org/sqlite` driver.
- A valid throttle or function command now renews the control lease.
- The WebSocket snapshot now includes command-station capabilities and current status.
- Command-station capabilities now expose `maxFunctionNumber`; `functions` remains the number of functions for compatibility.
- A WebSocket connection now expires with the access token used to open it and closes after session revocation; closing it does not automatically release leases.
- Benchmark reports now use schema v3. Schema v2 reports remain readable and
  are migrated in memory.
- GoReleaser now packages `trainpilot-bench`, benchmark profiles, fixtures, and
  operational monitoring resources with the existing binaries and docs.

## v0.0.1

### Changed

- Initial version
- Z21 interface mostly working. RBUS still not integrated
- Train driving is working through command line
