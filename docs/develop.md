# Developing

Working in it, day to day, as with `docker compose`.

```console
jig up          # start everything; ports on localhost; Ctrl-C stops it
jig up -d       # start it and give the terminal back
jig ps          # what is running, and how it is doing
jig logs -f     # follow the logs
jig ui          # a UI on it
jig down        # stop it
```

## `jig up`

The first time, it creates a local cluster, builds your images, starts the data services and then your services. In the foreground, every port your services declare is on localhost, and their logs scroll by. Ctrl-C stops it all and keeps the cluster, so the next `jig up` is quick.

**Changed your code?** Run `jig up` again (or `jig up -d` from another terminal): it rebuilds and restarts what changed. Your data services stay as they are, data included.

**Starting over?** `jig up --replace`.

## `jig ps`

```console
jig ps                    # everything
jig ps api                # one service
jig ps -l tier=backend    # by label
```

Ready, restarts, image, ports, and when something is wrong, why: `CrashLoopBackOff`, `ImagePullBackOff`, a rollout that is stuck.

## `jig logs`

```console
jig logs                  # everything so far
jig logs -f api           # follow one service
jig logs -l tier=backend  # by label
jig logs --since 10m
```

Each line is prefixed with its service. Following picks up new pods as they come.

## `jig ui`

```console
jig ui
```

Opens [Headlamp](https://headlamp.dev) on localhost with a token to sign in: every pod, its logs, its CPU and memory, and a shell into the containers. To have it installed with every `jig up`:

```yaml
ui: true
```

## `jig down`

```console
jig down            # stop your services; the cluster, your volumes and your data services stay
jig down -v         # the volumes and data services too, with their data
jig down --clean    # the cluster too
```

## On a cluster you already have

```console
jig up --use-current        # the cluster kubectl points at
jig up --context staging    # or one by name
```

jig then creates no cluster, and `jig down` removes only what jig made.

## More

[reference/develop.md](reference/develop.md): everything each command does, the labels jig puts on what it makes, and scoping the UI. [reference/render.md](reference/render.md): everything a run would apply, as files.
