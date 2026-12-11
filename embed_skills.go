package wundergraphskills

import "embed"

// SkillsFS embeds the canonical skills/ directory at compile time so the
// standalone wg-skills binary can serve version-matched skills offline.
//
//go:embed skills
var SkillsFS embed.FS
