# Release

One tag `vX.Y.Z` versions everything ([ADR 0018](../adr/0018-charts-oci.md)):

| Artifact | Where |
|---|---|
| Images `operator`, `service`, `authz`, `agent`, `git-proxy`, `pool-scaler`, `landing-page` | `ghcr.io/eduide/eduide-control-plane/<name>:X.Y.Z` |
| Charts `eduide-control-plane-crds`, `eduide-control-plane`, `eduide-landing-page` | `oci://ghcr.io/eduide/eduide-control-plane/charts` |
| OpenAPI spec | `api/openapi/v1.yaml` (semantic spec version) |
| TypeScript client `@eduide/control-plane-client` | `clients/typescript` (no workflow publishes it to npm yet) |
| GitHub Release `vX.Y.Z` | Created by `release.yml` after the charts, notes are the `CHANGELOG.md` section of the version |

## Image tags

| Event | Tag |
|---|---|
| Pull request | `pr-<N>` |
| Push to `main` | `main` and `sha-<7>` |
| Manual run on another branch | `sha-<7>` only |
| Release tag `vX.Y.Z` | `X.Y.Z` |
| Release candidate tag `vX.Y.Z-rc.N` | `X.Y.Z-rc.N` |

To test a pull request on a test deployment, point the chart values at the `pr-<N>` image tags. Do this only on test deployments, and set `image.pullPolicy: Always` there: `pr-<N>` is a mutable tag, and the operator gives the same policy to the agent container of session pods. A change of the policy replaces idle instances. IDE images of templates have their own `imagePullPolicy` (`spec.imagePullPolicy`).
The workflow builds the amd64 image, scans it with Trivy and pushes the multi-arch image only when the scan passes.

## Steps

The skill `release` in [.claude/skills/release/SKILL.md](../../.claude/skills/release/SKILL.md) has the checklist. In short:

1. Pick the version. A breaking REST change is a new API version, not just a new tag ([api/README.md](../api/README.md)).
2. `make generate`, `make verify-generate`, `make lint`, `make test`, `make e2e` all pass. CI also runs `oasdiff`, the CRD schema diff, `govulncheck`, Trivy and Gitleaks. `govulncheck` and the Trivy filesystem scan also run every night.
   CI does not run on the tag itself, so wait for a green `ci-ok` of the push run on the release commit on `main` before you tag. The nightly run skips the code jobs and does not count.
3. Write the release notes into `CHANGELOG.md` under `## [X.Y.Z]`, grouped by reader (For users with Students, Instructors and Administrators, then Security, Dependencies, Development, Other; template in the skill `release`), and set chart `version` and `appVersion` and the `clients/typescript/package.json` version to the release version.
4. Ask the maintainer, then create the tag `vX.Y.Z` on a commit of `main`. Both workflows stop unless the tag matches `vX.Y.Z` and its commit is on `main`. Never force-push a tag.
5. `images.yml` builds, scans and pushes the images; `release.yml` pushes the charts as OCI artifacts and then creates the GitHub Release with the `CHANGELOG.md` section `## [X.Y.Z]` as notes (`hack/release-notes.sh`). The run fails when that section is missing. Watch them and act on failures.
6. Verify on a local kind cluster with the isolated `KUBECONFIG` ([testing.md](testing.md)).

## Release candidates

A tag `vX.Y.Z-rc.N` on a commit of `main` publishes images and charts with the version `X.Y.Z-rc.N`, through the same workflows and the same gate as a release.
Use it to try a release on a test or demo deployment before the final tag.
A release candidate does not move `latest`, needs no changelog section of its own (the changes stay under `Unreleased`), and is never deployed to a production deployment.
Its GitHub Release is a prerelease with the `Unreleased` section as notes.
Helm treats `X.Y.Z-rc.N` as a pre-release: `helm install` needs the exact `--version`.

## Upgrade order for operators

CRD chart first per cluster (additive only), then the control plane chart per deployment ([install.md](../operations/install.md)).
State this in the release notes. EduIDE-Helm bumps its dependency versions in its own pull request.
Never roll a productive deployment during an exam period.
