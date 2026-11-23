# The jig file, key by key

A jig is one YAML file. Like a GitHub Actions workflow, it has no `apiVersion` or `kind`: the keys are the document. The parser is strict: an unknown key is an error, and validation reports every problem at once.

| Key | Holds | More |
| --- | --- | --- |
| `name`, `description` | What it is | |
| `env` | Variables for the run | [env.md](env.md) |
| `services` | Your app's services, as in Compose | [services.md](services.md) |
| `volumes` | Named volumes the services mount | [services.md](services.md#named-volumes) |
| `data` | Data services: Postgres, MariaDB, RabbitMQ, Redis, Kafka | [data.md](data.md) |
| `helm`, `apply`, `wait` | Charts and manifests that stand while you work | below |
| `ui` | A UI on the cluster | [develop.md](develop.md#the-ui) |
| `cluster` | Which cluster, rarely needed | below |
| `steps` | Actions, in order: apply, helm, delete, commands | below |
| `checks` | What must be true | [checks.md](checks.md) |
| `guards` | Checked at the end of the run | [checks.md](checks.md) |
| `onFailure`, `finally` | What to run when it fails, and at the end | [checks.md](checks.md) |
| `imports` | Other jigs, run after this one | below |
| `functions` | Template functions of your own | |

A run goes in this order: everything that stands (cluster, services, data, charts, manifests, UI), then the steps, then the checks, then the report, which is always written. A check can run at the start (`after: start`), right after a named step, or after the last step (`after: steps`, the default).

## What stands while you work

- **`cluster`:** `provider: kind` (the default) creates a cluster; `provider: none` runs without one, for commands only. `name` names it. Run against an existing cluster instead (`--use-current`, `--context`) and jig deletes nothing it did not create.
- **`services`:** see [services.md](services.md).
- **`volumes`:** named volumes; see [services.md](services.md#named-volumes).
- **`data`:** the data services the app uses, declared instead of installed by hand; see [data.md](data.md).
- **`helm`, `apply`, `wait`:** charts and manifests that are always there, such as namespaces, a storage class or an ingress controller. An apply entry and a chart can carry a `description`, shown by `jig plan` and in a render's README.
- **`ui`:** `ui: true` installs a UI on the cluster (Headlamp, with a shell into the containers) with `jig up` and `jig run --keep`. The map form scopes it; see [develop.md](develop.md#the-ui).

## Steps

An ordered list. Each step has one action and an optional `name`, which checks can refer to with `after:`. `start` and `steps` are taken by `after:`, so a step can't use them as its name.

| Action | Does |
| --- | --- |
| `apply` | Applies a manifest: one path, a list, or entries with their own `wait`. |
| `helm` | `helm upgrade --install`: a first run installs, a later one upgrades. |
| `delete` | Deletes what the files declare. It doesn't wait for finalizers: the checks after it wait for what the deletion brings about. |
| `commands` | Runs commands from the jig's folder; an exit code other than the expected one (0 by default) fails the step. |

Any step can also take `wait` (resources to wait for after the action), `restart` (Deployments, StatefulSets or DaemonSets to roll out and wait for: for a workload reading a ConfigMap or Secret the step changed, which neither `kubectl apply` nor `helm upgrade` restarts), and `keep` (see [Imports](jig-file.md#imports)).

Steps are a list, not fixed blocks, because the order is yours: a chart may need manifests first, and a jig may act on the app between checks.

## Imports

`imports` runs other jigs after this one. Each is a whole run with its own services, data, steps, checks and result, listed under the parent's report.

```yaml
name: shop-suite
description: Every shop jig, on one cluster

imports:
  - ./api/jig.yaml                 # a path alone
  - path: ./worker/jig.yaml
    wait: 5s                       # pause before it starts
  - path: ./upgrade/jig.yaml
    freshCluster: true             # its own cluster
```

A jig with only `imports` is a suite: it lends its cluster to the imports that share one.

- `freshCluster: true` gives an import its own cluster; `context: <name>` runs it in that kubeconfig context, a cluster jig neither creates nor deletes (one or the other, not both). An import's env is its parent's, with its own winning. Otherwise it shares one: a parent that only imports lends its cluster; a parent that ran its own checks gives its imports a separate `<name>-imports` cluster; an existing context is used as is.
- A shared import undoes everything it did, Helm releases included, except the steps marked `keep: true`. What such a step applied and the release it installed stay for the imports after it: they upgrade the release with their own values, and the parent removes it all once, after the last import. Run on its own, the jig tears the step down as usual.

  ```yaml
  steps:
    - name: platform
      helm: { chart: ./charts/platform, namespace: platform }
      keep: true      # the imports after this one reuse it
    - name: app
      helm: { chart: ./charts/app }
  ```

  Inrun marks its bundle and its own release this way, so each of its imports upgrades one Inrun.
- `wait` pauses before an import starts.

---

Back to the [docs](../index.md).
