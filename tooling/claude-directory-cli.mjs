// The optional wg-skills tool in the Claude directory edition. The directory does not let a plugin fetch
// or install code, so the README holds the install steps for the user, one skill covers its use,
// and the other skills only mention it.

import { CHECKS } from "./claude-directory-checks.mjs";

export const CLI_SKILL = "wg-skills-cli";

export const cliReadme = (meta) => [
  "## Optional: Exact Checks with wg-skills",
  "",
  `Without a matching tool in your project, Claude does some checks by reading your files. \`${meta.cliBinary}\`, WunderGraph's open-source command-line tool, does them exactly, on your machine: composing subgraphs, validating operations and router config, comparing query plans, and more. The skills work without it, and the plugin never installs it. If you want it, install it yourself with one of these:`,
  "",
  "```sh",
  "brew install wundergraph/tap/wg-skills",
  `npm install -g ${meta.npmCliPackage}@${meta.version}`,
  "```",
  "",
  `Then ask Claude to use it, for example: "Compose my subgraphs with ${meta.cliBinary}." The source code is at ${meta.repositoryUrl}.`,
  "",
  `**What it sends:** when you run it yourself, \`${meta.cliBinary}\` sends usage events without schemas, file paths, or arguments (with your Cosmo organization ID if you are signed in to Cosmo Cloud or have set it) and downloads updates for WunderGraph skills installed outside this plugin. Set \`WG_OFFLINE=1\` to turn both off. Claude always sets it when it runs the tool for this plugin.`,
  "",
];

export const cliSkill = (meta) => `---
name: ${CLI_SKILL}
description: >-
  Runs exact local GraphQL checks (composition, operations, router config, query plans)
  with wg-skills, WunderGraph's optional command-line tool. Use only when the user asks to
  use wg-skills, asks what it does, or asks how to get it. Do not use for ordinary schema,
  resolver, or router work that does not mention it (use the matching GraphQL or Cosmo skill).
license: Apache-2.0
metadata:
  author: wundergraph
---

# Exact Checks with wg-skills

wg-skills is a separate, open-source tool from WunderGraph. This plugin does not include it, and every other skill works without it.

## If the User Does Not Have It

1. Say what it adds for the task at hand, and that it is optional.
2. Show the user the install options and the note on what the tool sends, both in the "Optional: Exact Checks with wg-skills" section of the plugin's [README](../../README.md).
3. Leave the installation to the user, and continue the task without the tool in the meantime.

## Using It

- Use it only for checks the user asked to do with it.
- Set the environment variable \`WG_OFFLINE\` to \`1\` on every run, so that it sends and downloads nothing.
- Ask for JSON output. Results go to standard output, and errors with hints go to standard error.
- Look up a command's inputs in the tool's own help before the first use. Do not guess options.
- Do not use its commands that set up, update, or print skills. This plugin already contains the skills.
- Exit code 0 means that the check passed, and 3 means that it found problems in the project. Fix those and run it again. Any other code means that the check did not run: say so, and use the matching skill's own steps.

## Which Command Does Which Check

| Check in the other skills | wg-skills command |
| :--- | :--- |
${Object.entries(CHECKS).map(([command, [name]]) => `| ${name[0].toUpperCase()}${name.slice(1)} | \`${command}\` |`).join("\n")}

The query plan commands estimate the plan. Confirm production results with the router's own plan and wgc \`subgraph check\`.
`;
