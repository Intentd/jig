# Env, every form

The guides use `${{ env.NAME }}` everywhere and `$NAME` in commands. These are all the forms.

`env` declares variables for the run, on the jig and on each check. A value reads them as in GitHub Actions:

```yaml
env:
  HELLO: world

checks:
  - name: greets
    env:
      NAME: jig
    commands:
      - run: echo "$HELLO ${NAME}"                   # the shell expands both
    external:
      - { name: hello, url: "http://web/${{ env.HELLO }}" }  # ${{ env.NAME }}, as in Actions
    resources:
      - { kind: ConfigMap, name: "greeting-${HELLO}", namespace: default }
```

| Form | Expands in | From |
| --- | --- | --- |
| `${{ env.NAME }}` | Every value, commands included (before their shell runs, as in GitHub Actions) | The check's env, then the jig's, then the process environment. A name none of them sets fails the check, or the step, before it runs. |
| `${NAME}` | Every value but commands | The same, by jig |
| `$NAME`, `${NAME}` | Commands | Their shell: the env is exported to every command. Outside commands a bare `$` passes through, so `$patch` and passwords survive. |
| `{{ .env.NAME }}` | Templates | The same values |
| `${ env.NAME }` | CEL | The same values |

Templates (`{{ … }}`) and CEL (`${ … }`) use [KEL](https://github.com/intentd/kel)'s functions, the jig's `functions:` block, and any the caller supplies.

---

Back to the [docs](../index.md).
