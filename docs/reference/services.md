# Services, every field

The guide is [../services.md](../services.md). This is all of it.

## Services

- **`services`:** as Compose's, a map keyed by name. A service is an image at the least: its reference (`redis: redis:7`), or a `build` that produces one, built and loaded into the cluster before anything references it. `context` resolves against the jig's directory and `dockerfile` (default `Dockerfile`) against the context, as in Docker Compose; a build without `image` is named `jig-<name>-<index>`. A service runs as a Deployment (and a Service when it has ports), unless it says `run: false`. The key is its name: what `dependsOn`, `--services` and `jig logs` name, and its Deployment's and container's names unless `name` or `containerName` says otherwise. An image a service runs without building it is pulled when your Docker doesn't have it, as Compose pulls it, and loaded with the rest; all are checked before any is loaded, so one that can't be had fails before the cluster is touched. On a cluster jig can't load into (not kind), the cluster pulls it, and jig warns first about one it can't find from here. `--services` narrows them, by name or image, and never adds one; with none declared, its values are the images to load (the CI case, where the just-built image is the point).
- **Services from their repositories**, as Docker Compose runs them: an image can come from `git` (a remote `url`, cloned once into `~/.jig/cache/git` and fetched as `pull` says, `Always` by default or `IfNotPresent`; or a local path, built from its working tree as it is, or from a temporary worktree at a `branch` or `ref`). `build.context` and `dockerfile` then resolve inside the checkout. `dependsOn` names the services whose Deployments come first, as Compose's `depends_on`: a list means each has `started` (its Deployment applied), and `name: healthy` waits for its pods to be ready; services with nothing between them deploy together. A service is never `completed` (it runs as a Deployment): a one-off before it is `init`. `build.args` passes the Dockerfile's `ARG`s (`--build-arg`, values expanded like any other, `${{ env.VERSION }}`) and `build.target` picks a stage, as in Compose. jig installs git when a service uses it. `env` sets variables, as Compose's `environment` (a map, `DATABASE_URL: ${{ data.postgres.url }}`, or a list, `- AUTH_URL=http://auth.default:8080`; a bare `- API_TOKEN` is `${API_TOKEN}`, from the jig's `env` or the shell, and an unset one is an error), and `envFrom` loads Secrets whole. Services are deployed after the data services' Secrets. `labels` and `annotations`, as Compose's (a map, or a list of `key=value`), go on what deploying a service makes: its Deployment, pods, Service and Secrets, beside jig's own labels, which are kept (`app.kubernetes.io/name`, `app.kubernetes.io/managed-by` and `jig.intentd.dev/…` are jig's to set). `jig ps -l` and `jig logs -l` select services by them.

  ```yaml
  services:
    redis: redis:7
    auth:
      git: { url: https://github.com/acme/auth.git, branch: feat/sign-up }
      build: { context: . }
      ports: [8080]
      envFrom: [shop-deps]
    api:
      git: { url: ../api }            # the working tree, uncommitted changes included
      build: { context: . }
      dependsOn: { auth: healthy, redis: started }
      ports: [8090]
      env: { AUTH_URL: "http://auth.default:8080", DATABASE_URL: "${{ data.postgres.url }}" }
  ```

## Named volumes

- **`volumes`:** named volumes, as Compose's top-level `volumes` (`data: { size: 5Gi, storageClass: fast }`, 1Gi and the cluster's default class when left out). A service mounts them with `volumes`, in Compose's form: `data:/var/lib/data` (named: a PersistentVolumeClaim in the service's namespace; the Deployment is then recreated, not rolled), `/tmp` (anonymous: the pod's lifetime), `{ type: tmpfs, target: /cache }`, `:ro` for read-only. Bind mounts of host folders (`./src:/app`) come later: kind needs them when it creates the cluster.

## Running a service

A service runs as a Kubernetes Deployment, plus a Service when it exposes a port. Its settings sit on the service itself, as in Compose:

```yaml
ports: [8080, "8081:9090", { port: 9100, expose: false }]   # container port; host:container; container only
replicas: 2
containerName: app                # the container's name in the pod (default: the service's key)
env: { LOG_LEVEL: debug }
envFile: .env                     # a Secret, loaded with envFrom
envFrom: [shop-db]                # Secrets loaded whole
healthcheck:
  test: ["CMD", "curl", "-f", "http://localhost:8080/health"]   # → an httpGet probe
  interval: 10s
  as: [startup, readiness]        # readiness when as is left out
init:
  - command: ["./migrate", "up"]  # runs to completion before the app starts, the app's image
```

- **`ports`:** `8080` is the container port, forwarded to the same localhost port; `"8081:8080"` forwards localhost 8081 to it (Compose's order). The long form takes `port`, `host`, `forward: false` (a Service port, no forward) and `expose: false` (a container port only: no Service port, no forward).
- **`healthcheck`:** Compose's (`test`, `interval`, `timeout`, `retries`, `start_period`) as Kubernetes probes. A `curl`/`wget` of a localhost URL becomes an `httpGet` probe, so it works on images without curl; other `CMD`s run as `exec`, `CMD-SHELL` through `sh -c`. One check for several probes (`as`), or one per probe (`readiness:`, `liveness:`, `startup:`), not both.
- **`init`:** containers run to completion, in order, before the app's (Kubernetes' `initContainers`, where Compose needs a separate service and `depends_on`). Each needs a `command`; `image` defaults to the app's and is never built here (add a service for another); `env`, `envFrom` and `envFile` as the app's.
- **`envFile`:** one file or a list, as Compose's `env_file`: the variables become a Secret (`<name>-env`), a later file winning, values taken as written.
- **No ports:** it still runs (a worker, say), and still has a name: its Service is headless, so the name resolves to its pods and any port they listen on answers, as in Compose. With `ports`, the Service is a normal one, with an address of its own, load-balanced across replicas.
- **`run: false`:** only builds or loads the image into the cluster, without running it. For an image something else runs (a Helm chart, a manifest), or the CI case where loading it is the point. It can't sit beside run settings like `ports` or `env`.
- **The names:** the Deployment, its Service and the container are named for the service's key (or its `forEach` row); `containerName` renames only the container.

## Networks

`networks:` at the top declares them, as Compose's top-level `networks` (no settings yet), and a service joins some with `networks: [a, b]`. Once any service names one, a service that names none is on `default`, which needs no declaring.

Each network becomes a pod label, `jig.intentd.dev/network.<name>: <jig>`, and one NetworkPolicy per namespace its services are in, letting the network's pods be reached only by pods with that label, from any namespace. Policies limit ingress only: calls out, DNS, and the data services stay reachable. `jig logs`, `jig ui` and port-forwards go through the Kubernetes API, so they keep working. `jig plan` lists each network's services; `jig render` writes the policies.

The cluster must enforce NetworkPolicies for this to hold; on a cluster whose network plugin doesn't, every service still reaches every other.

## One service, several rows: `forEach`

A service with `forEach` stands for one per row, its values templates that read the row as `.item` (and `.index`, and `.<as>` when `as` names it):

```yaml
services:
  api:
    name: "api-{{ .item.ref }}"     # the rows' names; default api-0, api-1
    forEach:
      items:
        - { ref: main,        port: 8080 }
        - { ref: release/1.3, port: 8081 }
    image: "api:{{ .item.port }}"
    git:    { url: https://github.com/org/api, ref: "{{ .item.ref }}" }
    build:  { context: . }
    ports: ["{{ .item.port }}"]
```

- **Rows:** `items` as written, or a `matrix` of values (every combination; keys in name order, the first varying slowest), less the `exclude` rows it matches, plus the `include` rows as written.
- **Names:** rows are `<key>-<index>`; a `name`, which only a forEach service takes and must be a template, names them instead, resolved and slugified (`api-release-1-3`). `dependsOn: [api]` means every row of `api`.
- **When:** rows are made when the jig is read, so `jig plan` lists them. Only the row is there then: run values come in through `${{ env.… }}` and `${{ data.… }}`, which stay for the run.

## Includes for services, apply and helm

Wherever apply entries or Helm releases are listed (at the top of the file, or in a step), an entry can be `include: <file>`, and the file's entries are expanded in its place; among the services, the `include` key names files (one or a list) whose `services:` maps merge in at that place, a name declared twice being an error. The file holds them under the same key, so one file works everywhere:

```yaml
services:
  include: ./e2e/services.yaml           # services: { ... }
helm:
  - include: ./e2e/helm/cert-manager.yaml  # helm: [ ... ]
steps:
  - name: chart
    helm: { include: ./e2e/helm/shop.yaml }  # helm: [ one release ]
```

- Paths in the file (a build context, a manifest, a local chart, a values file) resolve from the file, not from the jig that includes it.
- An entry with `include` sets nothing else, and a step's `helm` is one release, so its file must hold exactly one.
- An include file can include others; a file that includes itself is an error naming the chain.

`steps` and `checks` themselves take no include, so a jig always shows its steps and checks.

---

Back to the [docs](../index.md).
