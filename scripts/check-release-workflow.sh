#!/usr/bin/env bash
# Checks the release workflow's npm publishing boundary with yq (mikefarah v4).
# Usage: scripts/check-release-workflow.sh [workflows-dir]
set -euo pipefail

DIR="${1:-.github/workflows}"
RELEASE="${DIR}/release.yml"
failures=0
fail() { echo "::error::$*" >&2; failures=$((failures + 1)); }
expect() { # expect <description> <expected> <actual>
  if [ "$3" != "$2" ]; then fail "$1: expected '$2', got '$3'"; fi
}

shopt -s nullglob
WORKFLOWS=("${DIR}"/*.yml "${DIR}"/*.yaml)
[ -f "${RELEASE}" ] || { echo "::error::${RELEASE} not found" >&2; exit 1; }

for wf in "${WORKFLOWS[@]}"; do
  # A string such as write-all grants id-token too.
  expect "${wf}: workflow-level permissions must be a map" "false" \
    "$(yq '(.permissions | type) == "!!str"' "${wf}")"
  expect "${wf}: workflow-level id-token" "false" "$(yq '.permissions | has("id-token")' "${wf}")"
  expect "${wf}: jobs with string permissions" "" \
    "$(yq '[.jobs | to_entries[] | select((.value.permissions | type) == "!!str") | .key] | join(",")' "${wf}")"
  if [ "${wf}" = "${RELEASE}" ]; then want="publish-npm"; else want=""; fi
  expect "${wf}: jobs with an id-token permission" "${want}" \
    "$(yq '[.jobs | to_entries[] | select(.value.permissions | has("id-token")) | .key] | join(",")' "${wf}")"
  expect "${wf}: setup-node steps with registry-url" "0" \
    "$(yq '[.jobs[].steps[]? | select((.uses // "") | test("^actions/setup-node@")) | select((.with // {}) | has("registry-url"))] | length' "${wf}")"
  for name in NPM_TOKEN NODE_AUTH_TOKEN NPM_OIDC_ENABLED NPM_CONFIG_TOKEN; do
    if grep -n "${name}" "${wf}" >&2; then fail "${wf} references ${name}"; fi
  done
done

publish='.jobs["publish-npm"]'
expect "publish-npm id-token" "write" "$(yq "${publish}.permissions[\"id-token\"]" "${RELEASE}")"
expect "publish-npm permissions" "contents,id-token" "$(yq "${publish}.permissions | keys | sort | join(\",\")" "${RELEASE}")"
expect "publish-npm contents" "read" "$(yq "${publish}.permissions.contents" "${RELEASE}")"
expect "publish-npm environment" "release" "$(yq "${publish}.environment" "${RELEASE}")"
expect "publish-npm needs" "plan-release,release" "$(yq "${publish}.needs | sort | join(\",\")" "${RELEASE}")"
expect "publish-npm if" \
  "\${{ needs.plan-release.outputs.should_release == 'true' && needs.plan-release.outputs.dry_run != 'true' }}" \
  "$(yq "${publish}.if" "${RELEASE}")"
expect "publish-npm secrets" "0" "$(yq "[${publish} | .. | select(tag == \"!!str\" and test(\"secrets\\.\"))] | length" "${RELEASE}")"

verify='.jobs["verify-npm-artifact"]'
expect "verify-npm-artifact permissions" "contents=read" \
  "$(yq "${verify}.permissions | to_entries | map(.key + \"=\" + .value) | join(\",\")" "${RELEASE}")"
expect "verify-npm-artifact if" "\${{ needs.plan-release.outputs.dry_run == 'true' }}" "$(yq "${verify}.if" "${RELEASE}")"
expect "verify-npm-artifact environment" "null" "$(yq "${verify}.environment" "${RELEASE}")"
expect "verify-npm-artifact secrets" "0" "$(yq "[${verify} | .. | select(tag == \"!!str\" and test(\"secrets\\.\"))] | length" "${RELEASE}")"

if [ "${failures}" -gt 0 ]; then
  echo "Release workflow check failed with ${failures} problem(s)." >&2
  exit 1
fi
echo "Release workflow check passed: only publish-npm has id-token: write, in environment release; no npm credential or registry-url."
