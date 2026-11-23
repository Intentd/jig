# jig render

```console
jig render            # into .jig/render; -o elsewhere, --dry-run lists the files
jig render --view deployment.yaml          # print files instead of writing them
jig render --view hello-web | kubectl apply --dry-run=client -f -
```

`--view` takes paths, comma-separated: a path from the render root, its ending (`deployment.yaml` is every service's, `hello-web/deployment.yaml` one), or a folder (`hello-web`, `03-deploy`), every file under it. The YAML ones come as one stream, each under a `# path` comment, so they pipe into `kubectl` or a validator; a path that names nothing lists the files there are.

The run as files and a README: the manifests, the charts' values, and the commands that apply them, in the order a run takes them, with each check's `kubectl` or `curl` and the check as declared. Follow the README to do the run by hand, without jig, or read it to review what a run applies.

Nothing secret is written: a generated password is `${JIG_PASSWORD_N}` and an env file's value `${KEY}`, which the README generates or loads and fills in through `envsubst`.

---

Back to the [docs](../index.md).
