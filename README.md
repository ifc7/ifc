[<img src="docs/logo.svg" alt="IFC7 Logo" width="80">](https://ifc7.dev)

# [ifc7](https://ifc7.dev) cli tool

[![GitHub License](https://img.shields.io/github/license/ifc7/ifc)](LICENSE)
[![ifc7.dev](https://img.shields.io/badge/hub-ifc7.dev-00D27F)](https://ifc7.dev)

One simple tool for all your API and Schema needs.

`ifc` manages OpenAPI and JSON Schema interfaces in your repository and on the **[ifc7.dev](https://ifc7.dev)** hub. It can:

- **Version and publish** specifications: track spec files, commit revisions locally and push them to the hub.
- **Consume** interfaces other people publish: track them by ref and fetch their revisions.
- **Lint and govern** specifications offline, with the built-in ruleset, a local ruleset, or your organization's hub policy, gates and waivers.
- **Detect breaking changes** between two versions of a specification.
- **Generate a Go SDK** (models, a net/http server and a client) with the same generator the hub uses for published SDKs.
- **Validate collections** (Arazzo, Postman, JSON Schema Test Suite, OpenCollection) the way the hub does.

`lint`, `compare`, `generate` and `collection validate` work on plain file paths too, with no project and no login.

---

# Installation

With [Homebrew](https://brew.sh):

```bash
brew install ifc7/tap/ifc
brew upgrade ifc   # later, to update
```

Homebrew also installs the bash, zsh and fish completions.

Or download a prebuilt binary. Prebuilt binaries for Linux and macOS (amd64, arm64) are attached to each [GitHub release](https://github.com/ifc7/ifc/releases), named `ifc_<version>_<os>_<arch>.tar.gz`:

```bash
version=0.0.3  # the release to install, without the leading v
os=linux       # or darwin
arch=amd64     # or arm64
curl -sSfL "https://github.com/ifc7/ifc/releases/download/v${version}/ifc_${version}_${os}_${arch}.tar.gz" | tar -xz ifc
sudo mv ifc /usr/local/bin/
```

Each release also has a `checksums.txt` (sha256) for the archives.

With Go 1.27.3 or later:

```bash
go install github.com/ifc7/ifc/cmd/ifc@latest
```

Or from a checkout, `make install` builds `bin/ifc` (with version information) and copies it to `$GOPATH/bin`.

Check the installed version with `ifc --version`.

### Shell completion

`ifc completion bash|zsh|fish|powershell` prints a completion script. For example:

```bash
source <(ifc completion bash)          # current shell
ifc completion zsh > "${fpath[1]}/_ifc" # zsh, permanently
```

Run `ifc completion <shell> --help` for the setup steps of each shell.

---

# Quickstart

### Publish your own interface

```bash
ifc init                              # writes ifc.yaml and .ifc/manifest.json
ifc add api/openapi.yaml rest-api     # track a spec file as an owned interface (or: ifc scan)
ifc lint                              # score every owned interface
ifc commit --notes "First version"    # snapshot owned files into .ifc/manifest.json
ifc login                             # browser device login to ifc7.dev
ifc push                              # create the interface on the hub and upload revisions
```

`ifc commit` works offline; you need `ifc login` only from `ifc push` on. The first `ifc push` of an interface asks which owner (you or one of your organizations) it belongs to, then records its hub `ref` in `ifc.yaml`.

### Use someone else's interface

```bash
ifc use ifc7.dev/i/interface-7/rest-api   # or interface_<id>
ifc fetch                                  # pull its revisions into .ifc/manifest.json
```

### Work offline on any file

```bash
ifc lint path/to/spec.yaml
ifc compare old.yaml new.yaml
ifc generate path/to/openapi.yaml --module example.com/petstore
ifc collection validate workflows.arazzo.yaml --interface path/to/openapi.yaml
```

---

# Project files

`ifc init` creates two things at the root of your repository.

**`ifc.yaml`** lists the interfaces the project cares about:

```yaml
use:                                   # interfaces owned by someone else, read-only here
  - ref: ifc7.dev/i/interface-7/rest-api
own:                                   # interfaces this repository publishes
  - name: rest-api                     # local name used by ifc commands
    path: api/openapi.yaml             # the specification file
    ref: ifc7.dev/i/my-org/rest-api    # set by the first ifc push
```

**`.ifc/manifest.json`** holds interface metadata and revisions (checksum and the base64 specification), written by `ifc commit` and `ifc fetch`. It can stay out of git: a missing manifest is treated as empty.

---

# Commands

Run `ifc <command> --help` for the full description of any command.

### Project and hub

| Command | What it does |
| --- | --- |
| `ifc init` | Create `ifc.yaml` and `.ifc/manifest.json` in the current directory. Fails if `ifc.yaml` exists. |
| `ifc login` | Authenticate with ifc7.dev through a browser device login. Works from any directory. Credentials are stored in your user config directory (`<config dir>/ifc/credentials.json`, e.g. `~/.config/ifc` on Linux, `~/Library/Application Support/ifc` on macOS). |
| `ifc use <ref>` | Add a hub interface (`ifc7.dev/i/<owner>/<name>` or `interface_<id>`) to the `use` list. Needs a login. |
| `ifc fetch` | Pull metadata and revisions for every `use` entry and every owned interface with a `ref` into the manifest. `--owned` fetches only owned interfaces. Needs a login or `IFC_TOKEN`. |
| `ifc add <path> <name>` | Track a local OpenAPI or JSON Schema file as an owned interface. If the file does not exist, offers to create it. |
| `ifc scan [path]` | Find OpenAPI and JSON Schema files (YAML or JSON) not yet in `ifc.yaml` and pick which to add. Skips `.git`, `node_modules`, `vendor` and similar directories. |
| `ifc commit` | Snapshot every owned file into the manifest as its latest revision. May prompt for a description (new interfaces) or notes; `--notes` sets the notes for every revision. |
| `ifc push [ref]` | Push committed owned interfaces (or just one) to the hub, creating any that have no `ref` yet. `--json` prints a report. |
| `ifc status` | Show each owned interface as `clean`, `modified`, `new`, `missing` or `error` against the manifest. Local only. |
| `ifc diff <name\|slug>` | Print a unified diff of an owned file against its latest manifest revision. Local only. |
| `ifc checkout [name\|slug]...` | Write owned files from the latest manifest revision (after `ifc fetch`). Creates missing files and skips locally modified ones unless `--force`. |

### Specification tools

| Command | What it does |
| --- | --- |
| `ifc lint [name\|path]...` | Lint specifications and print a 0-100 quality score; with no arguments, all owned interfaces. Can apply hub policy and gates; see [Governance](#governance). |
| `ifc compare <before> <after>` | Run the default change detector and print whether the change is breaking. Both must be the same type (OpenAPI or JSON Schema). `--changes` lists every change. Breaking changes do not fail the command. |
| `ifc generate <name\|path>` | Generate a Go SDK from an OpenAPI specification. See [Code generation](#code-generation). |
| `ifc collection validate <file>` | Validate a collection offline. See [Collections](#collections). |

Every `<name>` argument is an owned interface name from `ifc.yaml`; `lint`, `compare`, `generate` and `collection validate` also accept file paths.

The global `--non-interactive` flag makes any command fail instead of prompting.

Two more global flags control the network: `--timeout <duration>` stops the whole command after that long, such as `90s` or `5m` (default: no limit), and `--retries <n>` sets how many times a failed read from the hub is retried, from 0 to 10 (default 3).

Three global flags control how much `ifc` says on stderr; stdout stays the same. `-q`/`--quiet` prints only results and errors. `--verbose` prints more detail, such as the files `ifc` writes (`lint -v` also prints more findings). `--debug` logs every hub request with its status and duration, and includes `--verbose`. `--quiet` cannot be combined with the other two.

---

# Code generation

`ifc generate` builds a Go SDK from an OpenAPI specification with the default generator plugin (`openapi-go@v1`). It is the same generator, built on the [ifc7 fork of oapi-codegen](https://github.com/ifc7/oapi-codegen), that the hub uses for the SDKs of published releases, so local output matches what `go get` on a hub SDK gives you.

```bash
ifc generate rest-api                                   # owned interface → gen/<spec file name>/
ifc generate api/openapi.yaml -o internal/api           # into a package of an existing module
ifc generate api/openapi.yaml -o sdk --module example.com/acme/sdk --version v1.2.0
```

It writes three files:

| File | Contents |
| --- | --- |
| `types.gen.go` | models for the specification's schemas |
| `server.gen.go` | a strict `net/http` server interface and handler |
| `client.gen.go` | an HTTP client |

| Flag | Meaning |
| --- | --- |
| `-o, --out <dir>` | Output directory. Default `gen/<spec file name>`. |
| `--module <path>` | Write a `go.mod` for this module path, making the output a standalone module. Without it, the code is meant for a package inside an existing module: add the modules listed after the run to that module's `go.mod` (`go mod tidy` does it). |
| `--package <name>` | Go package name. Default: from the output directory. |
| `--version <v>` | Version recorded in the generated code. Default `v0.0.0`. |
| `--lang <lang>` | SDK language. Only `go` so far. |

JSON Schema interfaces and specifications with external `$ref`s are not supported yet.

---

# Collections

`ifc collection validate <file>` validates a collection source file offline, with the same checks the hub runs when a collection version is created. Nothing is fetched: Arazzo source descriptions and remote `$ref`s are not loaded.

| Format | Checks |
| --- | --- |
| `ARAZZO_1_0` | Arazzo 1.0 workflows, linted with Vacuum's recommended Arazzo rules |
| `POSTMAN_2_1` | Postman Collection v2.1 |
| `JSON_SCHEMA_TEST_SUITE` | JSON Schema Test Suite files; each test's data is checked against its schema |
| `OPEN_COLLECTION_1_0` | OpenCollection 1.0, against the pinned OpenCollection schema |

The format is detected from the file, or set with `--format`. `--interface <name|file>` binds the collection to a specification: Arazzo steps and Postman and OpenCollection requests are checked against its OpenAPI operations, and a test suite's schemas can `$ref` the interface schema by its `$id`. Those checks are warnings. `--strict` fails on warnings too, and `--json` prints a JSON report.

Exits 0 when there are no errors and 3 when there are. Other failures exit with the codes in [Exit status](#exit-status).

---

# Governance

`ifc lint` can reach the same pass or fail as the hub before you push:

```bash
ifc lint --gate push                           # every owned interface, against the hub's push gates
ifc lint rest-api --gate release --release-version 2.0.0
ifc lint --hub                                 # the hub's ruleset, weights and waivers, no gates
ifc lint api/v0.yaml --ruleset openlint.yaml --fail-on error
ifc lint api/v0.yaml --baseline old.yaml --breaking block --fail-on warn --new-only
```

| Flag | Meaning |
| --- | --- |
| `--hub` | Lint with each interface's effective policy: the organization, group and interface ruleset layers, score weights, inline-ignore setting, change-scoped rules and active waivers. Needs an owned interface with a `ref`, and a login or `IFC_TOKEN`. |
| `--gate push\|release` | Like `--hub`, and evaluate the gates the hub runs at that stage. |
| `--release-version <v>` | The version being released. Required with `--gate release`, for `breaking: requireMajor`. |
| `--ruleset <file>` | Lint with a local OpenLint ruleset. ifc7 ruleset references in `extends` (`https://ifc7.dev/r/{owner}/{slug}/v{n}`) are fetched from the hub without credentials, so only public rulesets resolve. Not with `--hub` or `--gate`. |
| `--baseline <file>\|none` | What breaking-change gates, `scope: new` gates and change-scoped rules (`x-ifc-scope: changed`) compare against. With `--hub` or `--gate` it defaults to the release the hub would use (the latest one, or for `--gate release` the highest one below `--release-version`), and to nothing otherwise. `--baseline-version` gives a file's version. |
| `--fail-on <severity>`, `--min-score <n>`, `--breaking block\|requireMajor`, `--new-only` | Add one blocking gate named `cli`, with or without a hub policy. `--fail-on` takes `error`, `warn`, `info` or `hint`. `--new-only` counts only findings not in the baseline. |
| `--strict` | Fail on advisory gates too. |
| `-v, --verbose` | Print the plugin's raw findings, waived and out-of-scope findings, and changes. |
| `--json` | Print one report to stdout: `passed`, and per interface the policy, baseline, score, findings with their status (`open`, `waived`, `ignored`, `ignored-counted`), out-of-scope findings, changes and the gate outcome. |

`ifc lint` exits with 0 when every interface was linted and no blocking gate failed, and 3 when a gate blocked. When an interface could not be linted, it exits 4 if every such failure was an authentication error, 5 if every one was a hub outage, 6 if `ifc` crashed on any of them, and 1 otherwise (see [Exit status](#exit-status)). Without gates, a low score never fails it.

The check itself is `pkg/governance/check`, the same lint, compare, scope, waiver and gate steps the hub runs on a push. Like the hub, `--gate push` compares with the latest release and `--gate release` with the highest release below `--release-version`. One difference remains: for a `scope: new` gate the hub lints the baseline release with the changes recorded when it was pushed, which the CLI doesn't have, so change-scoped rules apply to the whole baseline document. That can only make the CLI count fewer findings as new when a policy has change-scoped rules.

---

# CI

In CI, `ifc` reads its credentials and hub from the environment and never prompts:

```bash
export IFC_TOKEN=<ifc7 access token>   # used instead of `ifc login`; e.g. an agent token

ifc fetch --owned --non-interactive
ifc lint --gate push
ifc commit --non-interactive --notes "Describe the change"
ifc push --non-interactive --json > result.json
```

- `--non-interactive` is implied when `CI=true` (or `1`) or stdin is not a terminal. Owned interfaces without a `ref` are skipped with a warning; run `ifc push` interactively once to create them.
- `.ifc/` can stay gitignored: a missing manifest is treated as empty.
- `ifc push --json` prints one report to stdout, even on failure, listing each owned interface with `status` `pushed`, `up_to_date`, `skipped`, `failed` or `not_attempted`. Messages go to stderr. It exits 0 only if every interface that was not skipped was pushed or up to date.
- For GitHub Actions, `ifc7/ifc-action` installs `ifc` from the release archives.
- stdout carries only a command's result, such as a report, a diff or JSON. Messages, warnings, errors and prompts go to stderr, so `ifc status > status.txt` saves the table and nothing else.

### Environment variables

| Variable | Effect |
| --- | --- |
| `IFC_TOKEN` | Access token used for every hub request, in place of the stored login. |
| `IFC_HUB_URL` | Hub base URL (default `https://ifc7.dev`; the API is at `<IFC_HUB_URL>/api/v0/`). Refs in `ifc.yaml` keep their canonical host. |
| `IFC_TIMEOUT` / `IFC_RETRIES` | Same as `--timeout` / `--retries`; the flag wins. |
| `IFC_DEBUG` | `1` or `true` is the same as `--debug`; the flag wins. |
| `CI` | `true` or `1` turns on `--non-interactive`. |
| `NO_COLOR` / `CLICOLOR_FORCE=1` | Turn colored output off / force it on. |

### Exit status

Every command exits with one of these codes, so a pipeline can tell "retry later" from "fix the configuration". `ifc --help` prints the same table.

| Code | Meaning | Examples |
| --- | --- | --- |
| 0 | Success | Every interface pushed or up to date; lint passed |
| 1 | General error | Unreadable file, invalid ifc.yaml, any failure that does not fit another code |
| 2 | Incorrect usage | Unknown command or flag, wrong number of arguments |
| 3 | Policy failure | Lint gate blocked, collection invalid |
| 4 | Authentication or permission | Not logged in, login expired, IFC_TOKEN rejected, HTTP 401 or 403 |
| 5 | Hub unavailable | Connection failure, timeout, HTTP 429 or 5xx |
| 6 | Internal error | A crash, which is a bug in ifc |
| 130 | Interrupted | Ctrl-C or SIGTERM stopped the command |

These codes are stable: a code keeps its meaning in later releases. New codes may be added, so treat any non-zero code you do not recognize as a failure.

After an error, `ifc` prints a hint on the next line when there is a clear next step, such as `Run 'ifc login', or set IFC_TOKEN.` A crash prints `internal error` with a link for reporting it and exits 6; run the command again with `--verbose`, where it has that flag, or `--debug` to include the stack trace.

---

# Development

```bash
make compile   # build bin/ifc with version info, without regenerating code
make build     # go generate ./... then compile
make test      # tests with a coverage report (coverage.html)
make test-ci   # tests without coverage, as CI runs them
make lint      # golangci-lint
```

The public Go packages are usable as libraries:

- `pkg/spec` – detect and parse OpenAPI and JSON Schema documents
- `pkg/plugins` – the lint, compare, generate and collection plugins and their v1 contract
- `pkg/governance` – rulesets, findings, policies, waivers, gates and the `check` pipeline the hub shares

### Releasing

Push a `v*` tag (e.g. `git tag v0.0.4 && git push origin v0.0.4`). The Release workflow runs lint and tests, then [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`) builds the binaries and publishes the release. Check the config locally with `goreleaser release --snapshot --clean`.

---

# Built on

- [libopenapi](https://github.com/pb33f/libopenapi) — parse and compare OpenAPI documents
- [vacuum](https://github.com/daveshanley/vacuum) — lint OpenAPI, JSON Schema and Arazzo
- [jsonschema](https://github.com/kaptinlin/jsonschema) — detect and validate JSON Schema
- [oapi-codegen](https://github.com/ifc7/oapi-codegen) (ifc7 fork) — generate Go SDKs

---

# Contributing

Issues and pull requests are welcome.
