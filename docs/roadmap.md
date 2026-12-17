# Roadmap

## Vision

Audicia is the best tool for generating least-privilege RBAC policies from
Kubernetes audit logs. Focus on doing one thing extremely well: observe what
your workloads do, generate correct policies, and show you where you're
overprivileged.

---

## Completed

Everything below is implemented, tested, and running in production.

| Feature                        | Description                                                                                                                         |
| ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------- |
| **CRD Definitions**            | `AudiciaSource`, `AudiciaReport`, and `AudiciaPolicy` v1alpha1 with full spec/status separation                                     |
| **File Ingestion**             | Tail K8s audit log files with checkpoint/resume, inode-based rotation detection                                                     |
| **Webhook Ingestion**          | HTTPS receiver with TLS, mTLS, rate limiting, deduplication, backpressure                                                           |
| **Subject Normalizer**         | Parse ServiceAccount and User identities from audit events                                                                          |
| **Event Normalizer**           | Subresource concatenation, API group migration, non-resource URL handling                                                           |
| **Noise Filtering**            | Configurable allow/deny chains for users and namespaces (first-match-wins)                                                          |
| **Rule Aggregation**           | Deduplication with firstSeen/lastSeen/count and denied-request tracking, history kept across restarts, deterministic output         |
| **Policy Strategy Engine**     | scopeMode, verbMerge and wildcards knobs; access without a namespace follows scopeMode; resourceNames supports `Omit` only          |
| **Rendered Output**            | Generate Role/ClusterRole/RoleBinding/ClusterRoleBinding YAML in AudiciaPolicy                                                      |
| **RBAC Compliance Scoring**    | Resolve effective permissions including group bindings; score the share of granted actions used, wildcards expanded                 |
| **Sensitive Excess Detection** | Flag unused grants on secrets, nodes, webhooks, CRDs, tokenreviews                                                                  |
| **Helm Chart**                 | Single-command install with file/webhook modes, ServiceMonitor, full RBAC                                                           |
| **Prometheus Metrics**         | 9 operator metrics (events processed and filtered, rules generated, reports and policies updated, pipeline latency, checkpoint lag) |
| **mTLS Webhook Security**      | Client certificate verification with configurable CA bundle                                                                         |
| **Cloud Ingestion (AKS)**      | Azure Event Hub adapter for AKS audit logs with cluster identity validation                                                         |
| **Cloud Ingestion (EKS)**      | AWS CloudWatch Logs adapter for EKS audit logs with IRSA authentication                                                             |
| **Cloud Ingestion (GKE)**      | GCP Pub/Sub adapter for GKE audit logs with Workload Identity Federation                                                            |
| **Cloud Metrics**              | 5 dedicated cloud ingestion metrics (messages received, acked, errors, lag, parse errors)                                           |
| **Documentation Website**      | Deno + Fresh docs site at audicia.io with getting started guides                                                                    |
| **Helm Repository**            | Chart published at `charts.audicia.io` for `helm repo add` installation                                                             |
| **CI**                         | Lint, unit tests, Helm lint, E2E tests and SonarQube analysis on every pull request                                                 |
| **Kubernetes Events**          | `PipelineStarted`, `CompactionTriggered` and `FlushFailed` on AudiciaSource; `ReportCreated` and `DriftDetected` on AudiciaReport   |
| **Image Attestations**         | SBOM and provenance attestation on every operator image                                                                             |

---

## In Progress

| Feature                   | Description                                                | Status  |
| ------------------------- | ---------------------------------------------------------- | ------- |
| **Supply Chain Security** | Cosign image signing, govulncheck and image scanning in CI | Planned |

---

## Next

| Feature                 | Description                                                                                                   |
| ----------------------- | ------------------------------------------------------------------------------------------------------------- |
| **Secure Defaults**     | Client certificates required and the webhook NetworkPolicy on by default; AudiciaSource endpoints restricted  |
| **Dashboard UI**        | Web interface for browsing reports, compliance posture, and policy suggestions                                |
| **GitOps Integration**  | AudiciaPolicy triggers a PR to your policy repo with suggested changes                                        |
| **Historical Diffing**  | Structured diffs on observedRules between report versions                                                     |
| **Extended Conditions** | Add Degraded, Error, Processing, and Stale conditions to AudiciaSource, AudiciaReport, and AudiciaPolicy CRDs |

---

## Ideas (No Timeline)

Things that might make sense eventually, but only after the core is rock-solid:

- **Multi-cluster aggregation** – Unified view across multiple clusters
- **Compliance report exports** – PDF/CSV for SOC 2, ISO 27001, PCI DSS audits
- **Anomaly alerting** – Detect permission spikes via Prometheus/Alertmanager

---

## Design Principles

1. **Never auto-apply.** Audicia generates recommendations. Humans (or reviewed
   GitOps pipelines) apply them.
2. **CRD-native.** Every output is a Kubernetes resource. No side-channel files,
   no external databases required.
3. **Minimal operator permissions.** Audicia itself should be a model of
   least-privilege.
4. **Do one thing well.** Focus on audit log → RBAC policy generation. Don't try
   to be a platform.
