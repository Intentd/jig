# The command line

```console
jig init          # a starter jig.yaml and its files
jig validate      # is it valid? every problem at once
jig plan          # what a run will do
jig render        # the run as files and a README, to do by hand
jig run           # run it and its imports, and print the report (or: jig it)
jig up            # stand it up, its ports on localhost; Ctrl-C takes it down (-d: detached)
jig down          # take away what jig up stood up
jig ps            # what is up, and how it is doing
jig logs          # print the logs of what is up (-f: follow)
jig ui            # a UI on the cluster, with a shell into the containers
jig clean         # delete the clusters a run kept
jig version

jig run ./...     # every jig.yaml below, as one suite, like go test ./...
```

Each reads `jig.yaml` here, or the file or directory given as an argument or with `-f`. None but `run`, `up`, `down`, `ps`, `logs` and `ui` touches a cluster. `jig logs` reads the jig with `--file` only: `-f` is `--follow`, and its arguments are services.

| Command | Does |
| --- | --- |
| `jig init` | Writes a starter jig from an example pack (`-p/--pack`; `-l/--list` lists them). |
| `jig validate` | Reads the jig, expands its includes and checks it: valid, or every problem at once. |
| `jig plan` | What a run will do, in order: the cluster, the images, the data services, each apply, chart and wait, each step, each check (its kind and target, and what only jig checks), the imports and where each runs, the UI. `--format json` for tools (never a value: a chart's values by key, a Secret's by key); `-o/--output` writes it to a file. |
| `jig render` | The run as files and a README, in run order, nothing secret written: see [develop.md](render.md). `-o/--output` (default `.jig/render`), `--dry-run` lists the files, `--view` prints the ones it names instead of writing. |
| `jig run` | Runs the jig: by default in a kind cluster it creates and deletes afterwards. |
| `jig up`, `jig down` | Stand it up and leave it, recorded for `jig down`; see [develop.md](develop.md). |
| `jig ps` | What is up and how it is doing: the record, each service, the data services, the volumes, the UI. `[service...]`, `-n/--namespace`, `-l/--selector`, `-c/--context`, `-o/--format json`, `--file`: see [develop.md](develop.md#jig-ps). |
| `jig logs` | The logs of what is up, as `jig up` prints them; `-f/--follow`, `--tail`, `--since`, `-l/--selector`, `-c/--context`, and services to pick some: see [develop.md](develop.md#jig-logs). |
| `jig ui` | The UI: see [develop.md](develop.md#the-ui). |
| `jig clean` | Deletes the kind clusters a run left behind on purpose (`--keep`, `--keep=cluster`): the jig's, its `-imports` cluster, and those of its imports. |
| `jig version` | Prints the version. |

`jig run` flags:

| Flag | Does |
| --- | --- |
| `--use-current`, `-c/--context` | Run in the current context, or the one named; no cluster is created or deleted. |
| `--keep` | Leave everything as the run left it: no teardown, the cluster kept. `--keep=cluster` keeps only the cluster the run creates; what the run did is still torn down. Either way kubectl's context is left on the kept cluster, to look at it; without `--keep` it is switched back. |
| `-s/--services` | Narrow `services` to these, by name or image; with none declared, these images are loaded. |
| `--parallel` | How many images build at once (default: min(4, CPUs/2)); `--parallel=1` builds them one after another. |
| `--data services-chart` | The `data-services` chart for `data`: an `oci://` reference or a local chart directory (default: the chart jig pins). |
| `--workers`, `--kind-version` | Shape a cluster the run creates. |
| `--max-failures` | Stop after N failed checks. |
| `--replace` | When the jig is up (`jig up`), tear that down first; without, `jig run` refuses. |
| `--dry-run` | `client` (the default): print what would run. `server`: send the writes to an existing cluster as server dry runs, skipping commands and assertions. |
| `-r/--report` | Also write the report to a file: JSON for `.json`, JUnit XML for `.xml`, else Markdown (`report.md` when no name is given). |
| `--skip`, `--wait`, `--list`, `--limit` | With `./...`: leave out paths, pause between tests, list what a run would find (`--limit` of them). |

`--keep`, `--report` and `--dry-run` take their value with `=` (`--keep=cluster`); written bare, they mean `all`, `report.md` and `client`.

`jig up` runs in the foreground (forwards held until Ctrl-C, which takes it down keeping the cluster); `-d/--detach` stands it up and returns. It takes `--use-current`, `-c/--context`, `-s/--services`, `-p/--parallel`, `--data services-chart`, `-w/--workers` and `--kind-version` as `jig run` does, and `-r/--replace` (tear down what is up and stand it up anew; without, it updates it). `jig down --clean` deletes the cluster too, when jig created it; `-v/--volumes` deletes the named volumes, which it keeps otherwise.

`jig ui` flags:

| Flag | Does |
| --- | --- |
| `-n/--namespaces`, `-r/--restricted` | View, and have a shell into, only these namespaces, or every one but these; in place of the jig's `ui.namespaces`. |
| `-e/--exec` | A shell into the containers (default true); `--exec=false` is views and logs only. |
| `-c/--context` | The cluster: it becomes the current context. |
| `-p/--port` | The localhost port (default 8080, or the next free one). |
| `-t/--token` | Print a fresh token to sign in with, and nothing else. |
| `--uninstall` | Remove the UI and what jig made for it. |

## Every jig in a tree: `./...`

As with `go test ./...`, a path ending in `/...` means every `jig.yaml` below it:

```console
jig validate ./...                  # check each, one line per jig
jig run ./...                       # run them all as one suite, on one cluster
jig run ./e2e/... --skip vendor,testdata --wait 2s
jig run ./... --list                # what a run would find, without running it
```

The jigs run in path order, sharing one cluster the way a suite's imports do. A jig that only imports (a suite of its own) is left out, so its imports don't run twice; `--skip` leaves out paths that match, and `--wait` pauses between jigs.

## The report

The report is written even when standing it up or a step fails: Markdown for people and CI summaries, JSON for machines, JUnit XML for CI systems that show test results natively (GitLab, Jenkins, Azure DevOps, CircleCI, the GitHub test-report actions), by the report file's extension. It lists each check with its result, duration and last output, and each import as its own section.

---

Back to the [docs](../index.md).
