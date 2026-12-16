# Known Limitations

Current limitations of Audicia, organized by area.

---

## RBAC Resolution

| Limitation         | Impact                                                                                                                                                                                                                                                                                                                                                         |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Group bindings** | Bindings to a Group are not resolved for a user or ServiceAccount, although audit events carry the groups (`user.groups`). Access that comes through a group – `system:authenticated`, `system:serviceaccounts` or an identity provider group – shows neither as used nor as excess, and a user whose grants all come through groups gets no compliance block. |

---

## Policy Generation

| Limitation         | Impact                                                                                                                                                                       |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **ResourceNames**  | The `resourceNames: Explicit` option is defined in the CRD but not yet wired in the strategy engine output. Only `Omit` (default) is functional.                             |
| **Group subjects** | Reports and policies are made per user or ServiceAccount. Access that came through a group is attributed to the user who used it; no report or policy is made for the group. |

---

## Compliance Scoring

| Limitation                    | Impact                                                                                                                                                       |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Wildcard counting**         | `resources: ["*"]` counts as 1 excess rule, not N individual resources. A single broad grant shows as 1 unused rule even if it covers hundreds of resources. |
| **Non-resource URL matching** | Exact match only (no glob or prefix patterns). `/metrics` and `/metrics/cadvisor` are treated as distinct URLs.                                              |

---

## Platform

| Limitation                        | Impact                                                                                                                                                                        |
| --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Managed Kubernetes**            | All three major managed platforms are supported: AKS via Azure Event Hub, EKS via CloudWatch Logs, GKE via Cloud Pub/Sub. See [Cloud Ingestion](concepts/cloud-ingestion.md). |
| **Cloud: at-least-once delivery** | Cloud message buses provide at-least-once delivery. Duplicate events may be processed after restart; the aggregator handles idempotent merging.                               |
| **Cloud: build tags required**    | Cloud adapters require a binary built with the appropriate Go build tags (e.g., `-tags azure,aws,gcp`). The default binary does not include cloud SDKs.                       |
| **TLS cert rotation**             | `ListenAndServeTLS` loads certificates at startup. For rotation without pod restart, `tls.Config.GetCertificate` would be needed (not yet implemented).                       |
| **Inode detection**               | Log rotation detection uses `syscall.Stat_t` on Linux. On non-Linux platforms, inode detection is disabled – rotation falls back to file-not-found handling.                  |
