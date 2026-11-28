# DCC-EX declared turnouts

## Status and configuration

DEX-TURN-001 adds configuration and architecture. Object persistence, native
readback, provisioning and commands are separate implementation steps. Declared
mode currently rejects basic accessory commands and does not advertise binary
control. It never falls back to raw packets. No hardware qualification is claimed.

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

002: persistence/contracts. 003: native reads. 004: reconciliation. 005: native
commands. 006: route recovery. 007: explicit reinitialization. 008: diagnostics.
009: software scenarios. 010: physical qualification. No macOS client work,
sensor provisioning, signal aspect feedback or CV programming is included.
