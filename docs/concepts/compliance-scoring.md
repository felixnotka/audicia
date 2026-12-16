# Compliance Scoring

Audicia's compliance scoring compares what a subject actually does (observed
usage from audit logs) against what it's allowed to do (effective RBAC
permissions). This reveals overprivileged subjects and drives least-privilege
remediation.

## How It Works

### Step 1: Resolve Effective Permissions

For each subject (ServiceAccount, User, or Group), Audicia:

1. Lists all **ClusterRoleBindings** – filters by subject match – resolves each
   referenced ClusterRole into PolicyRules with cluster-wide scope.
2. Lists all **RoleBindings** – filters by subject match – resolves each
   referenced Role or ClusterRole into PolicyRules scoped to the RoleBinding's
   namespace.
3. Counts bindings to the groups the subject's requests carried – recorded in
   `status.groups` – as well, except the API server's own default bindings to
   groups such as `system:authenticated`, which every subject has.
4. Returns a flat list of `ScopedRule` entries (PolicyRule + Namespace).

This uses the controller-runtime informer cache, so it's fast and doesn't hit
the API server directly.

### Step 2: Diff Against Observed Usage

The diff engine is a pure function:
`Evaluate(observed, effective, catalog) → ComplianceReport`.

For each effective rule, it checks: **was this permission exercised by any
observed action?**

- **Used**: The effective rule was exercised at least once.
- **Excess**: The effective rule was never observed in use – this is
  overprivilege. Each excess rule is listed in `compliance.excessRules` so you
  can see exactly which permissions are unused.
- **Uncovered**: An observed action that isn't covered by any effective rule
  (may indicate a grant the resolver doesn't see). Each uncovered rule is listed
  in `compliance.uncoveredRules`.

### Step 3: Calculate Score

```
Score = usedActions / grantedActions × 100
```

The unit is the **action**: one verb on one resource of one API group, or one
verb on one non-resource URL. `grantedActions` counts what the effective rules
grant, `usedActions` how many of those were observed in use; both are in the
report.

A wildcard counts as every action it opens on this cluster. The operator reads
the resources the API server serves, and the verbs each supports, from its
discovery endpoints (refreshed every 10 minutes), so `*` in `apiGroups`,
`resources` or `verbs` is weighed by what it actually covers. A rule granting
`*` on everything with one action used scores close to 0; five single-resource
rules with one used score 20. A rule is never counted as more used than it
grants, and a cluster-wide rule used in several namespaces counts each action
once.

## Severity Thresholds

| Score  | Severity | Meaning                                                                     |
| ------ | -------- | --------------------------------------------------------------------------- |
| >= 80% | Green    | Tight permissions – most granted access is actually used                    |
| >= 50% | Yellow   | Moderate overprivilege – review excess grants                               |
| < 50%  | Red      | Significant overprivilege – the subject uses less than half its permissions |

## Matching Rules

### Namespace Scoping

- Cluster-wide effective rules (from ClusterRoleBindings) cover observed rules
  in **any** namespace.
- Namespace-scoped effective rules (from RoleBindings) only cover observed rules
  in **their own** namespace.

### Wildcard Handling

- `*` in verbs, resources, or apiGroups matches everything; `*/scale` matches
  the `scale` subresource of every resource.
- For the score, a wildcard counts as every action it opens (see above).
- Every effective rule that grants through a wildcard is listed in
  `compliance.wildcardRules`, whether it was used or not.

### ResourceNames

An effective rule restricted to `resourceNames` covers observed actions on its
resource and verbs. Observed rules carry no object names, and a request the API
server allowed only through such a rule was made on one of those names.

### Non-Resource URLs

Non-resource URLs (e.g., `/metrics`, `/healthz`) are matched separately from
resource rules.

## Sensitive Excess Detection

Excess grants on high-risk resources are flagged in `sensitiveExcess`. These
resources are:

- `secrets`
- `nodes`
- `clusterroles`, `clusterrolebindings`, `roles`, `rolebindings`
- `mutatingwebhookconfigurations`, `validatingwebhookconfigurations`
- `certificatesigningrequests`
- `tokenreviews`, `subjectaccessreviews`, `selfsubjectaccessreviews`,
  `selfsubjectrulesreviews`
- `persistentvolumes`, `storageclasses`
- `customresourcedefinitions`
- `serviceaccounts/token`

## Example

A ServiceAccount `backend` in namespace `my-team` has a broad Role granting 12
actions on pods, configmaps, secrets, services, and deployments. Audit logs show
it uses three of them: `get` and `list` on pods and `get` on configmaps.

```
$ kubectl get areport -n my-team -o wide
NAME              SUBJECT    KIND             COMPLIANCE   SCORE   AGE   NEEDED   EXCESS   UNGRANTED   SENSITIVE   AUDIT EVENTS
report-backend    backend    ServiceAccount   Red          25      1h    2        3        0           true        150
```

```yaml
status:
  compliance:
    score: 25
    severity: Red
    usedCount: 2
    excessCount: 3
    uncoveredCount: 0
    grantedActions: 12
    usedActions: 3
    excessRules:
      - apiGroups: [""]
        resources: ["secrets"]
        verbs: ["get", "list", "watch"]
        namespace: my-team
      - apiGroups: [""]
        resources: ["services"]
        verbs: ["get", "list"]
        namespace: my-team
      - apiGroups: ["apps"]
        resources: ["deployments"]
        verbs: ["get", "list", "watch"]
        namespace: my-team
    sensitiveExcess:
      - secrets
    lastEvaluatedTime: "2026-02-20T12:00:00Z"
```

This tells you: the SA uses 3 of its 12 granted actions, and has unused access
to secrets, services, and deployments. The `excessRules` list shows
exactly which permissions to remove.

## Edge Cases

| Scenario                      | Effective rules | Observed rules | Result                                                                                            |
| ----------------------------- | --------------- | -------------- | ------------------------------------------------------------------------------------------------- |
| No RBAC + no observations     | 0               | 0              | Score 100, Green – nothing to do                                                                  |
| No RBAC + observations exist  | 0               | > 0            | Compliance is `nil` – cannot be evaluated. Report still gets observed rules and suggested policy. |
| RBAC exists + no observations | > 0             | 0              | Score 0, Red – all grants are excess                                                              |

## Graceful Degradation

If the RBAC resolver fails (e.g., the operator doesn't have RBAC read
permissions, or the API server is unreachable), compliance is `nil` – the report
still gets observed rules and suggested policy. The operator logs the error and
continues normally.

## Known Limitations

See [Limitations](../limitations.md) for current compliance scoring limitations.
