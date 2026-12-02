---
name: release
description: Use when preparing a release of the control plane: one vX.Y.Z tag versioning the images, both charts, the OpenAPI spec and the TypeScript client, with changelog and generated code checks.
---

# Release

Rules:
- One tag `vX.Y.Z` versions everything: the images `ghcr.io/eduide/eduide-control-plane/{operator,service,authz,agent}`, the charts `eduide-control-plane-crds` and `eduide-control-plane`, the OpenAPI spec and the TypeScript client (U2, [ADR 0018](../../../docs/adr/0018-charts-oci.md)).
- Ask before tagging, committing or pushing. Never force-push a tag.
- A release candidate is the tag `vX.Y.Z-rc.N` on a commit of `main`: same workflows, images and charts `X.Y.Z-rc.N`, no changelog section, never on a production deployment ([docs/development/release.md](../../../docs/development/release.md)).
- Changes since the last release must follow the additive rules: no breaking API or CRD change without an ADR and a new version.
- Local cluster checks use an isolated `KUBECONFIG` (see run-e2e).

Steps:
1. Pick the version. Breaking change in the REST API means a new major API version, not just a new tag. A spec change bumps the spec version semantically in `api/openapi/v1.yaml`.
2. Run `make generate`, then `make verify-generate` (no diff), `make lint`, `make test` and `make e2e`. All must pass. The CI also runs `oasdiff`, the CRD schema diff, `govulncheck`, Trivy and Gitleaks. CI does not run on the tag itself: the release commit on `main` needs a green `ci-ok` of its push run first (the nightly run skips the code jobs).
3. Write the release notes into `CHANGELOG.md` under `## [X.Y.Z] - YYYY-MM-DD`, in the structure of "Release notes" below. This section becomes the GitHub Release notes, and the release run fails without it. Set the chart `version` and `appVersion` and `clients/typescript/package.json` to the release version.
4. Ask the user to confirm, then create the tag `vX.Y.Z` on the release commit, which must be on `main`. The workflows stop unless the tag matches `vX.Y.Z` and its commit is on `main`.
5. `images.yml` builds every image, scans it with Trivy and pushes it; `release.yml` pushes the charts as OCI artifacts and then creates the GitHub Release `vX.Y.Z` from the `CHANGELOG.md` section `## [X.Y.Z]` (`hack/release-notes.sh`; a release candidate becomes a prerelease with the `Unreleased` section). Never create the GitHub Release by hand. No workflow publishes the TypeScript client to npm. Watch both workflows, act on failures and check that the GitHub Release exists.
6. Upgrade order for clusters: the CRD chart first (additive only), then the control plane chart per deployment. Note this in the release notes. EduIDE-Helm bumps its dependency versions in its own pull request.
7. Verify on a local kind cluster with the published chart and images, using the isolated `KUBECONFIG`.
8. Never roll a production deployment during an exam period.

## Release notes

`Unreleased` collects the detailed entries while a change is developed (Added, Changed, Fixed, with API paths, config keys and limits). At release time, rewrite them for the people who use and run EduIDE, grouped by reader. The detailed entries stay readable in the history of `CHANGELOG.md`.

```markdown
## [X.Y.Z] - YYYY-MM-DD

One or two sentences: what this release is about, in words a lecturer understands.

### For users

#### Students

- What a student can do now, or what no longer goes wrong, as the student sees it

#### Instructors

- What changes for course setup, start links or exercises

#### Administrators

- What changes for the person who installs and runs EduIDE: new workloads, config keys with defaults, metrics, upgrade order and the CRD and API compatibility note

### Security

- Fixed vulnerabilities (name the package and the new version) and changes that protect users or data

### Dependencies

- Version bumps that are no security fix, old and new version

### Development

- API and protocol versions, new images, tests, CI, tooling

### Other

- Everything else
```

Rules:
- The groups and their order are the same in every EduIDE repository (EduIDE, EduIDE-Helm, EduIDE-control-plane, scorpio), so a reader finds their part in the same place.
- Sort every entry by who reads it, not by the kind of change. An entry appears once. A breaking change goes first in its group, marked **Breaking:**, with what the reader has to do.
- Students and Instructors read plain words: no API paths, config keys or object kinds. Those belong under Administrators and Development.
- Start an entry that deserves it with a short bold lead ("**Off by default.**"). Link the user and admin guides in the Docs and the runbooks at the tag (`/blob/vX.Y.Z/...`), because relative links break in a GitHub Release.
- Leave out empty groups, merge entries that describe one change, leave out pure refactoring.
- Use hyphens, never em or en dashes.
