# Data services

Your app's database, queue or cache, as production runs it, without setting one up by hand.

```yaml
data:
  postgres: { database: shop }
  redis: {}
  secrets:
    export: { name: shop-deps }          # every address and password, in one place

services:
  api:
    image: shop-api:dev
    build: { context: ./api }
    ports: [8080]
    envFrom: [shop-deps]               # POSTGRES_URL, REDIS_URL, … as env
```

`jig up` installs Postgres and Redis the way production clusters run them, each from its operator, waits until they are ready, and only then starts your app.

## What you can have

| | Your app reaches it at |
| --- | --- |
| `postgres` | `postgres-rw.data:5432` |
| `mariadb` | `mariadb.data:3306` |
| `rabbitmq` | `rabbitmq.data:5672` |
| `redis` | `redis.data:6379` |
| `kafka` | `kafka-kafka-bootstrap.data:9092` (with `topics: [orders]`) |

Each takes an optional `user`, `database` and `password`; the defaults are fine for development, and a password is made up for each run when you give none.

## Giving your app the details

**All of them at once**, as env, the way most apps want it:

```yaml
secrets:
  export: { name: shop-deps }     # POSTGRES_HOST, POSTGRES_PORT, POSTGRES_USER, POSTGRES_PASSWORD, POSTGRES_DATABASE, POSTGRES_URL, REDIS_…
```

and `envFrom: [shop-deps]` on the service.

**Under your own names**, when your app expects something else:

```yaml
secrets:
  define:
    api-db:
      keys: { DATABASE_HOST: postgres.host, DATABASE_PASSWORD: postgres.password }
```

**One value**, in a service's env (or a command or a check):

```yaml
env:
  DATABASE_URL: "${{ data.postgres.url }}"
```

## Look at them

```console
jig ps          # each data service, beside your services
jig logs data   # their logs
```

## More

[reference/data.md](reference/data.md): every field, the operators and their versions, readiness, namespaces, and a cluster you already have.
