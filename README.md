# cloud-ca

A small CLI for deploying and managing [Cloud.ru Container Apps](https://cloud.ru/docs/container-apps-evolution/ug/index.html) from a YAML manifest.

> New here? Start with [docs/getting-started.md](docs/getting-started.md): Cloud.ru setup, profile, secrets, certificates, the manifest, first deploy and CI.

`cloud-ca` is deliberately narrow:

- create a Container App;
- idempotently apply changes and publish a new revision;
- manage custom domains;
- show status and logs;
- start, stop, and delete an app;
- look up Certificate Manager certificates by name or DNS name.

It does **not** build or push images, manage DNS, issue certificates, manage databases, or expose an MCP server. Build/push stays in your CI or `just`/Makefile.

## Install

```bash
go install github.com/wett1988/cloud-ca/cmd/cloud-ca@latest
```

Or build from source:

```bash
make build
./bin/cloud-ca version
```

## Authentication

`cloud-ca` needs an IAM access key and a project ID.

```bash
export CLOUDRU_KEY_ID=...
export CLOUDRU_KEY_SECRET=...
export CLOUDRU_PROJECT_ID=...
```

Alternatively, create `~/.config/cloud-ca/config.yaml` with mode `0600`:

```yaml
default:
  projectId: 00000000-0000-0000-0000-000000000000
  keyId: ...
  keySecret: ...
  registry: registry.cr.cloud.ru
  repository: my-app
```

`registry` and `repository` are optional for app commands and required for
`cloud-ca registry login` / `cloud-ca registry image`.

Use `--profile` or `CLOUDRU_PROFILE` to select another profile. Flags override the environment, which overrides the config file.

Check access:

```bash
cloud-ca auth check
cloud-ca auth whoami
```

## Manifest

```yaml
apiVersion: cloud-ca/v1
kind: ContainerApp

metadata:
  name: zpstat
  description: ZpStat

spec:
  image: registry.cr.cloud.ru/zpstat-rust:20261211-0041-c83b037
  containerName: zpstat-app
  port: 8000
  public: true
  privileged: false

  resources:
    cpu: "0.1"
    memory: 256Mi

  scaling:
    min: 0
    max: 1
    idleTimeout: 120s
    requestTimeout: 60s
    rule:
      type: concurrency
      soft: 8
      hard: 0

  probe:
    liveness:
      http:
        path: /up
        port: 8000
      initialDelaySeconds: 10
      periodSeconds: 10
      timeoutSeconds: 3
      failureThreshold: 3

  env:
    APP_ENV: production
    APP_URL: https://zpstat.example.com

  secrets:
    DATABASE_URL: zpstat-database-url
    APP_KEY: zpstat-app-key

  domains:
    - domain: zpstat.example.com
      certificateName: zpstat-example-com
```

`secrets` maps an environment variable name to a Secret Management secret name. Values are never stored in the manifest. If the secret is stored in a folder, use the full path, for example `zpstat/zpstat-database-url`.

`domains[].certificateName` is resolved through Certificate Manager. You can use `certificateId` instead.

When the diff touches `env`, `cloud-ca` prints only variable names and marks references with `(secret)`. It never prints env values, because the current revision may still contain plain-text secrets.

## Commands

```bash
cloud-ca app apply -f cloud-ca.yaml --dry-run
cloud-ca app apply -f cloud-ca.yaml
cloud-ca app apply -f cloud-ca.yaml --image registry.cr.cloud.ru/app:new-tag
cloud-ca app apply -f cloud-ca.yaml --wait=false

cloud-ca app status -f cloud-ca.yaml
cloud-ca app status -f cloud-ca.yaml --json

cloud-ca app logs -f cloud-ca.yaml
cloud-ca app logs -f cloud-ca.yaml --system --tail 200

cloud-ca app domain add -f cloud-ca.yaml --domain app.example.com --certificate-name app-example-com
cloud-ca app domain remove -f cloud-ca.yaml --domain app.example.com
cloud-ca app domain list -f cloud-ca.yaml

cloud-ca app start -f cloud-ca.yaml
cloud-ca app stop -f cloud-ca.yaml --yes
cloud-ca app delete -f cloud-ca.yaml --yes

cloud-ca cert list
cloud-ca cert list --domain app.example.com
cloud-ca cert get --name app-example-com

cloud-ca registry image --tag 20261211-1331-c83b037
cloud-ca registry login
```

`registry image` prints `registry/repository:tag` and is meant for build/push
scripts. `registry login` reads the profile and runs `podman login` (or
`docker login` with `--engine docker`) using `--password-stdin`; it never prints
the key secret.

`apply` waits until the container is running by default. Use `--wait=false` for fire-and-forget CI steps or `--timeout` to change the wait limit.

`--dry-run` prints the changes and the request that would be sent. It never calls POST or PATCH.

## Apply semantics

- `GET` the existing container.
- If it does not exist, `POST /v2/containers`.
- If it exists, compare only the fields present in the manifest, merge them into the current template, and `PATCH`.
- Omitted fields are preserved. This avoids accidentally resetting a probe or an env var you did not mention.
- The container is always identified by `metadata.name`; `spec.containerName` is the name of the process inside the pod.
- `privileged` and the liveness probe can only be set when the container is created. Changing them later is rejected with a clear error; delete and recreate the container.
- `--image` overrides `spec.image`, which is useful right after a CI push.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success, including "no changes" |
| 2 | usage, manifest, or validation error |
| 3 | authentication or project ID error |
| 4 | Cloud.ru API error |
| 5 | wait timeout |

## Development

```bash
make test
make vet
make build
```

The API client is tested with `httptest`; no real Cloud.ru project is needed for unit tests.

## License

MIT
