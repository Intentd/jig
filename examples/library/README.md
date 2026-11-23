# Using jig as a library

Three ways to drive jig from Go, from the least code to the most control. Each loads or builds a declaration, validates it, plans it, runs it, and reads the report: the library's whole surface, described in [`docs/reference/library.md`](../../docs/reference/library.md).

`jig init --pack library` sets it up in your own project, on the jig version you have.

| | Where | The declaration comes from |
|---|---|---|
| A jig file | [`runjig`](runjig/main.go) | YAML on disk, as the CLI reads it |
| jig's types | [`integration/declaration_test.go`](integration/declaration_test.go) | a `spec.Declaration` built in Go, with no file |
| Your types | [`integration/adapter_test.go`](integration/adapter_test.go) | your application's own type, mapped onto jig's |

## A jig file

`runjig` is the smallest program that uses jig: load, validate, plan, run and report, in about eighty lines.

```console
make run                                   # go run ./runjig testdata/jig.yaml
go run ./runjig testdata/jig.yaml report.json
```

## jig's types

`goodGoDeclaration` builds, in Go, the same test as [`testdata/jig.yaml`](testdata/jig.yaml), and the tests validate, plan (as JSON) and run it. `badGoDeclaration` is the typed part of [`testdata/badjig.yaml`](testdata/badjig.yaml): an invalid timeout can be written in Go, an unknown YAML key can't.

## Your types

`TestSpec` is how an application might describe a test, without jig's types in its API. `toJigDeclaration` maps it onto a `spec.Declaration`, and the test runs the result. This is the shape for a tool that has its own format and uses jig underneath.

## Running the tests

They run the commands they declare, so they sit behind the `integration` build tag:

```console
make test                                  # go test -tags integration ./integration/...
```
