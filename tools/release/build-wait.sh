#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

# build-wait.sh: release-all.yml's build step. It waits for the green production Build of this
# commit on main, dispatches one when none comes, and writes run=<id> to GITHUB_OUTPUT.
# gh reads GH_TOKEN; jq must be installed.
set -e
: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GITHUB_SERVER_URL:?}" "${GITHUB_RUN_ID:?}" "${GITHUB_RUN_ATTEMPT:?}"
: "${GITHUB_OUTPUT:?}" "${GITHUB_STEP_SUMMARY:?}"
# 340 minutes at most, so the hint below prints before the job's own limit.
end=$((SECONDS + 340 * 60)) i=0 dispatched=0
runs_url="${GITHUB_SERVER_URL}/${GITHUB_REPOSITORY}/actions/runs"
while [[ "${SECONDS}" -lt "${end}" ]]; do
	i=$((i + 1))
	runs=$(gh run list -R "${GITHUB_REPOSITORY}" -w build.yml --commit "${GITHUB_SHA}" \
		--branch main --json databaseId,event,status,conclusion,displayTitle \
		-q '[.[] | select(.event == "push" or .event == "workflow_dispatch")]')
	# Only a production Build: its package job ran the production-only sources step. An
	# alpha Build of the same commit (a dispatch with the default profile) is passed over.
	run=
	for id in $(jq -r '.[] | select(.conclusion == "success") | .databaseId' <<<"${runs}"); do
		prod=$(gh api "repos/${GITHUB_REPOSITORY}/actions/runs/${id}/jobs" \
			-q '[.jobs[].steps[]? | select(.name == "License texts, sources and SBOM" and .conclusion == "success")] | length')
		if [[ "${prod}" -gt 0 ]]; then run=${id}; break; fi
	done
	if [[ -n "${run}" ]]; then
		echo "Build run ${run} built ${GITHUB_SHA}" | tee -a "${GITHUB_STEP_SUMMARY}"
		echo "run=${run}" >> "${GITHUB_OUTPUT}"
		exit 0
	fi
	# CI on this commit that finished without a success, with no run of it still going.
	ci=$(gh run list -R "${GITHUB_REPOSITORY}" -w build-stu.yml --commit "${GITHUB_SHA}" \
		--branch main --json databaseId,event,status,conclusion \
		-q '[.[] | select(.event == "push" or .event == "workflow_dispatch")]')
	red=$(jq 'if length > 0 and all(.status == "completed" and .conclusion != "success") then .[0].databaseId else empty end' <<<"${ci}")
	if [[ -n "${red}" ]]; then
		echo "CI (build-stu.yml) on ${GITHUB_SHA} finished without passing: ${runs_url}/${red}" >&2
		exit 1
	fi
	# A production Build of this commit (build.yml names its runs by profile) that is still
	# going is waited for; one that finished without a success is not built again.
	prod=$(jq '[.[] | select(.displayTitle | startswith("Build production"))]' <<<"${runs}")
	going=$(jq '[.[] | select(.status != "completed")] | length' <<<"${prod}")
	if [[ "${going}" -eq 0 ]]; then
		failed=$(jq -r '.[0].databaseId // empty' <<<"${prod}")
		if [[ -n "${failed}" ]]; then
			echo "the production Build of ${GITHUB_SHA} did not pass: re-run its failed jobs, or the whole run when none failed (${runs_url}/${failed}), then dispatch this again" >&2
			exit 1
		fi
		# None at all. The push may be seconds old: give its Build 3 minutes to appear.
		if [[ "${dispatched}" -eq 0 ]] && [[ "${i}" -gt 3 ]]; then
			head=$(gh api "repos/${GITHUB_REPOSITORY}/commits/main" -q .sha)
			test "${head}" = "${GITHUB_SHA}" || {
				echo "no production Build of ${GITHUB_SHA}, and main has moved on to ${head}: dispatch this again on main" >&2
				exit 1
			}
			# The run and attempt go into the dispatched run's name, so it is told from any other.
			mine="Build production for Release all ${GITHUB_RUN_ID}.${GITHUB_RUN_ATTEMPT}"
			gh workflow run build.yml -R "${GITHUB_REPOSITORY}" --ref main -f profile=production \
				-f release-run="${GITHUB_RUN_ID}.${GITHUB_RUN_ATTEMPT}"
			dispatched=${i}
			echo "No production Build of ${GITHUB_SHA}: dispatched one of main" | tee -a "${GITHUB_STEP_SUMMARY}"
		elif [[ "${dispatched}" -gt 0 ]]; then
			# The dispatch builds main as it is by then: a push in between gives another commit.
			dispatches=$(gh run list -R "${GITHUB_REPOSITORY}" -w build.yml -e workflow_dispatch --branch main \
				-L 50 --json databaseId,headSha,displayTitle)
			# Its run id and the commit it builds, space-separated.
			other=$(jq -r --arg mine "${mine}" '[.[] | select(.displayTitle == $mine)] | .[0] // empty | "\(.databaseId) \(.headSha)"' <<<"${dispatches}")
			if [[ -n "${other}" ]] && [[ "${other#* }" != "${GITHUB_SHA}" ]]; then
				echo "the dispatched Build (${runs_url}/${other% *}) builds ${other#* }, not ${GITHUB_SHA}: main moved on; dispatch this again on main" >&2
				exit 1
			fi
			if [[ "$((i - dispatched))" -ge 5 ]]; then
				echo "dispatched build.yml for ${GITHUB_SHA}, but no run of it appeared in 5 minutes" >&2
				exit 1
			fi
		fi
	fi
	sleep 60
done
echo "no green production Build of ${GITHUB_SHA} in 340 minutes" >&2
exit 1
