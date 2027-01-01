# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

SHELL := /bin/bash

ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))
BUILDROOT := $(ROOT)/buildroot
BUILDROOT_COMMIT := 6b6878cd7492cbe4aa0850b649a07599569022c0
# The pinned Buildroot is the LTS branch, 2025.02.21. A command-line <PKG>_VERSION overrides
# the package's .mk where we need a newer release than the LTS carries; each tarball hash is in
# os/board/common/patches/<package>/<package>.hash. Go stays on the release soundtapd is
# tested with (the LTS moved to 1.27). Drop an override once the LTS carries that version.
SOUNDTAP_GO_VERSION := 1.26.12
# Rust 1.96.1: librespot 0.8 needs 1.85 (edition 2024), the LTS has 1.82. mtd-utils 2.3.1: our
# mkfs.ubifs/ubiformat patches are against it.
# Buildroot checks a licence file against every hash file of the package, and 1.96.1's
# LICENSE-MIT differs from the LTS's, so legal-info reads only ours.
SOUNDTAP_PACKAGE_VERSIONS := RUST_BIN_VERSION=1.96.1 MTD_VERSION=2.3.1 \
	HOST_RUST_BIN_HASH_FILES=$(ROOT)/os/board/common/patches/rust-bin/rust-bin.hash
BUILDER_IMAGE := soundtap-builder:2026.05.1
DOCKER ?= docker
# The two inputs of a build that are not files of the tree (ADR 0011): every timestamp in
# the image is SOURCE_DATE_EPOCH, and SOUNDTAP_COMMIT is the commit it names. Both default to
# HEAD and can be set (`make os SOURCE_DATE_EPOCH=... SOUNDTAP_COMMIT=...`); outside a git
# checkout they must be, and require-build-ids refuses a build without them.
SOURCE_DATE_EPOCH ?= $(shell git -C "$(ROOT)" log -1 --format=%ct)
# The commit the image is built from, for /api/version.
SOUNDTAP_COMMIT ?= $(shell git -C "$(ROOT)" rev-parse HEAD)
HOST_OS := $(shell uname -s)

BR2_EXTERNAL ?= $(ROOT)/os
# Packages built side by side (BR2_PER_PACKAGE_DIRECTORIES in the defconfig). Each
# package still builds with its own -j (BR2_JLEVEL), so most of the gain is in the
# configure scripts and small packages that run one core at a time.
BR_JOBS ?= $(shell nproc)
BR2_DL_DIR ?= $(ROOT)/dl
BR2_CCACHE_DIR ?= $(ROOT)/.cache/buildroot-ccache
export BR2_EXTERNAL BR2_DL_DIR BR2_CCACHE_DIR

# The cross toolchain is built once per key by this Buildroot (soundtap_toolchain_defconfig)
# and kept under .cache, which the build host and CI keep between runs; soundtap_defconfig
# uses it as an external toolchain. The key is computed on the host, where git sees the tree;
# it covers our patches for the toolchain's own packages, which its defconfig applies.
TOOLCHAIN_PATCHES = $(sort $(wildcard $(addprefix $(ROOT)/os/board/common/patches/,$(addsuffix /*,gcc binutils musl linux-headers))))
SOUNDTAP_TOOLCHAIN_KEY ?= $(shell { git -C "$(ROOT)" rev-parse HEAD:buildroot; \
	cat "$(ROOT)/os/configs/soundtap_toolchain_defconfig" "$(ROOT)/os/container/Dockerfile.builder" $(TOOLCHAIN_PATCHES); } \
	| sha256sum | cut -c1-16)
SOUNDTAP_TOOLCHAIN = $(ROOT)/.cache/toolchain/$(SOUNDTAP_TOOLCHAIN_KEY)
TOOLCHAIN_OUTPUT := $(ROOT)/output/toolchain
export SOUNDTAP_TOOLCHAIN
export SOURCE_DATE_EPOCH SOUNDTAP_COMMIT

# One profile for every speaker (ADR 0011).
OUTPUT := $(ROOT)/output/os
IMAGES := $(OUTPUT)/images
BUILDROOT_MAKE = $(MAKE) -C "$(BUILDROOT)" O="$(OUTPUT)" BR2_EXTERNAL="$(BR2_EXTERNAL)" GO_VERSION=$(SOUNDTAP_GO_VERSION) \
	$(SOUNDTAP_PACKAGE_VERSIONS)
IN_BUILDER = $(DOCKER) run --rm \
	--user "$$(id -u):$$(id -g)" \
	--env HOME=/tmp \
	--env FORCE_UNSAFE_CONFIGURE=1 \
	--env SOURCE_DATE_EPOCH="$(SOURCE_DATE_EPOCH)" \
	--env SOUNDTAP_COMMIT="$(SOUNDTAP_COMMIT)" \
	--env SOUNDTAP_PROFILE="$(SOUNDTAP_PROFILE)" \
	--env SOUNDTAP_TOOLCHAIN_KEY="$(SOUNDTAP_TOOLCHAIN_KEY)" \
	--volume "$(ROOT):/work" \
	--workdir /work \
	"$(BUILDER_IMAGE)"

# The frontend is built here, in the app lane's Node, and Buildroot takes the result
# (ADR 0011). Pinned by digest: the bundle the image embeds must not change underneath a
# commit. npm ci checks every package against package-lock.json's SHA-512.
NODE_IMAGE := node:22.23.3-bookworm-slim@sha256:c3de60bf2f9dd0ac6370e6117950ff62d6e339527e7472301c9c78a017978392

EXTERNAL_TREE_FILES := .gitmodules os/Config.in os/external.desc os/external.mk \
	os/board/README.md os/configs/README.md os/package/Config.in

.DEFAULT_GOAL := all

.PHONY: all lint-license-hashes help demo os os-build toolchain-build stu legal-info legal-info-build sbom sbom-build spdx-schema source source-build configure image-check builder \
	require-build-ids repro-check repro-compare os-cves require-builder lint lint-fast lint-quick lint-shell lint-deadcode lint-python lint-c lint-rust lint-actions lint-dockerfiles lint-npm-licenses lint-go-licenses lint-go-vendor lint-image-pins lint-todo lint-reuse lint-buildroot web screenshots \
	check-package external-tree-check kernel-config-check test go-dist test-go test-go-386 test-go-race raop-check raop-check-airplay2 fuzz test-web test-e2e update-e2e-screens test-shell test-python test-firewall test-bco vuln dev

all: os

help:
	@printf '%s\n' \
		'SoundTap build interface' \
		'' \
		'  make / make os   Build SoundTap for every speaker, in Docker (output/os/images)' \
		'  make stu         Package it as the universal STU (dist/)' \
		'  make legal-info  License texts, sources and SBOM for a release (output/os)' \
		'  make sbom        Only the SBOM, after make os (output/os/sbom.cdx.json)' \
		'  make os-cves     Known CVEs of the OS packages in that SBOM (needs network)' \
		'  make repro-check Build twice from a clean tree and compare the images (hours)' \
		'  make web         Build the frontend that soundtapd embeds (output/web/dist)' \
		'  make demo        The web UI with speakers in the page, for the website (output/demo)' \
		'  make screenshots Remake the README screenshots from that frontend (docs/assets)' \
		'  make dev         soundtapd on a simulated speaker plus the UI with hot reload, no speaker' \
		'                   (MODEL=st10|st20|st300|wla; CONTRIBUTING.md, Develop without a speaker)' \
		'  make source      Download every source the build needs' \
		'  make lint        Validate the repository' \
		'  make test        Run every test that needs no speaker and no built image' \
		'  make test-go     Go: gofmt, both build targets, go vet, go test (app/)' \
		'  make test-go-race  Go: go test -race (app/)' \
		'  make test-web    Frontend: lint, format, typecheck, vitest, build' \
		'  make test-e2e    Frontend end to end: Playwright against the demo speaker (docs/tools)' \
		'  make update-e2e-screens  New reference shots for test-e2e'"'"'s screenshot comparison' \
		'  make test-shell  Python and shell tests in os/tests and recovery/tests: test-python, test-firewall' \
		'  make test-bco    C: the BCO app'"'"'s and WiLD core'"'"'s host tests, the first stage (bco/),' \
		'                   the recovery loader'"'"'s self-checks (recovery/loader)' \
		'                   Test map: docs/contributors/testing/README.md' \
		'  make vuln        Known vulnerabilities: govulncheck (Go), npm audit (UI) (needs network)' \
		'  make builder     Build the pinned Linux host environment'

builder:
	$(DOCKER) build --tag "$(BUILDER_IMAGE)" --file "$(ROOT)/os/container/Dockerfile.builder" "$(ROOT)/os/container"

require-builder:
	@$(DOCKER) image inspect "$(BUILDER_IMAGE)" >/dev/null 2>&1 || { \
		printf 'Builder image %s is missing; run `make builder` while online first.\n' "$(BUILDER_IMAGE)" >&2; \
		exit 2; \
	}

# alpha (the default: passwordless root SSH for bring-up) or production; ADR 0011.
SOUNDTAP_PROFILE ?= alpha

# Builds the toolchain unless this key's is already there. The SDK is prepared in place,
# moved to its key's directory and relocated there; the move is the commit, so a build
# cut short leaves no half toolchain behind. Its legal-info (gcc, binutils, musl and the
# kernel headers, with their sources) goes with it for legal-info-build.
toolchain-build:
	@if [ -x "$(SOUNDTAP_TOOLCHAIN)/sdk/bin/arm-buildroot-linux-musleabihf-gcc" ]; then \
		echo "toolchain $(SOUNDTAP_TOOLCHAIN_KEY) from the cache"; \
	else \
		rm -rf "$(TOOLCHAIN_OUTPUT)" "$(SOUNDTAP_TOOLCHAIN).new" && \
		$(MAKE) -C "$(BUILDROOT)" O="$(TOOLCHAIN_OUTPUT)" BR2_EXTERNAL="$(BR2_EXTERNAL)" soundtap_toolchain_defconfig && \
		$(MAKE) -C "$(BUILDROOT)" O="$(TOOLCHAIN_OUTPUT)" BR2_EXTERNAL="$(BR2_EXTERNAL)" prepare-sdk legal-info && \
		mkdir -p "$(SOUNDTAP_TOOLCHAIN).new" && \
		mv "$(TOOLCHAIN_OUTPUT)/host" "$(SOUNDTAP_TOOLCHAIN).new/sdk" && \
		mv "$(TOOLCHAIN_OUTPUT)/legal-info" "$(SOUNDTAP_TOOLCHAIN).new/legal-info" && \
		rm -rf "$(SOUNDTAP_TOOLCHAIN)" && mv "$(SOUNDTAP_TOOLCHAIN).new" "$(SOUNDTAP_TOOLCHAIN)" && \
		"$(SOUNDTAP_TOOLCHAIN)/sdk/relocate-sdk.sh" >/dev/null && \
		rm -rf "$(TOOLCHAIN_OUTPUT)" && echo "toolchain $(SOUNDTAP_TOOLCHAIN_KEY) built"; \
	fi

configure: toolchain-build
	@$(BUILDROOT_MAKE) soundtap_defconfig
	@case "$(SOUNDTAP_PROFILE)" in \
	alpha) ;; \
	production) \
		"$(BUILDROOT)/support/kconfig/merge_config.sh" -m -O "$(OUTPUT)" \
			"$(OUTPUT)/.config" "$(ROOT)/os/configs/production.fragment" && \
		$(BUILDROOT_MAKE) olddefconfig ;; \
	*) echo "SOUNDTAP_PROFILE must be alpha or production" >&2; exit 2 ;; \
	esac

source: builder
	$(IN_BUILDER) make source-build

source-build: configure
	@$(BUILDROOT_MAKE) source

# A copy of app/frontend, so npm ci's node_modules never lands in the source tree.
web:
	$(DOCKER) run --rm --user "$$(id -u):$$(id -g)" --env HOME=/tmp \
		--env npm_config_cache=/work/.cache/npm --env SOURCE_DATE_EPOCH="$(SOURCE_DATE_EPOCH)" \
		--volume "$(ROOT):/work" --workdir /tmp "$(NODE_IMAGE)" sh -euc '\
		cp -a /work/app/frontend /tmp/frontend && cd /tmp/frontend && rm -rf node_modules && \
		npm ci --ignore-scripts --no-audit --no-fund && \
		SOUNDTAP_WEB_OUT_DIR=/work/output/web/dist npm run build'

# The website's demo (docs/tools/build-demo.mjs): the same web UI with its speakers in the page.
# The site's build (mkdocs, docs/tools/root_pages.py) takes it from output/demo to /demo/.
demo: web
	$(DOCKER) run --rm --network none --user "$$(id -u):$$(id -g)" --volume "$(ROOT):/work" \
		"$(NODE_IMAGE)" node /work/docs/tools/build-demo.mjs /work/output/web/dist /work/output/demo

# The README screenshots and art in docs/assets, remade at every release (RELEASING.md,
# Steps): the web UI this tree builds, served with a fake speaker and photographed in a
# pinned Chromium (docs/tools). docs/assets/screenshots.source records the UI and tools it
# was made from; release.yml and dry-run.sh refuse a commit whose UI differs. Playwright's
# npm package comes from the network.
PLAYWRIGHT_IMAGE := mcr.microsoft.com/playwright:v1.64.1-noble@sha256:2f05f8a734509a7b3f26a912639488ee08f58a7b292d14d62271bcff9038768f
# 1.64.1 of v1.64.1-noble@sha256:…: the npm package the in-container scripts install.
PLAYWRIGHT_VERSION := $(patsubst v%,%,$(firstword $(subst -, ,$(word 2,$(subst :, ,$(PLAYWRIGHT_IMAGE))))))
SCREENSHOTS_RUN = $(DOCKER) run --rm --init --ipc=host --user "$$(id -u):$$(id -g)" --env HOME=/tmp \
	--env PLAYWRIGHT_VERSION=$(PLAYWRIGHT_VERSION) \
	--volume "$(ROOT)/docs/tools:/tools:ro" --volume "$(ROOT)/output/web/dist:/dist:ro" \
	--volume "$(ROOT)/output/screenshots:/shots" --volume "$(ROOT)/docs/assets:/out" \
	"$(PLAYWRIGHT_IMAGE)" sh /tools/in-container.sh
screenshots:
	@python3 "$(ROOT)/tools/release/screenshots.py" ready
	$(MAKE) web
	rm -rf "$(ROOT)/output/screenshots" && mkdir -p "$(ROOT)/output/screenshots"
	$(SCREENSHOTS_RUN) shoot.mjs
	$(SCREENSHOTS_RUN) compose.mjs
	@python3 "$(ROOT)/tools/release/screenshots.py" record

# The end-to-end tests (app/frontend/e2e): the web UI this tree builds (`make web`) in the
# screenshots' pinned Chromium, against the demo speaker in docs/tools: Wi-Fi setup, the
# speaker going away and coming back, switching speakers, a volume slider, and every screen
# compared pixel for pixel with its reference shot (visual.spec.mjs, ADR 0141).
# @playwright/test comes from the network, at the image's version. E2E_PART, from the
# environment, runs one part of them (e2e/in-container.sh), as CI's four e2e jobs do. What Playwright keeps
# of a failed test, the actual and the diff image of a shot among it, lands in output/e2e-results.
test-e2e: web
	@rm -rf "$(ROOT)/output/e2e-results" && mkdir -p "$(ROOT)/output/e2e-results"
	$(DOCKER) run --rm --init --ipc=host --user "$$(id -u):$$(id -g)" --env HOME=/tmp \
		--env npm_config_update_notifier=false --env E2E_PART --env PLAYWRIGHT_VERSION=$(PLAYWRIGHT_VERSION) \
		--volume "$(ROOT)/app/frontend/e2e:/e2e:ro" --volume "$(ROOT)/docs/tools:/tools:ro" \
		--volume "$(ROOT)/output/web/dist:/dist:ro" --volume "$(ROOT)/output/e2e-results:/results" \
		"$(PLAYWRIGHT_IMAGE)" sh /e2e/in-container.sh

# New reference shots for that comparison, after a change that is meant to show: the web UI
# this tree builds, in the same image, into app/frontend/e2e/screenshots.
update-e2e-screens: web
	$(DOCKER) run --rm --init --ipc=host --user "$$(id -u):$$(id -g)" --env HOME=/tmp \
		--env npm_config_update_notifier=false --env UPDATE_SCREENS=1 \
		--env PLAYWRIGHT_VERSION=$(PLAYWRIGHT_VERSION) \
		--volume "$(ROOT)/app/frontend/e2e:/e2e" --volume "$(ROOT)/docs/tools:/tools:ro" \
		--volume "$(ROOT)/output/web/dist:/dist:ro" "$(PLAYWRIGHT_IMAGE)" sh /e2e/in-container.sh

# The developer loop (CONTRIBUTING.md): soundtapd -dev on the simulated speaker at
# 127.0.0.1:8080, home in output/dev-home, and Vite with hot reload at localhost:5173. The
# host's Go and Node when they are new enough, else the pinned images below. No audio, no
# hardware, nothing announced on the LAN. Ctrl-C stops both.
dev:
	@MODEL="$(MODEL)" GO_IMAGE="$(GO_IMAGE)" NODE_IMAGE="$(NODE_IMAGE)" DOCKER="$(DOCKER)" "$(ROOT)/tools/dev/dev.sh"

# Without these, mkimage and the rootfs fall back to the clock and the image to no commit.
require-build-ids:
	@case "$(SOURCE_DATE_EPOCH)" in ''|*[!0-9]*) \
		echo "SOURCE_DATE_EPOCH must be seconds since 1970 (got '$(SOURCE_DATE_EPOCH)'); outside git, set it" >&2; \
		exit 2 ;; esac
	@test -n "$(SOUNDTAP_COMMIT)" || { echo "SOUNDTAP_COMMIT is empty; outside git, set it" >&2; exit 2; }

os: require-build-ids builder web
	$(IN_BUILDER) make os-build

# One image for every speaker; os/board/image/README.md.
os-build: require-build-ids configure
	@"$(ROOT)/os/board/rootfs/prepare-linux.sh" "$(ROOT)" "$(OUTPUT)" prepare
	@$(BUILDROOT_MAKE) -j$(BR_JOBS)
	@$(MAKE) image-check
	@"$(ROOT)/os/board/rootfs/prepare-linux.sh" "$(ROOT)" "$(OUTPUT)" record

# Reproducibility (ADR 0011): two builds of this tree, each from an empty output/os, with the
# same SOURCE_DATE_EPOCH and SOUNDTAP_COMMIT, must give the same SHA256SUMS and STU. Takes two
# full builds. REPRO_FRESH_CCACHE=1 gives the second build an empty compiler cache, so a
# cached object cannot hide a compiler that differs. Saved under output/repro/{a,b}.
repro-check: require-build-ids
	@SOURCE_DATE_EPOCH="$(SOURCE_DATE_EPOCH)" SOUNDTAP_COMMIT="$(SOUNDTAP_COMMIT)" \
		sh "$(ROOT)/os/support/repro-check.sh" "$(ROOT)"

# Two builds saved elsewhere: make repro-compare A=dir B=dir (repro_compare.py save).
repro-compare:
	@python3 "$(ROOT)/os/support/repro_compare.py" compare "$(A)" "$(B)"

# What a release owes its users besides the image (GPL and friends): every package's
# license texts and exact source, and a CycloneDX SBOM. Run after `make os`.
legal-info: builder
	$(IN_BUILDER) make legal-info-build

legal-info-build: configure
	@$(BUILDROOT_MAKE) legal-info
	@rm -rf "$(OUTPUT)/legal-info/toolchain" && cp -a "$(SOUNDTAP_TOOLCHAIN)/legal-info" "$(OUTPUT)/legal-info/toolchain"
	@cd "$(OUTPUT)/legal-info" && for d in host-sources/soundtap-bco-app-*/soundtap-inputs/bco/wild/fw/src \
		host-sources/soundtap-bootloaders-*/soundtap-inputs/os/bootloader/uboot \
		sources/linux-*/soundtap-inputs/os/drivers \
		sources/soundtapd-*/soundtap-inputs/app/cmd/soundtapd \
		sources/soundtapd-*/soundtap-inputs/app/frontend/src \
		sources/soundtap-runtime-*/soundtap-inputs/os/overlay \
		sources/soundtap-aic3256-loader-*/soundtap-inputs/os/drivers; do \
		test -d $$d || { echo "legal-info lacks $$d" >&2; exit 1; }; done
	@# NOTICE.md names every target package; this project's own ones are covered there by path.
	@cut -d, -f1 "$(OUTPUT)/legal-info/manifest.csv" | tr -d '"' | sed 1d \
		| grep -v -x -e 'soundtapd' -e 'soundtap-runtime' -e 'soundtap-aic3256-loader' -e 'skeleton.*' -e 'toolchain.*' \
		| while read -r p; do grep -q "^| $$p |" NOTICE.md || { echo "NOTICE.md lacks $$p" >&2; exit 1; }; done
	@$(MAKE) --no-print-directory sbom-build

# The SBOM alone, from the configured tree, for `make os-cves` on every build: legal-info also
# copies every source, which only a release needs.
sbom: builder
	$(IN_BUILDER) make sbom-build

# The image takes the C library from the external toolchain, whose package names no version
# or CPE, so the SBOM would leave musl out of `make os-cves`. The toolchain's own configuration
# has Buildroot's musl package, with its version, CPE, patches and ignored CVEs: its entry goes
# into the image's show-info before the SBOM is written.
TOOLCHAIN_INFO := $(ROOT)/output/toolchain-info
sbom-build: configure spdx-schema
	@$(BUILDROOT_MAKE) -s --no-print-directory show-info >"$(OUTPUT)/show-info.json"
	@$(MAKE) -s -C "$(BUILDROOT)" O="$(TOOLCHAIN_INFO)" BR2_EXTERNAL="$(BR2_EXTERNAL)" soundtap_toolchain_defconfig >/dev/null
	@$(MAKE) -s -C "$(BUILDROOT)" O="$(TOOLCHAIN_INFO)" BR2_EXTERNAL="$(BR2_EXTERNAL)" --no-print-directory show-info \
		>"$(TOOLCHAIN_INFO)/show-info.json"
	@python3 -c 'import json, sys; i, t = (json.load(open(p)) for p in sys.argv[1:]); i["musl"] = dict(t["musl"], dependencies=[]); json.dump(i, open(sys.argv[1], "w"))' \
		"$(OUTPUT)/show-info.json" "$(TOOLCHAIN_INFO)/show-info.json"
	@"$(BUILDROOT)/utils/generate-cyclonedx" --cdx-version $(CDX_VERSION) -i "$(OUTPUT)/show-info.json" >"$(OUTPUT)/sbom.cdx.json.part"
	@mv "$(OUTPUT)/sbom.cdx.json.part" "$(OUTPUT)/sbom.cdx.json"

# generate-cyclonedx names the SPDX licences by the CycloneDX schema's list. It downloads that
# once into $(BR2_DL_DIR)/cyclonedx and reads it from there, with no retry: two Builds failed on
# a 503 from GitHub. So it is fetched here first, with pauses of 20 and 40 s between three
# tries, and checked against its hash. Build runs it before compiling, so an outage fails early;
# the download cache keeps it only from its next new key on. CDX_VERSION is generate-cyclonedx's
# default at the pinned Buildroot: when a Buildroot bump moves that default, move it and the
# hash with it.
CDX_VERSION := 1.6.2
SPDX_SCHEMA := $(BR2_DL_DIR)/cyclonedx/spdx-$(CDX_VERSION).schema.json
SPDX_SCHEMA_URL ?= https://raw.githubusercontent.com/CycloneDX/specification/$(CDX_VERSION)/schema/spdx.schema.json
SPDX_SCHEMA_SHA256 := c41917196639055e9f9670811bac23ef777732144f3ff5a2f39686f61580dbe6
spdx-schema:
	@mkdir -p "$(dir $(SPDX_SCHEMA))"
	@echo "$(SPDX_SCHEMA_SHA256)  $(SPDX_SCHEMA)" | sha256sum -c --status 2>/dev/null || \
	for pause in 20 40 end; do \
		if wget -nv --tries=1 --timeout=30 -O "$(SPDX_SCHEMA).part" "$(SPDX_SCHEMA_URL)"; then \
			echo "$(SPDX_SCHEMA_SHA256)  $(SPDX_SCHEMA).part" | sha256sum -c --status && \
			mv "$(SPDX_SCHEMA).part" "$(SPDX_SCHEMA)" && exit 0; \
			rm -f "$(SPDX_SCHEMA).part"; \
			echo "SPDX schema from $(SPDX_SCHEMA_URL) does not match SPDX_SCHEMA_SHA256" >&2; exit 1; \
		fi; \
		rm -f "$(SPDX_SCHEMA).part"; \
		[ $$pause != end ] || { echo "no SPDX schema from $(SPDX_SCHEMA_URL) in three tries" >&2; exit 1; }; \
		echo "SPDX schema: try again in $$pause s" >&2; sleep $$pause; \
	done

# The SBOM's packages against NVD; fails on an open CVE scoring 7.0 or more.
# SBOM= takes another one, such as a release candidate's SoundTap-X.Y.Z.cdx.json.
SBOM ?= $(OUTPUT)/sbom.cdx.json
os-cves:
	@$(DOCKER) run --rm --env NVD_API_KEY --env NVD_OUTAGE_WARNS -v "$(ROOT)/tools/release:/r:ro" -v "$(abspath $(SBOM)):/sbom.json:ro" \
		$(PYTHON_IMAGE) python3 -I /r/os_cves.py /sbom.json

# The universal package from the image, through the packager and its install dry runs.
stu:
	SOUNDTAP_RHINO_KERNEL="$(IMAGES)/uImage-st10" \
	SOUNDTAP_RHINO_ROOTFS="$(IMAGES)/rootfs.ubi" \
	SOUNDTAP_SPOTTY_KERNEL="$(IMAGES)/uImage-st20" \
	SOUNDTAP_BOOT_MLO="$(IMAGES)/spl/MLO" \
	SOUNDTAP_BOOT_UBOOT="$(IMAGES)/uboot/u-boot.img" \
	SOUNDTAP_STU_OUT="$(ROOT)/dist/Update-soundtap-buildroot.stu" \
	sh "$(ROOT)/os/installer/build-universal-stu.sh"

image-check:
	@cd "$(IMAGES)" && sha256sum -c SHA256SUMS
	@python3 "$(ROOT)/os/support/kernel_size_check.py" "$(IMAGES)/uImage-st10" "$(IMAGES)/uImage-st20"
	@python3 "$(ROOT)/os/support/kernel_config_check.py" "$(IMAGES)/kernel.config"
	@python3 "$(ROOT)/os/support/ignore_cves.py" --kernel-config "$(IMAGES)/kernel.config" --buildroot-config "$(OUTPUT)/.config"
	@python3 "$(ROOT)/os/support/rootfs_check.py" --profile "$(SOUNDTAP_PROFILE)" --accounts "$(IMAGES)/rootfs-tree" "$(OUTPUT)/target"
	@python3 "$(ROOT)/os/support/dtb_stock_pads.py" "$(OUTPUT)/target/boot"
	@python3 "$(ROOT)/os/support/tool_commands.py" "$(OUTPUT)/target"
	@python3 "$(ROOT)/os/support/check_provenance.py" --rootfs "$(OUTPUT)/target"

LINT_FAST := lint-shell lint-go lint-deadcode lint-python lint-c lint-rust lint-actions lint-dockerfiles lint-npm-licenses lint-go-licenses lint-go-vendor lint-license-hashes lint-image-pins lint-todo lint-reuse kernel-config-check
lint: $(LINT_FAST) external-tree-check

# Everything lint runs except the checks that need the Buildroot submodule, so a fresh
# worktree can run it before a merge.
lint-fast: $(LINT_FAST)

# make lint in three: its two slow checks apart, and all the others. CI runs each as a job of
# its own, so its lint takes as long as cppcheck, not the sum (test_ci_entry.py holds the
# three to lint's list).
LINT_SLOW := lint-c lint-rust
lint-quick: $(filter-out $(LINT_SLOW),$(LINT_FAST)) external-tree-check

kernel-config-check:
	@python3 "$(ROOT)/os/support/kernel_config_check.py" --fragment "$(ROOT)/os/board/image/linux.fragment"

# The tests that need no speaker and no built image. tools/ci/run-ci.sh runs each as one CI
# step (docs/contributors/testing/README.md); CI's jobs call the same script. Images are overridable for a
# machine that lacks the pinned ones.
GO_IMAGE := golang:$(SOUNDTAP_GO_VERSION)-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff
GOVULNCHECK_VERSION := v1.9.0
test: test-go test-go-race test-web test-e2e test-shell test-bco

# The whole repository is mounted: Go tests read fixtures outside app/. The embedded UI
# needs one file in dist to compile; the real one comes from `make web`. test-go prints each
# package's statement coverage (-cover) for the log; nothing gates on the figure.
# internal/childproc runs a second time without cgo, as soundtapd is built: its tests of the
# calls that reach every thread (capabilities, the seccomp filter, ExecAs) skip in a test binary
# that links cgo, and CHILDPROC_MUST_RUN makes a skip there a failure. -v: the log names each test that ran.
GO_RUN = docker run --rm -e GOFLAGS=-buildvcs=false -v "$(ROOT):/w" -w /w/app -v soundtap-gomod:/go/pkg/mod -v soundtap-gocache:/root/.cache $(GO_IMAGE)
go-dist:
	@mkdir -p "$(ROOT)/app/internal/web/dist" && touch "$(ROOT)/app/internal/web/dist/.keep"

test-go: go-dist
	@$(GO_RUN) sh -c 'unformatted=$$(gofmt -l ./cmd ./internal ./oled) && \
		{ test -z "$$unformatted" || { echo "gofmt needed: $$unformatted"; exit 1; }; } && \
		GOOS=linux GOARCH=arm GOARM=7 go build ./... && GOOS=darwin GOARCH=arm64 go build ./... && \
		go vet -tags integration ./... && go test -tags integration -shuffle=on -cover -timeout 300s ./... && \
		CGO_ENABLED=0 CHILDPROC_MUST_RUN=1 go test -v -shuffle=on -timeout 300s ./internal/childproc'

# The tests once more as 32-bit code, as the speaker's ARMv7 is: an int or a pointer of 32 bits,
# and 64-bit atomics that must be aligned by hand, fail here and never on a 64-bit runner. 386
# runs on the runner itself, where arm would need an emulator.
test-go-386: go-dist
	@$(GO_RUN) sh -c 'GOARCH=386 go test -tags integration -shuffle=on -timeout 300s ./...'

# internal/web alone needs 130-290 s under -race on a shared runner.
test-go-race: go-dist
	@$(GO_RUN) go test -race -shuffle=on -timeout 600s ./...

# The AirPlay sender against a classic or an AirPlay 2 shairport-sync
# (tools/dev/raop-receiver/check.sh), with the raop test binary built here, static, for the
# container.
raop-check raop-check-airplay2:
	@mkdir -p "$(ROOT)/.cache"
	@$(GO_RUN) env CGO_ENABLED=0 go test -c -o /w/.cache/raop.test ./internal/raop
	@"$(ROOT)/tools/dev/raop-receiver/check.sh" "$(ROOT)/.cache/raop.test" \
		$(if $(filter raop-check-airplay2,$@),airplay2)

# One Go fuzz target for a while, as .github/workflows/fuzz.yml runs each:
#   make fuzz FUZZ="./internal/stu FuzzScan" FUZZTIME=7m
# What the search kept is then run once more as 32-bit code: the speaker's int is 32 bits,
# the build host's 64 (an x86 host: an ARM one cannot run that code). An input that fails
# stays in the package's testdata/fuzz; when the 32-bit run fails, all it ran stay, as found-*.
FUZZTIME ?= 7m
fuzz: go-dist
	@$(GO_RUN) sh -euc 'set -- $(FUZZ); [ $$# = 2 ] || { echo "make fuzz FUZZ=\"./internal/<pkg> FuzzX\""; exit 2; }; \
		go test -run "^\$$" -fuzz "^$$2\$$" -fuzztime $(FUZZTIME) -timeout 30m "$$1"; \
		found="$$(go env GOCACHE)/fuzz/$$(go list "$$1")/$$2"; kept="$$1/testdata/fuzz/$$2"; \
		if [ -d "$$found" ]; then mkdir -p "$$kept"; \
			for input in "$$found"/*; do [ -e "$$input" ] || continue; cp "$$input" "$$kept/found-$${input##*/}"; done; fi; \
		GOARCH=386 go test -run "^$$2\$$" "$$1"; \
		rm -f "$$kept"/found-*; rmdir -p "$$kept" 2>/dev/null || true'

# In a copy of app/frontend, as `make web` does, so node_modules never lands in the tree.
# typecheck regenerates the API types from ../internal/web/openapi.json, so that comes along.
# build:desktop is the desktop app's bundle (Tauri's beforeBuildCommand), into /tmp/desktop/dist:
# Desktop itself runs only when desktop files change, and this builds the rest of the web UI's
# changes into it on every push.
test-web:
	@$(DOCKER) run --rm --user "$$(id -u):$$(id -g)" --env HOME=/tmp --env npm_config_cache=/work/.cache/npm \
		--env npm_config_update_notifier=false --volume "$(ROOT):/work" --workdir /tmp "$(NODE_IMAGE)" sh -euc '\
		cp -a /work/app/frontend /tmp/frontend && cd /tmp/frontend && rm -rf node_modules && \
		mkdir -p /tmp/internal/web && cp /work/app/internal/web/openapi.json /tmp/internal/web/ && \
		npm ci --ignore-scripts --no-audit --no-fund && npx eslint . && npm run format:check && \
		npm run typecheck && npm run typecheck:app && \
		npm run typecheck:desktop && npm test && npm run build && npm run build:desktop'

test-shell: test-python test-firewall

# unittest finds each test_*.py under os/tests and recovery/tests, and tools/ci/python_tests.py runs their test
# classes side by side, one process each, a CPU each. The Go image because it already carries
# python3, git and cc, which the tests call, plus jq for the workflow scripts the tests run as
# on the runner, and busybox, whose ash (the speaker's shell) runs the init script's tests; the
# git directory is mounted so a worktree works. CI is passed on, so a test that needs jq or
# busybox fails there instead of skipping. --init reaps the stubs a test leaves behind,
# or they keep the captured pipes open. First the installer's fuzz harness is compiled as far
# as its syntax: only the Fuzz workflow builds it, weekly and by hand, and it includes installer.c whole.
test-python:
	@printf 'FROM %s\nRUN apt-get update && apt-get install -y --no-install-recommends jq busybox && rm -rf /var/lib/apt/lists/*\n' \
		"$(GO_IMAGE)" | $(DOCKER) build -q -t soundtap-python-tests - >/dev/null
	@docker run --rm --init --user "$$(id -u):$$(id -g)" --env HOME=/tmp -v "$(ROOT):$(ROOT)" -v "$(GIT_COMMON):$(GIT_COMMON):ro" \
		-e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' -e CI \
		-w "$(ROOT)" soundtap-python-tests sh -euc 'cc -fsyntax-only os/tests/installer/fuzz/installer_fuzz.c; \
		exec python3 -B tools/ci/python_tests.py'

# The production input filter, loaded in a network namespace (hence --privileged): the setup
# AP's DHCP and DNS must pass, a closed port must not, and SSDP only from the speaker's own
# subnet. A static read of firewall.nft cannot show what the kernel actually accepts.
test-firewall:
	@docker run --rm --privileged -v "$(ROOT):/w" $(ALPINE_IMAGE) sh /w/os/tests/wifi/firewall_setup_ap_test.sh

# The BCO (ADR 0031): every bco/app/tests/*_test.c and every bco/wild/fw/tests/*_test.c (our
# WiLD core, under ASan and UBSan, with its air-frame fuzz), then our first stage built with the
# pinned arm-none-eabi toolchain and run under Unicorn, which must bring up the clock and the
# SDRAM exactly as bco/app/first-init-trace.json records. No QEMU, no Bose bytes, no hardware.
test-bco:
	@sh "$(ROOT)/bco/app/tests/run-all.sh"
	@sh "$(ROOT)/bco/wild/fw/tests/run-all.sh"
	@$(DOCKER) build -q -t soundtap-bco-toolchain "$(ROOT)/bco/app" >/dev/null
	@$(DOCKER) run --rm --user "$$(id -u):$$(id -g)" -v "$(ROOT)/bco/app:/src:ro" soundtap-bco-toolchain sh -euc '\
		flags="-mcpu=arm926ej-s -marm -Os -ffreestanding -fno-unwind-tables -fno-asynchronous-unwind-tables -nostdlib" && \
		arm-none-eabi-gcc $$flags -Wl,-T,/src/first.ld /src/src/start.S /src/src/first.c -o /tmp/first.elf && \
		arm-none-eabi-objcopy -O binary /tmp/first.elf /tmp/first.bin && \
		python3 /src/check-first-init.py /tmp/first.bin'
	@$(DOCKER) build -q -t soundtap-rom-usb-loader:bookworm -f "$(ROOT)/recovery/loader/Dockerfile.loader" \
		"$(ROOT)/recovery/loader" >/dev/null
	@$(DOCKER) run --rm -v "$(ROOT)/recovery/loader:/src:ro" soundtap-rom-usb-loader:bookworm \
		sh -euc 'cp -a /src /tmp/l && make -C /tmp/l clean test'

# Known vulnerabilities in what ships, against today's databases, so a commit that passed
# yesterday can fail today: govulncheck reports the vulnerable code soundtapd actually calls,
# npm audit the UI's runtime dependencies (build tools such as vite never reach a speaker).
vuln: go-dist
	@$(GO_RUN) go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@$(DOCKER) run --rm --user "$$(id -u):$$(id -g)" --env HOME=/tmp --env npm_config_cache=/tmp/npm \
		--env npm_config_update_notifier=false --volume "$(ROOT)/app/frontend:/src:ro" --workdir /tmp "$(NODE_IMAGE)" sh -euc '\
		cp /src/package.json /src/package-lock.json /tmp/ && npm audit --omit=dev --audit-level=high'

# Lint tools run in containers, pinned: the runners have neither installed.
SHELLCHECK_IMAGE := koalaman/shellcheck:v0.11.0@sha256:bb596a0d169b85ddd81d8b6d3a2ff6d5baf5fca10b97f575ebc647c3dff62b3d
PYTHON_IMAGE := python:3.12-slim@sha256:5e2bdb1b0d542d5039cffb8181c65930093949194a65c365dfb1b0fe13a4fa5b
GOLANGCI_IMAGE := golangci/golangci-lint:v2.15.0@sha256:fbfcfd12a6f8d7f1b97b3362ca80fc2a244d46863148c73cb88e7793af96c481
GIT_COMMON = $(shell git -C "$(ROOT)" rev-parse --path-format=absolute --git-common-dir)
RUFF_VERSION := 0.13.3
ZIZMOR_VERSION := 1.32.0
ALPINE_IMAGE := alpine:3.20@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc
CPPCHECK_VERSION := 2.14.0-r0
ACTIONLINT_IMAGE := rhysd/actionlint:1.7.7@sha256:887a259a5a534f3c4f36cb02dca341673c6089431057242cdc931e9f133147e9
HADOLINT_IMAGE := hadolint/hadolint:v2.12.0@sha256:30a8fd2e785ab6176eed53f74769e04f125afb2f74a6c52aef7d463583b6d45e
REUSE_IMAGE := fsfe/reuse:6.3.0@sha256:2748d04c2adeb747c9a44831bc99a9cbfd7bf7ff6fc371a4b63204944e3e47b6

# A syntax error in os/overlay/etc/init.d/soundtap does not fail a build -- it ends the
# boot, on the speaker, with no console. That has happened; it should not need to happen
# twice. tools/ci/shell_scripts.py lists every tracked shell script (*.sh, plus any
# file with a sh shebang: /init, init.d and udhcpc hooks carry no extension), NUL-separated.
# bash -n runs in the pinned Go image, so a macOS host's bash 3.2 does not judge the scripts.
SHELL_SCRIPTS = python3 "$(ROOT)/tools/ci/shell_scripts.py" "$(ROOT)"

lint-shell:
	@$(SHELL_SCRIPTS) | docker run --rm -i -v "$(ROOT):/w:ro" -w /w $(GO_IMAGE) xargs -0 -n1 bash -n
	@# The speaker runs these under BusyBox ash, so shellcheck reads each by its shebang
	@# (sh = POSIX, which catches bashisms bash -n lets through). Every check is on, the
	@# optional ones too, down to style; it follows sourced files (-x) next to the script.
	@# SC1007 is the deliberate `CDPATH= cd` idiom; any other exception is an inline
	@# directive with its reason. gcc format: the image has no locale to print the
	@# scripts' non-ASCII comments in.
	@$(SHELL_SCRIPTS) | xargs -0 docker run --rm -v "$(ROOT):/mnt" -w /mnt \
		$(SHELLCHECK_IMAGE) -S style --enable=all -x -P SCRIPTDIR -e SC1007 -f gcc
	@# The init script's modules (os/overlay/opt/soundtap/init) use globals only the script
	@# assigns, so both read them in place, as the one script the boot runs, and each finding
	@# is named by its module's own file and line (os/support/init_source.py). pipefail: a
	@# module that will not expand, or a shellcheck that dies printing nothing, fails too.
	@set -o pipefail; python3 "$(ROOT)/os/support/init_source.py" "$(ROOT)/os/overlay" | docker run --rm -i $(GO_IMAGE) bash -n
	@set -o pipefail; python3 "$(ROOT)/os/support/init_source.py" "$(ROOT)/os/overlay" \
		| docker run --rm -i -v "$(ROOT):/mnt" -w /mnt/os/overlay/etc/init.d \
			$(SHELLCHECK_IMAGE) -S style --enable=all -x -P SCRIPTDIR -e SC1007 -f gcc - \
		| python3 "$(ROOT)/os/support/init_source.py" --where "$(ROOT)/os/overlay"

# lint-go judges the whole Go module with every linter of app/.golangci.yml, not only what
# changed, for linux and again for darwin/arm64, which -dev and the off-Linux stubs build
# for; the darwin run's issues follow its own heading in the log. The repository sits at
# its own path so the config's paths resolve as on the host.
lint-go:
	@mkdir -p "$(ROOT)/app/internal/web/dist" && touch "$(ROOT)/app/internal/web/dist/.lint"
	@status=0; docker run --rm -v "$(ROOT):$(ROOT)" -w "$(ROOT)/app" \
		-v soundtap-gomod:/go/pkg/mod -v soundtap-golangci-cache:/root/.cache \
		$(GOLANGCI_IMAGE) sh -c 'golangci-lint run ./...; s=$$?; \
			echo "== darwin/arm64"; GOOS=darwin GOARCH=arm64 golangci-lint run ./... || s=1; exit $$s' \
		|| status=$$?; \
		rm -f "$(ROOT)/app/internal/web/dist/.lint"; exit $$status

# Production Go that no main package reaches, on linux/arm and on darwin/arm64 (-dev), fails:
# code that only tests call gives false coverage. The test-helper packages are left out, and
# DEADCODE_KEEP names the test oracles kept on purpose (tables a test holds another list to).
# A name there that deadcode no longer reports fails too, so the list stays exact. The recipe
# installs deadcode on each run, so it needs network; Go's checksum database pins the module.
DEADCODE_VERSION := v0.54.0
DEADCODE_KEEP := internal/counters.Reset internal/hw.KeypadLines internal/hw/model.ForVariant \
	internal/install.PackageModule internal/lpm.Choice.Keep internal/panel.Untranslated internal/release.Sign \
	internal/web/apierror.Codes oled.PanelLines oled/screen.Has oled/screen.TitleLines
lint-deadcode: go-dist
	@$(GO_RUN) sh -euc 'go install golang.org/x/tools/cmd/deadcode@$(DEADCODE_VERSION); export LC_ALL=C; \
		for t in linux/arm darwin/arm64; do \
			GOOS=$${t%/*} GOARCH=$${t#*/} /go/bin/deadcode ./... >/tmp/raw; sort /tmp/raw >/tmp/$${t%/*}; done; \
		comm -12 /tmp/linux /tmp/darwin | sed -E "s|/[^/]+\.go:[0-9]+:[0-9]+: unreachable func: |.|" \
			| grep -vE "^internal/(dbustest|flash/flashtest|testexec|ubootenv/ubootenvtest|wpactrl/wpactrltest)\." \
			| sort >/tmp/dead || true; \
		printf "%s\n" $(DEADCODE_KEEP) | sort >/tmp/keep; \
		comm -23 /tmp/dead /tmp/keep | sed "s/^/no main package reaches /" >/tmp/out; \
		comm -13 /tmp/dead /tmp/keep | sed "s/^/DEADCODE_KEEP lists a function deadcode no longer reports (reached, moved or deleted): /" >>/tmp/out; \
		cat /tmp/out; test ! -s /tmp/out'

lint-python:
	@docker run --rm -v "$(ROOT):/w" -w /w $(PYTHON_IMAGE) \
		sh -c 'pip install -q --disable-pip-version-check --root-user-action=ignore ruff==$(RUFF_VERSION) && ruff check -q --no-cache .'

# Firmware and host tools, every check on: style, performance, portability, information and
# unusedFunction, inconclusive ones too, at the exhaustive check level, and the BCO headers on
# the include path. A finding the code is right about carries an inline cppcheck-suppress with
# its reason. Suppressed here on purpose: asserts with side effects (the tests never build with
# NDEBUG); subtractPointers on the linker's start and end symbols of a blob; system headers,
# which the container does not have; the active-checker count, which is no finding; in the
# U-Boot sources, TweetNaCl as fetched (variable scope) and soundtap-sig.c, whose functions
# U-Boot's patched code calls and whose bytes are the bootloader an update writes to mtd0-mtd4;
# four style notes in the codec loader, whose sources os/package/soundtap-aic3256-loader
# pins by hash; and the headers of QEMU, which the boot test's machine is compiled into:
# os/support/cppcheck-qemu.cfg names the macros of it that the check has to know.
#
# Two runs side by side, five to ten minutes on a CI runner where one run on one core took
# fourteen to twenty-three: most of the work is the WiLD and Wi-Fi tests, which include the
# sources they test and are checked once per configuration. The first run has every check but
# unusedFunction, on every core (-j; the build dir keeps the whole-program checks), and finds
# what the one-core run found. With -j this cppcheck breaks unusedFunction: it ignores inline
# suppressions and names the wrong file for a function a test includes. So the second run is
# that check alone on one core, its value flow cut short (the check reads names, not values;
# under a minute), and it fails only on an unused function or a stale unusedFunction
# suppression: its other checks are off, so their suppressions match nothing there.
# The one thing -j cannot do: match tune.c's inline suppressions, whose findings show only
# where tune_test.c includes it, so those three alone are exempt from the unmatched check.
CPPCHECK_ARGS := --inconclusive --inline-suppr -I bco/app/src -I bco/wild/fw/src \
	--library=os/support/cppcheck-qemu.cfg --suppress=missingInclude:os/tests/boot/qemu/machine/am335x.c \
	--suppress=assertWithSideEffect --suppress=subtractPointers \
	--suppress=missingIncludeSystem --suppress=checkersReport \
	--suppress=variableScope:os/bootloader/uboot/tweetnacl.c \
	--suppress=variableScope:os/bootloader/uboot/soundtap-sig.c \
	--suppress=unusedFunction:os/bootloader/uboot/soundtap-sig.c \
	--suppress=constVariablePointer:os/drivers/aic3256-bitbang.c:22 \
	--suppress=constParameterPointer:os/drivers/aic3256-bitbang.c:98 \
	--suppress=variableScope:os/drivers/aic3256-loader.c:40 \
	--suppress=variableScope:os/drivers/aic3256-loader.c:61
# bco/app/src/wifi_*.c and wpa_*.c are parts of wifi.c's and wpa.c's one translation unit: checked
# through the file that includes them, never alone, where each would miss what comes before it.
lint-c:
	@git -C "$(ROOT)" ls-files -z '*.c' ':(exclude)app/vendor/**' ':(exclude)bco/app/src/wifi_*.c' \
		':(exclude)bco/app/src/wpa_*.c' | xargs -0 docker run --rm -v "$(ROOT):/w" -w /w $(ALPINE_IMAGE) \
		sh -c 'apk add -q --no-progress cppcheck=$(CPPCHECK_VERSION) >/dev/null || exit; mkdir /tmp/build; \
		cppcheck -q $(CPPCHECK_ARGS) --enable=unusedFunction,information,missingInclude --check-level=normal \
			--valueflow-max-iterations=1 --performance-valueflow-max-if-count=1 \
			--suppress=checkLevelNormal --suppress=normalCheckLevelMaxBranches \
			--template="{file}:{line}: {severity}: {message} [{id}]" "$$@" >/tmp/unused 2>&1 & \
		cppcheck $(CPPCHECK_ARGS) --enable=all --disable=unusedFunction --check-level=exhaustive --error-exitcode=1 \
			-j "$$(nproc)" --cppcheck-build-dir=/tmp/build \
			--suppress=unmatchedSuppression:bco/wild/fw/src/tune.c "$$@"; all=$$?; \
		wait $$! || { cat /tmp/unused; exit 1; }; \
		sed "/ unusedFunction \[unmatchedSuppression\]$$/b; /\[unmatchedSuppression\]$$/d" /tmp/unused >/tmp/left; \
		cat /tmp/left; [ "$$all" = 0 ] && [ ! -s /tmp/left ]' cppcheck

# The desktop app's Rust (app/desktop/src-tauri): rustfmt's layout, and clippy with the lints its
# Cargo.toml names, every warning an error. The crate embeds app/desktop/dist, which only has to
# exist here; cargo's downloads and build stay in volumes between runs.
lint-rust:
	@$(DOCKER) build -q -t soundtap-desktop-lint - < "$(ROOT)/app/desktop/Dockerfile.lint" >/dev/null
	@mkdir -p "$(ROOT)/app/desktop/dist"
	@$(DOCKER) run --rm -v "$(ROOT)/app/desktop:/src" -w /src/src-tauri \
		-v soundtap-cargo:/usr/local/cargo/registry -v soundtap-desktop-target:/src/src-tauri/target \
		soundtap-desktop-lint sh -euc 'cargo fmt --check && cargo clippy --locked --all-targets -- -D warnings && cargo test --locked'

# actionlint checks the workflows' syntax, expressions and run scripts (SC2086 and SC2016
# fire on deliberately empty arguments and on sed patterns); zizmor their security: pinned
# actions (.github/zizmor.yml), credentials left behind, injection, permissions. Offline:
# no GitHub token, the same result everywhere.
lint-actions:
	@docker run --rm -v "$(ROOT):/w" -w /w $(ACTIONLINT_IMAGE) -color=false -ignore SC2086 -ignore SC2016
	@docker run --rm -v "$(ROOT):/w:ro" -w /w $(PYTHON_IMAGE) \
		sh -c 'pip install -q --disable-pip-version-check --root-user-action=ignore zizmor==$(ZIZMOR_VERSION) && \
		zizmor -q --offline --no-progress --config .github/zizmor.yml .github'

lint-dockerfiles:
	@git -C "$(ROOT)" ls-files -z '*Dockerfile*' | xargs -0 docker run --rm -v "$(ROOT):/w" -w /w \
		--entrypoint hadolint $(HADOLINT_IMAGE) --no-color

lint-npm-licenses:
	@python3 "$(ROOT)/tools/ci/npm_licenses.py" --check \
		--lock "$(ROOT)/app/frontend/package-lock.json" \
		--licenses "$(ROOT)/app/frontend/THIRD_PARTY_LICENSES.txt"

# ADR 0124: every Go module's licence file against NOTICE.md. The download fills the shared
# module cache (go list -m all fetches the go.mod files of the whole module graph, which the
# check lists); the check itself runs offline.
lint-go-licenses:
	@docker run --rm -v "$(ROOT):$(ROOT)" -w "$(ROOT)/app" -v soundtap-gomod:/go/pkg/mod \
		$(GO_IMAGE) sh -c 'go mod download && go list -mod=readonly -m all >/dev/null && \
		python3 "$(ROOT)/tools/ci/go_licenses.py" --module-dir . --notice "$(ROOT)/NOTICE.md"'

# app/vendor is what `go mod vendor` makes of go.mod and go.sum, byte for byte (ADR 0124): the
# Buildroot build compiles it offline (-mod=vendor), so an edit there would ship unnoticed.
# go mod verify holds the module cache to go.sum's hashes first.
lint-go-vendor:
	@$(GO_RUN) sh -c 'go mod verify && rm -rf /tmp/vendor && go mod vendor -o /tmp/vendor && diff -r /tmp/vendor vendor'

# REUSE (https://reuse.software, ADR 0124): every file names its licence and copyright, in an
# SPDX header or in REUSE.toml, and every licence named has its text in LICENSES/. reuse asks
# git which files are ignored, so the git directory is mounted where a worktree's .git points.
lint-reuse:
	@docker run --rm -v "$(ROOT):$(ROOT):ro" -v "$(GIT_COMMON):$(GIT_COMMON):ro" -w "$(ROOT)" \
		-e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' \
		$(REUSE_IMAGE) --root "$(ROOT)" lint --lines

lint-license-hashes:
	@python3 "$(ROOT)/tools/ci/license_hashes.py"

# Every image a target, script or workflow pulls is pinned by digest (ADR 0011).
lint-image-pins:
	@python3 "$(ROOT)/tools/ci/image_pins.py" "$(ROOT)"

# No open to-do marker in our own code; vendored code, patches and lock files are upstream's.
lint-todo:
	@git -C "$(ROOT)" ls-files -z | docker run --rm -i -v "$(ROOT):/w" -w /w $(PYTHON_IMAGE) python3 -I tools/ci/todo_lint.py /w

lint-buildroot:
	@test -f "$(BUILDROOT)/Makefile" || { \
		printf '%s\n' 'Buildroot is missing; run git submodule update --init --recursive' >&2; \
		exit 1; \
	}
	@test "$$(git -C "$(BUILDROOT)" rev-parse HEAD)" = "$(BUILDROOT_COMMIT)" || { \
		printf 'Buildroot must be pinned to %s\n' "$(BUILDROOT_COMMIT)" >&2; \
		exit 1; \
	}
	@$(MAKE) -s -C "$(BUILDROOT)" BR2_EXTERNAL="$(BR2_EXTERNAL)" help >/dev/null

check-package: lint-buildroot require-builder
	@$(DOCKER) run --rm --network none --volume "$(ROOT):/work:ro" \
		--workdir /work "$(BUILDER_IMAGE)" \
		/bin/bash -euc 'cp -a os/package/soundtap-librespot \
				os/package/soundtap-shairport-sync /tmp/; \
			chmod -R a-x /tmp/soundtap-librespot /tmp/soundtap-shairport-sync; \
			buildroot/utils/check-package --br2-external \
			/tmp/soundtap-librespot/Config.in \
			/tmp/soundtap-librespot/soundtap-librespot.mk \
			/tmp/soundtap-librespot/soundtap-librespot.hash \
			/tmp/soundtap-librespot/*.patch \
			/tmp/soundtap-shairport-sync/Config.in \
			/tmp/soundtap-shairport-sync/soundtap-shairport-sync.mk \
			/tmp/soundtap-shairport-sync/soundtap-shairport-sync.hash'

# The files that make os/ a Buildroot external tree are there, and the pinned Buildroot
# submodule carries no local changes.
external-tree-check: lint-buildroot
	@for file in $(EXTERNAL_TREE_FILES); do \
		test -f "$(ROOT)/$$file" || { printf 'missing Buildroot external tree file: %s\n' "$$file" >&2; exit 1; }; \
	done
	@test "$$(git -C "$(BUILDROOT)" status --short)" = '' || { \
		printf '%s\n' 'Buildroot submodule has local modifications' >&2; \
		exit 1; \
	}

