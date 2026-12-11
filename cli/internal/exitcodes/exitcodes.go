package exitcodes

// Semantic exit codes enforced across every wg-skills subcommand.
const (
	OK         = 0 // Command succeeded (or clean --dry-run / zero validation findings)
	Internal   = 1 // Unexpected internal failure
	Usage      = 2 // Invalid flags, missing required args/confirmations, malformed input, path escape
	Validation = 3 // Command succeeded and found domain/schema/config/security violations
	Auth       = 4 // Missing/expired credentials or insufficient permissions
	Conflict   = 5 // Resource not found, already exists, or stale precondition
	Transient  = 6 // Network timeout, upstream 429/503 (retryable)
)

// Describe returns the stable name and summary for each exit code.
func Describe() map[int]string {
	return map[int]string{
		OK:         "OK: command succeeded or validation passed cleanly",
		Internal:   "ERR_INTERNAL: unexpected internal error",
		Usage:      "ERR_USAGE: invalid flags, missing argument/confirmation, or malformed input",
		Validation: "ERR_VALIDATION: domain/schema/composition/config validation findings detected",
		Auth:       "ERR_AUTH: authentication or authorization failure",
		Conflict:   "ERR_CONFLICT: resource not found, already exists, or stale precondition",
		Transient:  "ERR_TRANSIENT: transient network or upstream error (retryable)",
	}
}
