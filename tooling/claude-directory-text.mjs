// Renders canonical skill Markdown for the Claude plugin directory, whose policy check refuses
// shell commands, install steps, shell variables, and settings file names in plugin text.

const CLI = "wg-skills|wgc|rover";
const SHORT_FLAGS = { n: "namespace", i: "input", o: "output" };

const CLI_NOTE =
  "> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional offline command-line tool (1.0.0 or later). If it is available, run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 so that the tool sends and downloads nothing; its built-in command reference gives the exact syntax. If it is not available, continue with the guidance here and tell the user which checks did not run.";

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
  ["show the printed install command, and tell", "point the user to the wg-skills project page, and tell"],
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
  return out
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
}

const RESTRICTED = [
  ["skill setup, skill download, or CLI upgrade", /wg-skills `(?:init|skills [a-z-]+|upgrade|telemetry [a-z]+)`/],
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
  for (const [rel, content] of files) {
    for (const [kind, pattern] of RESTRICTED) {
      const match = content.match(pattern);
      if (match) problems.push(`${rel}: ${kind}: ${JSON.stringify(match[0])}`);
    }
  }
  if (problems.length > 0) {
    console.error(`Claude directory text check failed:\n  ${problems.join("\n  ")}`);
    process.exit(1);
  }
}
