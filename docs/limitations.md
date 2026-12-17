# Known Limitations

Current limitations of Audicia, organized by area.

---

## RBAC Resolution

| Limitation                 | Impact                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Default group bindings** | Grants through the groups a subject's requests carry (`user.groups`) count toward its effective permissions, except the API server's own default bindings (annotated `rbac.authorization.kubernetes.io/autoupdate: "true"`), such as discovery and self-review for `system:authenticated`: every subject has them. A default binding that names the subject itself counts, and so does any binding an administrator makes to such a group. |

---

## Policy Generation

| Limitation         | Impact                                                                                                                                                                       |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **ResourceNames**  | The `resourceNames: Explicit` option is defined in the CRD but not yet wired in the strategy engine output. Only `Omit` (default) is functional.                             |
| **Group subjects** | Reports and policies are made per user or ServiceAccount. Access that came through a group is attributed to the user who used it; no report or policy is made for the group. |

---

## Compliance Scoring

| Limitation                    | Impact                                                                                                                                                           |
| ----------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Wildcard counting**         | A wildcard counts as the resources and verbs the API server's discovery lists. When discovery cannot be read at all, a wildcard group or resource counts as one. |
| **Non-resource URL matching** | Exact match only (no glob or prefix patterns). `/metrics` and `/metrics/cadvisor` are treated as distinct URLs.                                                  |

---

## Platform

| Limitation                        | Impact                                                                                                                                                                        |
| --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Managed Kubernetes**            | All three major managed platforms are supported: AKS via Azure Event Hub, EKS via CloudWatch Logs, GKE via Cloud Pub/Sub. See [Cloud Ingestion](concepts/cloud-ingestion.md). |
| **Cloud: at-least-once delivery** | Cloud message buses provide at-least-once delivery. Duplicate events may be processed after restart; the aggregator handles idempotent merging.                               |
| **Cloud: build tags required**    | Cloud adapters require a binary built with the appropriate Go build tags (e.g., `-tags azure,aws,gcp`). The default binary does not include cloud SDKs.                       |
| **TLS cert rotation**             | `ListenAndServeTLS` loads certificates at startup. For rotation without pod restart, `tls.Config.GetCertificate` would be needed (not yet implemented).                       |
| **Inode detection**               | Log rotation detection uses `syscall.Stat_t` on Linux. On non-Linux platforms, inode detection is disabled – rotation falls back to file-not-found handling.                  |
