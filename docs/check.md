# Checking it works

The same file can say what "working" means, and jig checks it.

```yaml
checks:
  - name: the API is ready
    resources:
      - { kind: Deployment, name: api, ready: true }

  - name: the API answers
    kubectl:
      port-forward:
        - { service: api, port: 8080, path: /health, contains: ok }

  - name: the API connected to its database
    kubectl:
      logs:
        - { labelSelector: jig.intentd.dev/service=api, contains: connected to postgres }
```

Then:

```console
jig it          # start it on a fresh cluster, run the checks, take it all away
```

It prints each check as it passes or fails, and a summary. `jig it --report` also writes `report.md`.

## What a check can ask

What you would ask with `kubectl` if you knew Kubernetes well:

| | Asks |
| --- | --- |
| `resources` | Is it there? Is it ready? |
| `kubectl.get` | What does the object say? (`match:` it in its own shape) |
| `kubectl.logs` | What did it log? |
| `kubectl.exec` | What does a command inside it print? |
| `kubectl.port-forward` | What does it answer over HTTP? |
| `commands` | What does a command on your machine print? |

Each check is retried until it passes or its `timeout` (default 60s) runs out, so it waits for things to start.

## When

```yaml
- name: the flags are applied
  after: flags          # right after the step named flags
```

By default a check runs after your last step. `after: start` runs it as soon as everything is up, before any step.

## In CI

CI runs the same command, `jig it`, on the same file. It exits non-zero when a check fails, and `--report=report.xml` writes JUnit for CI systems that show test results.

## More

[reference/checks.md](reference/checks.md): every kind of check, `match` and `expr:`, checks over time (`stays`, `settles`, `order`), saving a value for later (`capture`), guards, and what to run when something fails.
