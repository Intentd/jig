# Checks, every kind

The guide is [../check.md](../check.md). This is all of it.

`checks` is a list of named checks. Each is retried until it passes or its `timeout` runs out.

| Field | Meaning |
| --- | --- |
| `after` | When it runs: `start` (once everything is up, before any step), `steps` (the default: after the last step), or a step's name (right after that step). |
| `resources` | Resource checks: kind, name, namespace, count, readiness, field assertions. |
| `commands` | Commands with an expected exit code and assertions on their output. |
| `kubectl` | `get`, `logs`, `describe`, `exec`, `port-forward` and more, without writing the command. |
| `external` | Calls from the machine running jig (HTTP, Prometheus, Postgres, Redis, Mongo, Kafka) with assertions on what they return. |
| `when`, `or` | Conditions for running it at all. |
| `include` | A file of checks, expanded in place. An include file can include others (one folder per area, say), each path resolved from the file that names it; a file that includes itself is an error. See [`examples/commands`](../../examples/commands/checks.yaml). |
| `onFailure` | Diagnostics when it fails; `stop: true` ends the run after them. |
| `finally` | Side effects after it, whatever happened: undo what it changed. |

A failing check is recorded and later ones still run, unless `onFailure.stop` says otherwise. The jig's own `onFailure` runs once when the run fails, and its `finally` once at the end of every run.

## Including kubectl entries

Any list under `kubectl` (`get`, `logs`, `exec`, `port-forward`, `apply` and the rest) can take `include: <file>`, in a check, `onFailure` or `finally`. The file is written like a `kubectl:` block, and the include takes the list under the same key. So one file can hold a service's `get`, `logs` and `exec` checks, and each list includes it:

```yaml
checks:
  - name: api
    kubectl:
      get:
        - include: ./checks/api.yaml     # the file's get: entries
      logs:
        - include: ./checks/api.yaml     # the file's logs: entries
```

An include sets nothing else beside it. Paths in the file (an `apply` file, a snapshot) are read from the file's folder, and files can include other files.

## Counting lines: `countLines:`

`countLines:` turns the output into a number: how many of its lines match. Then you check that number with `equals`, `min`, `max` or `between`. It works on logs, commands, and every `kubectl` check.

Give it one text, or a list. A line counts if it matches any of them. Plain text works as it is. Pattern symbols (`^` for the start of a line, `$` for the end, `|` for "or") are there if you need them.

```yaml
- name: the migration ran once, not three times
  kubectl:
    logs:
      - labelSelector: app=shop
        container: migrate
        countLines: migrating the shop database
        equals: "1"

- name: the other two waited
  kubectl:
    logs:
      - labelSelector: app=shop
        container: migrate
        countLines:
          - ": waiting"
          - is done already
        equals: "2"
```

`countLines` picks the value, as `jsonPath`, `jq` and `yq` do, so use only one of them in a check.

`kubectl.logs` reads each pod's whole log. `tail: 50` keeps only the last 50 lines of each, as `kubectl logs --tail` does.

## Asking about an object: `json:`, `expr:` and `match:`

Every assertion takes the same operators (`equals`, `prefix`, `contains`, `regex`, `greaterThan`, `between`, `in`, `exists`, and their negations) and `expr:`, expressions that must each come out true (one line, or a list: each is checked on its own, and a failure names the one that failed), written as everywhere else: `${ … }` is CEL, `{{ … }}` a template, both with KEL's functions. `value` is what is asserted on (a number stays a number), and `object` is the whole document: the object a `get` returned, whether the `expr:` sits on the `get` itself or under `json:`. On the `get` itself the two are the same; under `json:`, `value` is just what is at the path.

```yaml
kubectl:
  get:
    - kind: Deployment
      name: shop-api
      namespace: shop
      json:
        - { path: .spec.replicas, equals: "2" }
        - { path: .status.readyReplicas, expr: "${ value == object.spec.replicas }" }
```

`match:` writes the same in the object's own shape, as KUTTL and Chainsaw tests do, and is turned into `json:` assertions, one per leaf: a literal is `equals`, a `${ … }` or `{{ … }}` value is `expr:`, lists are matched element by element, and keys not given are ignored.

```yaml
kubectl:
  get:
    - kind: Deployment
      name: shop-api
      namespace: shop
      match:
        spec:
          replicas: 2
          template:
            spec:
              containers:
                - name: api
                  image: '${ value.startsWith("shop-api:") }'
        status:
          readyReplicas: '${ value >= 2 }'
```

With a `labelSelector`, every object must match (`objects: all`, the default) or one (`objects: any`). A failure names the object and the path: `shop-api-7d9: json .spec.template.spec.containers[0].image: "shop-api:old" fails value.startsWith("shop-api:")`. `match` stands alone in its `get`; `jig validate` compiles every `expr:`.

## Over time and across the run

| Field | Where | Does |
| --- | --- | --- |
| `capture: NAME` | a `json:` entry | Saves the value at its path for later checks: `${{ env.NAME }}`. |
| `stays: 2m` | check | After passing, the checks must keep passing for the window. |
| `settles: 15s` | `kubectl.get` (one object) | The object's `resourceVersion` stops changing for the window. |
| `snapshot: ./file.yaml` | `kubectl.get` (one object) | The object, without status and identity fields, equals the file. Written on the first run; `{file, update: true}` rewrites it on drift. |
| `order:` | check | Objects' timestamps come in the order listed: `[{kind, name, namespace, at: .metadata.creationTimestamp}, …]`. |
| `repeat: 50` | external call | Makes the call 50 times; the assertions read `{count, errors, p50, p95, p99, max, mean}` (ms). |
| `guards:` | jig | Checked at the end of the run: `events` (Warning events), `restarts`, `logs` (`notContains`). |

```yaml
checks:
  - name: before the upgrade
    after: install
    kubectl:
      get:
        - { kind: Deployment, name: api, namespace: shop, json: [{ path: .metadata.uid, capture: API_UID }] }
  - name: the upgrade kept the Deployment, and it stays ready
    after: upgrade
    stays: 1m
    kubectl:
      get:
        - kind: Deployment
          name: api
          namespace: shop
          settles: 10s
          json: [{ path: .metadata.uid, equals: "${{ env.API_UID }}" }]

guards:
  - name: no Warning events
    events: { namespaces: [shop] }
```

---

Back to the [docs](../index.md).
