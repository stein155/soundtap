# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Pin the one-product release shape.

build.yml builds only the universal STU, from the
one Buildroot profile, hands off as the run's `candidate` artifact, release.yml publishes
that exact candidate as a draft, and sign.yml, alone with the release key, signs and
publishes it.
"""
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import textwrap
import unittest
from pathlib import Path
from typing import TypedDict, Unpack

root = Path(__file__).parents[3]
workflow = (root / ".github/workflows/build.yml").read_text()
release = (root / ".github/workflows/release.yml").read_text()
sign = (root / ".github/workflows/sign.yml").read_text()
release_all = (root / ".github/workflows/release-all.yml").read_text()
# The environment without a GIT_DIR or GIT_INDEX_FILE from a hook that could point a test's git at
# this repository, and without the user's git configuration.
GIT_ENV = dict({k: v for k, v in os.environ.items() if not k.startswith("GIT_")}, GIT_CONFIG_GLOBAL=os.devnull,
               GIT_CONFIG_NOSYSTEM="1", GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.org",
               GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.org")
# The bash of release.yml's release step and of release-all.yml's build step.
DRAFT_SH = root / "tools/release/draft.sh"
BUILD_WAIT_SH = root / "tools/release/build-wait.sh"
draft = DRAFT_SH.read_text()
build_wait = BUILD_WAIT_SH.read_text()
play = (root / ".github/workflows/play.yml").read_text()
desktop = (root / ".github/workflows/desktop.yml").read_text()
store = (root / ".github/workflows/store.yml").read_text()
codeowners = (root / ".github/CODEOWNERS").read_text()

ci = (root / ".github/workflows/build-stu.yml").read_text()
# The Buildroot profile of a Build: what a dispatch asks for, production for the push of a
# release commit, alpha for every other push.
PROFILE = ("${{ inputs.profile || (github.event_name == 'push' && "
           "startsWith(github.event.head_commit.message, 'chore(release)') && 'production') || 'alpha' }}")
# The package job: everything before the install gate.
package_job = workflow.split("\n  install-gate:\n")[0]


class ReleaseShapeTest(unittest.TestCase):
    """The shape of build.yml, release.yml and the other workflows, read from the files."""

    def test_one_buildroot_tree_builds_everything(self) -> None:
        """One Buildroot tree builds kernel, rootfs and bootloaders (ADR 0011), with no script leg left.

        No matrix: the install gate is one job after the one package job, its guest image built
        once (or loaded from the cache) for every cell. The build goes through the entry script a
        build host runs too (test_ci_entry.py runs it).
        """
        self.assertNotIn("matrix", workflow)
        gate = job_of(workflow, "install-gate")
        self.assertIn("hashFiles('os/tests/installer/nandsim-install-test.sh')", gate)
        self.assertIn("NANDSIM_IMAGE_CACHE: ${{ runner.temp }}/soundtap-nandsim", gate)
        self.assertIn("path: ${{ runner.temp }}/soundtap-nandsim", gate)
        self.assertNotIn("os/bootloader/build-nand.sh", workflow)
        self.assertNotIn("build-nand-rootfs.sh", workflow)
        self.assertNotIn("build-uboot.sh", workflow)
        self.assertNotIn("build-product-spl.sh", workflow)
        self.assertIn("run: tools/ci/run-build.sh os\n", workflow)
        self.assertIn("run: tools/ci/run-build.sh stu run\n", workflow)
        self.assertIn("run: tools/ci/run-build.sh gate\n", gate)

    def test_the_boot_of_the_untested_boards_holds_up_a_release(self) -> None:
        """The boot test is a job of the Build beside the gate, with nothing that lets it fail quietly (ADR 0146)."""
        boot = job_of(workflow, "boot-test")
        self.assertIn("    needs: package\n", boot)
        self.assertIn("run: tools/ci/run-build.sh boot\n", boot)
        for cache in ("NANDSIM_IMAGE_CACHE: ${{ runner.temp }}/soundtap-nandsim", "path: ${{ runner.temp }}/soundtap-nandsim",
                      "SLOT_BOOT_IMAGE_CACHE: ${{ runner.temp }}/soundtap-slot-boot", "path: ${{ runner.temp }}/soundtap-slot-boot",
                      "hashFiles('os/tests/boot/qemu/**')"):
            self.assertIn(cache, boot)
        self.assertNotIn("continue-on-error", boot)
        # The one condition is the cache save's, after the test.
        self.assertEqual(re.findall(r" if: (.*)", boot),
                         ["github.ref == 'refs/heads/main' && steps.slot-boot.outputs.cache-hit != 'true'"])
        self.assertLess(boot.index("run: tools/ci/run-build.sh boot\n"), boot.index("actions/cache/save@"))

    def test_only_main_saves_the_builds_caches(self) -> None:
        """A dispatched branch Build restores main's caches and saves none: each copy takes from the 10 GB budget."""
        self.assertNotRegex(workflow, r"uses: actions/cache@")
        self.assertEqual(re.findall(r"uses: actions/cache/save@.*\n\s+if: (.*)", workflow), [
            "github.ref == 'refs/heads/main' && steps.nandsim.outputs.cache-hit != 'true'",
            "github.ref == 'refs/heads/main' && steps.slot-boot.outputs.cache-hit != 'true'"])
        gate = job_of(workflow, "install-gate")
        self.assertLess(gate.index("run: tools/ci/run-build.sh gate\n"), gate.index("actions/cache/save@"))
        action = (root / ".github/actions/buildroot-cache/action.yml").read_text()
        conds = re.findall(r"- uses: actions/cache/save@.*\n\s+if: (.*)", action)
        self.assertEqual(len(conds), 3)
        for cond in conds:
            self.assertRegex(cond, r"^always\(\) && inputs\.mode == 'save' && github\.ref == 'refs/heads/main'( && |$)")
        # One run's ccache figures: the cap step logs them, the report prints them.
        self.assertIn("stats_log = /work/output/ccache-stats.log", action)
        self.assertIn("--show-log-stats", workflow)

    def test_every_job_runs_on_a_github_hosted_runner(self) -> None:
        """Every job of every workflow runs on a GitHub-hosted runner (ADR 0011).

        So every build starts without a Buildroot tree and says so to release.yml, which
        publishes only such a build.
        """
        self.assertIn("runs-on: ubuntu-24.04", workflow)
        self.assertNotIn("self-hosted", workflow)
        self.assertNotIn("dist/reuse", workflow)
        self.assertNotIn("dist/reuse", release)
        self.assertEqual(release.count("runs-on: ubuntu-24.04"), 3)
        self.assertEqual(set(re.findall(r"runs-on: (\S+)", ci)), {"ubuntu-24.04"})
        for path in (root / ".github/workflows").glob("*.yml"):
            text = path.read_text()
            self.assertNotIn("self-hosted", text, path.name)
            for runner in re.findall(r"runs-on: (\S+)", text):
                self.assertIn(runner, ("ubuntu-24.04", "ubuntu-24.04-arm", "${{"), (path.name, runner))
        self.assertNotIn("github.event.pull_request.head.repo.full_name", ci)

    def test_the_documented_build_command_declares_its_inputs(self) -> None:
        """Every workflow-dispatch input in the documented build command is declared, and one build per ref runs at a time."""
        instructions = (root / "RELEASING.md").read_text()
        for command in re.findall(r"^gh workflow run build.yml.*$", instructions, re.MULTILINE):
            for argument in re.findall(r"-f (\w+)=", command):
                self.assertIn(f"      {argument}:", workflow.split("permissions:")[0], argument)
        self.assertNotIn("buildroot-reuse.sh", workflow)
        self.assertIn("group: buildroot-nand-${{ github.ref }}", workflow)

    def test_the_candidate_is_an_artifact_of_the_build_run(self) -> None:
        """ADR 0011: no CI-storage release; the candidate is an artifact of the Build run.

        Build publishes nothing, so it cannot write the repository's contents. Release reads
        only that artifact, so a build that could not upload it fails.
        """
        self.assertNotIn("ci-store", workflow)
        self.assertNotIn("ci-store", release + draft)
        self.assertIn("name: candidate", workflow)
        self.assertIn("actions/upload-artifact", workflow)
        self.assertNotIn("gh release", workflow)
        self.assertNotIn("contents: write", workflow)
        self.assertNotIn("continue-on-error", package_job)
        self.assertNotIn("gh release download candidate-", draft)

    def test_tags_and_names_come_from_the_version_files(self) -> None:
        """ADR 0140: tags and names come from the VERSION files, never from a typed input."""
        self.assertNotIn("version:", release.split("jobs:")[0])
        self.assertIn("tag=v${version} stu=SoundTap-${version}.stu", draft)
        self.assertNotIn("tag=app-v", draft)
        self.assertIn('--title "SoundTap ${version}"', draft)
        self.assertEqual(draft.count("tools/release/notes.py"), 1)

    def test_os_version_keeps_lf_on_every_runner(self) -> None:
        """os/VERSION is checked out with LF on every runner, Windows included: with a CR the desktop build's tag check fails."""
        attrs = subprocess.run(["git", "-C", str(root), "check-attr", "text", "eol", "--", "os/VERSION"],
                               check=True, capture_output=True, text=True).stdout
        self.assertEqual(attrs, "os/VERSION: text: set\nos/VERSION: eol: lf\n")
        self.assertNotIn(b"\r", (root / "os/VERSION").read_bytes())

    def test_release_publishes_the_build_of_this_commit(self) -> None:
        """Release downloads the candidate the Build run made from this very commit."""
        self.assertEqual(release.splitlines().count("        run: tools/release/draft.sh"), 1)
        self.assertIn('gh run download "${run}"', draft)
        self.assertIn("-n candidate -D dist", draft)
        self.assertIn('-w build.yml --commit "${GITHUB_SHA}"', draft)
        self.assertIn('test "${built}" = "${GITHUB_SHA}"', draft)

    def test_only_an_alpha_draft_is_a_prerelease(self) -> None:
        """ADR 0140: an X.Y.Z-alpha.N version makes its draft a prerelease; nothing else does.

        HostedDraftTest runs the release script with both.
        """
        self.assertEqual(draft.count('if [[ "${version}" == *-alpha.* ]]; then pre=(--prerelease); fi'), 1)
        self.assertEqual(draft.count('--draft "${pre[@]}"'), 1)
        self.assertEqual(draft.count("--prerelease"), 1)

    def test_neither_lane_publishes_a_commit_ci_has_not_passed(self) -> None:
        """ADR 0140: no release publishes a commit CI has not passed on.

        A release waits on the README screenshots of the released UI (test_screenshots.py).
        """
        self.assertIn('-w build-stu.yml --commit "$GITHUB_SHA"', release)
        self.assertEqual(re.findall(r"needs: .*ci-passed.*", release), ["needs: [ci-passed, recovery, recovery-attest]"])
        self.assertIn('python3 tools/release/screenshots.py check "$GITHUB_SHA"', job_of(release, "ci-passed"))

    def test_release_never_sees_the_release_key(self) -> None:
        """ADR 0140: release.yml never sees the release key; it publishes a draft.

        sign.yml signs it in the release environment (SignWorkflowTest) and makes it public on
        request.
        """
        self.assertNotIn("SOUNDTAP_RELEASE_KEY", release + draft)
        self.assertNotIn("sign.sh", release + draft)
        self.assertNotIn("secrets.", release)
        self.assertNotIn("environment:", release)
        self.assertEqual(draft.count("--draft"), 1)
        sign_release = (root / "tools/release/sign-release.sh").read_text()
        self.assertIn("sign.sh", sign_release)
        self.assertIn("--draft=false", sign_release)

    def test_only_an_alpha_draft_is_signed_right_away(self) -> None:
        """An alpha's draft, and only an alpha's, is signed right after it is made, never published.

        GitHub gives a called workflow no secret, its environment's included, unless the caller
        inherits them; release.yml's own jobs still read none.
        """
        block = job_of(release, "sign-os")
        self.assertIn("needs: release\n", block)
        self.assertIn("if: contains(needs.release.outputs.tag, '-alpha.')\n", block)
        self.assertIn("uses: ./.github/workflows/sign.yml\n", block)
        self.assertNotIn("publish", block)
        self.assertIn("    secrets: inherit", block.splitlines())
        self.assertEqual(draft.count('echo "tag=${tag}" >> "${GITHUB_OUTPUT}"'), 1)


    def test_field_contract(self) -> None:
        """Releases keep the shape every speaker since 0.1.0-alpha.22 updates from (ADR 0140).

        The tag v<version>, its SoundTap-<version>.stu and a kind=core .sig of the tag's version.
        The speaker still reads the os-v<version> tags with SoundTap-Core-<version>.stu up to
        the 0.1.0-alpha.22 bridge.
        """
        update = (root / "app/internal/update/update.go").read_text()
        sign_release = (root / "tools/release/sign-release.sh").read_text()
        self.assertIn('if number, ok := strings.CutPrefix(tag, "os-v"); ok {\n\t\treturn "SoundTap-Core-" + number + ".stu", true', update)
        self.assertIn('return "SoundTap-" + strings.TrimPrefix(tag, "v") + ".stu", true', update)
        self.assertIn("release.Verify(m.keys, sig, release.KindCore)", update)
        self.assertIn("statement.Version != version", update)
        self.assertIn("tag=v${version} stu=SoundTap-${version}.stu", draft)
        self.assertIn("v*) kind=core version=${tag#v}", sign_release)
        self.assertIn('[ "${asset}" = "SoundTap-${version}.stu" ]', sign_release)


class ReleaseAllTest(unittest.TestCase):
    """release-all.yml: one dispatch from the production build to the signed drafts, with the gates of the three workflows it calls."""

    def test_one_dispatch_takes_the_push_build_then_releases(self) -> None:
        """The checks come first, then the wait for the green push Build of this commit; the release waits for it and takes that run's candidate.

        No second build: the release commit's push Build is the production one (build.yml).
        """
        self.assertNotIn("uses: ./.github/workflows/build.yml", release_all)
        self.assertIn("  build:\n    needs: preflight\n", release_all)
        block = job_of(release_all, "build")
        self.assertIn("        run: tools/release/build-wait.sh", block.splitlines())
        self.assertIn('-w build.yml --commit "${GITHUB_SHA}"', build_wait)
        self.assertIn("--branch main", build_wait)
        self.assertIn('select(.conclusion == "success")', build_wait)
        self.assertIn('echo "run=${run}" >> "${GITHUB_OUTPUT}"', build_wait)
        # Only a production Build: the step that runs on that profile alone, by its name in build.yml.
        step = "License texts, sources and SBOM"
        self.assertIn(f'.name == "{step}"', build_wait)
        self.assertIn(f"- name: {step}\n        if: env.SOUNDTAP_PROFILE == 'production'\n", workflow)
        # The wait (340 minutes plus one last poll) ends well before the job's own limit.
        self.assertIn("end=$((SECONDS + 340 * 60))", build_wait)
        self.assertGreaterEqual(int(re.search(r"timeout-minutes: (\d+)", block).group(1)), 350)
        block = job_of(release_all, "release-os")
        self.assertIn("needs: build\n", block)
        self.assertIn("uses: ./.github/workflows/release.yml\n", block)
        self.assertNotIn("lane:", block)
        self.assertIn("build-run: ${{ needs.build.outputs.run }}", release_all)
        self.assertNotIn("needs:", job_of(release_all, "preflight"))
        self.assertNotIn("inputs:", release_all.split("\njobs:")[0])
        self.assertNotIn("workflow_call:", workflow)
        self.assertIn("workflow_call:", release)

    def test_preflight_checks_the_release_before_the_build(self) -> None:
        """Versions, tags, CHANGELOG sections and screenshots fail in a minute, not after the build; the hardware gate is stated, not skipped silently."""
        block = job_of(release_all, "preflight")
        self.assertIn('test "$GITHUB_REF" = refs/heads/main', block)
        self.assertIn('python3 tools/release/changelog.py check "$tag"', block)
        self.assertIn("os/VERSION", block)
        self.assertNotIn("app/VERSION", block)
        self.assertIn('python3 tools/release/screenshots.py check "$GITHUB_SHA"', block)
        self.assertIn('python3 tools/release/release_guard.py "$TAG"', block)
        self.assertIn("TAG: ${{ steps.checks.outputs.tag }}", block)
        # Drafts are listed only to a token that can write contents.
        self.assertEqual(permissions_of("\n" + block), ["      actions: read\n      contents: write\n"])
        self.assertIn("Hardware reports: SKIPPED for an alpha (ADR 0140)", block)
        self.assertIn("sign.yml refuses until releases/v", block)

    def test_publishing_waits_for_the_rollout_approval_and_only_alphas_run_on(self) -> None:
        """The staged rollout is an environment approval, not a dispatch: publish starts only after it.

        The environment must really hold a reviewer (checked up front), or it would be created
        empty and let the publish through. A release (not an alpha) stops after its drafts.
        """
        self.assertIn("    environment: rollout\n", release_all)
        self.assertIn("required_reviewers", release_all)
        self.assertIn("  rollout:\n    needs: announce\n", release_all)
        self.assertIn("  announce:\n    needs: [preflight, release-os]\n    if: needs.preflight.outputs.alpha == 'true'", release_all)
        # Only the speaker release and the approval: the desktop apps never hold it back.
        block = job_of(release_all, "publish-os")
        self.assertIn("needs: [release-os, rollout]\n", block)
        self.assertIn("uses: ./.github/workflows/sign.yml\n", block)
        self.assertIn("      publish: true\n", block)
        self.assertIn("    secrets: inherit", block.splitlines())
        # Only the Store submission waits for the desktop apps, and they can still go into a
        # release that is already published, adding files without replacing any.
        waiting = [name for name, job in jobs_of(release_all).items() if re.search(r"needs: .*\bdesktop\b", job)]
        self.assertEqual(waiting, ["store"])
        self.assertNotIn("is not a draft", desktop)
        self.assertIn('sh tools/release/desktop-upload.sh "$TAG" out', desktop)
        # The feeds are no job of their own and no commit to main: sign-release.sh attaches them
        # to the release it publishes.
        self.assertNotIn("\n  feed:\n", release_all)
        self.assertFalse((root / ".github/workflows/feed-update.yml").exists())

    def test_no_release_step_waits_for_a_desktop_push_run(self) -> None:
        """A push builds the desktop apps only when the desktop app changes, so nothing may wait for that run.

        Release tooling reads only CI's and Build's runs of a commit; the release's own apps come
        from release-all.yml's call, which no push filter touches.
        """
        push = desktop.split("\non:\n")[1].split("\n  workflow_dispatch:")[0]
        self.assertEqual(re.findall(r'      - "(.*)"', push), [
            "app/desktop/**", "app/frontend/src/desktop/**", "!app/frontend/src/desktop/**/*.test.*",
            "app/frontend/src/**/*.desktop.*", "app/frontend/tsconfig.json", "app/frontend/tsconfig.desktop*.json",
            "app/frontend/vite.config.mjs", "app/frontend/index.html", "app/frontend/public/**",
            "app/frontend/package.json", "app/frontend/package-lock.json", ".github/workflows/desktop.yml"])
        tooling = [(path.name, path.read_text()) for path in (root / "tools/release").iterdir() if path.is_file()]
        tooling += [(path.name, path.read_text()) for path in (root / ".github/workflows").glob("*.yml")]
        for name, text in tooling:
            for line in text.splitlines():
                with self.subTest(name, line=line):
                    # Every list of runs names CI or Build; nothing reads a commit's checks or statuses.
                    if "gh run list" in line:
                        self.assertRegex(line, r" -w (build|build-stu)\.yml ")
                    # A server the job starts on its own machine is not GitHub's: a WebDriver's
                    # /status says the driver is up.
                    remote = re.sub(r"https?://(?:127\.0\.0\.1|localhost)(?::\d+)?/\S*", "", line)
                    self.assertNotRegex(remote, r"check-runs|check-suites|statusCheckRollup|/status\b|actions/workflows/")
                    if name != "desktop.yml" and not line.lstrip().startswith("#"):
                        # desktop.yml as a whole name: apps-smoke-desktop.yml is another workflow.
                        self.assertNotRegex(line.replace("uses: ./.github/workflows/desktop.yml", ""),
                                            r"(?<![\w.-])desktop\.yml")

    def test_the_app_goes_to_the_open_test_after_the_publish(self) -> None:
        """An alpha's app is built beside the speaker build and goes to Play's beta track after publish-os (so after the rollout approval).

        The bundle is built from the release commit as the tag it gets; only the upload waits.
        Both calls must inherit the Play secrets, and both play.yml jobs run in the google-play
        environment, which holds them: a job outside it reads them empty.
        A release (X.Y.Z) is published by a sign.yml dispatch outside this run, so its app goes by
        a dispatch of play.yml (RELEASING.md). Production stays a manual dispatch as well.
        """
        build = job_of(release_all, "play-build")
        self.assertIn("    needs: preflight\n", build)
        self.assertIn("      step: build\n", build)
        self.assertIn("      version: ${{ needs.preflight.outputs.tag }}", build.splitlines())
        self.assertIn('echo "tag=$tag" >> "$GITHUB_OUTPUT"', release_all)
        block = job_of(release_all, "play-app")
        self.assertIn("needs: [preflight, release-os, play-build, publish-os]\n", block)
        self.assertIn("      step: upload\n", block)
        self.assertIn("      version: ${{ needs.release-os.outputs.tag }}\n", block)
        for b in (build, block):
            self.assertIn("if: needs.preflight.outputs.alpha == 'true'\n", b)
            self.assertIn("uses: ./.github/workflows/play.yml\n", b)
            self.assertIn("      track: beta\n", b)
            self.assertNotIn("production", b)
            self.assertIn("    secrets: inherit", b.splitlines())
        # play.yml: the bundle is an artifact, and the upload takes that very file.
        bundle = job_of(play, "bundle")
        upload = job_of(play, "play")
        self.assertIn("if: inputs.what == 'release' && inputs.step != 'upload'", bundle)
        self.assertIn("bundleRelease", bundle)
        self.assertIn("environment: google-play", bundle)
        self.assertIn("name: play-bundle", bundle)
        self.assertIn('test "v$(tr -d \' \\n\' < os/VERSION)" = "$WANT"', bundle)
        self.assertIn("if: inputs.step != 'build' && !failure() && !cancelled()", upload)
        self.assertIn("name: play-bundle", upload)
        self.assertNotIn("bundleRelease", upload)
        self.assertIn("--aab android/app/build/outputs/bundle/release/app-release.aab", upload)
        self.assertIn("environment: google-play", upload)
        # play.yml: called and dispatched; a caller's version must be the checkout's newest tag.
        self.assertIn("  workflow_dispatch:\n", play)
        self.assertIn("  workflow_call:\n", play)
        self.assertNotIn("play.yml", sign)
        self.assertIn("options: [internal, beta, production]", play)
        self.assertIn("if: inputs.version != ''", play)
        self.assertIn("git describe --tags --abbrev=0 --match 'v*'", play)
        self.assertIn('test "$GITHUB_REF" = refs/heads/main', play)
        self.assertEqual(play.count("environment: google-play"), 2)

    def test_the_msix_goes_to_the_store_after_the_publish(self) -> None:
        """An alpha's Windows MSIX goes to the Microsoft Store after publish-os, beside the Play upload.

        store.yml runs in the microsoft-store environment, from main only, takes the published
        release's .msix and submits nothing (a notice, no failure) while a credential is missing,
        so releases go on before the owner sets the Store up. A release (X.Y.Z) goes by dispatch.
        """
        block = job_of(release_all, "store")
        self.assertIn("needs: [preflight, release-os, desktop, publish-os]\n", block)
        self.assertIn("if: needs.preflight.outputs.alpha == 'true'\n", block)
        self.assertIn("uses: ./.github/workflows/store.yml\n", block)
        self.assertIn("    secrets: inherit", block.splitlines())
        self.assertIn("      tag: ${{ needs.release-os.outputs.tag }}", block.splitlines())
        self.assertIn("  workflow_dispatch:\n", store)
        self.assertIn("  workflow_call:\n", store)
        self.assertEqual(store.count("environment: microsoft-store"), 1)
        for name in ("MS_STORE_TENANT_ID", "MS_STORE_CLIENT_ID", "MS_STORE_CLIENT_SECRET", "MS_STORE_SELLER_ID"):
            self.assertIn(f"{name}: ${{{{ secrets.{name} }}}}", store)
        self.assertIn("MS_STORE_PRODUCT_ID: ${{ vars.MS_STORE_PRODUCT_ID }}", store)
        self.assertIn('test "$GITHUB_REF" = refs/heads/main', store)
        self.assertIn('test "$draft" = false', store)
        self.assertIn("-p 'SoundTap-*-windows-x64.msix'", store)
        # Every step after the credentials check waits for all of them.
        steps = store.split("\n      - ")[2:]
        self.assertTrue(steps)
        for step in steps:
            self.assertIn("if: steps.creds.outputs.ready == 'true'", step)
        self.assertIn('echo "ready=false" >> "$GITHUB_OUTPUT"', store)
        self.assertNotIn("exit 1", store.split("The Store's credentials", 1)[1].split("\n      - ", 1)[0])
        # Microsoft's CLI, pinned by checksum; this repository takes only GitHub's own actions.
        self.assertIn("sha256sum -c -", store)
        self.assertNotRegex(store + desktop, r"uses: (?!actions/)")
        self.assertIn("msstore publish", store)
        # msstore saves its secret through libsecret: a throwaway keyring on a session bus of the
        # step's own, its script in plain lines that actionlint's shellcheck reads, not a bash -c.
        self.assertIn('bus=$(dbus-launch --sh-syntax)\n          eval "$bus"\n', store)
        self.assertIn("""trap 'kill "$DBUS_SESSION_BUS_PID" || true' EXIT""", store)
        self.assertIn("gnome-keyring-daemon --unlock --components=secrets", store)
        self.assertNotRegex(store, r"bash -\w*c ")
        self.assertNotIn("store.yml", sign)

    def test_the_windows_app_has_an_msix_for_the_store(self) -> None:
        """The Windows job packs SoundTap.exe as an MSIX with the Partner Center identity, beside the NSIS installer.

        The version is the Store's (four parts, last 0), the release goes to the release with the others,
        and the check installs and starts a signed copy.
        """
        manifest = (root / "app/desktop/msix/AppxManifest.xml").read_text()
        self.assertIn('Name="SteinMilder.SoundTapforSoundTouch"', manifest)
        self.assertIn('Publisher="CN=7509846D-9AA4-4A07-B281-71AE03297897"', manifest)
        self.assertIn("<PublisherDisplayName>Stein Milder</PublisherDisplayName>", manifest)
        self.assertIn("<DisplayName>SoundTap for SoundTouch</DisplayName>", manifest)
        self.assertIn('Executable="SoundTap.exe"', manifest)
        self.assertEqual(manifest.count('Version="1.0.0.0"'), 1)
        for asset in re.findall(r"Assets\\(\w+\.png)", manifest):
            self.assertTrue((root / "app/desktop/src-tauri/icons" / asset).is_file(), asset)
            self.assertIn(asset.removesuffix(".png"), desktop)
        self.assertIn("bundles: nsis\n", desktop)
        self.assertIn('makeappx" pack -d msix -p "out/SoundTap-$VERSION-windows-x64.msix"', desktop)
        self.assertIn("if ($id.Version -ne $env:MSIX)", desktop)
        self.assertIn("Add-AppxPackage signed.msix", desktop)
        # The release job uploads the apps, the MSIX with the rest, under one SHA256SUMS
        # (desktop-upload.sh, DesktopUploadTest).
        self.assertIn('sh tools/release/desktop-upload.sh "$TAG" out', desktop)
        # Only main's apps go into a release, as only main's speaker package and app bundle do.
        block = job_of(desktop, "release")
        self.assertLess(block.index('test "$GITHUB_REF" = refs/heads/main'), block.index("desktop-upload.sh"))

    def test_the_dry_run_checks_a_releases_hardware_reports(self) -> None:
        """dry-run.sh runs release_approval.py for X.Y.Z as sign.yml would; without reports it is incomplete."""
        dry = (root / "tools/release/dry-run.sh").read_text()
        block = dry.split('step "hardware reports')[1].split("\nstep ")[0]
        self.assertIn('release_approval.py" --asset "${stu}" --reports "${root}/releases/v${version}"', block)
        self.assertIn("INCOMPLETE: no releases/v${version}", block)
        self.assertIn("incomplete=1", block)
        self.assertIn("*-alpha.*)", block)
        self.assertLess(block.index("release_approval.py"), block.index("*-alpha.*)"))

    def test_the_apps_that_built_go_in_and_the_run_still_fails(self) -> None:
        """One system's build failing or cancelled (macos-15 in 0.1.0-alpha.56) keeps no app out.

        The release job runs unless the run was cancelled, adds what was built and then fails,
        so store.yml in release-all.yml still waits for a complete set.
        """
        block = job_of(desktop, "release")
        self.assertIn("    needs: bundle\n    if: ${{ !cancelled() && inputs.tag != '' }}\n", block)
        self.assertLess(block.index("desktop-upload.sh"), block.index("- name: Every system built"))
        self.assertIn("        if: needs.bundle.result != 'success'\n", block.split("- name: Every system built")[1])
        self.assertIn("exit 1", block.split("- name: Every system built")[1])

    def test_a_release_gets_the_apps_of_its_own_commit(self) -> None:
        """A dispatch for a published release builds its tag's commit, not main's newest."""
        block = job_of(desktop, "bundle")
        self.assertLess(block.index("- name: The commit to build"), block.index("uses: actions/checkout@"))
        self.assertIn('git ls-remote "$GITHUB_SERVER_URL/$GITHUB_REPOSITORY" "refs/tags/$TAG" "refs/tags/$TAG^{}"', block)
        self.assertIn("          ref: ${{ steps.commit.outputs.sha }}\n", block)
        # Then the version check still holds the tag to that commit's os/VERSION.
        self.assertLess(block.index("ref: ${{ steps.commit.outputs.sha }}"), block.index('test "$TAG" = "v$version"'))

    def test_the_macos_runner_is_a_choice_of_a_dispatch(self) -> None:
        """A dispatch can build the universal macOS app on Intel when no Apple-silicon runner comes."""
        dispatch = desktop.split("  workflow_dispatch:\n", 1)[1].split("  workflow_call:\n", 1)[0]
        self.assertIn("options: [macos-15, macos-15-intel]\n", dispatch)
        self.assertIn("default: macos-15\n", dispatch)
        self.assertNotIn("macos-runner", desktop.split("  workflow_call:\n", 1)[1].split("\npermissions:", 1)[0])
        self.assertNotIn("macos-runner", release_all)
        bundle = job_of(desktop, "bundle")
        self.assertIn("- os: ${{ inputs.macos-runner || 'macos-15' }}\n            name: macos\n", bundle)
        self.assertIn('lipo "app/desktop/src-tauri/target/$TARGET/release/SoundTap" -verify_arch arm64 x86_64', bundle)
        self.assertIn('test "$GITHUB_REF" = refs/heads/main', job_of(desktop, "release"))

    def test_a_play_dispatch_builds_the_releases_commit(self) -> None:
        """play.yml by dispatch: main moved on after v1.0.0, the bundle is built from v1.0.0's commit."""
        block = job_of(play, "bundle")
        step = block.split("- name: A dispatch builds the newest release's own commit\n", 1)[1]
        self.assertIn("        if: inputs.version == ''\n", step.split("run: |", 1)[0])
        self.assertLess(block.index("A dispatch builds"), block.index("Build the app bundle"))
        script = textwrap.dedent(step.split("run: |\n", 1)[1].split("\n      - ", 1)[0])
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        git = ["git", "-C", str(tmp), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"]
        subprocess.run(["git", "init", "-q", str(tmp)], check=True)
        subprocess.run([*git, "commit", "-q", "--allow-empty", "-m", "release"], check=True)
        subprocess.run([*git, "tag", "v1.0.0"], check=True)
        released = subprocess.run([*git, "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout
        subprocess.run([*git, "commit", "-q", "--allow-empty", "-m", "main moves on"], check=True)
        subprocess.run(["bash", "-e", "-c", script], cwd=tmp, check=True, capture_output=True)
        self.assertEqual(subprocess.run([*git, "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout,
                         released)

    def test_the_msix_version_rises_with_the_release(self) -> None:
        """msix-version.sh: four parts of at most 65535, first not 0, last 0, rising as Play's versionCode does."""
        script = root / "app/desktop/scripts/msix-version.sh"
        want = {"0.1.0-alpha.36": "1.1.36.0", "0.1.0-alpha.37": "1.1.37.0", "0.1.0-beta.1": "1.1.301.0",
                "0.1.0-rc.1": "1.1.601.0", "0.1.0": "1.1.999.0", "0.1.1-alpha.1": "1.1.1001.0",
                "0.2.0": "1.2.999.0", "1.0.0": "2.0.999.0"}
        got = {v: subprocess.run(["bash", str(script), v], capture_output=True, text=True, check=True).stdout.strip()
               for v in want}
        self.assertEqual(got, want)
        parts = [tuple(map(int, v.split("."))) for v in got.values()]
        self.assertEqual(parts, sorted(parts))
        for p in parts:
            self.assertEqual(p[3], 0)
            self.assertGreater(p[0], 0)
            self.assertLessEqual(max(p), 65535)
        for bad in ("0.1.0-alpha.0", "0.1.0-alpha.300", "0.1.65", "v0.1.0", "0.1"):
            self.assertNotEqual(subprocess.run(["bash", str(script), bad], capture_output=True, check=False).returncode, 0, bad)

    def test_the_app_version_follows_the_release(self) -> None:
        """app.config.js takes versionName from the newest v tag and versionCode from it, rising with every alpha, release and final."""
        config = (root / "app/frontend/app.config.js").read_text()
        self.assertIn("'--match', 'v*'", config)
        self.assertIn("alpha: 0, beta: 300, rc: 600", config)
        codes = {"0.1.0-alpha.32": 100032, "0.1.0-alpha.33": 100033, "0.1.0": 100999, "1.0.0-alpha.1": 10000001, "1.0.0": 10000999}
        script = ("const m=require('module');const src=require('fs').readFileSync(process.argv[1],'utf8');"
                  "const f=src.slice(src.indexOf('const STAGES'),src.indexOf('// Signs a release'));"
                  "eval(f+';console.log(JSON.stringify(process.argv.slice(2).map(versionCode)))')")
        node = shutil.which("node")
        if node:
            out = subprocess.run([node, "-e", script, str(root / "app/frontend/app.config.js"), *codes],
                                 capture_output=True, text=True, check=True).stdout
            self.assertEqual(json.loads(out), list(codes.values()))
        self.assertEqual(list(codes.values()), sorted(codes.values()))

    def test_the_rollout_gate_is_for_main_only(self) -> None:
        """The preflight refuses an alpha unless the rollout environment takes deployments from main alone."""
        block = job_of(release_all, "preflight")
        self.assertIn("custom_branch_policies", block)
        self.assertIn("deployment-branch-policies", block)
        self.assertIn('[ "$names" = main ]', block)

    def test_no_release_workflow_writes_to_main(self) -> None:
        """Nothing commits to main: a token that could would let any contents: write workflow rewrite the feed.

        The first-install feeds are assets of the release (sign-release.sh --publish), so there is
        no contents API call, push or branch commit in the release workflows.
        """
        for name, text in (("release-all", release_all), ("release", release), ("sign", sign), ("build", workflow)):
            self.assertNotIn("git push", text, name)
            self.assertNotIn("/contents/", text, name)
        self.assertIn("sign-release.sh --publish", sign)

    def test_the_release_workflows_have_a_code_owner(self) -> None:
        """build.yml makes the bytes, release-all.yml hands the key to sign.yml: both need the maintainer's review like the others."""
        owned = {line.split()[0] for line in codeowners.splitlines() if line.startswith("/")}
        for name in ("build", "release-all", "release", "sign", "feed"):
            self.assertIn(f"/.github/workflows/{name}.yml", owned, name)

    def test_release_all_never_sees_the_release_key(self) -> None:
        """Like release.yml: the key is sign.yml's, in its environment, from main."""
        self.assertNotIn("SOUNDTAP_RELEASE_KEY", release_all)
        self.assertNotIn("secrets.SOUNDTAP", release_all)
        self.assertNotIn("environment: release", release_all)

    def test_ci_is_waited_for_not_skipped(self) -> None:
        """The build no longer waits for CI, so ci-passed does: success passes, a finished run without one fails."""
        gate = job_of(release, "ci-passed")
        self.assertIn("for i in $(seq 80)", gate)
        # The wait is 80 x 30 s = 40 minutes, so the job's own limit must outlast it.
        timeout = int(re.search(r"timeout-minutes: (\d+)", gate).group(1))
        self.assertGreater(timeout, 80 * 30 // 60)
        self.assertIn('-w build-stu.yml --commit "$GITHUB_SHA"', gate)
        self.assertIn('select(.conclusion == "success")', gate)
        self.assertIn("sleep 30", gate)
        self.assertTrue(gate.rstrip().endswith('python3 tools/release/screenshots.py check "$GITHUB_SHA"'))
        self.assertIn("run=${BUILD_RUN:-$(gh run list", draft)

    def test_a_push_to_main_never_cancels_the_ci_of_the_commit_before(self) -> None:
        """CI on main groups by commit, so the release commit's CI runs to the end; elsewhere a newer push still cancels."""
        self.assertIn("  group: ${{ github.workflow }}-${{ github.ref == 'refs/heads/main' && github.sha || github.ref }}\n"
                      "  cancel-in-progress: true\n", ci)
        self.assertEqual(ci.count("concurrency:"), 1)

    def test_a_production_build_never_queues_behind_an_alpha(self) -> None:
        """The profile is part of Build's concurrency group, so a release's build starts at once."""
        self.assertIn("group: buildroot-nand-${{ github.ref }}-" + PROFILE, workflow)


def build(run_id: int, state: str = "success", title: str = "Build production", event: str = "push",
          sha: str = "sha") -> dict:
    """Return a build.yml run as `gh run list` lists it; state is queued, in_progress or a finished run's conclusion."""
    going = state in {"queued", "in_progress"}
    return {"databaseId": run_id, "event": event, "status": state if going else "completed", "headSha": sha,
            "conclusion": "" if going else state, "displayTitle": title}


# The name build.yml gives the Build that Release all run 7, attempt 1, dispatched.
MINE = "Build production for Release all 7.1"


class BuildWaitTest(unittest.TestCase):
    """build-wait.sh, release-all.yml's Build wait, with gh and sleep stubbed; each poll is a minute.

    BUILDS lists the Build runs of the commit per poll (the last one repeats), CI likewise,
    PRODUCTION the runs whose sources step passed, DISPATCHES the dispatched Builds of main per
    poll, which the listing shows once build.yml was dispatched. The real shell and jq run.
    """

    def wait(self, builds: list, ci: list | None = None, production: tuple = (), main: str = "sha",
             dispatches: list | None = None) -> tuple[subprocess.CompletedProcess[str], list[list[str]], str]:
        """Run the wait and return its result, the gh calls and its outputs."""
        base = Path(self.enterContext(tempfile.TemporaryDirectory()))
        bin_dir = base / "bin"
        bin_dir.mkdir()
        (bin_dir / "sleep").write_text("#!/bin/sh\n")
        (bin_dir / "gh").write_text("""#!/usr/bin/env python3
import json, os, pathlib, sys
args = sys.argv[1:]
base = pathlib.Path(os.environ['FIXTURE'])
with (base / 'calls').open('a') as f:
    f.write(json.dumps(args) + '\\n')
calls = [json.loads(line) for line in (base / 'calls').read_text().splitlines()]
polls = sum(1 for c in calls if c[:4] == ['run', 'list', '-R', 'fixture/soundtap'] and '--commit' in c
            and c[c.index('-w') + 1] == 'build.yml')
fixture = json.loads(os.environ['SCENARIO'])
def at(lists):
    return lists[min(polls, len(lists)) - 1]
if args[:2] == ['run', 'list'] and '-e' in args:
    assert args[args.index('-e') + 1] == 'workflow_dispatch' and args[args.index('--branch') + 1] == 'main'
    assert any(c[:2] == ['workflow', 'run'] for c in calls)
    print(json.dumps(at(fixture['dispatches'])))
elif args[:2] == ['run', 'list']:
    assert args[args.index('--commit') + 1] == 'sha' and args[args.index('--branch') + 1] == 'main'
    print(json.dumps(at(fixture['builds'] if args[args.index('-w') + 1] == 'build.yml' else fixture['ci'])))
elif args[0] == 'api' and args[1].endswith('/jobs'):
    print(1 if int(args[1].split('/')[-2]) in fixture['production'] else 0)
elif args[:2] == ['api', 'repos/fixture/soundtap/commits/main']:
    print(fixture['main'])
elif args[:2] == ['workflow', 'run']:
    assert args[2:] == ['build.yml', '-R', 'fixture/soundtap', '--ref', 'main', '-f', 'profile=production',
                        '-f', 'release-run=7.1'], args
else:
    sys.exit('unexpected gh command')
""")
        for command in bin_dir.iterdir():
            command.chmod(0o755)
        scenario = {"builds": builds, "ci": ci or [[]], "production": list(production), "main": main,
                    "dispatches": dispatches or [[]]}
        env = dict(os.environ, PATH=f"{bin_dir}{os.pathsep}{os.environ['PATH']}", FIXTURE=str(base),
                   SCENARIO=json.dumps(scenario), GITHUB_SHA="sha", GITHUB_REPOSITORY="fixture/soundtap",
                   GITHUB_SERVER_URL="https://github.com", GITHUB_RUN_ID="7", GITHUB_RUN_ATTEMPT="1",
                   GITHUB_OUTPUT=str(base / "output"), GITHUB_STEP_SUMMARY=str(base / "summary"))
        result = subprocess.run(["bash", str(BUILD_WAIT_SH)], env=env, text=True,
                                capture_output=True, check=False, timeout=60)
        calls = [json.loads(line) for line in (base / "calls").read_text().splitlines()]
        output = (base / "output").read_text() if (base / "output").exists() else ""
        return result, calls, output

    @staticmethod
    def dispatches(calls: list[list[str]]) -> int:
        """Return how often build.yml was dispatched."""
        return sum(1 for call in calls if call[:2] == ["workflow", "run"])

    @staticmethod
    def polls_after_dispatch(calls: list[list[str]]) -> int:
        """Return how many polls of the commit's Builds came after the dispatch."""
        first = next(n for n, call in enumerate(calls) if call[:2] == ["workflow", "run"])
        return sum(1 for call in calls[first:] if call[:2] == ["run", "list"] and "--commit" in call
                   and call[call.index("-w") + 1] == "build.yml")

    def setUp(self) -> None:
        """Run the shell with jq as on the runner: CI's test image has jq, so there its absence fails."""
        if not shutil.which("jq"):
            if os.environ.get("CI"):
                self.fail("jq is missing from the test image (make test-python installs it)")
            self.skipTest("jq required")

    def test_a_green_production_build_is_taken(self) -> None:
        """A green production Build of the commit, at once or after it finishes, is the run; nothing is dispatched."""
        # A green alpha Build of the same commit, listed first, is passed over.
        alpha = build(3, event="workflow_dispatch", title="Build alpha")
        for builds in ([[build(1)]], [[build(1, "in_progress")], [build(1, "queued")], [build(1)]], [[alpha, build(1)]]):
            with self.subTest(builds=builds):
                result, calls, output = self.wait(builds, production=(1,))
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(output, "run=1\n")
                self.assertEqual(self.dispatches(calls), 0)

    def test_a_missing_production_build_is_dispatched_once(self) -> None:
        """Only an alpha Build of the commit: after the grace minutes one production Build of main is dispatched and taken."""
        alpha = build(5, "in_progress", title="Build alpha")
        mine = build(6, "queued", event="workflow_dispatch", title=MINE)
        builds = [[alpha]] * 4 + [[alpha, mine]] * 3 + [[alpha, build(6, event="workflow_dispatch", title=MINE)]]
        result, calls, output = self.wait(builds, production=(6,), dispatches=[[mine]])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(output, "run=6\n")
        self.assertEqual(self.dispatches(calls), 1)
        # Not before the push had 3 minutes to start its own Build.
        first = next(n for n, call in enumerate(calls) if call[:2] == ["workflow", "run"])
        self.assertEqual(sum(1 for call in calls[:first] if "--commit" in call and "build.yml" in call), 4)

    def test_another_dispatch_is_not_taken_for_ours(self) -> None:
        """Another production dispatch of a newer main is passed over; ours, appearing late, is waited for and taken."""
        others = [build(8, "in_progress", event="workflow_dispatch", sha="newer"),
                  build(9, "in_progress", event="workflow_dispatch", sha="newer", title="Build production for Release all 99.1")]
        mine = build(10, "queued", event="workflow_dispatch", title=MINE)
        builds = [[]] * 7 + [[mine], [build(10, event="workflow_dispatch", title=MINE)]]
        result, calls, output = self.wait(builds, production=(10,), dispatches=[others] * 6 + [[mine, *others]])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(output, "run=10\n")
        self.assertEqual(self.dispatches(calls), 1)

    def test_no_dispatch_once_main_moved_on(self) -> None:
        """With main on another commit nothing is dispatched: the run fails and says to start again on main."""
        result, calls, _ = self.wait([[]], main="newer")
        self.assertEqual(result.returncode, 1)
        self.assertIn("main has moved on to newer", result.stderr)
        self.assertEqual(self.dispatches(calls), 0)

    def test_a_dispatch_that_builds_another_commit_stops_the_run(self) -> None:
        """When main moved between the check and the dispatch, our own run says which commit it builds and stops the run."""
        result, calls, _ = self.wait([[]], dispatches=[[build(8, "queued", event="workflow_dispatch", sha="newer", title=MINE)]])
        self.assertEqual(result.returncode, 1)
        self.assertIn("dispatched Build (https://github.com/fixture/soundtap/actions/runs/8) builds newer, not sha",
                      result.stderr)
        self.assertEqual(self.dispatches(calls), 1)

    def test_a_dispatch_that_never_starts_fails(self) -> None:
        """A dispatch whose run never appears fails after 5 polls, without a second dispatch."""
        result, calls, _ = self.wait([[]])
        self.assertEqual(result.returncode, 1)
        self.assertIn("no run of it appeared in 5 minutes", result.stderr)
        self.assertEqual(self.dispatches(calls), 1)
        self.assertEqual(self.polls_after_dispatch(calls), 5)

    def test_a_failed_production_build_is_not_built_again(self) -> None:
        """A production Build that finished without a success fails the run with its link; nothing is dispatched."""
        for conclusion in ("failure", "cancelled"):
            for title in ("Build production", MINE):
                with self.subTest(conclusion=conclusion, title=title):
                    result, calls, _ = self.wait([[build(4, conclusion, title=title)]])
                    self.assertEqual(result.returncode, 1)
                    self.assertIn("or the whole run when none failed (https://github.com/fixture/soundtap/actions/runs/4)",
                                  result.stderr)
                    self.assertEqual(self.dispatches(calls), 0)

    def test_red_ci_fails_at_once_unless_a_run_is_still_going(self) -> None:
        """CI on the commit that finished without passing fails the wait with its link, unless another CI run is going or passed."""
        pending = [[build(2, "in_progress")]]
        red = {"databaseId": 9, "event": "push", "status": "completed", "conclusion": "failure"}
        result, _, _ = self.wait(pending, ci=[[red]])
        self.assertEqual(result.returncode, 1)
        self.assertIn("finished without passing: https://github.com/fixture/soundtap/actions/runs/9", result.stderr)
        for other in ({"status": "in_progress", "conclusion": ""}, {"status": "completed", "conclusion": "success"}):
            with self.subTest(other=other):
                rerun = {"databaseId": 10, "event": "workflow_dispatch", **other}
                result, _, output = self.wait([*pending, [build(2)]], ci=[[rerun, red]], production=(2,))
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(output, "run=2\n")

    def test_the_shape_of_the_wait(self) -> None:
        """Only the build job may dispatch; build.yml names its runs by profile and dispatching run; ci-passed stays the gate."""
        writers = [name for name, job in jobs_of(release_all).items() if "actions: write" in job]
        self.assertEqual(writers, ["build"])
        self.assertIn("run-name: Build " + PROFILE + "${{ inputs.release-run && format(' for Release all {0}', inputs.release-run) || '' }}\n",
                      workflow)
        self.assertIn("  ci-passed:\n", release)
        self.assertIn("needs: [ci-passed, ", release)


class CveJobTest(unittest.TestCase):
    """The CVE check and the release commit's push build, in build.yml."""

    def test_a_release_commit_is_built_once_as_production(self) -> None:
        """The push Build of a chore(release) commit builds production: the one build its release publishes."""
        self.assertIn("SOUNDTAP_PROFILE: " + PROFILE, package_job)
        self.assertNotIn("\n    if:", job_of(workflow, "package").split("\n    steps:", 1)[0])

    def test_the_cve_check_is_a_job_of_its_own(self) -> None:
        """The NVD query runs next to the install gate, from the build's SBOM, and still decides the run."""
        self.assertNotIn("os-cves", job_of(workflow, "package"))
        block = job_of(workflow, "cves")
        self.assertIn("needs: package\n", block)
        self.assertIn("run: make os-cves SBOM=sbom/sbom.cdx.json", block)
        self.assertIn("NVD_API_KEY: ${{ secrets.NVD_API_KEY }}", block)
        # Only a production Build fails closed on an NVD outage: the same profile, compared with production.
        self.assertIn("NVD_OUTAGE_WARNS: ${{ (" + PROFILE.removeprefix("${{ ").removesuffix(" }}") + ") != 'production' && '1' || '' }}\n", block)
        self.assertIn("name: sbom", package_job)


class AttestJobTest(unittest.TestCase):
    """The build provenance, in build.yml."""

    def test_only_the_attest_job_can_ask_for_an_oidc_token(self) -> None:
        """The job that runs every package's build scripts holds no id-token; a small job after it signs the candidate."""
        self.assertNotIn("id-token", job_of(workflow, "package"))
        self.assertNotIn("attest-build-provenance", job_of(workflow, "package"))
        block = job_of(workflow, "attest")
        self.assertIn("    needs: package\n", block)
        self.assertIn("      id-token: write", block)
        self.assertIn("      attestations: write", block)
        self.assertIn("          name: candidate\n", block)
        self.assertIn("          subject-path: dist/SoundTap-*.stu\n", block)
        self.assertIn("    if: ${{ !github.event.repository.private }}\n", block)
        # Two pinned actions and nothing of the tree: no checkout, no run step, no local action.
        self.assertEqual(re.findall(r"\n      - (?:name: .*\n        )?(\w+):", block), ["uses", "uses"])
        self.assertEqual(re.findall(r"uses: ([\w/-]+)@[0-9a-f]{40} ", block),
                         ["actions/download-artifact", "actions/attest-build-provenance"])
        self.assertEqual([job for job, text in jobs_of(workflow).items() if "id-token" in text], ["attest"])


class RescueBundleReleaseTest(unittest.TestCase):
    """The release builds the rescue bundle from its own commit and stops without it (docs/owners/usb-backup.md)."""

    def test_the_release_builds_the_bundle_of_its_commit_for_both_architectures(self) -> None:
        """release.yml calls the Recovery bundle workflow for this commit, x64 and arm64, with no secret."""
        block = job_of(release, "recovery")
        self.assertIn("    uses: ./.github/workflows/recovery-bundle.yml\n", block)
        self.assertIn("      ref: ${{ github.sha }}\n", block)
        self.assertIn("        arch: [arm64, x64]\n", block)
        self.assertNotIn("secrets", block)
        self.assertEqual(permissions_of(block), ["      contents: read\n"])
        bundle = (root / ".github/workflows/recovery-bundle.yml").read_text()
        self.assertIn("  workflow_call:\n", bundle)
        self.assertNotIn("secrets.", bundle)
        self.assertNotIn("write", bundle)
        self.assertIn("  contents: read\n", bundle)

    def test_only_the_recovery_attest_job_can_ask_for_an_oidc_token(self) -> None:
        """The bundle's build holds no token; a small job after it states its provenance, and release-all grants that only."""
        block = job_of(release, "recovery-attest")
        self.assertIn("    needs: recovery\n", block)
        self.assertIn("          subject-path: recovery-build/soundtap-recovery-*.tar\n", block)
        self.assertEqual(re.findall(r"uses: ([\w/-]+)@[0-9a-f]{40} ", block),
                         ["actions/download-artifact", "actions/attest-build-provenance"])
        self.assertEqual([job for job, text in jobs_of(release).items() if "id-token" in text], ["recovery-attest"])
        self.assertIn("      id-token: write\n", job_of(release_all, "release-os"))
        self.assertEqual([job for job, text in jobs_of(release_all).items() if "id-token" in text], ["release-os"])

    def test_no_draft_without_the_bundle(self) -> None:
        """The draft is made only after the bundle and its provenance, and only with the assets assembled from them."""
        self.assertIn("    needs: [ci-passed, recovery, recovery-attest]\n", job_of(release, "release"))
        self.assertIn("          pattern: recovery-bundle-${{ github.sha }}-*\n", job_of(release, "release"))
        self.assertLess(draft.index("tools/release/recovery_bundle.py assemble"), draft.index('gh release create "${tag}"'))
        self.assertIn('"${recovery[@]}" 2>&1); then', draft)


class HostedDraftTest(unittest.TestCase):
    """draft.sh, release.yml's release step, with GitHub, tag lookup and package inspection stubbed; checksums and shell gates run."""

    def draft(self, scenario: str, version: str = "0.1.0",
              ) -> tuple[subprocess.CompletedProcess[str], list[str] | None, list[str] | None]:
        """Run the script and return its result, the `gh release create` arguments and the notes.py arguments.

        The `gh release create` arguments are None when it creates no draft, the notes.py
        arguments None when notes.py did not run. A stub git finds no tag.
        """
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            (base / "os").mkdir()
            (base / "os/VERSION").write_text(version + "\n")
            candidate = base / "candidate"
            candidate.mkdir()
            stu = f"SoundTap-{version}.stu"
            data = b"local candidate fixture; not firmware"
            (candidate / stu).write_bytes(data)
            digest = hashlib.sha256(data).hexdigest()
            (candidate / (stu + ".sha256")).write_text(f"{digest}  {stu}\n")
            # The preview package (ADR 0133) travels with the candidate, with its own checksum.
            preview = f"SoundTap-{version}-preview.stu"
            if scenario != "missing-preview":
                pdata = b"local preview fixture; not firmware"
                (candidate / preview).write_bytes(pdata)
                (candidate / (preview + ".sha256")).write_text(
                    f"{hashlib.sha256(pdata).hexdigest()}  {preview}\n")
            if scenario == "preview-checksum":
                (candidate / preview).write_bytes(b"changed")
            (candidate / "commit").write_text("other" if scenario == "commit" else "candidate-sha")
            (candidate / "profile").write_text("alpha" if scenario == "alpha" else "production")
            for asset in (f"SoundTap-{version}-sources.tar", f"SoundTap-{version}.cdx.json"):
                if scenario != "missing-" + asset.rsplit(".", 1)[1]:
                    (candidate / asset).write_text("fixture")
            if scenario == "checksum":
                (candidate / stu).write_bytes(b"changed")
            bin_dir = base / "bin"
            bin_dir.mkdir()
            (bin_dir / "gh").write_text("""#!/usr/bin/env python3
import json, os, pathlib, shutil, sys
args = sys.argv[1:]
base = pathlib.Path(os.environ['FIXTURE'])
with (base / 'calls').open('a') as f:
    f.write(json.dumps(args) + '\\n')
if args[:2] == ['run', 'list']:
    assert args[args.index('--commit') + 1] == 'candidate-sha'
    print('' if os.environ['SCENARIO'] == 'no-build' else '42')
elif args[:2] == ['run', 'download']:
    shutil.copytree(base / 'candidate', base / 'dist')
elif args[:2] == ['release', 'create']:
    if os.environ['SCENARIO'] == '403':
        sys.exit('HTTP 403: Resource not accessible by integration (https://api.github.com/repos/fixture/soundtap/releases)')
    assert '--draft' in args
    assert args[args.index('--target') + 1] == 'candidate-sha'
    for stu in ('SoundTap-' + os.environ['VERSION'] + '.stu',
                'SoundTap-' + os.environ['VERSION'] + '-preview.stu'):
        assert (base / 'dist' / stu).read_bytes() == (base / 'candidate' / stu).read_bytes()
        assert 'dist/' + stu in args and 'dist/' + stu + '.sha256' in args, args
    rescue = 'SoundTap-' + os.environ['VERSION'] + '-recovery'
    for name in ('-linux-x64.tar', '-linux-arm64.tar', '-sources.tar', '.cdx.json', '.SHA256SUMS'):
        assert 'dist/' + rescue + name in args and (base / 'dist' / (rescue + name)).is_file(), args
else:
    sys.exit('unexpected gh command')
""")
            (bin_dir / "git").write_text("""#!/bin/sh
case "$1" in
rev-parse) exit 1;;
*) exit 99;;
esac
""")
            # Keep the independent STU parser out of this release-orchestration fixture.
            inspector = base / "os/support"
            inspector.mkdir(parents=True)
            (inspector / "stu_check.py").write_text(
                "import os, sys\n"
                "scenario = os.environ['SCENARIO']\n"
                "sys.exit(1 if scenario == 'structure' or (scenario == 'payloads' and sys.argv[1] == 'same-payloads') else 0)\n")
            (base / "tools/release").mkdir(parents=True)
            (base / "tools/release/notes.py").write_text(
                "import json, pathlib, sys\n"
                "pathlib.Path('notes-args').write_text(json.dumps(sys.argv[1:]))\n"
                "print('fixture release notes')\n")
            shutil.copy(root / "tools/release/changelog.py", base / "tools/release/changelog.py")
            # recovery_bundle.py has its own test (test_recovery_bundle.py): here it writes the
            # five rescue assets from this commit's bundles, or refuses when there are none.
            (base / "tools/release/recovery_bundle.py").write_text(
                "import argparse, os, pathlib, sys\n"
                "p = argparse.ArgumentParser()\n"
                "for a in ('version', 'commit', 'built', 'sources', 'out'):\n"
                "    p.add_argument('--' + a, required=True)\n"
                "a = p.parse_args(sys.argv[2:])\n"
                "assert sys.argv[1] == 'assemble' and a.commit == 'candidate-sha' and a.built == 'recovery-build', sys.argv\n"
                "assert a.sources == f'dist/SoundTap-{a.version}-sources.tar' and a.out == 'dist', sys.argv\n"
                "if os.environ['SCENARIO'] == 'missing-recovery':\n"
                "    sys.exit('recovery_bundle.py: no rescue bundle of candidate-sha for arm64')\n"
                "for n in ('-linux-x64.tar', '-linux-arm64.tar', '-sources.tar', '.cdx.json', '.SHA256SUMS'):\n"
                "    pathlib.Path(a.out, f'SoundTap-{a.version}-recovery{n}').write_text('fixture')\n")
            # release_guard.py has its own test below: here it passes and names main, or refuses.
            (base / "tools/release/release_guard.py").write_text(
                "import os, sys\n"
                "sys.exit('release_guard.py: a draft exists') if os.environ['SCENARIO'] == 'guard' else print('main-sha')\n")
            tag = "v0.0.9" if scenario == "no-changelog" else f"v{version}"
            (base / "CHANGELOG.md").write_text(f"# Changelog\n\n## [Unreleased]\n\n## [{tag}] - 2026-12-01\n\n- First.\n")
            for command in bin_dir.iterdir():
                command.chmod(0o755)
            env = dict(GIT_ENV, PATH=str(bin_dir) + os.pathsep + os.environ["PATH"],
                       FIXTURE=tmp, SCENARIO=scenario, GITHUB_SHA="candidate-sha",
                       GITHUB_REPOSITORY="fixture/soundtap", VERSION=version,
                       GITHUB_SERVER_URL="https://github.com", GITHUB_RUN_ID="7",
                       GITHUB_OUTPUT=str(base / "output"))
            result = subprocess.run(["bash", str(DRAFT_SH)],
                                    cwd=base, env=env, text=True, capture_output=True, check=False)
            # The tag goes to the job's outputs, for sign.yml to sign an alpha right away.
            if result.returncode == 0:
                self.assertEqual((base / "output").read_text(), f"tag=v{version}\n")
            calls_file = base / "calls"  # Absent when the script stops before it asks gh anything.
            calls = [json.loads(line) for line in calls_file.read_text().splitlines()] if calls_file.exists() else []
            created = next((call for call in calls if call[:2] == ["release", "create"]), None)
            notes = base / "notes-args"
            return result, created, json.loads(notes.read_text()) if notes.exists() else None

    @unittest.skipUnless(shutil.which("sha256sum"), "GNU checksum tools required")
    def test_hosted_candidate_draft_gates(self) -> None:
        """Only a complete, matching candidate of this commit becomes a draft, and not a prerelease."""
        for scenario in ("success", "commit", "alpha", "checksum", "missing-tar",
                         "missing-json", "no-build", "structure", "no-changelog",
                         "missing-preview", "preview-checksum", "payloads", "guard", "403",
                         "missing-recovery"):
            with self.subTest(scenario=scenario):
                result, created, _ = self.draft(scenario)
                self.assertEqual(result.returncode == 0, scenario == "success", result.stderr)
                # On a 403 the create was tried and refused by GitHub.
                self.assertEqual(created is not None, scenario in {"success", "403"}, result.stdout + result.stderr)
                if created:
                    self.assertNotIn("--prerelease", created)

    @unittest.skipUnless(shutil.which("sha256sum"), "GNU checksum tools required")
    def test_a_refused_create_names_both_commits_and_the_run(self) -> None:
        """The guard runs right before the create; a 403 from GitHub still says which commits and which run."""
        self.assertLess(draft.index('main=$(python3 tools/release/release_guard.py "${tag}")'),
                        draft.index('gh release create "${tag}"'))
        result, _, _ = self.draft("403")
        self.assertEqual(result.returncode, 1)
        self.assertIn("HTTP 403", result.stderr)
        self.assertIn("target candidate-sha, main main-sha, run https://github.com/fixture/soundtap/actions/runs/7",
                      result.stderr)
        result, _, _ = self.draft("guard")
        self.assertIn("a draft exists", result.stderr)

    @unittest.skipUnless(shutil.which("sha256sum"), "GNU checksum tools required")
    def test_an_alpha_draft_is_a_prerelease(self) -> None:
        """ADR 0140: an alpha's draft is a prerelease, with every gate of a release."""
        result, created, _ = self.draft("success", version="0.1.0-alpha.1")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--prerelease", created)
        self.assertIn("SoundTap 0.1.0-alpha.1", created)
        for scenario in ("alpha", "missing-tar", "commit", "missing-recovery"):
            with self.subTest(scenario=scenario):
                result, created, _ = self.draft(scenario, version="0.1.0-alpha.1")
                self.assertNotEqual(result.returncode, 0)
                self.assertIsNone(created)

    @unittest.skipUnless(shutil.which("sha256sum"), "GNU checksum tools required")
    def test_other_suffixes_are_not_versions(self) -> None:
        """A suffix other than -alpha.N, or a version short of X.Y.Z, is no version and makes no draft."""
        for version in ("1.0", "0.1.0-beta.1", "0.1.0-alpha", "0.1.0-alpha.0", "0.1.0-rc.1"):
            with self.subTest(version=version):
                result, created, _ = self.draft("success", version=version)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIsNone(created)

    @unittest.skipUnless(shutil.which("sha256sum"), "GNU checksum tools required")
    def test_the_notes_get_the_packages_and_no_previous_tag(self) -> None:
        """notes.py takes what changed from CHANGELOG.md, so the draft gives it the packages and their checksums only."""
        for version in ("0.2.0", "0.2.0-alpha.2"):
            with self.subTest(version=version):
                result, created, notes = self.draft("success", version=version)
                self.assertEqual(result.returncode, 0, result.stderr)
                stu, preview = f"SoundTap-{version}.stu", f"SoundTap-{version}-preview.stu"
                self.assertEqual([notes[i] for i in (0, 1, 3, 4)], [version, stu, "--preview", preview])
                self.assertEqual(len(notes), 6)
                self.assertEqual(created[created.index("--notes-file") + 1], "dist/notes.md")


class ReleaseGuardTest(unittest.TestCase):
    """release_guard.py on a throwaway clone of a throwaway main, with the releases API stubbed."""

    def setUp(self) -> None:
        """Make main with one workflow, a clone of it and a stub gh that lists the releases in RELEASES."""
        base = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.env = {**os.environ, "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
                    "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
                    "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
                    "GITHUB_REPOSITORY": "fixture/soundtap", "RELEASES": "[]"}
        self.origin, self.clone = base / "origin", base / "clone"
        self.git(base, "init", "-q", "-b", "main", str(self.origin))
        (self.origin / ".github/workflows").mkdir(parents=True)
        (self.origin / ".github/workflows/ci.yml").write_text("name: CI\n")
        self.main = self.commit(self.origin, "start")
        self.git(base, "clone", "-q", str(self.origin), str(self.clone))
        bin_dir = base / "bin"
        bin_dir.mkdir()
        (bin_dir / "gh").write_text(
            "#!/usr/bin/env python3\n"
            "import os, sys\n"
            "assert sys.argv[1:] == ['api', '--paginate', 'repos/fixture/soundtap/releases?per_page=100'], sys.argv\n"
            "if os.environ['RELEASES'] == 'error':\n"
            "    sys.exit('HTTP 502: Bad Gateway')\n"
            "print(os.environ['RELEASES'], end='')\n")
        (bin_dir / "gh").chmod(0o755)
        self.env["PATH"] = f"{bin_dir}{os.pathsep}{os.environ['PATH']}"

    def git(self, repo: Path, *args: str) -> str:
        """Run git in repo and return its output."""
        return subprocess.run(["git", "-C", str(repo), "-c", "commit.gpgsign=false", *args], env=self.env,
                              check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, repo: Path, message: str) -> str:
        """Commit everything in repo and return the commit."""
        self.git(repo, "add", "-A")
        self.git(repo, "commit", "-q", "-m", message)
        return self.git(repo, "rev-parse", "HEAD")

    def guard(self, sha: str, releases: str = "[]") -> subprocess.CompletedProcess[str]:
        """Run release_guard.py for v0.1.0-alpha.37 in the clone, as release candidate sha."""
        return subprocess.run([sys.executable, "-I", str(root / "tools/release/release_guard.py"), "v0.1.0-alpha.37"],
                              cwd=self.clone, env={**self.env, "GITHUB_SHA": sha, "RELEASES": releases},
                              check=False, capture_output=True, text=True)

    @staticmethod
    def release(tag: str, *, draft: bool, assets: tuple[str, ...] = ()) -> dict:
        """Return a release as the API lists it."""
        return {"id": 488195879, "tag_name": tag, "draft": draft, "target_commitish": "f4f8d366",
                "html_url": f"https://github.com/fixture/soundtap/releases/tag/{tag}",
                "assets": [{"name": name} for name in assets]}

    def test_main_passes_and_is_named(self) -> None:
        """No draft of the tag and main's workflows: the guard passes and prints main's commit."""
        other = [self.release("v0.1.0-alpha.36", draft=True), self.release("v0.1.0-alpha.37", draft=False)]
        done = self.guard(self.main, json.dumps(other))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(done.stdout.strip(), self.main)

    def test_a_draft_of_the_tag_is_refused_and_kept(self) -> None:
        """A draft of the tag, on any page, is refused with its ID, page, target and signature files.

        Nothing is deleted: the stub gh takes the one listing call and nothing else.
        """
        sigs = ("SoundTap-0.1.0-alpha.37.stu.sig", "SoundTap-0.1.0-alpha.37-preview.stu.sig")
        for assets, signed in ((sigs, "both present"), (sigs[:1], "not both present")):
            with self.subTest(signed=signed):
                pages = json.dumps([self.release("v0.1.0-alpha.36", draft=False)]) + "\n" + json.dumps(
                    [self.release("v0.1.0-alpha.37", draft=True, assets=assets)])
                done = self.guard(self.main, pages)
                self.assertEqual(done.returncode, 1)
                self.assertIn("draft 488195879 for v0.1.0-alpha.37: "
                              "https://github.com/fixture/soundtap/releases/tag/v0.1.0-alpha.37, "
                              f"target f4f8d366, signature files {signed}", done.stderr)
                self.assertIn("deletes nothing", done.stderr)

    def test_an_api_error_is_refused(self) -> None:
        """A failed listing is a refusal, not an empty list."""
        done = self.guard(self.main, "error")
        self.assertEqual(done.returncode, 1)
        self.assertIn("HTTP 502", done.stderr)

    def test_workflows_other_than_mains_are_refused(self) -> None:
        """A candidate whose workflows differ from main's is refused, naming both commits; other changes pass."""
        (self.clone / ".github/workflows/ci.yml").write_text("name: CI, changed\n")
        changed = self.commit(self.clone, "ci: change")
        done = self.guard(changed)
        self.assertEqual(done.returncode, 1)
        self.assertIn(f"the .github/workflows of {changed} differ from main's at {self.main}", done.stderr)
        self.assertIn("HTTP 403", done.stderr)
        # main moves on without touching the workflows: an older candidate still passes.
        (self.origin / "README.md").write_text("more\n")
        moved = self.commit(self.origin, "docs")
        done = self.guard(self.main)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(done.stdout.strip(), moved)


class DesktopUploadTest(unittest.TestCase):
    """desktop-upload.sh against a stubbed gh: what goes into a draft and into a published release."""

    APPS = ("SoundTap-1.0.0-macos.dmg", "SoundTap-1.0.0-windows-x64-setup.exe", "SoundTap-1.0.0-linux-x86_64.AppImage")
    SUMS = "SoundTap-1.0.0-desktop.SHA256SUMS"

    def upload(self, *, draft: bool, have: dict[str, str], built: list[str],
               target: str = "c0ffee") -> tuple[subprocess.CompletedProcess[str], str]:
        """Run it for v1.0.0 with the apps in built, of commit c0ffee; have is the release's assets, name to content.

        target is the draft's commit.

        The stub gh refuses to upload over an asset without --clobber, as gh does. Return the run
        and the gh calls; self.release is the release's directory afterwards.
        """
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        self.release, out, bin_ = tmp / "release", tmp / "out", tmp / "bin"
        for d in (self.release, out, bin_):
            d.mkdir()
        for name, text in have.items():
            (self.release / name).write_text(text)
        for name in built:
            (out / name).write_text(f"{name} bytes\n")
        log = tmp / "gh.log"
        (bin_ / "gh").write_text(textwrap.dedent(f"""\
            #!/bin/sh
            echo "$*" >> {log}
            rel={self.release}
            case "$1 $2 $5" in
            "release view isDraft") echo {'true' if draft else 'false'} ;;
            "release view targetCommitish") echo {target} ;;
            "release view assets") ls "$rel" ;;
            "release download "*) mkdir -p "$7" && cp "$rel/$5" "$7" ;;
            "release upload "*)
                clobber=; for f; do [ "$f" = --clobber ] && clobber=1; done
                shift 3
                for f; do
                    case $f in --*) continue ;; esac
                    if [ -e "$rel/$(basename "$f")" ] && [ -z "$clobber" ]; then echo "asset exists: $f" >&2; exit 1; fi
                    cp "$f" "$rel"
                done ;;
            esac
            """))
        (bin_ / "gh").chmod(0o755)
        env = dict(os.environ, PATH=f"{bin_}:{os.environ['PATH']}", GITHUB_SHA="c0ffee")
        done = subprocess.run(["sh", str(root / "tools/release/desktop-upload.sh"), "v1.0.0", str(out)],
                              check=False, env=env, capture_output=True, text=True)
        return done, log.read_text() if log.exists() else ""

    def sums(self) -> dict[str, str]:
        """Read the release's checksum file as name to digest; a name listed twice fails the test."""
        lines = (self.release / self.SUMS).read_text().splitlines()
        names = [line.split("  ", 1)[1] for line in lines]
        self.assertEqual(len(names), len(set(names)), lines)
        return {line.split("  ", 1)[1]: line.split("  ", 1)[0] for line in lines}

    @staticmethod
    def digest(text: str) -> str:
        """sha256 of text, as sha256sum prints it."""
        return hashlib.sha256(text.encode()).hexdigest()

    def test_a_draft_takes_every_app_over_the_old_ones(self) -> None:
        """A draft: every app built goes in with --clobber, and one checksum file over them."""
        done, calls = self.upload(draft=True, have={self.APPS[0]: "old\n"}, built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn("--clobber", calls.splitlines()[-2])
        self.assertEqual((self.release / self.APPS[0]).read_text(), f"{self.APPS[0]} bytes\n")
        self.assertEqual(self.sums(), {a: self.digest(f"{a} bytes\n") for a in self.APPS})

    def test_a_draft_keeps_the_lines_of_apps_not_built_now(self) -> None:
        """A draft that has Windows from an earlier run gets macOS and Linux; Windows keeps its line."""
        windows = self.digest("w\n")
        have = {self.APPS[1]: "w\n", self.SUMS: f"{windows}  {self.APPS[1]}\n"}
        done, _ = self.upload(draft=True, have=have, built=[self.APPS[0], self.APPS[2]])
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.sums(), {self.APPS[1]: self.digest("w\n"),
                                       self.APPS[0]: self.digest(f"{self.APPS[0]} bytes\n"),
                                       self.APPS[2]: self.digest(f"{self.APPS[2]} bytes\n")})

    def test_a_published_release_keeps_what_it_has(self) -> None:
        """Published with only Linux and Windows (macOS cancelled): macOS is added, nothing replaced."""
        windows, linux = self.digest("w\n"), self.digest("l\n")
        sums = f"{windows}  {self.APPS[1]}\n{linux}  {self.APPS[2]}\n"
        have = {self.APPS[1]: "w\n", self.APPS[2]: "l\n", self.SUMS: sums, "SoundTap-1.0.0.stu": "stu"}
        done, calls = self.upload(draft=False, have=have, built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn(f"release upload v1.0.0 {self.APPS[0]}\n", calls)
        self.assertEqual((self.release / self.APPS[1]).read_text(), "w\n")
        self.assertEqual(self.sums(), {self.APPS[1]: self.digest("w\n"), self.APPS[2]: self.digest("l\n"),
                                       self.APPS[0]: self.digest(f"{self.APPS[0]} bytes\n")})

    def test_a_replaced_app_gets_one_line(self) -> None:
        """Published, macOS deleted by hand after a bad build: the new one replaces its stale line."""
        sums = "".join(f"{self.digest('old ' + a)}  {a}\n" for a in self.APPS)
        have = {self.APPS[1]: "old " + self.APPS[1], self.APPS[2]: "old " + self.APPS[2], self.SUMS: sums}
        done, _ = self.upload(draft=False, have=have, built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.sums()[self.APPS[0]], self.digest(f"{self.APPS[0]} bytes\n"))
        self.assertEqual(self.sums()[self.APPS[1]], self.digest("old " + self.APPS[1]))

    def test_an_app_uploaded_without_its_line_gets_the_release_copys(self) -> None:
        """Published, an earlier upload stopped after an app but before the checksum file."""
        windows = self.digest("w\n")
        have = {self.APPS[0]: "uploaded\n", self.SUMS: f"{windows}  {self.APPS[1]}\n", self.APPS[1]: "w\n"}
        done, _ = self.upload(draft=False, have=have, built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual((self.release / self.APPS[0]).read_text(), "uploaded\n")
        self.assertEqual(self.sums()[self.APPS[0]], self.digest("uploaded\n"))
        self.assertEqual(set(self.sums()), set(self.APPS))

    def test_a_kept_app_gets_the_digest_of_the_releases_copy(self) -> None:
        """Published with an app whose line is stale (a run that failed before its checksum file)."""
        sums = f"{self.digest('older')}  {self.APPS[1]}\n"
        done, _ = self.upload(draft=False, have={self.APPS[1]: "newer", self.SUMS: sums}, built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual((self.release / self.APPS[1]).read_text(), "newer")
        self.assertEqual(self.sums()[self.APPS[1]], self.digest("newer"))
        done, calls = self.upload(draft=False, have={**dict.fromkeys(self.APPS, "x"), self.SUMS: sums},
                                  built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(self.sums(), dict.fromkeys(self.APPS, self.digest("x")))
        self.assertEqual(calls.count("release upload"), 1)

    def test_only_the_desktop_apps_go_in(self) -> None:
        """Any other file the build left, a speaker package above all, fails the upload before it starts."""
        for other in ("SoundTap-1.0.0.stu", "SoundTap-1.0.0.stu.sha256", "SoundTap-1.0.0-macos.dmg.sig",
                      "SoundTap-1.0.1-macos.dmg", "notes.txt", ".hidden",
                      "SoundTap-1.0.0-macos.dmg SoundTap-1.0.0-linux-amd64.deb"):
            with self.subTest(other=other):
                done, calls = self.upload(draft=True, have={"SoundTap-1.0.0.stu": "stu"}, built=[*self.APPS, other])
                self.assertNotEqual(done.returncode, 0)
                self.assertIn(f"{other} is not a desktop app of v1.0.0", done.stderr)
                self.assertNotIn("release upload", calls)
                self.assertEqual((self.release / "SoundTap-1.0.0.stu").read_text(), "stu")
        names = [f"SoundTap-1.0.0-{s}" for s in ("macos.dmg", "windows-x64-setup.exe", "windows-x64.msix",
                                                 "linux-x86_64.AppImage", "linux-amd64.deb")]
        done, _ = self.upload(draft=True, have={}, built=names)
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(set(self.sums()), set(names))
        workflow = (root / ".github/workflows/desktop.yml").read_text()
        for name in names:
            self.assertIn(name.replace("1.0.0", "$VERSION"), workflow)

    def test_a_draft_takes_only_apps_of_its_own_commit(self) -> None:
        """A draft of another commit than the run's (a dispatch from main's newest) is refused."""
        done, calls = self.upload(draft=True, have={self.APPS[0]: "old\n"}, built=list(self.APPS), target="deadbeef")
        self.assertNotEqual(done.returncode, 0)
        self.assertIn("the draft v1.0.0 is of deadbeef, these apps of c0ffee", done.stderr)
        self.assertNotIn("release upload", calls)
        self.assertEqual((self.release / self.APPS[0]).read_text(), "old\n")

    def test_a_published_release_with_every_app_is_left_alone(self) -> None:
        """Published with every app and its line already: nothing is uploaded."""
        sums = "".join(f"{self.digest('x')}  {a}\n" for a in self.APPS)
        done, calls = self.upload(draft=False, have={**dict.fromkeys(self.APPS, "x"), self.SUMS: sums},
                                  built=list(self.APPS))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertNotIn("release upload", calls)

    def test_nothing_built_fails(self) -> None:
        """Every system failed: the script says so and fails, it does not claim the apps are in."""
        done, calls = self.upload(draft=True, have={}, built=[])
        self.assertNotEqual(done.returncode, 0)
        self.assertIn("no apps were built", done.stderr)
        self.assertNotIn("release upload", calls)


def job_of(text: str, name: str) -> str:
    """One job of a workflow: the lines after its key, up to the next job's key or the end."""
    head = f"\n  {name}:\n"
    if head not in text:
        msg = f"the workflow has no job {name}"
        raise AssertionError(msg)
    return re.split(r"\n {0,2}(?=\S)", text.split(head, 1)[1], maxsplit=1)[0]


def permissions_of(job: str) -> list[str]:
    """Each permissions block of a job, its lines without their comments (zizmor asks for one per permission)."""
    return [re.sub(r" +#.*", "", block) for block in re.findall(r"\n    permissions:\n((?:      .*\n)+)", job)]


def jobs_of(text: str) -> dict[str, str]:
    """Every job of a workflow by name, in the file's order: each from its key to the next job's."""
    jobs = re.split(r"\n  (?=[a-z-]+:\n)", text.split("\njobs:\n", 1)[1])
    return {job.split(":", 1)[0].strip(): job for job in jobs}


def sign_steps() -> list[dict]:
    """Parse the steps of sign.yml's job, in the order Actions runs them.

    sign.yml is the one workflow that reads the release key (ADR 0140); its steps are run
    below with a stub sign-release.sh.
    """
    job = sign.split("\n    steps:\n", 1)[1]
    steps = []
    for chunk in re.split(r"\n      - ", "\n" + job)[1:]:
        step = {"env": {}}
        lines = chunk.splitlines()
        i = 0
        while i < len(lines):
            line = lines[i].strip() if i else lines[i]
            if line.startswith("name: "):
                step["name"] = line[6:]
            elif line.startswith("uses: "):
                step["uses"] = line[6:]
            elif line.startswith("if: "):
                step["if"] = line[4:]
            elif line == "env:":
                while i + 1 < len(lines) and lines[i + 1].startswith(" " * 10):
                    i += 1
                    key, value = lines[i].strip().split(": ", 1)
                    step["env"][key] = value
            elif line == "run: |":
                body = []
                while i + 1 < len(lines) and (lines[i + 1].startswith(" " * 10) or not lines[i + 1].strip()):
                    i += 1
                    body.append(lines[i])
                step["run"] = textwrap.dedent("\n".join(body)) + "\n"
            elif line.startswith("run: "):
                step["run"] = line[5:] + "\n"
            i += 1
        steps.append(step)
    return steps


KEY = "-----BEGIN ENCRYPTED PRIVATE KEY-----\nfixture key, not a key\n-----END ENCRYPTED PRIVATE KEY-----"
KEY_PHRASE = "fixture passphrase"


class JobOptions(TypedDict, total=False):
    """How run_job runs sign.yml's job; see run_job for each option."""

    ref: str
    publish: bool
    reports: bool
    fail: bool
    key: str


class SignWorkflowTest(unittest.TestCase):
    """sign.yml's shape, and its job's steps run with a stub sign-release.sh."""

    def test_shape(self) -> None:
        """sign.yml is dispatched or called, writes only releases, in the release environment, reading each secret once."""
        head, job = sign.split("\njobs:\n", 1)
        # Dispatched by hand, or called by release.yml for an alpha; inputs tag and publish.
        self.assertIn("  workflow_dispatch:\n", head)
        self.assertIn("  workflow_call:\n", head)
        self.assertEqual(head.count("      tag:\n"), 2)
        self.assertEqual(head.count("      publish:\n"), 2)
        self.assertEqual(head.count("        default: false\n"), 2)
        # Read-only by default; the one job writes releases and nothing else, and reads the
        # rescue bundle's attestations.
        self.assertIn("\npermissions:\n  contents: read\n", head)
        self.assertEqual(permissions_of(job), ["      contents: write\n      attestations: read\n"])
        # The key lives in the release environment, whose branch rule is main.
        self.assertIn("\n    environment: release\n", job)
        self.assertEqual(job.count("runs-on: ubuntu-24.04"), 1)
        self.assertNotIn("set -x", sign)
        self.assertNotIn("ACTIONS_STEP_DEBUG", sign)
        # The secrets are read once each, into one step's environment.
        self.assertEqual(sorted(re.findall(r"secrets\.(\w+)", sign)),
                         ["SOUNDTAP_RELEASE_KEY", "SOUNDTAP_RELEASE_KEY_PASSPHRASE"])

    def test_no_expression_in_a_script(self) -> None:
        """Inputs reach the shell through the environment, never spliced into its text."""
        for step in sign_steps():
            self.assertNotIn("${{", step.get("run", ""), step.get("name"))
            for value in step["env"].values():
                self.assertRegex(value, r"^\$\{\{ (inputs\.tag|inputs\.publish|github\.token|github\.repository|secrets\.\w+) \}\}$")

    def test_actions_are_pinned_by_commit(self) -> None:
        """Every action of every workflow is pinned by commit."""
        for path in (root / ".github/workflows").glob("*.yml"):
            for ref in re.findall(r"uses: (\S+)", path.read_text()):
                if not ref.startswith("./"):
                    self.assertRegex(ref, r"^[\w.-]+/[\w./-]+@[0-9a-f]{40}$", path.name)

    def test_order(self) -> None:
        """The steps run in order: the key is removed always, and publishing comes last, on request."""
        names = [step.get("name") or step["uses"].split("@")[0] for step in sign_steps()]
        self.assertEqual(names, [
            "Only main, only a release tag", "actions/checkout", "Hardware reports from the repository",
            "Release key into a private file", "Sign the draft", "Remove the release key",
            "Publish the signed draft"])
        steps = sign_steps()
        self.assertEqual(steps[5].get("if"), "always()")
        self.assertEqual(steps[6].get("if"), "inputs.publish")
        self.assertIn("persist-credentials: false", sign)

    def run_job(self, tag: str,
                **options: Unpack[JobOptions]) -> tuple[list[tuple[str, subprocess.CompletedProcess[str]]], str, Path]:
        """Run the job's steps as Actions would; return the step results, the stub's log and the runner's temporary directory.

        ref is the ref the job runs on, publish the publish input, reports whether the tag's
        reports are committed, fail whether the stub fails, and key the key secret.
        """
        ref = options.get("ref", "refs/heads/main")
        publish = options.get("publish", False)
        reports = options.get("reports", False)
        fail = options.get("fail", False)
        key = options.get("key", KEY)
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        tree, temp = tmp / "tree", tmp / "runner-temp"
        (tree / "tools/release").mkdir(parents=True)
        temp.mkdir()
        if reports:
            (tree / "releases" / tag).mkdir(parents=True)
        log = tmp / "log"
        stub = tree / "tools/release/sign-release.sh"
        stub.write_text(f"""#!/bin/sh
{{
	echo "args $*"
	if [ "$1" != --publish ]; then
		echo "file $SOUNDTAP_RELEASE_KEY_FILE"
		echo "mode $(stat -c %a "$SOUNDTAP_RELEASE_KEY_FILE" 2>/dev/null || stat -f %Lp "$SOUNDTAP_RELEASE_KEY_FILE")"
		echo "passin $SOUNDTAP_RELEASE_KEY_PASSIN"
		echo "publishing $SOUNDTAP_PUBLISHING"
		var=${{SOUNDTAP_RELEASE_KEY_PASSIN#env:}}
		eval "[ \\"\\${{$var}}\\" = '{KEY_PHRASE}' ]" && echo "passphrase reaches openssl"
		cmp -s "$SOUNDTAP_RELEASE_KEY_FILE" "$KEY_COPY" && echo "key intact"
	fi
}} >> {log}
exit {1 if fail else 0}
""")
        stub.chmod(0o755)
        (tmp / "key-copy").write_text(key + "\n")
        values = {"inputs.tag": tag, "inputs.publish": "true" if publish else "false", "github.token": "fixture-token",
                  "github.repository": "fixture/soundtap",
                  "secrets.SOUNDTAP_RELEASE_KEY": key,
                  "secrets.SOUNDTAP_RELEASE_KEY_PASSPHRASE": KEY_PHRASE}
        results, failed = [], False
        for step in sign_steps():
            condition = step.get("if", "success()")
            run = {"success()": not failed, "always()": True,
                   "inputs.publish": not failed and publish}[condition]
            if not run or "run" not in step:
                continue
            env = dict(os.environ, GITHUB_REF=ref, RUNNER_TEMP=str(temp), KEY_COPY=str(tmp / "key-copy"))
            for name, value in step["env"].items():
                env[name] = values[value[4:-3]]
            done = subprocess.run(["bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step["run"]],
                                  cwd=tree, env=env, text=True, capture_output=True, check=False)
            results.append((step["name"], done))
            failed = failed or done.returncode != 0
        return results, log.read_text() if log.exists() else "", temp

    def assert_no_secret_shown(self, results: list[tuple[str, subprocess.CompletedProcess[str]]]) -> None:
        """Check that no step's output shows the passphrase or the key."""
        for name, done in results:
            for secret in (KEY_PHRASE, "fixture key, not a key"):
                self.assertNotIn(secret, done.stdout + done.stderr, name)

    def test_an_alpha_is_signed_without_reports_and_the_key_removed(self) -> None:
        """An alpha or an app is signed without reports, the key reaching openssl intact and removed after."""
        for tag in ("v0.1.0-alpha.1",):
            with self.subTest(tag=tag):
                results, log, temp = self.run_job(tag)
                self.assertTrue(all(done.returncode == 0 for _, done in results), results)
                self.assertIn(f"args {tag}\n", log)
                self.assertIn(f"file {temp}/release-key.pem\n", log)
                self.assertIn("mode 600\n", log)
                self.assertIn("passin env:SOUNDTAP_RELEASE_KEY_PASSPHRASE\n", log)
                self.assertIn("passphrase reaches openssl\n", log)
                self.assertIn("key intact\n", log)
                self.assertNotIn("--publish", log)
                self.assertEqual(list(temp.iterdir()), [])
                self.assert_no_secret_shown(results)

    def test_a_core_release_is_signed_against_the_committed_reports(self) -> None:
        """A Core release is signed against the committed reports, an alpha's too when there are any."""
        results, log, temp = self.run_job("v0.1.0", reports=True)
        self.assertTrue(all(done.returncode == 0 for _, done in results), results)
        self.assertIn("args v0.1.0 releases/v0.1.0\n", log)
        self.assertEqual(list(temp.iterdir()), [])
        # An alpha's reports, when there are any, are checked as well.
        _, log, _ = self.run_job("v0.1.0-alpha.2", reports=True)
        self.assertIn("args v0.1.0-alpha.2 releases/v0.1.0-alpha.2\n", log)

    def test_a_core_release_without_reports_never_touches_the_key(self) -> None:
        """A Core release without committed reports never touches the key."""
        results, log, temp = self.run_job("v0.1.0")
        self.assertIn("no releases/v0.1.0 on main", results[-2][1].stderr)
        self.assertEqual(log, "")
        self.assertEqual(list(temp.iterdir()), [])

    def test_publish_comes_after_the_key_is_gone(self) -> None:
        """Publishing comes after the key is removed."""
        results, log, temp = self.run_job("v0.1.0-alpha.1", publish=True)
        self.assertTrue(all(done.returncode == 0 for _, done in results), results)
        self.assertEqual([name for name, _ in results][-2:], ["Remove the release key", "Publish the signed draft"])
        self.assertTrue(log.endswith("args --publish v0.1.0-alpha.1\n"), log)
        # The signing before it knows a publish follows: a .sig over other bytes is refused there.
        self.assertIn("publishing true\n", log)
        self.assertEqual(list(temp.iterdir()), [])

    def test_a_failed_signature_removes_the_key_and_publishes_nothing(self) -> None:
        """A failed signature still removes the key and publishes nothing."""
        results, log, temp = self.run_job("v0.1.0-alpha.1", publish=True, fail=True)
        self.assertNotEqual(results[-2][1].returncode, 0)
        self.assertEqual(results[-1][0], "Remove the release key")
        self.assertNotIn("--publish", log)
        self.assertEqual(list(temp.iterdir()), [])

    def test_only_main_and_only_release_tags(self) -> None:
        """Only main signs, and only a release tag, before the key is touched."""
        for tag, ref in (("v0.1.0-alpha.1", "refs/heads/feature"),
                         ("v0.1.0-alpha.1", "refs/tags/v0.1.0-alpha.1"),
                         ("v0.1.0-beta.1", "refs/heads/main"),
                         ("v0.1.0-alpha.0", "refs/heads/main"),
                         ("candidate-abc", "refs/heads/main"),
                         ("v0.1.0; echo pwned", "refs/heads/main"),
                         ("v0.1.0\nos-v0.2.0", "refs/heads/main"),
                         ("app-v0.1.0", "refs/heads/main"),
                         ("app-v$(id)", "refs/heads/main")):
            with self.subTest(tag=tag, ref=ref):
                results, log, temp = self.run_job(tag, ref=ref, reports=True)
                self.assertNotEqual(results[0][1].returncode, 0)
                self.assertEqual(log, "")
                self.assertEqual(list(temp.iterdir()), [])

    def test_an_empty_key_secret_is_refused(self) -> None:
        """An empty key secret is refused."""
        results, log, temp = self.run_job("v0.1.0-alpha.1", key="")
        self.assertIn("no SOUNDTAP_RELEASE_KEY", results[-2][1].stderr)
        self.assertEqual(log, "")
        self.assertEqual(list(temp.iterdir()), [])
