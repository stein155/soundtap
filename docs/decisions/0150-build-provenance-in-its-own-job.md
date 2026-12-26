# 0150. The Build's provenance is signed in a job of its own

Status: accepted — 2026-12-26 (proposed 2026-12-25)

## Context

Every Build attests the candidate's provenance (https://slsa.dev): a statement, signed through
Sigstore with the run's OIDC token, of which workflow run built which package from which commit.
`gh attestation verify SoundTap-X.Y.Z.stu -R stein155/soundtap` checks it (RELEASING.md).

The attestation step sat in the `package` job, which runs every Buildroot package's build
scripts, and a job's permissions hold for each of its steps. Those scripts run in the builder
container, which gets no token variables, but it mounts the checkout read-write, and later steps
of the same job run files from it on the runner (`tools/ci/run-build.sh`, the Buildroot cache
action, `make legal-info`). A script that rewrote one of those could have reached an OIDC token
of this repository's Build and had a statement of its own signed.

## Decision

`build.yml` signs the provenance in a job `attest` after `package`. It downloads the `candidate`
artifact, checks out nothing, runs nothing of the tree, and alone holds `id-token: write` and
`attestations: write`. `package` keeps only `actions: write`, for the Buildroot cache action's
clean-up, and `contents: read`.

The statement still names the same workflow file, ref, commit and run: Sigstore's certificate
identifies the workflow and the run, not the job. The subjects are the same files
(`dist/SoundTap-*.stu`, the package and its preview) with the same digests, read from the
artifact the install gate, release.yml and the hardware test read too. Nothing that reads a
Build's result changes: release tooling takes the run's conclusion and a step of `package` by
name, and an `attest` that fails turns the run red as the step did. Unlike the step, it fails
after the candidate is uploaded, so a red run can hold a whole candidate; release tooling still
takes only a green run, and re-running the failed job signs it without a rebuild (the
certificate then names that attempt).

Alternative that lost: keeping the step in `package` behind a narrower condition. A job's token
permissions cannot be narrowed per step.

## Consequences

- A Buildroot package's scripts can no longer reach a signing token for this repository.
- One more job per Build, about a minute, beside the install gate and the CVE check.
- Do not add a checkout, a `run:` step or a local action to `attest`, nor `id-token` to another
  Build job (`os/tests/build/test_release_workflows.py` holds both).

## Code

- `.github/workflows/build.yml`: the `package` and `attest` jobs.
- `os/tests/build/test_release_workflows.py`: `AttestJobTest`.
