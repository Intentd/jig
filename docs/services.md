# Services

Your app's services, written the way Docker Compose writes them.

```yaml
services:
  api:
    image: shop-api:dev
    build: { context: ./api }
    ports: [8080]
    env:
      LOG_LEVEL: debug
  web:
    image: nginx:1.27
    dependsOn: [api]
    ports: ["8081:80"]
```

Each key is a service's name. jig builds what has a `build`, and runs every service, as Compose does.

## Image or build

```yaml
api:
  image: shop-api:dev               # the name to give it
  build:
    context: ./api                  # as in Compose
    dockerfile: Dockerfile.dev      # optional
    args: { VERSION: "1.2" }        # optional, the Dockerfile's ARGs
web:
  image: nginx:1.27                 # pulled if you don't have it, as Compose does
```

## Ports

```yaml
ports: [8080]           # on localhost:8080 while jig up runs
ports: ["8081:8080"]    # localhost:8081 → the container's 8080
```

Other services reach every service by its name, `http://api:8080`, with `ports` or without, as in Compose. `ports` is what puts it on your laptop, and gives it a stable address of its own.

## Env

```yaml
env:
  LOG_LEVEL: debug
# or Compose's list:
env:
  - LOG_LEVEL=debug
  - API_TOKEN               # taken from your shell
envFile: .env               # as Compose's env_file
```

A value can read the jig's own `env:` with `${{ env.NAME }}`. If a variable a service needs is not set, `jig up` stops before it starts anything.

## Volumes

```yaml
volumes:
  data: {}                        # a named volume, kept across jig down
services:
  db:
    volumes:
      - data:/var/lib/data      # named
      - /tmp                    # gone with the container
      - { type: tmpfs, target: /cache }   # in memory
```

Mounting a folder from your laptop (`./src:/app`) is not there yet.

## Order and health

```yaml
web:
  dependsOn: [api]                  # api starts first
  dependsOn: { api: healthy }       # api must be healthy first
api:
  healthcheck:
    test: ["CMD", "curl", "-f", "http://localhost:8080/health"]
    interval: 10s
```

## Networks

```yaml
networks:
  backend: {}

services:
  api:
    image: api:dev
    networks: [backend]
  db-proxy:
    image: proxy:dev
    networks: [backend]
  web:
    image: web:dev           # names none: on "default"
```

As in Compose, services reach each other only on a network they share: `web` can't call `db-proxy`. A service that names no network is on `default`. With no networks anywhere, every service reaches every other.

Only what comes *in* is limited: every service can still call out, and reach your data services.

## Labels

```yaml
api:
  labels: { tier: backend }
  annotations: [owner=platform]
```

Then `jig ps -l tier=backend` and `jig logs -l tier=backend` show just those services.

## From another repository

```yaml
auth:
  image: auth:dev
  git: { url: https://github.com/acme/auth.git, branch: main }
  build: { context: . }
```

jig clones it and builds it there. A local path (`git: { url: ../auth }`) builds your working copy as it is.

## Build it, don't run it

```yaml
operator:
  image: my-operator:dev
  build: { context: . }
  run: false            # built and loaded into the cluster; your chart runs it
```

## Just some of them

```console
jig up --services api,web
```

## More

[reference/services.md](reference/services.md) has everything else: replicas, a command to run before the app starts (`init`), one entry for several services (`forEach`), services from another file (`include`), and every field.
