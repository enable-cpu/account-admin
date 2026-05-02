# account-admin

Standalone Go tool for Sub2API admin account operations.

It supports three workflows:

- `cleanup-errors`: list `status=error` accounts and optionally delete them
- `test-active`: list `status=active` accounts and test them in batches
- `serve`: start a local web console for the same operations

## Features

- Uses `x-api-key` for Sub2API admin authentication
- Reads configuration from `.env`, environment variables, or flags
- Web console keeps the admin key on the local server side
- Batch test jobs support concurrency, fail-fast, and live progress events
- Automatically marks an account as `error` when the test result contains `Provided authentication token is expired`

## Requirements

- Go `1.26.2`
- Reachable Sub2API server with admin API enabled
- Valid admin key

## Configuration

Copy `.env.example` to `.env` and fill in the real values:

```bash
cp .env.example .env
```

```env
SUB2API_BASE_URL=http://127.0.0.1:8080
SUB2API_ADMIN_KEY=replace-with-real-admin-key
```

Loading order:

1. Existing process environment variables
2. `.env` in the current directory
3. Explicit CLI flags

## Build

```bash
go build -o account-admin .
```

## Usage

### Show help

```bash
./account-admin help
```

### List error accounts

```bash
./account-admin cleanup-errors
```

### Delete matched error accounts

```bash
./account-admin cleanup-errors --apply
```

### Dry-run active account tests

```bash
./account-admin test-active --dry-run
```

### Batch test active accounts

```bash
./account-admin test-active --batch-size 10 --concurrency 3
```

### Use an explicit model for all tests

```bash
./account-admin test-active --model claude-3-7-sonnet
```

### Start the web console

```bash
./account-admin serve --listen 127.0.0.1:8088
```

Then open:

```text
http://127.0.0.1:8088
```

## Web console behavior

- `Platform`, `Type`, and `Group` filters are dropdowns
- The browser only talks to the local `account-admin` server
- The local server uses the configured admin key to call the remote Sub2API admin API
- Long-running cleanup and test operations run as local jobs with live updates

## Deployment

### Suggested layout

```text
/opt/subcli/
├── account-admin
├── .env
└── account-admin.service
```

### Copy files to the server

```bash
scp account-admin root@YOUR_HOST:/opt/subcli/account-admin
scp .env.example root@YOUR_HOST:/opt/subcli/.env
scp account-admin.service root@YOUR_HOST:/etc/systemd/system/account-admin.service
```

### Example `.env`

```env
SUB2API_BASE_URL=http://127.0.0.1:8080
SUB2API_ADMIN_KEY=replace-with-real-admin-key
```

### systemd

Install the provided `account-admin.service` file, then run:

```bash
systemctl daemon-reload
systemctl enable --now account-admin
systemctl status account-admin
```

### Restart after updating the binary

```bash
systemctl restart account-admin
```

### Docker

Build the image:

```bash
docker build -t account-admin .
```

Run it with environment variables:

```bash
docker run -d \
  --name account-admin \
  -p 8088:8088 \
  -e SUB2API_BASE_URL=http://host.docker.internal:8080 \
  -e SUB2API_ADMIN_KEY=replace-with-real-admin-key \
  account-admin
```

Or mount a local `.env` file into `/app/.env`:

```bash
docker run -d \
  --name account-admin \
  -p 8088:8088 \
  -v $(pwd)/.env:/app/.env:ro \
  account-admin
```

### Docker Compose

Copy `.env.example` to `.env`, then start with:

```bash
docker compose up -d --build
```

Stop it with:

```bash
docker compose down
```

The provided `docker-compose.yml`:

- builds from the local `Dockerfile`
- loads variables from `.env`
- exposes `8088:8088`
- restarts automatically unless stopped

Then open:

```text
http://127.0.0.1:8088
```

The container starts with:

```text
account-admin serve --listen 0.0.0.0:8088
```

## Provided deployment files

- `.env.example`: template environment file
- `account-admin.service`: example systemd unit
- `Dockerfile`: container image build file
- `docker-compose.yml`: Compose deployment file

## Notes

- `SUB2API_BASE_URL` may include or omit `/api/v1`
- If `--model` is not provided, the tool uses the first available model returned by the backend for each account
- The web server listens on `127.0.0.1:8088` by default
