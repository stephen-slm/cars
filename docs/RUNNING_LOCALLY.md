# Running CARS locally

## Prerequisites

- Go 1.27.5 or later, Make, and Docker Engine with API 1.40 or later, BuildKit, and the Docker Compose v2 plugin.
- A Linux Docker daemon. The loader must be able to share its execution directory with the daemon through bind mounts.
- A daemon with the `runsc` runtime for staging or production (`environment=staging` or `environment=production`). Development uses `runsc` when available and Docker's default runtime otherwise. Only use trusted code with the development fallback.

## Start the services

From the repository root:

```bash
# Build the language images. Rebuild after changing the runner.
make build-languages
# Or build just one image for local runner development:
make build-languages/verbose CLANG=rust

# Start PostgreSQL and NSQ.
docker compose up -d --wait

# Build and start in separate terminals.
make build
./bin/cars-api
./bin/cars-loader
```

The API listens on port 8080 over plaintext gRPC. Keep it behind an authenticated TLS proxy; do not expose it directly. The development database and NSQ ports are published on loopback only. Stop the backing services with `docker compose down`. For an existing database on an older PostgreSQL major, back up and migrate the data before replacing it with PostgreSQL 19.

To call `Ping` from Bash:

```bash
make install-tools
./bin/grpcurl -plaintext -protoset <(./bin/buf build --as-file-descriptor-set) \
  localhost:8080 content.consumer.v1.ConsumerService/Ping
```

## Configure the backends

Set the same queue and file storage settings on the API and loader. Flags override their environment variables.

| Flag | Environment variable | Default |
| --- | --- | --- |
| `--database-connection-string` | `DATABASE_CONNECTION_STRING` | Local Compose PostgreSQL on `127.0.0.1:54320` |
| `--nsq-address` / `--nsq-port` | `NSQ_ADDRESS` / `NSQ_PORT` | `127.0.0.1:4150` |
| `--nsq-topic` / `--nsq-channel` | `NSQ_TOPIC` / `NSQ_CHANNEL` | `containers` / `main` |
| `--sqs-queue` | `SQS_QUEUE` | Unset; use NSQ |
| `--s3-bucket` | `S3_BUCKET` | Unset; use local files |
| `--max-concurrent-containers` | `MAX_CONCURRENT_CONTAINERS` | `5` |
| `--wait-time-seconds` | `WAIT_TIME_SECONDS` | `10` (SQS only) |

S3 and SQS use the AWS SDK's standard region and credential configuration. For SQS, configure a dead-letter queue and set the visibility timeout longer than the maximum execution duration, including startup and artifact upload. With local storage the API and loader must share the same temporary directory.

## Verify changes

Run `make test` for Go tests, `make lint` for Go lint, and `make lint-proto` for schema lint. Run `make generate-proto` after schema changes. `make test/e2e` also needs a running Docker daemon with the language images built.
