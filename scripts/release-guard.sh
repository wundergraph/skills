#!/usr/bin/env bash
# Runs in plan-release, before anything is tagged.
# Env: VERSION (from release-meta.json), DRY_RUN ("true" for a dry run), GITHUB_REF.
set -euo pipefail

: "${VERSION:?VERSION is required}"
: "${GITHUB_REF:?GITHUB_REF is required}"

if ! [[ "${VERSION}" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo "::error::release-meta.json version '${VERSION}' is not a stable X.Y.Z version. Prereleases are not released." >&2
  exit 1
fi

# Anything but an explicit dry run is a real release.
if [ "${DRY_RUN:-}" != "true" ] && [ "${GITHUB_REF}" != "refs/heads/main" ]; then
  echo "::error::Real releases run only from refs/heads/main, not ${GITHUB_REF}. Dispatch with dry_run: true on other refs." >&2
  exit 1
fi

echo "Release guard passed for ${VERSION} on ${GITHUB_REF} (dry_run=${DRY_RUN:-false})."
