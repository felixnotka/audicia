# Releasing

## Versioning Policy

Audicia follows [Semantic Versioning](https://semver.org/) for the operator binary and Helm chart.

CRD API versions follow Kubernetes conventions:

| API Version | Stability    | Compatibility Guarantee                                                                     |
|-------------|--------------|---------------------------------------------------------------------------------------------|
| `v1alpha1`  | Experimental | Breaking changes may occur between minor releases. Migration guides will be provided.       |
| `v1beta1`   | Pre-stable   | Breaking changes only between major releases. Deprecation notices with 2-release lead time. |
| `v1`        | Stable       | No breaking changes within a major version.                                                 |

**Current API version: `v1alpha1`**

During `v1alpha1`, we aim for stability but reserve the right to make breaking CRD schema changes. When this happens:

1. The changelog will document the breaking change.
2. A migration guide will be provided.
3. Where possible, a conversion webhook or migration script will be included.

## Release Process

### Pre-release Checks

- [ ] All CI gates pass on the release pull request (`develop` → `main`): lint, unit tests, Helm lint, E2E tests and the SonarQube quality gate
- [ ] `docs/changelog.md` has a section for the release with all changes since the last one
- [ ] CRD schema changes are documented (if any)

### Release Pipeline

Releases are fully automated via GitHub Actions. Merging the release pull request into `main` triggers:

1. **Version computation** — `version.json` (Major.Minor) + auto-incremented patch from git tags
2. **Change detection** — Only operator/Helm changes trigger operator builds
3. **Lint and test** — Go linting (`golangci-lint`) and unit tests
4. **Docker build and push** — Multi-platform image with SBOM and provenance attestation
5. **Helm chart packaging** — Chart version and app version are both set to the release version; bundled as a GitHub Release artifact
6. **Git tag and GitHub Release** — Created automatically with generated release notes
7. **Site build and push** — Downloads all chart releases, regenerates `charts.audicia.io` index

Every pull request into `develop` or `main` runs the same pipeline up to the images: when it changes the operator, it builds and pushes operator images tagged `X.Y.0-dev.N` (`N` is the workflow run number), and it builds the site, without a git tag or release. A merge into `develop` runs nothing.

### Planned (Not Yet Implemented)

- Cosign image signing (keyless/OIDC)

## Changelog

All notable changes are documented in [`docs/changelog.md`](docs/changelog.md).

Format follows [Keep a Changelog](https://keepachangelog.com/). Each release entry includes:

- **Added** — New features
- **Changed** — Changes in existing functionality
- **Deprecated** — Features that will be removed
- **Removed** — Removed features
- **Fixed** — Bug fixes
- **Security** — Vulnerability fixes
- **Breaking** — Changes that require user action (CRD migrations, config changes)

## Supported Kubernetes Versions

| Audicia Version | Kubernetes Versions | Audit Event Versions |
|-----------------|---------------------|----------------------|
| v0.6.x          | 1.32 and later      | `audit.k8s.io/v1`    |
| v0.5.x          | 1.32 and later      | `audit.k8s.io/v1`    |

The chart declares `kubeVersion: >=1.32.0-0`. The E2E tests run on the Kubernetes version of the kind release the CI uses.

## Helm Chart Versioning

Chart version and app version are the release version: the pipeline sets both when it packages the chart, so chart `0.5.3` installs operator `0.5.3`. The values in `Chart.yaml` only matter for a local `helm lint` or `helm template`.

Users pin to a chart version, which determines the operator version:

```bash
helm repo add audicia https://charts.audicia.io
helm install audicia audicia/audicia-operator -n audicia-system --create-namespace --version 0.5.3
```
