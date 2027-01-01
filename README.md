# garage-bootstrap

`garage-bootstrap` creates Garage access keys and buckets and grants bucket permissions from YAML. Removing a declaration leaves existing resources and permissions in Garage.

## Commands

| Command    | Behavior                                                                                                |
| ---------- | ------------------------------------------------------------------------------------------------------- |
| `serve`    | Apply the configuration at startup, then serve `GET /healthz` until shutdown. Restart to apply changes. |
| `apply`    | Apply the configuration and exit. Use this for scripts and Kubernetes Jobs.                             |
| `plan`     | Read the current state from Garage, log proposed changes, and exit without writing.                     |
| `validate` | Check YAML and policy references locally without contacting Garage.                                     |

```sh
garage-bootstrap validate --config=bootstrap.yaml
garage-bootstrap plan --config=bootstrap.yaml --admin-url=http://garage-admin:3903
garage-bootstrap apply --config=bootstrap.yaml --admin-url=http://garage-admin:3903
garage-bootstrap serve --config=bootstrap.yaml --admin-url=http://garage-admin:3903
```

## Retries

`serve`, `apply`, and `plan` retry transport errors, HTTP 429, and HTTP 5xx. Other API errors fail immediately. Each request has its own attempt limit. Set `--retry-max-attempts=1` to disable retries.

| Flag                   | Environment variable                   | Default       |
| ---------------------- | -------------------------------------- | ------------- |
| `--retry-strategy`     | `GARAGE_BOOTSTRAP__RETRY_STRATEGY`     | `exponential` |
| `--retry-interval`     | `GARAGE_BOOTSTRAP__RETRY_INTERVAL`     | `1s`          |
| `--retry-max-interval` | `GARAGE_BOOTSTRAP__RETRY_MAX_INTERVAL` | `5m`          |
| `--retry-max-attempts` | `GARAGE_BOOTSTRAP__RETRY_MAX_ATTEMPTS` | `9`           |

`exponential` doubles the initial interval up to the maximum. Nine attempts include the first request and eight waits of 1s, 2s, 4s, 8s, 16s, 32s, 64s, and 128s. These waits total 4m 15s, excluding request time.

`linear` waits the same interval after each failure. Both intervals must be positive, and the maximum must be at least the initial interval.

```sh
garage-bootstrap apply --config=bootstrap.yaml --admin-url=http://garage-admin:3903 \
  --retry-strategy=linear --retry-interval=10s --retry-max-attempts=4
```

## Configuration

Every command requires `--config`. Only `serve` accepts `--listen-address`. The three commands that contact Garage require `--admin-url` and accept `--admin-token` and `--request-timeout`.

| Flag                | Environment variable                | Default          |
| ------------------- | ----------------------------------- | ---------------- |
| `--admin-url`       | `GARAGE_BOOTSTRAP__ADMIN_URL`       | Required         |
| `--config`          | `GARAGE_BOOTSTRAP__CONFIG`          | Required         |
| `--admin-token`     | `GARAGE_BOOTSTRAP__ADMIN_TOKEN`     | Empty            |
| `--request-timeout` | `GARAGE_BOOTSTRAP__REQUEST_TIMEOUT` | `10s`            |
| `--listen-address`  | `GARAGE_BOOTSTRAP__LISTEN_ADDRESS`  | `127.0.0.1:8080` |

Point `--admin-url` at the Garage Admin API. Use `GARAGE_BOOTSTRAP__ADMIN_TOKEN` to keep the token out of command-line arguments.

### Bootstrap YAML

The bootstrap configuration has `users` and `policies`, with Garage's native bucket-level `read`, `write`, and `owner` permissions.

```yaml
users:
  - accessKey: GKEXAMPLEBACKUP
    secretKey: REPLACE_WITH_SECRET
    policy: db-backup

policies:
  - name: db-backup
    buckets:
      - name: db-backups
        read: true
        write: true
```

- **Users** import an access key with `accessKey` and `secretKey`, or let Garage generate one by supplying `name` instead. Garage-generated secrets must be retrieved separately from Garage. Imported key IDs must be valid for Garage. `allowCreateBucket` is optional and defaults to `false`.
- **Policies** are reusable: multiple users may reference the same policy. Their bucket entries declare the global aliases to create and their permissions. The permissions `read`, `write`, and `owner` default to `false`. Garage's `write` includes deleting objects. These policies exist only in bootstrap; they are not Garage IAM objects.

Each policy bucket entry creates one grant for every user assigned that policy. Omitting an entry does not revoke existing Garage permissions. Other Garage users, buckets, and permissions are untouched. Unknown YAML fields, duplicate declarations, and invalid bucket names are rejected.

Keep bootstrap YAML private if it contains secrets, and never commit live credentials. Use a dedicated Garage Admin token with the scopes required for your declarations: `ListKeys`, `GetKeyInfo`, `CreateKey`, `ImportKey`, `UpdateKey`, `GetBucketInfo`, `CreateBucket`, and `AllowBucketKey`.

## Deployment

- **Docker Compose:** [`deploy/compose.yaml`](deploy/compose.yaml). See the short setup below.
- **Kubernetes:** [`deploy/kubernetes/README.md`](deploy/kubernetes/README.md). A Deployment reconciles on startup; Stakater Reloader can restart it when its Secret changes.

For Compose, edit the two local files, then start the service:

```sh
cp deploy/bootstrap.example.yaml deploy/bootstrap.yaml
cp deploy/.env.example deploy/.env
chmod 600 deploy/bootstrap.yaml deploy/.env
# Edit the config, Admin token and LOCAL_UID (from `id -u`).
cd deploy
docker compose up -d --build
```

The health endpoint becomes available after reconciliation succeeds. The Compose example uses `http://host.docker.internal:3903`; change the URL in `deploy/compose.yaml` if needed. Health is available at `http://127.0.0.1:8080/healthz`.

## License

[Apache License 2.0](LICENSE).
