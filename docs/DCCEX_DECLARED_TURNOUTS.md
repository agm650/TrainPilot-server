# DCC-EX declared turnouts

Current contracts are listed in the [version table](API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200).
Ticket sections below retain the versions that introduced each feature.

## Status and configuration

DEX-TURN-001 adds configuration and architecture; DEX-TURN-002 adds local
association persistence. DEX-TURN-003 adds driver-level inventory and native
readback. DEX-TURN-004 wires metadata reconciliation into startup/reconnection
and network changes. DEX-TURN-005 adds native commands and guarded driver-level
initialization. Declared control requires verified metadata and initialized
state; its explicit initialization action is available since DEX-TURN-007. It never
falls back to raw packets. No hardware qualification is claimed.

`station.dccexTurnoutMode` accepts `raw` (default) or `declared`. This is a
dimensionless string; empty and unknown values are rejected. Declared mode
requires `station.driver: "dccex"`. Existing files need no changes. Select the
mode at startup, not during an active operation. Example station fragment:

```json
{
  "station": {
    "driver": "dccex",
    "address": "127.0.0.1",
    "port": 2560,
    "dccexTurnoutIdentity": "bench-main-2026",
    "dccexTurnoutMode": "declared"
  }
}
```

No new duration is introduced in 001. Later operations must use bounded contexts.
`turnout.confirmationTimeout` remains the existing business command-step limit.
Version **5.6.6** is the initial reviewed firmware. Before a declared operation,
identify that exact version on the current connection; unknown or other versions
must fail explicitly. Raw operation retains its existing firmware behavior.

## Protocol review: 5.6.6

| Command | Meaning |
| --- | --- |
| `<JT>` | Lists visible IDs as `<jT ...>`, including an empty list |
| `<JT id>` | Returns `C`/`T` and description; `X` means absent or hidden |
| `<T id X>` | Reads definition/state; DCC objects emit typed and legacy `H` frames |
| `<T id DCC linear>` | Creates/updates the object; `<O>` accepts, `<X>` rejects |
| `<T id 0\|1>` | Commands closed/thrown; a change can broadcast `<H id state>` |
| `<T id>` | Deletes; never use this form to read |

No request ID exists. Generic `<O>`/`<X>` are not endpoint observations. Hidden
objects are omitted from `JT`; check the targeted definition before creation.

The DCC constructor initializes logical thrown state without a DCC output
command. Updating a DCC object keeps its logical state without moving its output.
Creating over another type can replace it: reject such conflicts before writing.
SERVO/VPIN objects can have different effects and are outside this feature.

For DCC objects, `setClosed` invokes output even for an unchanged target. Only
the change broadcast is suppressed, so read back after a same-target command.
Build options can change DCC polarity; record them during bench qualification.

The DCC EEPROM loader constructs the initial state rather than restoring the
saved closed flag. Saved objects cannot establish continuity. Commands to
persisted objects can update EEPROM inside firmware. TrainPilot must issue
neither automatic `<E>` saves nor `<e>` erases; this does not mean firmware
performs no EEPROM writes.

Sources reviewed:

- [Parser v5.6.6-Prod](https://github.com/DCC-EX/CommandStation-EX/blob/v5.6.6-Prod/DCCEXParser.cpp).
- [Turnout implementation v5.6.6-Prod](https://github.com/DCC-EX/CommandStation-EX/blob/v5.6.6-Prod/Turnouts.cpp).
- [Turnout structures](https://github.com/DCC-EX/CommandStation-EX/blob/v5.6.6-Prod/Turnouts.h).

These findings come from source review, not physical measurements.

## Layer contract for subsequent tickets

| Layer | Responsibility |
| --- | --- |
| Storage | Stable endpoint/object association, central configuration identity, provenance and revision; no persisted fresh observation |
| Service | Existing logical positions, inversions, safety, route locks, compound sequences and initialization decisions |
| Driver | Binary object inventory, definition validation and bounded native operations |
| Existing optional `BasicAccessoryStateQuerier` | Fresh address-based read without output activation |

No second turnout catalogue is introduced. One compound turnout can have several
central objects. Central IDs differ from linear addresses and TrainPilot string
IDs. Allocate positive IDs `1..32767`, within the signed parser range, as a
TrainPilot policy. Keep the portable DCC address range `1..2040`.

Definition management will use an optional interface, not mandatory additions
to `CommandStation`. Do not automatically adopt an existing foreign object.
Readiness is per output; an interface's presence does not establish that its
current mode can query that output. Raw-mode querying must return unsupported.

## Preparation lifecycle

### Native read rounds (003)

The driver provides `ListTurnoutObjectIDs`, `ReadTurnoutObject` and the optional
`BasicAccessoryStateQuerier`. Native reads require declared mode and current
firmware identity 5.6.6. `BasicAccessoryQuerySupport` keeps raw mode explicitly
unsupported in the existing signal recovery service; method presence alone no
longer implies runtime support. There is no new public API in 003.

Read-only rounds are serialized with a context-aware gate. The total wait,
including queue time, is bounded to two seconds or the caller's earlier deadline.
Safety writes do not acquire that gate. A targeted definition round sends
`<T id X>` followed by `<JT id>` in one write; it collects definition replies
until the identified terminal response. A generic `<X>` alone cannot prove an
ID is absent. A hidden object can still return its definition. Foreign ID zero
is readable, although TrainPilot does not allocate it.

Timeout, cancellation, malformed or ambiguous replies retire the connection.
Old readers and expectations cannot enter its replacement. Missing-object
results require a completed targeted round. Connection and binding changes
cancel pending reads; declared power-stream renewal clears firmware identity
and requests discovery again. Native readback is never evidence of mechanical
position. State broadcasts do not establish a definition or initialization.

`SetTurnoutBindings` installs a desired snapshot without I/O, verified ownership
or initialized state. `QueryBasicAccessory` returns unknown for uninitialized
bindings even if the central reports a binary value. Connection/power loss clears
both preparation and initialization. Runtime loading/provisioning is reserved for
004 and initialization/command integration for 005/007.

### Deployment-local associations (002)

`station.dccexTurnoutIdentity` is required in declared mode. It is an operator
chosen installation identifier, up to 128 bytes, with no surrounding whitespace,
NUL or line breaks. It has no unit or automatic default. It does not identify the
physical hardware cryptographically. Keep it stable across server restarts;
choose a new value when replacing the central. Do not copy another installation's
SQLite database or identity to transfer ownership. Firmware cannot identify a
replacement at the same network address; strict initialization remains required.

The `dccex_turnout_bindings` table stores this namespace, logical turnout ID,
endpoint ID, central object ID, desired linear address, revision, locally created
address and active flag. It stores no observed position or initialized flag.
Allocation skips inventory IDs and all local reservations, including retired
objects. It reserves positive IDs deterministically, without hardware I/O.

Replacing/importing a layout preserves local associations for stable endpoint
IDs. Remapping increments the binding revision and preserves the old created
address for later ownership checks. Removed endpoints retain retired records;
their IDs are not recycled. Cleanup is a separate targeted operation. Confirmation
checks that the endpoint still has the expected address and revision.

Associations and creation provenance are intentionally excluded from network
archives and public turnout schemas. A network archive remains portable and
never authorizes overwriting foreign central objects. An import into a new
installation starts with no ownership. Existing clients and archive versions
therefore need no migration or new API fields for 002. Runtime diagnostics are
reserved for 008. Inventory/definition checks before hardware writes belong to
003/004, not to the persistence layer.

| Internal state | Meaning |
| --- | --- |
| Unprepared | Current binding/connection not yet verified |
| Synchronizing | Definition comparison or creation underway |
| Initialization required | Object exists but state continuity is uncertain |
| Ready | Definition verified and explicit initialization confirmed in current epoch |
| Conflict | ID/address/type/ownership mismatch; foreign object stays intact |
| Error | Refused or expired operation prevents using the output |

These are preparation facts. They do not replace existing `reportedStatus`,
`reportQuality`, `commandStatus` and `pending`. An unusable observation remains
`unknown`, regardless of a successful metadata operation.

## Strict recovery policy

The user confirmed this policy on 28 November 2026: require explicit
initialization when continuity is uncertain. Version 5.6.6 has no reliable boot
identifier. Matching version, definitions, persisted bindings or EEPROM content
does not establish continuity after communication loss. A new server session
or lost connection therefore requires explicit initialization before declared
turnout state can authorize routes. A query cannot lift this requirement.
This intentionally restricts automatic recovery even if inventory survived.

Invalidate observations at degraded. Retire operations and check connection,
power and binding/configuration epochs again when applying results. A power
interruption requires renewed trustworthy initialization before route use.
Recreated or remapped objects also require initialization. Never promote their
default logical value through queries or unsolicited reports.

Reconciliation preserves conforming objects and modifies only owned definitions.
It never flushes inventory, moves an output, changes power or restarts a loco.
An initialization is a separate operator command with occupancy, route and
compound-transition protections. Commands plus fresh readback establish at most
`station` quality, never mechanical confirmation. Unrelated routes can recover
independently. STOP and power-off retain priority over all queries.

## Delivery boundaries

### Metadata reconciliation (004)

Declared mode configures an optional manager before feedback processing starts.
A separate worker waits for current verified firmware, reads inventory and
reserves local endpoint bindings. It checks configuration every 500 ms and
retries unresolved objects; successful independent objects are retained. This
fixed scheduling interval is internal, not a new configuration variable.

Before preparation, affected runtime observations and command generations are
invalidated. A preemptible configuration lease checks the endpoint, address and
binding revision. Imports cancel the lease before committing their mutation;
transport reads cannot hold a SQLite transaction open. Safety dispatch uses
neither the worker nor its read gate.

For each binding, targeted readback first establishes the current definition.
An existing object is accepted only when its DCC type/address matches locally
recorded provenance. A changed desired address can then correct that owned
definition. A different type, unexpected address or missing provenance is a
conflict, even if an unowned object matches the desired address.

A missing object is created at the reserved ID. A completed native acceptance
and definition round must verify its DCC type/address before local provenance
is recorded. The object remains uninitialized. If connection/configuration is
lost after an uncertain creation, do not claim a pre-existing object on retry:
report the conflict for operator investigation. This favors preserving foreign
definitions over automatic adoption after ambiguous writes.

Only one configuration writer may provision these central IDs. The native
protocol has no atomic compare-and-create against competing external writers.
Hidden foreign objects are protected by targeted ID checks. Inventory alone
cannot prove that a different hidden object does not use the same DCC address.
Do not configure the same physical output through multiple central objects or
controllers; inspect such assignments before enabling the installation.

No deletion runs during reconciliation. Retired bindings keep their ID and
creation provenance. Cleanup is an explicit maintenance procedure: stop affected
operation, identify the retired record, verify the actual DCC definition against
its recorded created address, and only then delete that owned ID using the
central's maintenance interface. If ownership/type/address does not match, leave
the object intact. Do not erase EEPROM or use deletion as a reconnect strategy.

Preparing a definition does not restore its runtime position or authorize a route.

### Native position commands (005)

In declared mode, ordinary commands require a prepared, initialized binding,
current firmware and MAIN power ON. Otherwise they fail explicitly. The driver
advertises binary support only on verified firmware; each output still has its
own preparation and initialization gates. Default raw control is unchanged.

Commands send `<T id state>`, then targeted definition/readback in the serialized
query round. Preflight rechecks binding and connection after waiting for that
gate. Any native refusal fails the round, even if old readback matches the target.
Success requires matching DCC definition, address, position and current epochs.
Same-target commands do not wait for an optional change broadcast.

`BasicAccessoryInitializer` is an optional low-level operation that deliberately
reissues the chosen state, including an unchanged state. It must be called only
after explicit intent and business safety checks. It is not an automatic recovery
operation and no public initialization endpoint is provided in 005. Ordinary
commands cannot initialize an output accidentally; they return the HTTP 409 code
`turnout_initialization_required` until the separate initialization action exists.

On confirmed readback the driver publishes a `station` report through the existing
service. Initialized native `H id state` broadcasts also update observed state,
without changing desired position. Failed attempts invalidate their observation;
no physical confirmation is inferred. Internal connection/power/binding fences
are not public event fields. A power interruption invalidates initialization even
if power returns before the next command. Raw, z21 and simulator reports keep
their existing meanings. DEX-TURN-005 introduced HTTP 1.25.0 without changing
event/archive formats at that stage.

### Route and client recovery (006)

The optional `AccessorySynchronizationProvider` exposes an internal, read-only
token per output. It includes connection, power, binding and observation epochs,
preparation, readiness and the last usable logical position. No new public event
fields or API version are introduced. State tokens are not physical feedback.

Signal recovery captures tokens before and after each fresh query and checks
them again for the whole compound turnout. A cached complete round can authorize
an opening only while every output keeps exactly its current ready token. Final
dispatch repeats that check. An unknown/uninitialized output is not polled into
readiness. Independent routes retain their own valid observations. Existing
occupancy rules, opening delay, resynchronization pacing and STOP priority remain.

Native output attempts invalidate readiness while in progress. Confirmed commands
and changed external reports advance the output observation token. Network loss,
power loss, configuration changes and an additional identity frame invalidate the
relevant initialization. The additional identity can indicate a central reset
behind a persistent TCP bridge; an unchanged firmware string is not trusted.
This identity handling concerns turnout continuity, not a new sensor protocol.

A connected-stream `<Q>` refresh does not repeat `<s>` discovery. A renewed power
stream still performs discovery. Existing sensor snapshot and power/network
generations remain authoritative for occupancy; this feature never substitutes
turnout data for detector observations.

An internal invalidation boundary has priority over old reports in a full driver
queue. The railway service clears runtime observations and wakes interrupted
commands. Superseded known reports are rejected before persistence. REST,
topology reads, snapshots and outgoing turnout state events additionally project
the live declared state, so a stored position cannot become known after a lost
epoch. Compound projections use a stable complete token set. This protects client
views while queued persistence work catches up; it does not mutate layout exports.

Binding identity includes the logical turnout and endpoint IDs. An old output at
the same address cannot supply a new owner's observation. Declared command
preparation compares the current definition atomically before marking it pending,
then holds a preemptible configuration lease through native dispatch. Runtime
feedback does not cancel that lease; an actual layout import does. Dry-run layout
validation does not change the configuration lease. This also avoids a command's
own confirmation canceling its metadata operation. Safety routing leases retain
their existing independent behavior.

After an uncertain connection, conforming object definitions can be reused without
movement, but their route state remains unknown until explicit initialization.
The current strict policy intentionally prevents automatic reopening based only
on a new query of a surviving or recreated object.

002: persistence/contracts. 003: native reads. 004: reconciliation. 005: native
commands. 006: route recovery. 007: explicit reinitialization. 008: diagnostics.
009: software scenarios. 010: physical qualification. No macOS client work,
sensor provisioning, signal aspect feedback or CV programming is included.

## Explicit initialization (007)

Use `POST /api/v1/turnouts/{id}/initialize` with `{"position":"straight"}`,
or `dccctl turnout ID straight --initialize`. Dispatcher permission is required.
The operation requires declared prepared outputs, MAIN power ON, no emergency,
known free blocks explicitly containing the turnout, and no reserved/active route
using it. A pending command blocks new route reservations. Related signals must
have completed their restrictive fallback dispatch before any output is moved.
The ordinary signal gate lets emergency/STOP preempt each native operation.
Occupancy and power are checked before steps and during configured waits.
An ongoing turnout command is rejected as busy. No failed action is replayed.

Compound turnouts with unknown initial position require `initializationSequence`.
Steps contain `endpointId`, logical `position` (`position1` or `position2`) and
optional `waitAfterMs` (default 0; 0..60000 ms). At most 128 steps are allowed.
For a three-way turnout, a safe reset example is:

```json
"initializationSequence": [
  {"endpointId":"A","position":"position1","waitAfterMs":100},
  {"endpointId":"B","position":"position1","waitAfterMs":100}
]
```

Validation proves every post-step possible vector is declared, without assuming
unknown outputs have a default position. Every output must be assigned. The final
vector is the reset anchor; a validated ordinary path then reaches the requested
target. Endpoint inversion is applied once at dispatch. An absent sequence is
rejected for an unknown compound turnout; a simple turnout can initialize directly.
A matching target is deliberately reissued. This validates logical combinations,
not mechanical travel or timing: actual waits must be qualified on the bench.

The sequence is layout configuration, never command-station ownership. Omitted
sequences in legacy imports preserve existing settings; explicit empty arrays
clear them. Since layout 12, exports include sequences explicitly. Old formats
remain readable. DEX-TURN-007 introduced HTTP 1.26.0, Events 1.20.0 and layout 12.
Failed/canceled actions retain unknown initialization and a failed command status.
Track power is never
enabled implicitly. Physical qualification remains pending.

## Diagnostics and operation (008)

Read `GET /api/v1/turnouts/diagnostics`, or run `dccctl turnouts --diagnostics`
with the usual server/authentication options. Viewer permission suffices.
The JSON contains the active mode, cached firmware identity, installation
namespace, all local associations (including retired ones), and last error.
This read performs no central I/O. It creates neither objects nor observations.
The endpoint was introduced in HTTP 1.27.0. At that stage, Events remained
1.20.0 and layout remained 12.

Each binding exposes IDs, desired/created addresses, revision and a state:

| State | Meaning and next action |
| --- | --- |
| `querying` | Targeted definition round is waiting for a reply |
| `creating` | A missing object is being created, or an owned address corrected; acceptance/readback is pending |
| `synchronizing` / `unprepared` | Binding/metadata is not currently usable; wait for reconciliation |
| `firmware_unavailable` | No verified supported firmware identity; check connectivity and exact 5.6.6 firmware |
| `error` | Inspect `reasonCode` and human-readable `reason` |
| `initialization_required` | Metadata is prepared; perform explicit guarded initialization |
| `ready` | Current logical station observation is usable; no mechanical proof |
| `retired` | Endpoint removed; object ID remains reserved locally |

Stable `reasonCode` values are `timeout`, `superseded`, `definition_conflict`,
`object_missing`, `station_refused`, `invalid_response`, `offline`, `unsupported`
and `preparation_failed`. A conflict explains actual type/address, locally
created address and desired address; a created address of zero means no established
local ownership. A missing object normally progresses through `creating`, not
an indefinite error. Reasons describe the last completed failure; retries may
show current progress instead. `lastError` is historical until the entire current
preparation succeeds. A superseded round is expected during configuration/loss,
not proof of a defective decoder. No diagnostic lifts initialization requirements.

HTTP authorization uses the existing 401/403 errors. Ordinary commands still
return 409 `turnout_initialization_required` when applicable. Initialization
uses the documented turnout safety errors; diagnostic reason codes are read-only
facts, not new HTTP failure categories. Existing snapshots/events retain their
schemas. Repeated identical reported position/status/quality values do not publish
another turnout transition; command result changes still publish normally.

Detailed `station.turnout.reconciliation` logs use the existing opt-in feedback
logger (`--log-feedback` / `diagnostics.logFeedback`). Changed per-object failures
and recovery are logged once; alternating failures on different objects do not
repeat unchanged entries. IDs/addresses appear only as fields. The existing
station-command counter and duration include bounded operation
`declared_turnout_prepare`; object IDs/addresses never become metric labels.

Activation: stop operations, back up the local database, configure the example
above, restart, inspect diagnostics, then initialize explicitly with known free
turnout blocks and restrictive signals. Returning to raw mode requires stopping
operations, changing `dccexTurnoutMode` to `raw` and restarting. Local reservations
remain; raw commands regain only `assumed` quality and cannot supply fresh route
queries. Mode changes do not delete central objects.

Conflict resolution is explicit maintenance. Suspend affected routes, compare
the diagnostic with the actual central definition, and preserve foreign objects.
Change the layout mapping or resolve the foreign definition through the central's
maintenance interface only after verifying ownership. Never edit creation
provenance to adopt an unowned object. An ambiguous create can require maintenance
because acceptance was not established. A retired owned object can be removed
with the targeted procedure above; never flush the whole inventory.

For a replacement central, stop TrainPilot and select a new installation identity.
Reconciliation allocates a new namespace, preserves foreign definitions and
prepares missing objects. Existing matching inventory is insufficient ownership.
Inspect conflicts, then initialize explicitly; neither a recreated default state
nor an EEPROM-restored state establishes usable position. TrainPilot issues no
implicit movement, power enable, global deletion, `<E>` save or `<e>` erase.


## Software qualification (009)

The [scenario matrix](DCCEX_DECLARED_TURNOUT_SCENARIOS.md) maps every required
recovery case to executable tests. The complete server scenario reopens a real
SQLite file and checks native TCP recovery, REST, connected/reconnected WebSocket
clients, route/signal decisions and explicit initialization. Interrupted native
creation cannot establish ownership; an interrupted output command is not replayed.
Tests use loopback fixtures only. Physical qualification remains DEX-TURN-010.

## Physical acceptance (010)

The [declared-mode bench procedure](hardware-tests/turnouts/dccex-declared-DEX-TURN-010.md)
contains the eleven required tests, separate protocol/mechanical observations,
recovery timing and a report template. Preparation is complete; every physical
result remains `NOT_TESTED`. Actual firmware, decoder, addresses and occupancy
availability must be recorded before execution. Without a trustworthy free
turnout block, public initialization and route tests remain unavailable.
