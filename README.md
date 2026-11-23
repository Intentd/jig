<div align="center">
  <img src="./assets/jig.svg" alt="jig: Compose's simplicity, on the Kubernetes your app runs on" height="64" />

  <p><strong>Compose's simplicity, on the Kubernetes your app runs on.</strong></p>

  <p>
    <a href="https://github.com/intentd/jig/actions/workflows/ci.yml"><img src="https://github.com/intentd/jig/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://pkg.go.dev/github.com/intentd/jig"><img src="https://pkg.go.dev/badge/github.com/intentd/jig.svg" alt="Go Reference" /></a>
    <img src="https://img.shields.io/badge/Go-1.27+-00ADD8.svg" alt="Go 1.27+" />
    <img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License" />
  </p>
</div>

Developers avoid Kubernetes because it looks complex. For the problem it solves, it is. So are Docker and Docker Compose, yet developers love Compose. Why? Because it is simple to use.

jig brings that simplicity to Kubernetes. If developing on the thing your app actually runs on were that simple, would you still develop on anything else?

jig assembles what the Kubernetes community has spent a decade building and proving, so you can develop on it with Compose's simplicity.

## One file

```yaml
name: shop

services:
  api:
    image: shop-api:dev
    build: { context: ./api }
    ports: [8080]
    envFrom: [shop-db]        # the database's address and password
  web:
    image: nginx:1.27
    dependsOn: [api]
    ports: ["8081:80"]

data:
  postgres: { database: shop }  # the Postgres your platform runs, from its operator
  secrets:
    export: { name: shop-db }

checks:
  - name: the API answers
    kubectl:
      port-forward:
        - { service: api, port: 8080, path: /health, contains: ok }
```

The services read as Compose's do: an image or a build, ports, env, volumes, a health check, `dependsOn`, labels.

## Every day

```console
jig up          # a cluster, your images built, everything running; ports on localhost
jig ps          # what is running, and how it is doing
jig logs -f     # follow the logs
jig ui          # a UI on it, with a shell into the containers
jig down        # take it away; the cluster stays for next time
```

Change your code and `jig up` again: it rebuilds and redeploys what changed.

## What production runs

The databases, queues and caches your app uses are declared, not hand-built: Postgres, MariaDB, RabbitMQ, Redis and Kafka, each from the operator that runs it in production. jig installs them and hands your services their addresses and passwords.

Anything else comes the way it always has on Kubernetes: a Helm chart or a manifest.

## Prove it works

```console
jig it          # stand it up on a fresh cluster, run the checks, take it away
```

The checks are what you would ask with `kubectl` if you knew Kubernetes well: is it ready, what does it answer, what did it log. CI runs the same file.

## Install

```console
curl -sSL https://raw.githubusercontent.com/intentd/jig/main/install.sh | bash
```

Or `brew install intentd/tap/jig`, or from source with `make build`.

You need Docker or Podman, and jig makes a local cluster with [kind](https://kind.sigs.k8s.io). Or point it at a cluster you already have (`--use-current`). It fetches `kubectl`, `helm` and kind itself when they are missing.

New to it? `jig init` writes a starter project, and `jig init --list` shows the examples.

## Examples

| Example | What it is |
| --- | --- |
| [`app-image`](examples/app-image/jig.yaml) | Build an image and prove it serves |
| [`stack`](examples/stack/jig.yaml) | Several services, the Compose case |
| [`data`](examples/data/jig.yaml) | An app and its Postgres and Redis |
| [`helm-chart`](examples/helm-chart/jig.yaml) | A chart, and its upgrade |
| [`manifests`](examples/manifests/jig.yaml) | A job that must finish, then be gone |
| [`commands`](examples/commands/jig.yaml) | A script, no cluster at all |
| [`library`](examples/library) | jig from Go |

## Learn more

[The docs](docs/index.md): writing a jig, data services, developing on it, every command, and jig as a Go library.

## Building

```console
make build      # → ~/.jig/bin/jig
make test
make examples   # every example, on kind
```

jig started inside [Inrun](https://github.com/intentd/inrun), which runs its end-to-end tests with it, and is now a separate tool with no dependency on Inrun. It builds on [tools](https://github.com/intentd/tools), [KEL](https://github.com/intentd/kel) and [kind](https://kind.sigs.k8s.io).
