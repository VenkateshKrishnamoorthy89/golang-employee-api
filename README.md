# Golang Employee API

[![Go CI](https://github.com/VenkateshKrishnamoorthy89/golang-employee-api/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/VenkateshKrishnamoorthy89/golang-employee-api/actions/workflows/ci.yml)

A Go portfolio project for employee management. It implements paginated employee CRUD, PostgreSQL-backed users, bcrypt password hashing, JWT authentication and role-based access, and Redis-backed refresh rotation and list caching. It also demonstrates validated configuration, explicit dependency wiring, versioned SQL migrations, and graceful HTTP shutdown.

## Stack and architecture

Go 1.26.2, standard-library `net/http` and `database/sql`, PostgreSQL 17 with `lib/pq`, Redis 7 with `go-redis`, `golang-jwt`, and bcrypt. Docker Compose runs the local stack. GitHub Actions builds, vets, and tests the Go module.

```mermaid
flowchart LR
    Client --> Router["HTTP router and auth middleware"]
    Router --> Handlers["Employee and auth handlers"]
    Handlers --> Services["Employee and auth services"]
    Services --> Repositories["Employee and user repositories"]
    Repositories --> Postgres[(PostgreSQL)]
    Services --> Redis[(Redis cache and refresh sessions)]
```

The [employee migration](internal/migrations/sql/001_employees.sql) creates generated integer IDs, nonblank names and departments, nonnegative whole-unit salaries, and a department/ID index. The [user migration](internal/migrations/sql/002_users.sql) creates unique normalized usernames, bcrypt hashes, constrained roles, active status, and timestamps. The migration command applies SQL in order under a transaction-scoped lock and records version checksums. A repeat run applies zero migrations when the database is current.

## Run with Docker Compose

Use Docker with Compose and keep the demo on your machine. The stack publishes only the API to loopback. PostgreSQL and Redis stay on the Compose network.

1. Copy [.env.example](.env.example) to an ignored local `.env`. Set `DB_USER`, `DB_PASSWORD`, and `DB_NAME` for this dedicated demo. Supply a freshly generated `JWT_SECRET` with at least 32 random bytes. For example, set it for the current PowerShell session:

   ```powershell
   $env:JWT_SECRET = [Convert]::ToBase64String([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
   ```

2. From this directory, start the dependencies, build the image, and apply migrations before starting the API:

   ```powershell
   docker compose up -d --wait postgres redis
   docker compose build api
   docker compose run --rm --no-deps api /app/migrate up
   ```

3. To create an administrator, pipe a password from a masked prompt. Provisioning creates a new account and refuses to overwrite an existing username.

   ```powershell
   Read-Host -MaskInput "Administrator password" | docker compose run --rm -T --no-deps api /app/provision-admin local_admin
   ```

4. Start the API and check readiness.

   ```powershell
   docker compose up -d api
   Invoke-RestMethod http://127.0.0.1:8080/health/ready
   ```

   Use your configured host port if it differs from 8080. `docker compose down` stops the demo and retains the PostgreSQL volume.

### Run with the Go toolchain

With Go 1.26.2 and dedicated PostgreSQL and Redis services, use the environment template to set connection addresses, credentials, `JWT_ISSUER`, `JWT_AUDIENCE`, and the signing secret. The native defaults require verified PostgreSQL TLS and Redis TLS. Set `DB_SSLMODE=disable` and `REDIS_TLS=false` only for isolated local services without TLS. The environment takes precedence over `.env`.

```powershell
go run ./cmd/migrate up
Read-Host -MaskInput "Administrator password" | go run ./cmd/provision-admin local_admin
go run ./cmd/api
```

## API

The [OpenAPI 3 specification](docs/openapi.json) describes request and response schemas, bearer authentication, and error statuses. Send JSON bodies with `Content-Type: application/json` and protect employee requests with `Authorization: Bearer <access_token>`.

| Method | Path | Access | Success |
| --- | --- | --- | --- |
| POST | `/api/v1/auth/register` | Public | `201` with username and ordinary role |
| POST | `/api/v1/auth/login` | Username and password | `200` with access and refresh tokens |
| POST | `/api/v1/auth/refresh` | Refresh token | `200` with a replacement pair |
| POST | `/api/v1/auth/logout` | Refresh token | `204` |
| GET | `/api/v1/employees` | User or admin | `200` with a page and filtered total |
| GET | `/api/v1/employees/{id}` | User or admin | `200` with one employee |
| POST | `/api/v1/employees` | Admin | `201` with an employee and `Location` |
| PUT | `/api/v1/employees/{id}` | Admin | `200` with the full replacement |
| DELETE | `/api/v1/employees/{id}` | Admin | `204` |
| GET | `/health/live` | Public | `200` when the process responds |
| GET | `/health/ready` | Public | `200` when PostgreSQL and Redis respond, otherwise `503` |

Registration and login take `username` and `password`. Registration normalizes usernames to lowercase and requires 12–72 UTF-8 password bytes without control characters. Refresh and logout take `refresh_token`. Employee creation and replacement require `name`, `department`, and integer `salary` in whole units of the demo currency.

List query parameters are `page` (1–10000, default 1), `limit` (1–100, default 20), exact `department`, `sort` (`id`, `name`, `department`, or `salary`), and `order` (`asc` or `desc`). The default is ascending ID. Responses include `items`, `page`, `limit`, and `total`. For example, `GET /api/v1/employees?department=Engineering&sort=salary&order=desc`.

## Tests

```sh
go mod verify
go build -mod=readonly ./...
go vet -mod=readonly ./...
go test -mod=readonly ./...
```

The standard suite checks configuration, routing, role authorization, token validation, request validation, cache behavior, and concurrency with small substitutes. Unit tests and live integration tests run separately.

| Final validation | Result |
| --- | --- |
| Go formatting, module verification, build, and vet | Passed |
| Default Go tests | Passed, 77 cases across four packages |
| Live PostgreSQL 17 test | Passed, including migration replay, employee CRUD, filtering, and username uniqueness |
| Live Redis 7 test | Passed, including concurrent refresh rotation, failed replacement handling, and cache generation changes |
| Docker and OpenAPI checks | Compose configuration, Dockerfile check, and OpenAPI route and reference validation passed |

Both live tests used disposable containers on dynamically assigned loopback ports. Their containers, network, and volume were removed after the run.

Compile the integration suite without contacting services with `go test -tags integration -run '^$' ./integration`. For a live run, configure a fresh PostgreSQL database named `employee_api_test*` and a dedicated standalone Redis instance. Set `EMPLOYEE_API_INTEGRATION=disposable` and `EMPLOYEE_API_TEST_REDIS_ADDR` to the same confirmed address as `REDIS_ADDR`. Then run `go test -tags integration -count=1 -v ./integration`. The suite applies migrations and writes test fixtures. Use only disposable services.

## From Java to Go

| Familiar Java approach | Go implementation in this project |
| --- | --- |
| Spring controllers and security filters | Method-aware `net/http` routing, handlers, and middleware |
| Spring dependency injection | Constructor calls and explicit wiring in `cmd/api` |
| JDBC or JPA repositories | `database/sql`, parameterized SQL, explicit transactions, and `context.Context` |
| JUnit and MockMvc | Table-driven tests, `httptest`, small interfaces, and opt-in integration tests |

## Demo limitations

Keep this project on loopback and off unrestricted public networks. It has no login rate limiting or account recovery. Logout removes the Redis refresh session, while a previously issued access token remains usable until expiration. Redis rotation assumes a standalone server. Losing the response after successful rotation requires signing in again.

List caching is best-effort. Entries expire after 60 seconds, and a failed generation update can leave a stale page until its TTL expires. Readiness requires both dependencies even though list requests can fall back to PostgreSQL during Redis cache failures. The Compose stack uses unencrypted database connections on its private network.

This project grew out of Go learning exercises by a Java developer. AI assistance supported implementation, review, testing, and documentation during that learning process.

## Related project

Explore the standalone concurrency, HTTP, gRPC, persistence and benchmarking exercises in the [Go Learning Lab](https://github.com/VenkateshKrishnamoorthy89/golang-learning-lab).

## License

This project is available under the [MIT License](LICENSE).
