# Start

Five minutes, from nothing to your app running on Kubernetes.

## Install

```console
curl -sSL https://raw.githubusercontent.com/intentd/jig/main/install.sh | bash
```

Or `brew install intentd/tap/jig`.

You need Docker (or Podman). jig makes a local Kubernetes cluster for you with [kind](https://kind.sigs.k8s.io), and fetches `kubectl` and `helm` if you don't have them.

## Your first project

```console
jig init my-app
cd my-app
```

That gives you three files: a web page, the `Dockerfile` that serves it, and `jig.yaml`:

```yaml
name: app-image

services:
  hello-web:
    image: hello-web:dev
    build: { context: . }
    ports: [8080]
```

If you know Docker Compose, you can read it: one service, built from this folder, on port 8080. (The starter's `jig.yaml` also has checks and comments; ignore them for now.)

## Run it

```console
jig up
```

The first time, jig creates the cluster, builds your image, and starts it. Then it stays in the foreground:

- open <http://localhost:8080>: *hello from jig*;
- its logs scroll by;
- Ctrl-C stops it, and keeps the cluster so the next `jig up` is quick.

Edit `index.html`, run `jig up` again, and refresh.

## Leave it running

```console
jig up -d       # start it and give the terminal back
jig ps          # is it running?
jig logs -f     # follow its logs
jig down        # stop it
```

## Next

- [Services](services.md): more of your app — env, databases, volumes, several services.
- [Data services](data-services.md): the Postgres or Redis your app uses, as production runs them.
- [Developing](develop.md): everything `up`, `ps`, `logs`, `ui` and `down` do.
- `jig init --list`: more starters.
