# Changelog

All notable changes to Audicia are documented here.

The project uses automatic patch-level versioning: `version.json` defines
Major.Minor, and CI auto-increments the patch on each release to `main`.

---

## 0.6.1

### Fixed

- **A deleted report of an inactive subject came back** – since 0.6.0 the
  operator reads the existing reports at start, also those whose rules had all
  passed retention, and kept their subjects for as long as it ran. Their empty
  reports were written again on every flush, so deleting one lasted at most
  until the next. A subject with no rule left in retention is now dropped after
  its report is written once without rules; a deleted report stays deleted
  until the subject acts again.

---

## 0.6.0

This release changes what Audicia suggests and how it scores. Access without a
namespace follows `scopeMode` for every subject, and the compliance score
counts granted actions, a wildcard weighing as much as it opens – policies and
scores change on upgrade. Reports keep their history across restarts, count
grants through the subject's groups and mark denied requests.

**Upgrade:** Helm does not upgrade CRDs. Apply
`crds/audicia.io_audiciareports.yaml` from the 0.6 chart before upgrading the
operator.

### Breaking

- **Access without a namespace follows `scopeMode` for every subject** –
  cluster-scoped resources (`nodes`, `namespaces`, …), requests across all
  namespaces and non-resource URLs can only be granted by a ClusterRole. They
  used to land in a Role, where they grant nothing: a ServiceAccount's in its
  own namespace, a User's or Group's in each namespace it used. ServiceAccounts
  also got a ClusterRole for non-resource URLs whatever the scope mode, and
  `ClusterScopeAllowed` put a User's namespaced access into the ClusterRole,
  widening it to every namespace. Now access observed in a namespace always goes
  into that namespace's Role. Access without one goes into a ClusterRole with
  `ClusterScopeAllowed`; with `NamespaceStrict`, the default, it is left out of
  the policy and listed in the new report field `status.notExpressible`.
  Policies change accordingly, and names follow one rule for all subjects (see
  [Strategy Engine](components/strategy-engine.md#names-and-order)). Roles are
  written in namespace order, so the same rules always give the same manifests.
- **The score counts actions, not rules** – it was the share of effective rules
  used, one rule counting as one whatever it covered: `*` on everything with
  one action used scored 100 Green, five single-resource rules with one used 20
  Red. The score is now the share of granted actions used – one verb on one
  resource of one API group, or on one non-resource URL – with a wildcard
  counted as every action it opens, read from the API server's discovery
  endpoints. The report gains `compliance.grantedActions`,
  `compliance.usedActions` and `compliance.wildcardRules`, which lists every
  grant through a wildcard, used or not. Scores of broad grants drop
  accordingly.

### Added

- **Denied requests are marked** – each observed rule in a report gains
  `deniedCount`, how many of its requests the API server refused with 403.
  Denied requests still count and still go into the suggested policy; a rule
  whose `deniedCount` equals its `count` was only ever denied, so the policy
  would grant access the subject does not hold today.

### Changed

- **Dependency updates come as one weekly pull request** – Renovate groups all
  minor, patch and digest updates into a single pull request on Monday
  mornings instead of one per group whenever an update appears. Major updates
  still come one by one.
- **Kubernetes client libraries to 0.37.4** – `k8s.io/api`, `apimachinery`,
  `apiserver` and `client-go` move from 0.37.1, `controller-runtime` to 0.25.3.
  `kubeVersion` is unchanged at `>=1.32.0-0`.
- **Cloud SDKs and runtime images** – AWS, Azure and GCP ingestor SDKs updated;
  the operator image runs on `alpine:3.25` and the site image builds on
  `denoland/deno:2.9.9`.

### Fixed

- **Grants through groups were not resolved** – a binding to a group the
  subject belongs to counted neither as used nor as excess, and a user whose
  access all came through groups got no compliance block, although audit events
  carry the groups. The report now records them in `status.groups` and the
  resolver counts bindings to them, except the API server's own default
  bindings to groups such as `system:authenticated`, which every subject has.
- **A rule with `resourceNames` counted as unused** – and its use as uncovered,
  so a subject restricted to named objects looked both overprivileged and
  underprivileged. Such a rule now covers observed actions on its resource and
  verbs.
- **A restart lost every report's history** – the observed rules, their counts
  and `firstSeen` lived only in memory, so after a restart of the operator, an
  upgrade or a change to the source, the next flush replaced each report with
  what had been observed since. A pipeline now fills its aggregators from the
  source's existing reports before the first event and continues them.

---

## 0.5.3

This release fixes how the operator runs: it wrote every report and policy on
every flush, kept retrying writes for subjects of deleted namespaces, left a
pipeline that had stopped stopped, and lost events in webhook and file mode; the
chart did not let it write its events. Alongside come more than 150 dependency
updates that had accumulated on `develop` since 0.5.2, the site's privacy policy
and beacon, and fixes to CI.

### Changed

- **Kubernetes client libraries to 0.37.1** – `k8s.io/api`, `apimachinery`,
  `apiserver` and `client-go` move from 0.35.2. `kubeVersion` is unchanged at
  `>=1.32.0-0`; the client libraries support a wider range than the chart
  declares.
- **Cloud SDKs and runtime images** – AWS, Azure and GCP ingestor SDKs,
  `prometheus/client_golang` and `go-logr` updated; the operator image builds on
  `golang:1.27-alpine` and the site image on `denoland/deno:2.9.7`.
- **Site rendering stack** – `@deno/gfm` 0.12 with the versions it imports:
  `marked` 17, KaTeX 0.16 and `marked-gfm-heading-id` 4; `sanitize-html` 2.18.
  Renovate no longer raises those three on its own – it had moved them past
  what `@deno/gfm` accepts, and the site image stopped building. Rendered output
  was compared page by page across blog and docs: heading anchors, code blocks
  and inline code are unchanged.
- **Privacy policy on audicia.io** – the sections on hosting, server log files
  and audience measurement are now the ones every site on the platform shows:
  hosting with OVH in Limburg (Germany), log files deleted after seven days,
  records without the IP address deleted after 180 days, and the beacon below.

### Added

- **Page-view beacon on audicia.io** – each page reports to `/_b` on its own
  host, which the gateway answers itself: a page view when it has loaded (route
  pattern, path, title and the referring domain), the first interaction, and –
  when the page is hidden or left – how far it was scrolled and how long it was
  visible. Nothing is stored on the device: no cookie, no identifier, so no
  visitor is followed across pages or days. A browser that sends Global Privacy
  Control, or one driven by automation (`navigator.webdriver`), sends nothing.
- **A check for the site in CI** – nothing ran `deno task check`, so `site/`
  could accumulate formatting, lint and type errors indefinitely. It had.

### Fixed

- **Lint failed on every operator change** – golangci-lint 2.15 reported an
  unchecked error in the webhook server, and the lint job did not run when only
  its own workflow changed, so the update that brought the new version in passed
  unseen. The error is handled, and lint now also runs when its workflow or the
  linter configuration changes.
- **OpenShift audit log path in the SELinux examples** – the documented path was
  the Linux auditd log rather than the API server audit log at
  `/var/log/kube-apiserver/audit.log`.
- **Chart.yaml declared 0.1.0 / appVersion 0.4.0** – the release pipeline
  overrides both when it packages, so no published chart was ever wrong, but a
  local `helm template` or `helm lint` rendered a version that had not been true
  for several releases.
- **Type and lint errors across `site/`** – a `types` entry in `deno.json`
  pointed at a file that has never existed in the repository, which aborted type
  checking before it reached any source and hid five real errors underneath it.
- **Every flush rewrote every report and policy** – the operator wrote the
  status of each report and policy every 30 seconds, changed or not, and
  ordered rules by when they were last seen, so new activity on an older rule
  reordered the suggested manifests and marked an unchanged policy `Outdated`.
  Rules and the compliance rule lists now have a fixed order, and a report or
  policy is written only when its content changed. `lastProcessedTime` and
  `compliance.lastEvaluatedTime` now show the last flush that changed the
  report.
- **Subjects of deleted namespaces were retried on every flush** – a
  ServiceAccount whose namespace had been deleted stayed tracked, and every
  flush tried to write its report and its policy five times each, failing each
  time. The operator now forgets such a subject; should the namespace return
  and the subject act again, it is tracked anew. A policy is no longer written
  when the strategy can express none of the observed rules (for example only
  cluster-scoped access in `NamespaceStrict` mode) – the API server rejected
  those on every flush.
- **A stopped pipeline stayed stopped** – when a pipeline ended on its own
  (a source that cannot be built, a filter that does not compile, an ingestor
  that fails or whose stream ends), `Ready` kept its old value and nothing
  started the pipeline again until the operator restarted. The controller now
  sets `Ready` to `False` with the reason and restarts the pipeline, waiting
  10 seconds to 5 minutes between attempts. Events gathered since the last
  flush are now also written when the ingestor closes its stream.
- **Change detection judged a push by its last commit alone** – anything changed
  in an earlier commit of the same push was invisible to it, so an operator
  change that was not the final commit would skip the tests and the release.
- **The operator's events were refused** – the operator records events through
  the `events.k8s.io` API, but the chart's ClusterRole granted only core
  `events`, so every event (`PipelineStarted`, `CompactionTriggered`) was denied
  and none ever appeared on an `AudiciaSource`. The E2E suite ran the operator
  as cluster-admin, which hid the gap; a new E2E test checks the chart's role on
  its own.
- **The webhook lost an event of every batch it refused** – when the event
  channel was full, the webhook answered 429 at once, after part of the batch
  was already taken, and it had marked the event that did not fit as seen, so
  the sender's retry skipped it. The webhook now waits for room until the
  request ends, and marks an event as seen only once it is on the channel; a
  refused batch delivers each of its events exactly once on the retry.
- **File mode stopped reading after a quiet second** – once a poll found no
  new data, the reader stayed at the end of the file and no later line was read
  until the log was rotated. A line the API server had only half written was
  also parsed as it was, skipped as malformed, and the checkpoint moved past
  it. The file ingestor now reads complete lines from the last offset on every
  poll, and leaves an unfinished line – and the checkpoint – where they are
  until the line is complete.

---

## 0.5.2

### Added

- **`auditLog.seLinuxOptions` Helm value** – on SELinux-enforcing platforms
  (OpenShift, RHEL) the audit log directory carries the `auditd_log_t` label,
  which blocks container access even when running as root. Setting
  `auditLog.seLinuxOptions.type: spc_t` grants the container read access. The
  option is only applied when `auditLog.enabled` is true; existing deployments
  are unaffected.

---

## 0.5.1

### Changed

- **CRD short names simplified** – removed `ap` and `ar` short names from
  `AudiciaPolicy` and `AudiciaReport` CRDs to avoid collisions with other
  projects (e.g. Istio's `AuthorizationPolicy` uses `ap`). Only `apolicy` and
  `areport` remain – all existing documentation already used these.

### Added

- **`AudiciaPolicyReport` deprecated CRD reference** – added a reference page
  for the old 0.4.x CRD with field tables and migration pointers, listed in the
  site navigation and features page.

### Fixed

- **Site logging noise** – static asset requests (fonts, CSS, JS, favicon,
  og-image) are no longer logged, reducing log volume while keeping page
  requests and `charts.audicia.io` downloads visible.

---

## 0.5.0

### Breaking

- **CRD split: `AudiciaPolicyReport` → `AudiciaReport` + `AudiciaPolicy`** – the
  monolithic report CRD has been split into two purpose-built resources:
  - `AudiciaReport` (`areport`) – compliance scoring, observed rules, drift
    analysis. This is the primary assessment resource.
  - `AudiciaPolicy` (`apolicy`) – suggested RBAC manifests with an approval
    workflow. New policies start as `Pending`; when the operator detects
    manifest changes on an approved policy, it transitions to `Outdated`.
  - **Migration:** delete the old CRD
    (`kubectl delete crd
    audiciapolicyreports.audicia.io`), upgrade the Helm
    chart, and the operator will regenerate reports and policies from the next
    audit log flush.

### Added

- **`AudiciaPolicy` CRD** with approval workflow states: `Pending` → `Approved`
  → `Applied` → `Outdated`.
- **`audicia_policies_updated_total`** Prometheus metric tracking policy writes.

---

## 0.4.2

### Added

- **Kubernetes Events** – the operator now emits events for operational
  visibility. Events appear in `kubectl describe` and `kubectl get events`:
  - `PipelineStarted` (Normal) on AudiciaSource when ingestion begins.
  - `CompactionTriggered` (Warning) on AudiciaSource when rules exceed
    `maxRulesPerReport` and oldest rules are dropped.
  - `FlushFailed` (Warning) on AudiciaSource when a report write fails.
  - `ReportCreated` (Normal) on AudiciaReport when a subject's report is first
    generated.
  - `DriftDetected` (Warning) on AudiciaReport when compliance severity degrades
    (e.g., Green to Yellow).

### Fixed

- **Report flush race condition** – the two-phase report write (create spec,
  then update status) could fail with "not found" if the report was deleted
  between phases. Both phases now run inside a single retry loop so the report
  is re-created automatically.

---

## 0.4.1

### Removed

- **Kube-proxy-free workarounds** – removed `hostNetwork`, `dnsPolicy`,
  `webhook.hostPort`, and `webhook.service.nodePort` Helm values and all
  associated template logic. These were workarounds for a misconfigured host
  firewall, not an inherent kube-proxy-free issue. The operator is a normal
  Kubernetes operator that expects cluster networking to work.
- **Startup retry with exponential backoff** – removed `startWithRetry` and the
  `STARTUP_MAX_RETRIES` environment variable from the operator binary. The
  operator now starts directly; Kubernetes' own restart policy handles transient
  failures.
- **Kube-Proxy-Free Guide** – deleted `docs/guides/kube-proxy-free.md` and
  removed it from the site navigation. Added a one-line troubleshooting entry
  instead: ensure your host firewall allows traffic from the pod CIDR.

### Changed

- **Leader election re-enabled by default** – `operator.leaderElection.enabled`
  now defaults to `true`, matching standard operator behaviour. Disable
  explicitly with `operator.leaderElection.enabled=false` for single-replica
  deployments.

---

## 0.4.0

**Released:** 2026-03-04

Official public launch.

### Changed

- **Version bump to 0.4.0** – first publicly announced release
- **OG social preview image** – centered layout with larger logo and text for
  better rendering in Teams, WhatsApp, and LinkedIn link previews
- **Helm chart appVersion** – updated from `0.1.0` to `0.4.0` to match the
  release version

### Fixed

- **Double `.md` extension in doc/blog routes** – requests ending in `.md` (e.g.
  `/docs/getting-started/introduction.md`) no longer 404 with a
  `readfile 'introduction.md.md'` error; the slug is now stripped before
  building the file path

---

## 0.3.10

**Released:** 2026-03-04

### Fixed

- **Operator build triggering on docs-only pushes** – `dorny/paths-filter` in
  the pipeline workflow now compares against `HEAD~1` instead of the push
  event's `before` SHA, preventing multi-commit pushes from falsely detecting
  operator changes

---

## 0.3.9

**Released:** 2026-03-04

### Changed

- **Changelog backfill** – added release dates (from git tags) to all 16
  versions and added missing entries for 0.1.3, 0.1.4, 0.3.5, and 0.3.6
- **Brand assets** – added logo variants (mark and text in dark-on-white,
  green-on-navy, white-on-navy) and SVG source, replaced favicon, added OG image

### Removed

- **Kubestronaut image** – removed unused `kubestronaut.png` from site static
  assets
- **Cloud vendor quick start guides** – deleted `quick-start-eks.md`,
  `quick-start-aks.md`, and `quick-start-gke.md` which were full infrastructure
  setup procedures mislabeled as quick starts; the dedicated setup guides
  (`eks-setup.md`, `aks-setup.md`, `gke-setup.md`) already cover this content

### Fixed

- **Broken AKS link in blog post** – the Kubernetes audit logging guide now
  links to the AKS setup guide (`guides/aks-setup`) instead of the deleted quick
  start

---

## 0.3.8

**Released:** 2026-03-03

### Fixed

- **Malformed ServiceAccount empty name** – `NormalizeSubject` now rejects
  usernames like `system:serviceaccount:ns:` where the SA name after the final
  colon is empty, which previously produced a `Subject` with `Name: ""` and
  invalid report names (`report-`)
- **NonResourceURL rules fail CRD validation** – the aggregator now initialises
  `APIGroups` and `Resources` to empty slices (`[]`) for NonResourceURL rules
  instead of leaving them nil, which serialised as `null` and failed the
  required-field validation (`status.observedRules[].apiGroups: Required value`)
- **Nil slices in ComplianceRule output** – `scopedToComplianceRule` and
  `observedToComplianceRule` now use `emptyIfNil` to guarantee `[]` instead of
  `null` for `apiGroups`, `resources`, and `verbs` in excess/uncovered rule
  lists

---

## 0.3.7

**Released:** 2026-03-03

### Fixed

- **Empty-subject report names** – `NormalizeSubject` now rejects empty
  usernames, preventing invalid report names like `report-` that fail Kubernetes
  naming validation
- **Unresolvable audit events** – `processEvent` now skips events with no
  `objectRef` and no `requestURI`, which previously produced rules with empty
  `apiGroups`/`resources` that fail CRD validation
  (`status.observedRules[].apiGroups: Required value`)
- **Underscore in report names** – `sanitizeName` now replaces underscores with
  hyphens, and trims leading hyphens in addition to trailing ones, producing RFC
  1123-compliant resource names (e.g., `felix_notka_admin` →
  `felix-notka-admin`)
- **EKS IAM policy missing log-stream resource** – CloudWatch Logs
  `FilterLogEvents` requires a separate `log-stream:*` resource ARN; both EKS
  guides now include both resource patterns in the IAM policy
- **Redundant `--version` in Helm install** – all cloud guides (EKS, AKS, GKE)
  no longer pass `--version` to `helm install`, since the chart version is
  independent of the image tag set in the values file

---

## 0.3.6

**Released:** 2026-03-02

### Added

- **IRSA verification steps** – EKS guides now include ServiceAccount annotation
  and pod environment variable checks before verifying event flow
- **STS AccessDenied callout** – quick-start EKS includes a diagnostic note
  distinguishing IRSA trust errors from CloudWatch Logs permission errors
- **Expanded EKS troubleshooting** – three new rows covering STS
  AssumeRoleWithWebIdentity failures, eksctl/Helm role ARN mismatches, and IRSA
  webhook injection issues

### Changed

- **File-based patterns for editable manifests** – guides that require
  user-specific values (IAM policies, trust policies, AudiciaSource YAMLs) now
  instruct users to create and edit files before applying, while static
  manifests use inline heredocs
- **EKS IRSA setup split into two options** – the EKS Setup Guide now presents
  eksctl (recommended) and manual IAM role as mutually exclusive options with
  separate Helm values, preventing the double-ownership bug where both eksctl
  and Helm manage the ServiceAccount annotation
- **Standardized log commands** – all guides consistently use
  `kubectl logs -f -n audicia-system deploy/audicia-operator`

### Fixed

- **EKS IRSA double ownership** – quick-start EKS now uses
  `serviceAccount.create: false` when eksctl manages the ServiceAccount, with a
  warning against mixing approaches
- **Premature verification step** – removed ServiceAccount check from EKS setup
  that ran before the namespace existed
- **Typo** – fixed `deploy/audciia-operator` → `deploy/audicia-operator` in EKS
  Setup Guide

---

## 0.3.5

**Released:** 2026-02-27

### Changed

- **Streamlined webhook and kube-proxy-free guides** – trimmed
  `webhook-setup.md` from ~530 to ~440 lines and `kube-proxy-free.md` from ~300
  to ~210 lines by removing repeated warnings, edge-case notes, and tangential
  explanations
- **Deleted redundant `mtls-setup.md` stub** – the redirect page from 0.3.3 is
  no longer needed now that all cross-references point to `webhook-setup.md`
- **Docs navigation restructured** – split into "Setup Guides" and "Guides"
  sections
- Fixed `audicia-audicia-operator` naming across docs and broken anchors from
  the restructure

---

## 0.3.4

**Released:** 2026-02-27

### Fixed

- **Helm resource naming** – set `fullnameOverride: "audicia-operator"` so that
  all resources (Deployment, ServiceAccount, ClusterRole, etc.) are named
  `audicia-operator` regardless of the Helm release name. Previously, using
  `helm install audicia` produced `audicia-audicia-operator`, breaking the
  ServiceAccount name documented in the cloud setup guides for IRSA and Workload
  Identity
- **CI operator build detection on merge to main** – the `detect-changes` job
  now uses `fetch-depth: 0` so that `dorny/paths-filter` can reliably compare
  against the previous main HEAD on fast-forward merges. With the default
  shallow checkout, operator path changes were not detected and the operator
  build was silently skipped

---

## 0.3.3

**Released:** 2026-02-27

### Added

- **`excessRules` and `uncoveredRules` in ComplianceReport** – the CRD status
  now includes the full rule lists for excess and uncovered permissions, making
  reports self-contained. Previously only counts were reported, requiring manual
  diffs to identify specific unused or ungranted rules
- **"How mTLS Works" section** in the Webhook Setup Guide – clear conceptual
  explanation of the three-step mTLS handshake, moved from the standalone guide
- **"Verify mTLS Is Working" section** in the Webhook Setup Guide – includes
  curl test for unauthorized client rejection

### Changed

- **GCP Pub/Sub v1 → v2** – migrated `cloud.google.com/go/pubsub` to
  `cloud.google.com/go/pubsub/v2`. The v1 library is deprecated and will stop
  receiving patches in mid-2026. `Subscription` renamed to `Subscriber`, import
  path updated; all other APIs unchanged
- **GitHub Actions major upgrades** – `actions/upload-artifact` v6 → v7,
  `actions/download-artifact` v7 → v8 in CI and nightly workflows
- **Go module updates** – Kubernetes client libs `0.35.0` → `0.35.2`, AWS SDK
  `v1.36` → `v1.41`, Google Cloud/gRPC libraries, `golang.org/x/*` packages
- **Site dependency updates** – Deno runtime `2.6.10` → `2.7.1`, KaTeX `0.16.32`
  → `0.16.33`
- **Getting-started guides use values files** – all installation guides now show
  named `values-*.yaml` files (`values-file.yaml`, `values-webhook.yaml`,
  `values-webhook-mtls.yaml`, `values-dual.yaml`) instead of long `--set` chains
- **File-based `kubectl apply`** – quick-start guides use
  `kubectl apply -f <file>.yaml` instead of heredoc (`<<EOF`) patterns
- **Self-contained quick starts** – file and webhook quick-start guides now
  include their own Helm install steps instead of deferring to the installation
  page
- **mTLS documentation consolidated** – `webhook-setup.md` is now the single
  source of truth for all webhook TLS and mTLS configuration; `mtls-setup.md`
  replaced with a redirect page preserving existing bookmarks
- **Cross-references updated** – 7 links across 5 files now point to the correct
  `webhook-setup.md` anchors instead of `mtls-setup.md`
- **Renovate config** – excluded own operator image
  (`felixnotka/audicia-operator`) from digest pinning since the tag is set by CI
  at build time

### Fixed

- SonarQube quality gate failure on `zz_generated.deepcopy.go` – excluded
  generated deepcopy files (`**/zz_generated.*.go`) from duplication analysis

---

## 0.3.2

**Released:** 2026-02-26

### Fixed

- E2E file-mode tests failing after audit log path migration: the kube-apiserver
  creates audit log files with `0600` permissions (owner-only). The E2E helm
  install now sets `runAsUser=0` to match production file-mode requirements,
  where root access is needed to read the audit log
- Deployment template hostPath volume type changed from `File` (requires
  pre-existing file) to unset (no pre-existence check), improving compatibility
  with clusters where the audit log is created by the kube-apiserver at startup

---

## 0.3.1

**Released:** 2026-02-26

### Added

- **`hostNetwork` Helm value** – enables host network namespace for the operator
  pod, bypassing CNI service routing issues on control plane nodes. Required for
  file-mode deployments on Cilium and other kube-proxy-free clusters where pods
  cannot reach the Kubernetes API server ClusterIP (`10.96.0.1:443`). See the
  updated [Kube-Proxy-Free Guide](guides/kube-proxy-free.md)
- **`dnsPolicy` Helm value** – configurable DNS policy; automatically set to
  `ClusterFirstWithHostNet` when `hostNetwork` is enabled
- **Startup retry with exponential backoff** – the operator now retries startup
  up to 5 times (2s, 4s, 8s, 16s, 32s, capped at 60s) instead of crashing
  immediately on transient API server connectivity failures. Configurable via
  `STARTUP_MAX_RETRIES` environment variable
- Kube-Proxy-Free Guide updated with a dedicated
  [File Mode section](guides/kube-proxy-free.md#file-mode-hostnetwork) covering
  the `hostNetwork` workaround

### Changed

- **Default audit log path** – standardized to
  `/var/log/kubernetes/audit/audit.log` across Helm defaults, docs, examples,
  and kind configs, matching the CNCF recommended path (previously
  `/var/log/kube-audit.log`)
- **Leader election disabled by default** – single-replica deployments (the
  default) no longer require leader election, removing an unnecessary API
  dependency at startup. Enable it explicitly with
  `operator.leaderElection.enabled=true` when running multiple replicas
- File mode installation examples across all docs now include
  `--set
  hostNetwork=true` for kube-proxy-free clusters

### Fixed

- Operator startup failure on Cilium kube-proxy-free clusters in file mode: pods
  on control plane nodes could not reach the Kubernetes service ClusterIP
  through the CNI datapath, causing `dial tcp 10.96.0.1:443: i/o timeout` during
  RBAC cache informer initialization
- `staticcheck SA1019` – replaced deprecated `result.Requeue` with
  `result.RequeueAfter` in controller reconcile tests

---

## 0.3.0

**Released:** 2026-02-25

### Added

- **SonarQube quality gate enforcement** – PRs that fail the SonarQube quality
  gate can no longer be merged; the `sonarqube-quality-gate-action` step blocks
  the pipeline
- **Nightly CI workflow** – Scheduled build (02:00 UTC daily) runs tests,
  coverage, and SonarQube analysis independently of the main pipeline; also
  supports manual dispatch
- **E2E tests in main pipeline** – End-to-end tests now run as part of the
  standard lint-and-test workflow on every PR, not just nightly
- **Per-cloud-provider Docker images** – CI builds separate images with `azure`,
  `aws`, and `gcp` build tags alongside the default cloud-free image
- **README badges** – Pipeline status, nightly status, and license badges
- **Controller test coverage** – Unit tests for `flushCloudCheckpoint`,
  `eventLoop`, and additional uncovered controller paths
- **EKS and GKE documentation** – Quick start guides, setup guides, and example
  manifests for AWS CloudWatch Logs and GCP Pub/Sub ingestion

### Fixed

- 19 SonarQube code issues across operator and site: reduced cognitive
  complexity in GCP parser and docs search index builder, replaced deprecated
  patterns (`.match()` → `RegExp.exec()`, `.replace()` → `.replaceAll()`), added
  `Readonly` props, switched to `TypeError`, used `String.raw` template tags,
  stable React keys, and PascalCase component naming
- 3 additional SonarQube issues from post-scan feedback: removed unnecessary
  non-null assertions, fixed interactive role on non-interactive element
- Controller `staticcheck QF1008` – removed redundant embedded field selector
- E2E race condition and lint errors in controller tests
- Duplicate `.footer` CSS selector merged into one block

### Changed

- SonarQube coverage and duplication exclusions tuned to reduce false positives
  on test files, site code, and cloud provider adapters
- Docs navigation updated with EKS/GKE cloud examples

---

## 0.2.1

**Released:** 2026-02-24

### Added

- **AWS CloudWatch adapter** – Adapter for EKS audit logs via CloudWatch Logs
  with workload identity support
- **GCP Pub/Sub adapter** – Adapter for GKE audit logs via Cloud Pub/Sub with
  Cloud Logging LogEntry parsing and raw K8s event auto-detection
- **SEO foundation** – Meta tags, sitemap, RSS feed, 404 page, and internal link
  structure for the documentation site
- **Blog content** – 20 SEO blog posts covering Kubernetes RBAC, audit logging,
  and security automation topics

### Fixed

- GCP parse lint error – removed always-nil error return
- GCP parse type error and missing cloud adapter dependencies

---

## 0.2.0

**Released:** 2026-02-23

Minor version bump consolidating cloud ingestion features from 0.1.3–0.1.4.

### Changed

- **Native cross-compilation for multi-arch Docker build** – replaced
  `GOARCH=amd64` with `TARGETARCH` from Buildx for cleaner multi-platform builds

---

## 0.1.4

**Released:** 2026-02-23

### Added

- **AKS Quick Start** – Streamlined getting-started guide for AKS cloud
  ingestion via Workload Identity
- **Multi-arch Docker images** – CI now builds `linux/amd64` and `linux/arm64`
  images for ARM-based AKS node pools

---

## 0.1.3

**Released:** 2026-02-23

### Added

- **Cloud audit log ingestion** – New `CloudAuditLog` source type for managed
  Kubernetes platforms that export audit logs through cloud-native pipelines
- **Azure Event Hub adapter** – Full adapter for AKS audit logs via Azure Event
  Hub with Diagnostic Settings envelope parsing, partition-based checkpointing,
  and workload identity support
- **`spec.cloud` CRD fields** – `CloudConfig`, `AzureEventHubConfig`,
  `AWSCloudWatchConfig` (placeholder), `GCPPubSubConfig` (placeholder) types
  added to AudiciaSource
- **`status.cloudCheckpoint`** – Per-partition sequence number tracking for
  cloud source recovery
- **Cluster identity validation** – Defense-in-depth filter for shared Event Hub
  scenarios, matching events against `clusterIdentity`
- **`cloudAuditLog` Helm values** – Full configuration section for cloud
  provider and Azure-specific settings
- **Azure Workload Identity pod label** – Helm chart auto-adds
  `azure.workload.identity/use: "true"` pod label for AzureEventHub provider
- **5 cloud Prometheus metrics** – `cloud_messages_received_total`,
  `cloud_messages_acked_total`, `cloud_receive_errors_total`,
  `cloud_lag_seconds`, `cloud_envelope_parse_errors_total`
- **Go build tags** – `azure` build tag for conditional Azure SDK compilation;
  default binary remains cloud-free
- **`build-azure` Make target** – Build and Docker targets for the Azure-enabled
  binary
- **Cloud Ingestion concept page** – Architecture overview of
  MessageSource/EnvelopeParser abstractions and provider registry
- **AKS Setup guide** – End-to-end walkthrough for Azure Event Hub configuration
  with Workload Identity
- **Cloud AKS example** – AudiciaSource YAML example for AKS Event Hub ingestion
- **Azure build tag in CI** – Lint, test, and Docker build pipelines include
  `-tags azure` so the Azure adapter is compiled, tested, and shipped
- **[RBAC Policy Generation](concepts/rbac-generation.md) concept page** –
  explains what gets generated, the observation-to-RBAC pipeline, safety
  guardrails, and how to use the output

### Changed

- **Consolidated kube-proxy-free content** into a single dedicated
  [Kube-Proxy-Free Guide](guides/kube-proxy-free.md) instead of duplicating
  across 7 files
- Main webhook docs (setup, quick start, mTLS, installation, helm values) now
  focus on the standard ClusterIP path with callout links to the kube-proxy-free
  guide
- Platform compatibility table updated across docs: AKS now shows "Full support"
  for Cloud Mode
- Managed Kubernetes limitation updated: AKS addressed via cloud ingestion,
  EKS/GKE planned
- AKS guide now includes full Workload Identity setup steps (managed identity,
  role assignment, federated credential)
- Helm install commands in AKS docs include `helm repo add` and Workload
  Identity ServiceAccount annotation
- Removed connection string authentication – Azure Event Hub now uses Workload
  Identity exclusively
- Removed `credentialSecretName` from CRD, Helm values, and deployment template

### Fixed

- SonarQube code smells, security hotspots, and CSS bugs
- Removed unrelated Istio IP preservation section from kube-proxy-free guide

---

## 0.1.2

**Released:** 2026-02-23

### Added

- `webhook.hostPort` Helm value – exposes the webhook directly on the host,
  bypassing ClusterIP routing issues with Cilium and other kube-proxy-free CNIs
- `webhook.service.nodePort` Helm value – optional NodePort service type for the
  webhook

### Fixed

- Remaining incorrect Helm chart name references in webhook and mTLS guides
- Documented audit log file permissions (root-owned) and two workarounds
- Documented kube-apiserver restart procedure for kubeadm clusters

---

## 0.1.1

**Released:** 2026-02-23

### Fixed

- Helm chart `image.tag` no longer pins a stale image digest; defaults to chart
  `appVersion`
- Fixed incorrect Helm chart name (`audicia` → `audicia-operator`) across
  installation docs
- Updated site favicon and privacy policy

---

## 0.1.0

**Released:** 2026-02-23

### Added

- Initial release of the Audicia Kubernetes operator
- File-based audit log ingestion with checkpoint/resume via inode tracking
- Production-ready webhook ingestion mode with TLS and mTLS client certificate
  verification
- AudiciaSource and AudiciaPolicyReport CRDs (`audicia.io/v1alpha1`)
- Subject normalizer (ServiceAccount identity extraction from audit events)
- Event normalizer (API group migration, subresource handling)
- Configurable noise filter with allow/deny chains
- Rule aggregator with firstSeen/lastSeen/count tracking
- Policy strategy engine with scopeMode, verbMerge, and wildcards knobs
- Per-namespace Role generation for cross-namespace ServiceAccounts
- Rendered Role, ClusterRole, RoleBinding, and ClusterRoleBinding output
- RBAC resolver and compliance diff engine for comparing observed vs. granted
  permissions
- Compliance scoring with Green/Yellow/Red severity bands
- Sensitive excess detection for secrets, nodes, webhooks, and CRDs
- Helm chart for single-command installation
- CI pipeline with automated versioning, linting, testing, Docker build, and
  GitHub Releases
- Documentation website with getting-started guides, component deep-dives,
  examples, and API reference
- Helm chart repository
- `--version` flag on the operator binary
