# CLI, Container & Auth/RBAC Failure Triage

## 1. Isolating 403 / Permission Failures
1. Confirm credentials come from the intended org/namespace (**access review**).
2. Decode JWT claims (**token claims review** (from environment variable `MY_JWT`)) to check `iss`, `aud`, `exp`, and the scope format (space-delimited string or `scp` array).
3. If credentials and RBAC roles are valid but CI still gets `403`, check for an upstream WAF blocking request payloads or user agents.

## 2. Read-Only Containers & Version Skew
- **Read-only home directory:** In non-root CI containers, ensure cache dirs redirect to the system temp directory.
- **Protobuf decode errors / crashes after upgrades:** Indicates CLI version drift relative to the control plane; ask the user to pin a compatible CLI release.
