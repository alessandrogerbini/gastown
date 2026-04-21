---
spec: gt-yds
status: draft
owner: daemon/convoy-manager
related:
  - docs/design/convoy/spec.md
  - docs/design/polecat-lifecycle-patrol.md
  - docs/design/witness-at-team-lead.md
---

# Auto-Dispatch for `discovered-from` Bead Chains

> When a bead closes and has `discovered-from`-linked children in the same rig,
> the daemon automatically slings ready children to idle polecats — removing
> the Mayor from the dispatch path for routine follow-up work.

## 1. Problem

Mayor currently has to manually approve and sling every sub-bead produced by
triage/audit work. Example: `gt-8xi` audit filed 5 bug beads
(`gt-v97`, `gt-8ea`, `gt-cbz`, `gt-u9i`, `gt-do6`) and Mayor had to sling each
individually.

This is a Propulsion Principle failure: Mayor becomes a serialization point
for work the swarm already knows how to do. The user wants this to be
**default system behavior**, not a Mayor convention that depends on Claude
reading memory prompts.

## 2. Scope

### In scope

- Auto-sling `discovered-from` children when the parent closes, provided:
  - Child is in the same rig as the parent
  - Child is open, unassigned, not blocked
  - Child's priority is at/above the configured threshold
  - An idle polecat exists in the rig (or backpressure kicks in)
  - Rate limits are not exceeded

### Out of scope

- Cross-rig dispatch (still goes through Mayor)
- Novel / non-discovered work (still goes through Mayor)
- Creating new polecats when pool is empty (separate concern —
  `persistent-polecat-pool.md`)
- Changing convoy or wisp semantics
- `parent-child`, `tracks`, `related` auto-dispatch (separate features; this
  spec targets `discovered-from` only)

## 3. Background: what already exists

Three pre-existing capabilities make this cheap to build:

| Capability | Location | Current use |
|---|---|---|
| Event poll on bead closes | `internal/daemon/convoy_manager.go:186` (`runEventPoll`) | Triggers `CheckConvoysForIssue` on close events |
| Ready-issue feed → sling | `internal/convoy/operations.go:285` (`feedNextReadyIssue`) | Feeds next convoy-tracked issue to a rig when a prior one closes |
| Unified dispatch | `internal/cmd/sling_dispatch.go:86` (`executeSling`) | Single entry point used by humans and automation |
| `discovered-from` dep type | `bd dep add --type discovered-from` | Stored by beads SDK; **currently ignored** by DAG construction (`internal/cmd/convoy_stage.go:1196`) |

The pattern we want (event → find ready children → sling one → repeat on
next idle) is already shipped for convoys. This spec generalizes the same
mechanism to `discovered-from` edges.

## 4. Design

### 4.1 Who dispatches

**Daemon `ConvoyManager`, renamed or factored to `DispatchManager`.**

Rationale:
- Already event-driven (polls `GetAllEventsSince` every 5s).
- Already calls `gt sling` via `dispatchIssue`.
- Already handles dedup, backoff, rig-parking, and the stranded-scan
  recovery path.
- Witness is focused on polecat lifecycle (stalls, zombies, health) — adding
  dispatch there bloats its scope and complicates its model.
- Refinery is focused on MQ and is polling-driven, not event-driven — wrong
  shape.

Concretely: `pollStore` already loops close events and calls
`CheckConvoysForIssue`. Add a sibling call `CheckDiscoveredFromChildren`
on the same event. No new goroutine, no new polling loop.

### 4.2 Opt-in vs opt-out

**Opt-in per rig for v1. Opt-out default is a future migration.**

- Rig config (`rig.yaml`) gains `auto_dispatch: { discovered_from: true }`.
  Default `false` for v1.
- Per-parent-bead override: metadata key `auto_dispatch: false` on the
  parent disables auto-sling of its children even when the rig is opted in.
  Useful for audits that intentionally want Mayor review.
- Per-child-bead override: metadata key `auto_dispatch: false` on the child
  opts the individual child out.

Rationale: auto-dispatch has real fan-out risk (see §4.4). Starting per-rig
opt-in lets Mayor validate on one rig (gastown) before we flip the default
for all rigs. Once we have a month of stable operation, a follow-up bead
flips the default to `true` and the feature becomes the "defacto system
behavior" the spec-bead asks for.

### 4.3 Priority threshold

**Default: P0, P1, P2 auto-dispatch. P3+ requires Mayor.**

- P0/P1: urgent, latent-risk — auto-dispatch is clear win.
- P2: standard follow-up (the gt-8xi → 5-beads case) — auto-dispatch is the
  motivating case.
- P3: "maybe someday" — keep a human in the loop; these often need triage
  before they're real work.
- P4: backlog — never auto-dispatch.

Configurable per rig: `auto_dispatch: { priority_threshold: 2 }` (inclusive
max numeric priority, lower = higher priority).

### 4.4 Rate limits and fan-out safety

Two independent caps:

**Per-parent fan-out cap (default 10):** when a parent closes, at most N
children are auto-dispatched from that single close event. If the parent has
more eligible children, the remainder stay open and are picked up by the
normal ready-issue feed as polecats go idle. Prevents a misclosed
audit ("close this, I filed 50 cleanup beads") from spawning 50 polecats in
one burst.

**Per-rig concurrency cap:** auto-dispatch never exceeds
`polecat_pool_size - 1` concurrent slings from this code path. Leaves at
least one polecat free for Mayor-directed work. Reuses the existing idle
polecat count; no new bookkeeping.

Both are configurable in `rig.yaml`. Both default conservative.

### 4.5 Audit trail

On each auto-dispatched child:
- `dispatched_by` is set to `auto-dispatcher/<rig>` (not
  `witness/<rig>`, not `mayor`). Makes auto-dispatched beads grep-able and
  distinguishable from manual dispatches in the Dolt history.
- `auto_dispatch_parent` metadata key references the closing parent bead ID.
- A `gt-event` bead of category `auto_dispatch.fired` is written to hq with
  the parent, child, rig, and reason. Mayor can query via
  `bd list --type=event --event-category=auto_dispatch.fired`.

Skipped children (blocked, cross-rig, below threshold, fan-out capped, no
idle polecat) also emit events with `auto_dispatch.skipped` and a reason
field, so we have full observability on why the dispatcher did or didn't
act. This is cheap (single bead write per decision) and critical for
debugging the "why didn't my bead auto-sling?" question.

### 4.6 Pool interaction

**Auto-dispatch never creates polecats. It only feeds idle ones.**

When the parent closes:
1. Compute eligible children (same rig, open, unassigned, unblocked,
   above priority threshold, opted in).
2. Query idle polecat count in the rig.
3. Sling up to `min(eligible, idle_count, fan_out_cap)` children.
4. For every eligible child not slung: leave open and unassigned. The
   normal "polecat done → feed next ready" cycle (already shipped via
   `feedNextReadyIssue`) will pick them up as polecats finish other work.

If the rig pool has shrunk to zero (e.g., everyone busy on long
molecules), auto-dispatch defers — it does not wake new polecats. Pool
sizing is the pool manager's job, not ours.

### 4.7 Rollback / override

Three layers of kill-switch, ordered from coarsest to finest:

1. **Global:** `gt daemon config set auto_dispatch.enabled=false`. Stops
   the feature everywhere. Survives daemon restart via config file.
2. **Per-rig:** `gt rig park <rig>` already exists and is honored by
   `pollStore` (`isRigParked` check at line 259) — auto-dispatch will
   reuse that same guard, so parking a rig pauses both convoy feeding and
   auto-dispatch in one command.
3. **Per-bead:** metadata `auto_dispatch: false` on parent or child.

During an estop, option 1 is set; during planned maintenance on one rig,
option 2; for a Mayor-reviews-these audit, option 3.

## 5. Data model changes

None to the beads schema. `discovered-from` is already a supported dep
type (see `bd dep add --type` list). We are changing *behavior on read*,
not storage.

New config surface:

```yaml
# rig.yaml
auto_dispatch:
  discovered_from: true          # opt-in flag (default false)
  priority_threshold: 2          # max numeric priority (inclusive)
  fan_out_cap_per_parent: 10     # max slings per close event
```

New metadata keys (both optional, both default-absent):
- `auto_dispatch: false` on parent bead → children not auto-dispatched.
- `auto_dispatch: false` on child bead → this child not auto-dispatched.

## 6. Algorithm

On close event `E` for bead `P` in store `S`:

```
if not feature_globally_enabled:        return
if is_rig_parked(rig_of(P)):            return
if not rig_opted_in(rig_of(P)):         return
if P.metadata.auto_dispatch == false:   return

children := store.GetDependentsByType(P.ID, "discovered-from")
eligible := []
for c in children:
    if c.rig != P.rig:                           continue
    if c.status != "open":                       continue
    if c.assignee != "":                         continue
    if c.metadata.auto_dispatch == false:        continue
    if c.priority > priority_threshold:          continue
    if is_issue_blocked(c):                      continue
    if not is_slingable_type(c.type):            continue
    eligible.append(c)

sort eligible by (priority asc, id asc)

idle := idle_polecat_count(rig_of(P))
cap  := min(len(eligible), idle, fan_out_cap)

for c in eligible[:cap]:
    emit_event("auto_dispatch.fired", parent=P, child=c)
    dispatchIssue(c, rig, gtPath, baseBranch=default)

for c in eligible[cap:]:
    emit_event("auto_dispatch.skipped", parent=P, child=c, reason="capacity-or-cap")
```

Children not dispatched this tick are picked up by the existing
`feedNextReadyIssue` path as polecats go idle — we do not need to
re-trigger on a timer.

## 7. Failure modes

| Failure | Effect | Mitigation |
|---|---|---|
| Daemon crash between close and sling | Children remain open/unassigned | Stranded-scan already handles this for convoys; extend to discovered-from |
| Dolt unavailable | Same backoff path as existing event poll | Reuses existing backoff (convoy_manager.go:230-244) |
| Sling fails for one child | Logged, loop continues to next | Matches existing `feedNextReadyIssue` behavior |
| Parent reopened after auto-dispatch | Children already running are unaffected | Expected — reopen doesn't retract dispatches |
| Child has cyclical `discovered-from` back to parent | Treated as non-blocking (discovered-from is metadata, not a block) | Algorithm doesn't recurse; one hop only |
| Misconfigured `priority_threshold: 4` sprays all beads | Fan-out cap + idle cap contain blast radius to pool size | Plus per-rig opt-in gate |

## 8. Migration

- v1: ships with all rigs opted out (`auto_dispatch.discovered_from: false`).
- v1.1: gastown opts in. Run for 1–2 weeks. Mayor reviews
  `bd list --type=event --event-category=auto_dispatch.fired` regularly.
- v1.2: remaining rigs opt in as they become comfortable.
- v2: default flips to opt-out; rigs that want manual dispatch set
  `discovered_from: false` explicitly.

## 9. Open questions

1. **Assignee selection.** Should auto-dispatch prefer the polecat that
   worked on the parent (context continuity) or round-robin a fresh one
   (isolation)? Default: round-robin via existing `dispatchIssue` logic;
   revisit if we see context-reuse wins.
2. **Event source for `auto_dispatch_parent` metadata.** Is this written
   at child-create time (by the parent-polecat) or at auto-dispatch time
   (by the daemon)? Proposal: child-create time via `bd dep add
   discovered-from` already encodes the edge; the daemon just emits the
   event bead.
3. **Interaction with convoys.** If a child is also tracked by a convoy,
   do both mechanisms try to sling it? The convoy path already guards
   against `assignee != ""`, so whichever fires first wins. No data
   corruption, but worth asserting in tests.

## 10. Deliverables (implementation beads)

See sibling beads filed under `discovered-from` from `gt-yds`:

| Bead | Title | Type | Priority |
|---|---|---|---|
| (decision) | Architecture choice: confirm daemon-resident, opt-in v1 | decision | P2 |
| (impl) | `DispatchManager.CheckDiscoveredFromChildren` + algorithm | feature | P2 |
| (impl) | Rig config plumbing (`auto_dispatch` block in rig.yaml) | feature | P2 |
| (impl) | Per-bead metadata override handling | feature | P2 |
| (impl) | Fan-out cap + per-rig concurrency cap enforcement | feature | P2 |
| (observability) | `auto_dispatch.fired` / `skipped` event emission + query helpers | feature | P2 |
| (docs) | Update Mayor prompt / gt prime to reflect new default behavior | task | P3 |
| (test) | Integration test: parent-close → child-sling happy path + edge cases | task | P2 |

Scope is intentionally small: every bead should be a single polecat
session worth of work.
