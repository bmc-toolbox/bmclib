# Pull Request Review Guide for `bmclib`

This guide defines what to check when reviewing pull requests in `bmclib`—whether reviewed by an AI agent or a maintainer. It focuses on **maintainability, extensibility, correctness, and regression prevention**, rather than stylistic nitpicks or unsolicited large-scale refactors (for example, do not propose rewriting existing `bmc/` dispatch boilerplate with generics unless the PR itself targets that).

> **Tip — Local self-review before opening a PR:** When developing a feature or bug fix with an AI agent, agents should offer to run this review locally against the branch diff (`git diff origin/main...HEAD`) before submitting the PR. Catching design, validation, parity, and edge-case issues upfront—and letting the developer approve which findings to address as part of the change—saves review back-and-forth after the PR is opened.

---

## 1. API Design & Extensibility (`bmc/`, `client.go`, `providers/providers.go`)

* **Cohesive update APIs over per-property setter proliferation:**
  When adding write methods for a multi-property BMC resource (e.g., Redfish `EthernetInterface`, `NetworkProtocol`, `ComputerSystem`), evaluate whether adding a separate `bmc.*Setter` interface, `registrar.Feature`, `*Client` method, and provider pass-through per property will scale.
  * Check whether properties on the underlying resource are **coupled** and require an atomic single `PATCH` on real hardware (e.g., disabling `DHCPv4.DHCPEnabled` while setting `IPv4StaticAddresses`, or toggling `DHCPv4.UseDNSServers` alongside `StaticNameServers`).
  * Prefer a single patch/update struct (with pointer fields for partial updates) behind one `bmc` interface and one `registrar.Feature`. Thin convenience wrappers can still be exposed on `*bmclib.Client` if helpful, without multiplying provider interfaces and feature flags.

* **Read/write model symmetry:**
  Verify that values written by an update/setter can be inspected through the corresponding `bmc` getter struct (e.g., if an update configures `StaticNameServers`, the getter should expose `StaticNameServers`, not only the merged/effective `NameServers`) so callers can verify changes and build reconciliation loops.

* **Type consistency across domain structs:**
  Follow a consistent read vs. write typing rule: values read from a BMC generally stay `string` (preserving raw firmware output without failing on oddly formatted values), while values written are strongly typed (`netip.Addr`, `netip.Prefix`, typed string enums like `ManagerNetworkServiceName`). Call out any inconsistencies before they spread across follow-up PRs.

* **End-to-end input validation across layers (without unnecessary duplication):**
  Trace every input value from `bmclib.Client` through `bmc/`, the provider (`redfish`, `dell`, `lenovo`, `supermicro`, `ipmi`, etc.), internal wrappers (`redfishwrapper`, `ipmi`), and down to the underlying library (`gofish`, `go-ipmi`) or wire payload:
  1. **Single source of truth for provider-agnostic rules:** Place shared invariants (required IDs, valid ranges, non-empty updates, valid typed values) once in `bmc/` (e.g., an `Update.Validate()` method invoked at the top of `bmc.*FromInterfaces` before iterating providers). This ensures all providers inherit the same contract and multi-provider clients fail fast instead of retrying invalid inputs across every open provider.
  2. **Avoid duplicating checks—reuse or scope by layer:** Providers or wrappers that can also be called directly may invoke the shared `bmc` `Validate()` helper rather than re-implementing the same checks. Keep protocol- or vendor-specific constraints (Redfish schema rules, IPMI byte/length limits, `gofish` serialization quirks) in the layer that owns that protocol.
  3. **Validate against the post-normalization wire value:** Check whether any downstream transformation (unmapping, trimming, case folding, encoding, type conversion, or `nil`-to-empty conversion) can turn an input that passed validation into an invalid or unintended value on the wire—for example, `netip.Addr` carrying a local zone (`fe80::1%eth0`) or an IPv4-mapped unspecified address (`::ffff:0.0.0.0`) passing `IsUnspecified()` before `Unmap()` serializes it as `"0.0.0.0"`.
  4. **Fail fast before network I/O:** Ensure invalid inputs and empty identifiers are rejected before querying `/Managers`, collections, IPMI sessions, or other remote resources.

---

## 2. Redfish, `gofish`, and Dependency-Aware Review (`internal/redfishwrapper/`)

* **Inspect `gofish` behavior directly, not just method signatures:**
  Verify how `gofish` unmarshals fields, computes PATCH payloads in `Entity.Update()`, and handles headers.
  * *Slice diffing pitfall:* `gofish`'s `Update()` compares original and modified structs with `reflect.DeepEqual`. In Go, `reflect.DeepEqual([]string(nil), []string{})` is `false`. Assigning a non-nil empty slice `[]string{}` to a field that a BMC omitted or returned as `null` will still trigger a `PATCH` (which can fail with `400` on older Redfish schema versions) unless guarded explicitly.
  * *Write semantics consistency:* Note whether operations in the same file silently no-op on unchanged values (via `Entity.Update()`) versus always sending an explicit `PATCH`, and ensure behavior matches doc comments.

* **Multi-manager and multi-system selection:**
  Check how `Managers()`, `Systems()`, or `Chassis()` are selected. Selecting "the first manager/system with a link" is much riskier for **mutating** operations than for read-only getters on multi-manager hardware (e.g., HGX/GB200 or chassis with enclosure + BMC managers).
  * Compare against `c.bmcManager(ctx)`, `c.Manager(ctx)`, and `c.System()` to verify `systemName`, `systemSelector`, and `ManagerType == "BMC"` are respected for writes.
  * Check empty-collection handling: a Redfish collection with `"Members": []` unmarshals as a non-nil empty slice (`len(members) == 0`), so `if members == nil` will not skip it. Note any behavioral change when a single manager has an empty collection (e.g., returning `Err...NotFound` instead of `[]`).

---

## 3. Provider Wiring & Parity (`providers/`)

* **Compile-time interface assertions:**
  Because `bmc/` dispatches via runtime type assertions (`switch p := elem.(type)`), every provider that adds a `registrar.Feature` to `Features` should include a compile-time assertion:
  ```go
  var _ bmc.<InterfaceName> = (*Conn)(nil)
  ```
  Verify this across all wired providers (`redfish`, `dell`, `lenovo`, `supermicro`, etc.) so future signature changes cannot silently leave `Features` out of sync with implemented methods.

* **Cross-provider configuration parity:**
  When `redfishwrapper` relies on client options (such as `disableEtagMatch` for `If-Match` headers on `PATCH`/`POST`, `systemName`, or TLS settings), check whether all providers exposing the new feature actually wire those options—and flag gaps (or track them in a focused follow-up PR) where a provider's users wouldn't be able to opt out of firmware quirks.

* **Provider initialization guards:**
  In providers with staged or nullable internal clients (e.g., `supermicro`'s `c.serviceClient == nil || c.serviceClient.redfish == nil`), verify every new method checks initialization consistently with sibling methods.

---

## 4. Error Handling, Regressions & Git Hygiene

* **Preserve wrapped error chains:**
  `bmclib` targets Go 1.23+, which supports multiple `%w` verbs in `fmt.Errorf`. Prefer:
  ```go
  fmt.Errorf("%w: interface %s: %w", bmclibErrs.Err..., id, err)
  ```
  over formatting the cause with `%s` (`err.Error()`), so callers can match both `bmclib` sentinel errors (`errors.Is`) and underlying `gofish` `*schemas.Error` / transport errors (`errors.As`).

* **Verify refactors for behavioral regressions:**
  When a PR extracts a shared helper from an existing getter or setter, compare the before/after control flow line-by-line:
  * Nil checks on collections and members.
  * Skipping vs. returning errors on `404`, empty collections, or missing links.
  * Sentinel error types and wrapped error messages.

* **Commit history hygiene before merge:**
  `bmclib` merges PRs into `main` using **merge commits** rather than squash-merging. Appending rework commits during review makes re-review easy, so once the review converges, politely remind the author to squash or drop superseded commits (e.g., an earlier design replaced during review) before merging to keep `main`'s history clean per [AGENTS.md](./AGENTS.md).

---

## 5. Test Coverage

* **Test beyond the "happy path" fixture:**
  A single rich fixture (e.g., iDRAC with all optional fields populated) can mask edge cases. Check for tests covering:
  * Omitted optional fields, `null` values, and empty arrays (`[]`).
  * `If-Match` / `ETag` sent vs. `disableEtagMatch = true`.
  * BMC `4xx`/`5xx` rejection carrying the error body, sentinel error, and `errors.As` for `*schemas.Error`.
  * Refused/invalid inputs asserting **zero** provider calls (in `bmc/`) and **zero** HTTP requests (in `redfishwrapper/`).
  * Multi-manager mockup topologies for write selection.

* **Provider-level coverage:**
  Verify that wired providers have tests covering method delegation, sentinel error propagation, and provider-specific guards (such as uninitialized client checks), not just tests on a single vendor provider.

* **Verify locally:**
  Run `go test ./...` and `go vet ./...` on the PR head before finishing a review or re-review.

---

## 6. Review Process & GitHub (`gh` CLI) Workflow

### Process

1. **Draft first, post after approval:** Always draft the review summary and all inline comments locally and wait for explicit maintainer approval before posting anything to GitHub.
2. **Tone and placement:** Keep feedback polite, clear, concise, and actionable. Explain *why* a point matters and include drop-in GitHub ```` ```suggestion ```` blocks where a concrete replacement applies. Put line-specific items inline on the diff and reserve top-level PR comments for cross-cutting architecture/extensibility discussions.
3. **Re-reviewing updated PRs:** Fetch the updated PR head, inspect contributor replies across all review threads, verify every prior item against the net diff (`origin/main...HEAD`), check for new edge cases introduced by the rework, resolve addressed threads, and post any remaining follow-up inline.

### Useful `gh` CLI Snippets

**Inspect PR metadata, commits, and inline threads:**
```bash
# PR description, commits, reviews, and top-level comments
gh pr view <pr> --json headRefOid,baseRefOid,body,comments,reviews,commits

# All inline review comments (including contributor replies)
gh api repos/bmc-toolbox/bmclib/pulls/<pr>/comments \
  --jq '.[] | {id, in_reply_to_id, path, line, user: .user.login, body}'
```

**Fetch and diff the PR head locally without clobbering branches:**
```bash
git fetch origin pull/<pr>/head:refs/remotes/origin/pr-<pr>
git log --oneline origin/main..origin/pr-<pr>
git diff origin/main...origin/pr-<pr>
```

**Post inline review comments (with clickable GitHub suggestions):**

`gh pr review` only supports a top-level body, so use `gh api` against the Pull Request Reviews endpoint to anchor comments directly to diff lines:
* Every `line` (and optional `start_line`) must fall within the PR's diff hunks—verify actual file line numbers, not line numbers from a captured diff file.
* Use `"side": "RIGHT"` (and `"start_side": "RIGHT"` for multi-line ranges; omit `start_line`/`start_side` for single-line comments).
* Wrap exact line replacements in a fenced `suggestion` block so GitHub renders a **Commit suggestion** button.
* Set `"body": ""` to post inline comments without a top-level review summary, or include a short summary alongside the inline comments.

```bash
cat <<'EOF' > /tmp/review.json
{
  "commit_id": "<headRefOid>",
  "event": "COMMENT",
  "body": "Optional concise review summary",
  "comments": [
    {
      "path": "bmc/manager_network.go",
      "start_line": 397,
      "start_side": "RIGHT",
      "line": 403,
      "side": "RIGHT",
      "body": "Short explanation of the edge case.\n\n```suggestion\n\tif u.StaticNameServers != nil {\n\t\tfor i, server := range *u.StaticNameServers {\n\t\t\tif !server.IsValid() || server.Zone() != \"\" || server.Unmap().IsUnspecified() {\n\t\t\t\treturn fmt.Errorf(\"name server %d is not a valid address\", i)\n\t\t\t}\n\t\t}\n\t}\n```"
    }
  ]
}
EOF

gh api repos/bmc-toolbox/bmclib/pulls/<pr>/reviews --method POST --input /tmp/review.json
```

**Post a standalone top-level PR comment** (e.g., for high-level API/extensibility feedback):
```bash
gh pr comment <pr> --body-file /tmp/comment.md
```

**Reply inline to an existing review comment:**
```bash
gh api repos/bmc-toolbox/bmclib/pulls/<pr>/comments/<comment_id>/replies \
  --method POST -f body="Sounds good, thanks!"
```

**List and resolve addressed review threads (GraphQL):**
```bash
# Find unresolved thread node IDs
gh api graphql -f query='
query {
  repository(owner: "bmc-toolbox", name: "bmclib") {
    pullRequest(number: <pr>) {
      reviewThreads(first: 50) {
        nodes { id isResolved path comments(first: 1) { nodes { body } } }
      }
    }
  }
}'

# Resolve one or more addressed threads in a single mutation
gh api graphql -f query='
mutation {
  t1: resolveReviewThread(input: {threadId: "<thread_node_id>"}) {
    thread { id isResolved }
  }
}'
```
