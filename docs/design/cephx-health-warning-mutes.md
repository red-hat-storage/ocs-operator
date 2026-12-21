# FEATURE: Manage CephX health warning mutes through Rook's muteHealthWarning API

Tracking: RHSTOR-9598 (parent epic RHSTOR-9626, fix version "Alongside ODF v5.1.0")

## Summary

Ceph raises health warnings (`HEALTH_WARN`) for CephX keys that use the older
`aes` key type. ODF is moving its CephX keys to `aes256k`, but not every key
can be moved at the same time, so these warnings will be present on many
clusters for a long time. Rook now exposes a CephCluster API,
`spec.healthCheck.muteHealthWarning`, that mutes or unmutes named Ceph health
checks.

This design makes ocs-operator the owner of these mutes. ocs-operator sets the
CephX-related mutes on the CephCluster it creates, so that a healthy ODF cluster
does not show `HEALTH_WARN` only because of known, expected `aes` keys. It also
removes the mutes when they are no longer needed, so that an unexpected `aes`
key is visible again.

The work is delivered in two phases:

1. **Phase 1 (this release):** mute all four CephX warnings unconditionally on
   internal-mode clusters.
2. **Phase 2 (later):** derive the mute/unmute decision from the actual CephX
   key state reported in resource statuses, and unmute once ODF is certain no
   key should still be on `aes`.

## Motivation

- Rook's CephX key rotation documentation says that warnings are expected while
  any key remains on `aes`, and that they can be muted with a CephCluster patch
  and unmuted after all keys have been rotated to `aes256k`.
- Today the warning mutes only exist in downstream-only Rook code, commit
  [`20a90212`](https://github.com/red-hat-storage/rook/commit/20a90212fd9f88eacb92fea596c41f4e21b3ad75)
  ("core: mute key type errs and warnings during reconcile"), added as a
  workaround for 4.22 and earlier backports. In `setDefaultCephxKeyType()` it
  runs `ceph health mute <code> --sticky` for the four warning codes on every
  CephCluster reconcile, regardless of ODF configuration. That code should be
  removed once ocs-operator sets the mutes (see [Rook cleanup](#rook-cleanup)).
- ocs-operator already owns the CephX policy for ODF: it sets
  `allowedCiphers`, `daemon.keyRotationPolicy/keyGeneration` and
  `rbdMirrorPeer.keyType` in
  [`setCephXFeaturesSpec`](../../internal/controller/storagecluster/cephcluster.go),
  and creates the CephClients with `keyType: aes` for clients created with the
  CephX features annotation. It is the component that knows when the mutes are
  appropriate.

### Goals

- ocs-operator sets `spec.healthCheck.muteHealthWarning` on the CephCluster for
  the CephX warnings, without any manual patching by the user.
- Users can still see and control the result (see
  [User override](#user-override)).
- The design leaves a clear path to unmuting automatically in Phase 2.
- Rook's downstream-only mute workaround can be deleted after Phase 1 ships.

### Non-Goals

- Rotating the keys themselves. That is covered by the other stories in
  RHSTOR-9626 (CSI/DR key rotation).
- Muting any Ceph health warning other than the CephX ones listed below.
- The temporary muting of the two CephX health **errors**
  (`AUTH_INSECURE_SERVICE_KEY_TYPE`, `AUTH_INSECURE_SERVICE_TICKETS`) that the
  downstream Rook commit applies during the aes to aes256k upgrade. That is a
  time-limited mute tied to Rook's upgrade sequence and is not covered by
  RHSTOR-9598 (see [Rook cleanup](#rook-cleanup)).
- Changing Rook's behaviour. This design only consumes the existing API.

## Proposal

ocs-operator adds a step that writes the following into the CephCluster spec
whenever it builds or updates the CephCluster for an internal-mode
StorageCluster:

```yaml
spec:
  healthCheck:
    muteHealthWarning:
      AUTH_INSECURE_ROTATING_SERVICE_KEY_TYPE:
        policy: mute
      AUTH_INSECURE_CLIENT_KEY_TYPE:
        policy: mute
      AUTH_INSECURE_KEYS_ALLOWED:
        policy: mute
      AUTH_INSECURE_KEYS_CREATABLE:
        policy: mute
```

These four codes are the ones listed in Rook's CephX key rotation guide.

### User Stories

#### Story 1: Fresh or upgraded ODF cluster

As an ODF admin, I install or upgrade ODF. Some CephX keys (for example CSI
keys needed by older kernels, or RBD mirror peer keys) are still on `aes`. Ceph
would report `HEALTH_WARN`. With this feature, the cluster reports `HEALTH_OK`
for this reason and no manual patch is needed.

#### Story 2: Fully migrated cluster (Phase 2)

As an ODF admin, I have rotated all keys to `aes256k`. ODF detects this and
unmutes the warnings. If a key later ends up on `aes` unexpectedly, Ceph raises
the warning and I can see it.

### Notes/Constraints/Caveats

These were verified against the Rook API used by this repo
(`github.com/red-hat-storage/rook/pkg/apis@v0.0.0-20261110142314-4a61d294a02d`,
pinned by the `replace` in `go.mod`):

- Type: `CephClusterHealthCheckSpec.MuteHealthWarning
  map[string]MuteHealthWarningSpec`; `MuteHealthWarningSpec.Policy` is a string
  enum `mute` or `unmute`. The map is limited to 10 entries and keys must match
  `^[A-Z]+(_[A-Z]+)+$`.
- Rook's `configureHealthWarnings` only iterates over the entries present in the
  map. **Removing an entry does not unmute a warning.** Unmuting requires the
  entry to be present with `policy: unmute`. This is why Phase 2 must write
  `unmute` rather than simply delete the entries.
- `mute` runs `ceph health mute <code> --sticky`, and `unmute` runs
  `ceph health unmute <code>`.
- ocs-operator currently copies the user's
  `spec.managedResources.cephCluster.healthCheck` into the CephCluster as a
  whole inside `newCephCluster`. Any mutes ocs-operator adds must be merged
  after that copy so they are not overwritten.
- The CephX status that Rook reports is on `CephCluster.status.cephx`
  (`admin`, `mon`, `mgr`, `osd`, `csi`, `rbdMirrorPeer`, `crashCollector`,
  `cephExporter`) and on the status of child resources (for example
  `CephFilesystem`, `CephObjectStore`, `CephClient`). Each has `keyType`,
  which is empty if unknown (for example on brownfield clusters), and CSI also
  has `priorKeyCount`.

### Risks and Mitigations

| Risk | Mitigation |
|------|------------|
| Muting hides a genuine security-relevant warning | Phase 1 is a deliberate, documented trade-off (the Jira calls it "good enough for now"). Phase 2 restores visibility once all keys are rotated. |
| A mute is left on forever because Phase 2 never ships | Track Phase 2 under RHSTOR-9626. The StorageCluster/CephCluster mute entries are visible in the CR, so they can be audited. |
| Dropping an entry does not unmute (Rook semantics) | The implementation always writes explicit `mute` or `unmute`, never deletes. A unit test covers this. |
| User-provided `healthCheck` is lost | Merge mutes into the map after the user's `healthCheck` is copied; do not replace the user's other fields. |
| Muting is applied to a CephCluster that Rook cannot configure (external mode) | Skip external mode; see [Design Details](#design-details). |
| Rook version without the API | The CRD would reject or prune the field. ocs-operator and Rook are shipped together in the ODF bundle, so the pinned Rook API already contains it. |

## Design Details

### Where the change goes

In [`cephcluster.go`](../../internal/controller/storagecluster/cephcluster.go),
`ensureCreated` already calls `setCephXFeaturesSpec(cephCluster, sc)` in two
places, both after `newCephCluster` has built the spec:

- on create (the CephCluster was not found), and
- on every reconcile of an existing CephCluster.

Add a sibling function and call it right after each of those two calls:

```go
// setCephXHealthWarningMutes sets the mute policy for CephX related Ceph health
// warnings on the CephCluster spec. It must be called after newCephCluster so that
// it is applied on top of any user supplied healthCheck settings.
func setCephXHealthWarningMutes(cephCluster *rookCephv1.CephCluster, sc *ocsv1.StorageCluster) {
	// ...
}
```

It is not called for the external CephCluster (`newExternalCephCluster`),
because that CephCluster does not run Rook-managed Ceph daemons and the keys are
not owned by ODF. To be confirmed during review (see Open Questions).

A package-level list keeps the codes in one place:

```go
var cephXHealthWarnings = []string{
	"AUTH_INSECURE_ROTATING_SERVICE_KEY_TYPE",
	"AUTH_INSECURE_CLIENT_KEY_TYPE",
	"AUTH_INSECURE_KEYS_ALLOWED",
	"AUTH_INSECURE_KEYS_CREATABLE",
}
```

### Phase 1: unconditional mute

```go
func setCephXHealthWarningMutes(cephCluster *rookCephv1.CephCluster, sc *ocsv1.StorageCluster) {
	if cephCluster.Spec.HealthCheck.MuteHealthWarning == nil {
		cephCluster.Spec.HealthCheck.MuteHealthWarning = map[string]rookCephv1.MuteHealthWarningSpec{}
	}
	for _, code := range cephXHealthWarnings {
		// a policy explicitly set by the user for this code wins
		if _, ok := cephCluster.Spec.HealthCheck.MuteHealthWarning[code]; ok {
			continue
		}
		cephCluster.Spec.HealthCheck.MuteHealthWarning[code] =
			rookCephv1.MuteHealthWarningSpec{Policy: "mute"}
	}
}
```

Because the map comes from `sc.Spec.ManagedResources.CephCluster.HealthCheck`
(a pointer shared with the StorageCluster), the implementation must copy the map
before adding entries so the StorageCluster object in memory is not mutated.

### User override

A user can already set `spec.managedResources.cephCluster.healthCheck.muteHealthWarning`
on the StorageCluster. Since that field is copied into the CephCluster, user
entries for any of the four codes (including `policy: unmute`) take precedence
over ocs-operator's default. This gives an escape hatch with no new API.
Entries for other codes are left untouched. The 10-entry limit applies to the
total, so ocs-operator's four entries leave six for users.

No new StorageCluster API field is added.

### Phase 2: derive from key state

Replace the unconditional `mute` with a decision function:

```go
// cephXWarningsStillNeeded returns true if any CephX key that ODF manages can
// legitimately still be on the aes key type.
func cephXWarningsStillNeeded(found *rookCephv1.CephCluster /*, other resources */) bool
```

Inputs, all already reported by Rook:

- `CephCluster.status.cephx.*.keyType` for admin, mon, mgr, osd, csi,
  rbdMirrorPeer, crashCollector and cephExporter.
- `CephCluster.status.cephx.csi.priorKeyCount` (prior CSI keys remain active
  and may be `aes`).
- The `cephx.keyType` of ocs-operator-owned CephClients (storage consumer
  clients and the exporter client), which are intentionally created with
  `aes` when the CephX features annotation is present.
- CephFilesystem / CephObjectStore / other child resource `status.cephx`.

Rules:

- `mute` while any key above is on `aes`, has an empty/unknown `keyType`, or
  CSI `priorKeyCount > 0`.
- `unmute` (explicit entries, not deletion) only when every key is positively
  reported as `aes256k`.
- Once unmuted, never re-mute automatically; a regression must remain visible.
  The user can still re-mute through the user override above.

Phase 2 also depends on the product decision of when ODF stops using `aes` for
CSI and DR keys (CSI requires Ceph-CSI >= 3.17.1 and host kernel >= 7.0 for
`aes256k`), which is tracked in the sibling stories under RHSTOR-9626. Because
that is not decided yet, Phase 2 is out of scope for the first implementation
PR but the function boundary above is chosen so it can be added without
changing the call sites.

### Rook cleanup

The downstream-only Rook commit
[`20a90212`](https://github.com/red-hat-storage/rook/commit/20a90212fd9f88eacb92fea596c41f4e21b3ad75)
has three parts. Only the first is replaced by this design:

| Part of the Rook commit | Replaced by this design? | Action after Phase 1 ships |
|-------------------------|--------------------------|----------------------------|
| `keyTypeHealthWarnings` (the four `AUTH_INSECURE_*` warning codes): `ceph health mute <code> --sticky` on every reconcile in `setDefaultCephxKeyType()` | Yes | Remove from downstream Rook. |
| `keyTypeHealthErrs` (`AUTH_INSECURE_SERVICE_KEY_TYPE`, `AUTH_INSECURE_SERVICE_TICKETS`): 6h temporary mute while `auth_service_cipher` is `aes`, and `ceph health unmute` in `setRotatingServiceKeyType()` | No | Keep. A temporary mute with a TTL and an unmute step cannot be expressed with `muteHealthWarning`, which only offers `mute` (sticky) or `unmute`. |
| `MonDump.AuthServiceCipher`, used to decide whether keys are still upgrading | No | Keep, because the error mute above needs it. |

Notes for the Rook follow-up:

- The same commit also comments out `MonDumpEntry.CrushLocation` and the
  matching assertion in `mon_test.go`. That is unrelated to muting, but it is
  not accidental: the field is dropped on purpose because newer Ceph versions
  report `crush_location` as an array instead of a string, which breaks the
  `mon dump` unmarshal (see Rook commit `0fdab7930`, "mon: drop unused
  CrushLocation field to fix mon dump unmarshal on Squid+", and
  `TestMonDumpArrayCrushLocation`). The Rook change must leave it alone.
- The commit's own TODO says that when the warning block is removed it should
  be replaced with `ceph health unmute`. This design does not do that. Mutes
  are stored in Ceph, so removing the Rook code leaves existing mutes in place,
  and ocs-operator sets them again through the CephCluster spec. Plain removal
  is therefore safe and there is no window where warnings reappear.
- For Phase 1, Rook and ocs-operator both muting the same codes is harmless:
  `mute` with `--sticky` is idempotent, so the order in which the two changes
  ship is not critical.
- For Phase 2 the order **is** critical. While the downstream block exists, Rook
  re-mutes the four warnings on every reconcile, so an `unmute` written by
  ocs-operator would be undone. The Rook removal must ship before, or together
  with, Phase 2.
- Both the commit and Rook's `MuteHealthWarning` helper treat a failing
  `ceph health mute` as non-fatal. For the commit this is expected when the
  Ceph build does not have the warnings (RHCS 9.1z1; 9.1z2 re-enables them).
  The API path behaves the same way, so no ocs-operator handling is needed.

### RBAC and CRDs

No new RBAC is needed: ocs-operator already creates and updates CephClusters.
No change to the StorageCluster CRD. The generated CSV/bundle should not change.

### Test Plan

Unit tests in
[`cephcluster_test.go`](../../internal/controller/storagecluster/cephcluster_test.go),
next to `TestSetCephXFeaturesSpec`:

- no user `healthCheck`: all four codes are `mute`.
- user `healthCheck` with other fields (for example the monitor timeout): those
  fields are preserved and the four mutes are added.
- user sets `unmute` for one code: the user's value is kept, the other three
  are `mute`.
- user sets an unrelated code: it is kept and the four defaults are added.
- the StorageCluster's own `healthCheck.MuteHealthWarning` map is not mutated.
- applied on both the create path and the update path.
- external mode: no mutes are added (if the open question is confirmed).

For Phase 2, table-driven tests over the key-type matrix (all `aes256k`; one
`aes`; one unknown; `priorKeyCount > 0`; already unmuted).

Manual/e2e: deploy a cluster with at least one `aes` key and verify with
`ceph health detail` that the four warnings are muted and `ceph status` is
`HEALTH_OK` for that reason; then set `unmute` through the StorageCluster and
verify the warning appears.

### Monitoring Requirements

No new metrics. The existing Ceph health alerts continue to work and, with the
mutes, will no longer fire for these four warnings. Phase 2 should log at INFO
when it changes a mute to `unmute`, including the reason.

### Dependencies

- A Rook API that includes `healthCheck.muteHealthWarning` (already present in
  the Rook version pinned in `go.mod`) and the matching Rook operator image in
  the ODF bundle.
- Ceph version that raises the `AUTH_INSECURE_*` warnings.

## Alternatives

1. **Keep muting inside downstream Rook code.** Rejected: it is not driven by ODF
   configuration, it only exists as a backport workaround, it mutes
   unconditionally on every reconcile (so ODF can never unmute), and the Jira
   asks for it to be removed.
2. **Add a new StorageCluster API field to control the mutes.** Rejected for
   Phase 1: it adds API surface for a temporary behaviour. The existing
   `healthCheck` passthrough already lets users override.
3. **Remove entries from the map to unmute.** Not possible: Rook only acts on
   entries that are present, so deletion leaves the warning muted.
4. **Mute only when a non-`aes256k` key is detected (Phase 2 immediately).**
   Deferred: ODF cannot yet determine this for CSI and DR keys, and a
   conditional approach could flap `HEALTH_WARN` during rotations.

## Open Questions

1. Should the mutes also be applied to external-mode StorageClusters? The
   proposal says no, because the Ceph cluster is not managed by ODF.
2. When a user and ocs-operator disagree on a code, is "user wins" the right
   rule, or should ocs-operator always enforce `mute` until Phase 2?
3. The four warning codes match the downstream Rook commit exactly. Does the
   Ceph version shipped in 5.1 add more `AUTH_INSECURE_*` warning checks?
4. Which keys must be `aes256k` before Phase 2 may unmute, given that CSI and
   RBD mirror peer keys depend on kernel and Ceph-CSI versions?
5. Who owns the Rook follow-up that removes the warning mute block, and should
   it land in the same release as the ocs-operator change?
