# As a library

```go
d, err := jig.FromFile("jig.yaml")      // parse, expand includes; every problem at once
if err != nil { … }
result, err := jig.Run(ctx, d, jig.Options{
	UseCurrent: false,                   // or Context: "kind-dev"
	Services:   []string{"api"},         // narrows services
	ReportFile: "report.json",            // "" writes none; the CLI's bare --report writes report.md
})
```

`jig.Validate(d)` returns every problem; `jig.ValidateWith(d, funcs)` checks templates against your own functions too, when you run with `Options.Functions`. `jig.Plan(d)` returns what a run will do, written as text or JSON (`Write`, or `jig.PlanAndReport(w, d, "json")`), as `jig plan` does; `jig.Render(d)` returns the run as files and a README (`Write(dir)`). `Options.Parallel` bounds concurrent builds and `Options.EcosystemChart` installs another data-services chart.

To develop on it, as `jig up` and `jig down` do:

```go
err := jig.Up(ctx, d, jig.Options{})            // again on what is up: updates it
if path := jig.Standing(d); path != "" {       // the record, while it is up
	err = jig.Down(ctx, path, jig.DownOptions{Clean: true})
}
```

Callers import the `jig` package only: it carries the whole vocabulary (`jig.Declaration`, `jig.Step`, `jig.Check`, the constants and validators), and its packages stay its own.

A caller with its own format maps it onto a `jig.Declaration` and runs that. [Inrun](https://inrun.dev) does: it keeps its e2e spec, maps it with `ToJig()` (its CRDs, bundle and install become ordinary steps), and loads its imports through `Options.Load`, so an Inrun e2e file and a plain `jig.yaml` run the same way.

| Package | Holds |
| --- | --- |
| `jig` | `FromFile`, `Validate`, `ValidateWith`, `Plan`, `Render`, `Run`, `Up`, `Down`, `Standing`, `Discover`, `Suite`, and the vocabulary |
| `check` | The whole offline check: shape, files, images, git, dependsOn, expressions, references |
| `data services` | The data services: the plan, Secrets, install (`data services/operator`: the pinned operators) |
| `gitsource` | Checkouts for images built from repositories, and their cache |
| `spec` | The jig: the `Declaration`, parsing, validation |
| `runner` | The run: cluster, images, data services, charts and manifests, steps, checks by `after`, imports, teardown; jig up's record and jig down |
| `plan` | What a run will do, as text or JSON |
| `render` | The run as files and a README |
| `ui` | The UI: Headlamp, metrics-server, its access (RBAC), tokens |
| `checks` | Checks, side effects and the result; `expect/report` writes it |
| `kubectl` | The kubectl checks |
| `post` | Teardown |
| `cli` | The CLI: `cli.Command()` is the root command |
| `cmd/jig` | Runs it |

---

Back to the [docs](../index.md).
