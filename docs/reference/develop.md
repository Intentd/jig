# Developing, every detail

The guide is [../develop.md](../develop.md). This is all of it.

```console
jig up        # in the foreground: its ports on localhost; Ctrl-C takes it down
jig up -d     # detached: stand it up and leave it
jig up -d     # again: rebuild and redeploy what changed
jig ps        # what is up, and how it is doing
jig logs -f   # follow its logs, from another terminal
jig ui        # a UI on it, with a shell into the containers
jig down      # take it away; --clean deletes the cluster too
```

## `jig up`

**In the foreground**, as `docker compose up`: once it is up, every port the services forward (`ports`, `host:container`) and the UI are on localhost, printed in one block. A forward follows its Service: when a pod is replaced (a rollout, a restart, `jig up -d` from another terminal) it reconnects to a ready one, on the same port. Ctrl-C takes it down as `jig down` does, keeping the cluster, so the next `jig up` starts on it; a second Ctrl-C leaves it up, and `jig down` finishes.

**Detached** (`-d`), it stands it up and returns: `jig ui` opens the UI, `jig down` takes it down.

Standing it up does everything a run does before its checks: the cluster, the images, the data services, the deployments, the top-level `apply` and `helm`, the steps, and the UI when `ui` is on. No checks and no imports: `jig run` is for those.

What it stood up is recorded in `.jig/up/<name>.json`, beside the jig: `jig down` reads it back. If a step fails, what ran is recorded all the same. Add `.jig/` to your `.gitignore`.

**Again**, on what is up (`jig up -d` while it stands), it updates it: the same cluster, the images rebuilt, loaded and their Deployments restarted (a tag like `api:dev` stays the same, so restarting is what runs the new image), the manifests and charts applied again, the steps run again. The data services are kept as they are, with its passwords, read back from its Secrets: the Deployments still reach it. `--replace` tears it down and stands it up anew.

## `jig ps`

```console
jig ps                 # the record, then each service, the data services, the volumes, the UI
jig ps api -n dev      # one service; only what is in one namespace
jig ps -l tier=backend # the services whose labels match
jig ps -o json         # for scripts
```

As `docker compose ps`, with what only jig knows: whether it is up, down with its cluster kept, or stopped at a failed step (which), the context and cluster, then each service's Deployment (ready, restarts, image, ports, and why a pod isn't running: `CrashLoopBackOff`, `ImagePullBackOff`, read as [KEL](https://github.com/intentd/kel) reads pods, so it says failing when a check would), the data services' namespaces, the named volumes and the UI. A service the jig deploys that is missing from the cluster while it is up says so. A record whose cluster was deleted outside jig shows as gone.

## `jig logs`

```console
jig logs                       # every service's log so far
jig logs -f api worker         # follow two of them until Ctrl-C
jig logs -f -l tier=backend    # the services whose labels match
jig logs --tail 50 --since 10m
```

The logs `jig up` prints in the foreground, from any terminal: each service's pods, and the data services (every pod in their namespaces), each line prefixed and colored by its name. Name services to print only those: a service, or data services namespace. Following, it picks up the pods that come later (a rollout, a restart). It finds them by the labels below, in the context `jig up` recorded (`-c/--context` for another); the jig is `--file`, as `-f` is `--follow`.

## `jig down`

Tears down what `jig up` stood up, newest first, in the context it stood it up in: the UI, the releases, the manifests, and the services' Deployments and Services.

The cluster stays, and the next `jig up` stands up on it. `--clean` deletes it too, and only when jig created it: on a cluster it didn't (`--use-current`, `--context`), it says so before tearing down, and for a kind cluster gives the `kind delete cluster` to run yourself. A record whose context is gone, the cluster deleted outside jig, has nothing to tear down: `--clean` forgets it. Named volumes stay too, with the namespaces they are in, as `docker compose down` keeps them. So do the data services, still running, with their data and passwords: the next `jig up` finds them as they were, and your services log in to the same data. `--volumes` (`-v`) deletes both.

Everything jig makes is labelled `app.kubernetes.io/managed-by: jig`, `jig.intentd.dev/name: <jig>` and `jig.intentd.dev/part` (`service`, `volume`, `data services`, `ui`), and a service's objects `jig.intentd.dev/service`: `kubectl get all -A -l jig.intentd.dev/name=<jig>` shows a jig's own.

While something is up, `jig run` refuses, so a run's teardown never takes away what you're working in: `jig down` first, or `jig run --replace`.

## The UI

```yaml
ui:
  enabled: true
  namespaces: [shop, data]     # optional: short for allowed
  exec: true                   # the default: a shell into the containers
```

`jig up` and `jig run --keep` install it, Headlamp with metrics-server for each pod's CPU and memory, once everything else is up; a run that tears down skips it. `jig ui` forwards it to `localhost:8080` (or the next free port) and prints a token to sign in with; it also installs it on any cluster (`--context`), for a jig without `ui` too.

| | Views | Shell |
| --- | --- | --- |
| By default | the whole cluster, no Secrets | every namespace but the cluster's own (`kube-system`, `kube-public`, `kube-node-lease`, `local-path-storage`) and the UI's |
| `namespaces: [a, b]` (allowed) | `a` and `b` | `a` and `b` |
| `namespaces: { restricted: [c] }` | every namespace but `c` and the cluster's own | the same |
| `exec: false` | as above | none |

Scoped (allowed or restricted), Headlamp has to be told the namespaces in **Settings → Cluster → Allowed namespaces**: `jig ui` prints them. It reads Kubernetes' `view` role, so it never shows a Secret. `jig ui --token` mints another token (one lasts an hour); `jig ui --uninstall` removes it.

## Later: `jig compose`

`jig compose up` and `jig compose down` will stand up a `docker-compose.yaml` as it is, read into a jig, without writing one. Not yet: for now, declare the services in a jig.

`jig render`: see [render.md](render.md).

---

Back to the [docs](../index.md).
