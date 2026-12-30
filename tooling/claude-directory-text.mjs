// Renders canonical skill Markdown for the Claude plugin directory, whose policy check refuses
// shell commands, install steps, shell variables, and settings file names in plugin text.

import { CLI_OFFER, replaceCliChecks, unusedWording } from "./claude-directory-checks.mjs";
import { CLI_SKILL } from "./claude-directory-cli.mjs";

const CLI = "wg-skills|wgc|rover";
const SHORT_FLAGS = { n: "namespace", i: "input", o: "output" };

// Claude asks before it runs the separate tool or touches a shared system, and never fetches the tool.
const CLI_NOTE = [
  "> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.",
  ">",
  "> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.",
].join("\n");

// Canonical wording that needs a hand-written equivalent. Each entry must still match somewhere.
const REPLACEMENTS = [
  ["static router config or Docker Compose", "static router config or containers"],
  ["testing plugins without Docker", "testing plugins without containers"],
  // The plugin already provides the skills: no second copy from init, and no skill text from the CLI.
  [
    /1\. \*\*Initialize workspace skills & agent pointers \(preview first\):\*\*\n[\s\S]*?once confirmed\.\n/g,
    "1. **Set up the working folder:** a `./subgraphs` directory for the SDL files and a `config.yaml` for the router.\n",
  ],
  [/^- For (?:live )?version-matched [^\n]*`wg-skills skills get [^\n]*\n?/gm, ""],
  ["-> check `wg-skills upgrade --json`", "-> ask the user to update it"],
  ["pin a compatible CLI release via `wg-skills upgrade --json`", "ask the user to pin a compatible CLI release"],
  ["show the printed install command, and tell", "and tell"],
  ["Strictly read-only: use when", "Edits no project files and writes only the support bundle. Use when"],
  ["strictly read-only diagnostics\n  and redacted bundle generation", "diagnostics edit no project files;\n  writes only a redacted support bundle"],
  ["(mandatory before finishing)", "(before finishing, when wg-skills is in use)"],
  ["(skip if the CLI is not installed, and say so)", "(skip if the CLI is not available, and say so)"],
  ["Check the installed major version first", "Check the major version in use first"],
  ["prefer them when already installed", "prefer them when the project already uses them"],
  [/in `package\.json`, `go\.mod`,[^\n]*?`\.csproj`/g, "in the project's dependency manifest"],
  ["GraphQL Code Generator `typescript-resolvers`, `gqlgen generate`, DGS codegen", "GraphQL Code Generator `typescript-resolvers`, gqlgen, DGS codegen"],
  ["run `go run github.com/99designs/gqlgen generate`", "regenerate the code with gqlgen"],
  ["(`strawberry export-schema app.schema:schema`)", "with Strawberry's schema export"],
  ["(Vitest, Jest, `go test`, pytest, JUnit, xUnit)", "(Vitest, Jest, Go's standard test runner, pytest, JUnit, xUnit)"],
  ["if `NODE_ENV` is not `production` in deployed environments", "if deployed environments do not run Node in production mode"],
  ["Never run `--token <secret>` — tokens leak", "Never pass a raw token as an argument — tokens leak"],
  ["rejects `$since: String` when", "rejects a `String` variable when"],
  ["control-plane or npm updates", "control-plane or package updates"],
  ["set `TMPDIR` / use static `wg-skills` binary", "use a writable temp directory / use the static wg-skills binary"],
  [/`\$TMPDIR` \(`npm_config_cache="\$TMPDIR\/wg-npm-cache"`\)/g, "the system temp directory"],
  [/Read-only `\$HOME`/g, "Read-only home directory"],
  [/`\$HOME`/g, "home directory"],
  [/`\$\{OTEL_API_KEY\}` placeholders/g, "environment-variable placeholders"],
  [/`\$\{ENV_VAR\}` placeholders/g, "environment-variable placeholders"],
  [/`\$\{ENV_VAR\}`/g, "an environment-variable placeholder"],
  [
    /query \(\$representations: \[_Any!\]!\) \{\n {2}_entities\(representations: \$representations\) \{/g,
    'query {\n  _entities(representations: [{ __typename: "Product", id: "p1" }, { __typename: "Product", id: "missing" }]) {',
  ],
  [/Variables: `\{"representations":[^\n]*?\]\}`\. Assert/g, "Assert"],
];
const usedReplacements = new Set();

// "wg-skills router compose --dir ./subgraphs --json" -> "wg-skills `router compose` (dir `./subgraphs`)"
function describeCommand(command) {
  const tokens = command.replace(/^WG_SKILL=\S+\s+/, "").trim().split(/\s+/);
  const tool = new RegExp(`^(${CLI})$`).test(tokens[0]) ? tokens.shift() : "";
  const words = [];
  const targets = [];
  const options = [];
  while (tokens.length > 0) {
    const token = tokens.shift();
    const flag = token.match(/^--?([a-z][a-z-]*)(?:=(.+))?$/);
    if (!flag) {
      (/^[a-z][a-z-]*$/.test(token) ? words : targets).push(token);
      continue;
    }
    const name = SHORT_FLAGS[flag[1]] ?? flag[1];
    const value = flag[2] ?? (tokens.length > 0 && !tokens[0].startsWith("-") ? tokens.shift() : "");
    if (name !== "json") options.push(value ? `${name} \`${value}\`` : name);
  }
  return [
    tool,
    words.length > 0 ? `\`${words.join(" ")}\`` : "",
    targets.length > 0 ? `for ${targets.map((t) => `\`${t}\``).join(", ")}` : "",
    options.length > 0 ? `(${options.join(", ")})` : "",
  ]
    .filter(Boolean)
    .join(" ");
}

export function renderForClaudeDirectory(md) {
  let out = md
    .replace(/^> \*\*CLI fallback:\*\*.*$/gm, CLI_NOTE)
    .replace(/^\*\(If `wg-skills` is not on `PATH`[^\n]*\)\*$/gm, CLI_NOTE);
  REPLACEMENTS.forEach(([from, to], i) => {
    const next = out.replaceAll(from, to);
    if (next !== out) usedReplacements.add(i);
    out = next;
  });
  out = out
    .replace(/^([ ]*)```sh\n([\s\S]*?)^[ ]*```$/gm, (_, indent, body) =>
      body
        .trim()
        .split("\n")
        .map((line) => `${indent}- Run ${describeCommand(line.trim())}.`)
        .join("\n")
    )
    .replace(/`([^`\n]+)`/g, (span, code) => {
      if (/^--[a-z]/.test(code)) {
        const [, name, value] = code.match(/^--([a-z-]+)(?:[ =](.+))?$/);
        return value ? `${name} \`${value}\`` : `\`${name}\``;
      }
      return new RegExp(`^(${CLI}) [a-z]`).test(code) || / --[a-z]/.test(code) ? describeCommand(code) : span;
    });
  return replaceCliChecks(out);
}

// Only the README has install steps, and only the README and the CLI skill describe the CLI.
const ABOUT_CLI = new RegExp(`/(?:README\\.md|skills/${CLI_SKILL}/SKILL\\.md)$`);
const CLI_RULES = new Set(["wg-skills use, exit code, or output field", "install step or package manager"]);
const README_RULES = new Set(["shell code block", "command option"]);

const RESTRICTED = [
  ["wg-skills use, exit code, or output field", /wg-skills|\bexits? `\d|\bdata\.(?!order)[a-z]|diagnostics|>= 1\.0\.0/i],
  ["shell code block", /```(?:sh|bash|shell|zsh|console|powershell|text)\b/],
  ["shell command", /`(?:wg-skills|wgc|rover) |\b(?:curl|wget|sudo|chmod|docker|kubectl|git clone|go (?:run|build|get|test))\b/i],
  ["command option", /(?:^|[\s`(])--[a-z]/m],
  ["install step or package manager", /\binstall|\b(?:npm|npx|pnpm|yarn|bunx?|pip|pipx|uvx?|brew|homebrew|scoop)\b/i],
  ["variable or character code", /\$\{?[A-Za-z_]|&#?\w+;|\b(?:WG_SKILL|TMPDIR|NODE_ENV)\b|`PATH`/],
  ["settings, credentials, or agent file", /\.mcp\.json|settings(?:\.local)?\.json|\.npmrc|\.env\b|credentials\.json|package\.json|\b(?:CLAUDE|AGENTS)\.md/],
];

export function assertClaudeDirectoryText(files) {
  const problems = [];
  REPLACEMENTS.forEach(([from], i) => {
    if (!usedReplacements.has(i)) problems.push(`unused replacement in claude-directory-text.mjs: ${from}`);
  });
  for (const from of unusedWording()) problems.push(`unused wording in claude-directory-checks.mjs: ${from}`);
  for (const [rel, content] of files) {
    for (const [kind, pattern] of RESTRICTED) {
      if (ABOUT_CLI.test(rel) && CLI_RULES.has(kind)) continue;
      if (rel.endsWith("/README.md") && README_RULES.has(kind)) continue;
      const match = content.replace(CLI_OFFER, "").match(pattern);
      if (match) problems.push(`${rel}: ${kind}: ${JSON.stringify(match[0])}`);
    }
  }
  if (problems.length > 0) {
    console.error(`Claude directory text check failed:\n  ${problems.join("\n  ")}`);
    process.exit(1);
  }
}
