# LLM Gateway

An OpenAI-style gateway for chat completions. The full API contract is in
[`api/openapi.yaml`](api/openapi.yaml), where unfinished operations are marked
`x-status: planned`.

## API endpoints

| Method | Path | Purpose | Status |
|---|---|---|---|
| `POST` | `/v1/chat/completions` | Create a chat completion | Partial: Gemini and GLM models, no tool calls |
| `GET` | `/v1/models` | List the models and aliases a key can use | Planned |
| `GET` | `/v1/usage` | Get token usage and cost by day or model | Planned |
| `POST` | `/v1/feedback` | Rate a completion to improve routing | Planned |
| `POST` | `/admin/login`, `/admin/logout` | Sign in as an admin with an ID and password, or sign out | Available |
| `POST`, `GET` | `/admin/users` | Create or list users | Available |
| `GET`, `PUT`, `DELETE` | `/admin/users/{user_id}` | Get, change or delete a user | Available |
| `GET` | `/admin/teams` | List teams | Available |
| `PUT`, `GET`, `DELETE` | `/admin/teams/{team_id}` | Create or change, get or delete a team | Available |
| `GET` | `/admin/teams/{team_id}/members` | List a team's members | Available |
| `PUT`, `GET`, `DELETE` | `/admin/teams/{team_id}/members/{user_id}` | Add or change, get or remove a member | Available |
| `POST`, `GET` | `/admin/keys` | Create a gateway key, or list keys without their secrets | Available |
| `GET`, `PUT`, `DELETE` | `/admin/keys/{key_id}` | Get, change or revoke a key | Available |
| `GET` | `/healthz` | Check that the process is running (not in the OpenAPI file) | Available |
| `GET` | `/readyz` | Check that the gateway can take traffic | Planned |
| `GET` | `/metrics` | Prometheus metrics | Planned |

`/v1` uses `Authorization: Bearer gk_…` with a key stored in Postgres. `/admin` needs
the token from `/admin/login` instead, which lasts 8 hours; keys do not work there.
All sign-ins share a limit of 30 a minute. Chat remembers a key in memory for 10 seconds,
so a revoked key can work that much longer. The team and its `requests_per_minute`
come from the key. A team's `allowed_models` is saved but not enforced yet. Keep
`/readyz` and `/metrics` on the internal network.

Also planned for chat completions: `max_tokens`, `response_format` and tool calls.

## Mechanisms

**Built**

- Gemini and GLM connectors, chosen by model name
- Streaming (skips the semantic cache)
- One retry after a short provider fault, then the fallback model from `MODEL_FALLBACKS`,
  which also takes over after 60 seconds of silence. Neither happens once part of the
  answer has been sent
- Prompt injection checks on user messages: fake chat markers are blocked, and an LLM
  judge decides about other suspicious or long ones. They pass if the judge is off or fails
- Request rate limit per team, set through `/admin`
- Idempotency keys
- Chat keys checked against Postgres, with a short memory cache
- Users, teams, members and gateway keys in Postgres, managed through `/admin`
- Semantic cache (off by default)
- `auto` model routing with rules and a complexity agent (off by default)

**Planned, in build order**

1. More providers
2. Allowed models per team
3. Token limits and monthly budgets
4. Circuit breakers, so a provider that is down is skipped at once
5. Usage records, metrics and tracing
6. Output checks that retry one tier up
7. Evaluation set and feedback loop for routing
8. Routing that considers live latency, price and errors

## Run it locally

```sh
cp .env.example .env   # then add your API keys
go run ./cmd/api
```

The server loads `.env` from the directory you run it in. Variables already set
in your shell take priority.

Send a model name as `model`: `gemini-*` goes to Gemini and `glm-*` to GLM, if its
key is set. `MODEL_ALIASES` adds short names such as `smart`. Without any key the
server starts, but chat requests return `502`. The prompt judge, complexity agent and
semantic cache always need the Gemini key.

The server listens on `:8080`; set `ADDR` to change it. After Ctrl+C or `SIGTERM` it
finishes running answers, which can take 130 seconds. Let your host wait that long, or
press Ctrl+C again to exit at once.

`make generate` builds the chat code from the OpenAPI file, without planned
features. When you build one, add its operation to `api/codegen.yaml` or delete its
action from `api/built.overlay.yaml`.

## Set up Postgres and the first admin

Chat and `/admin` return `503` without it. Set `DATABASE_URL` in `.env` to the same database, then:

```sh
createdb llm_gateway
make migrate                  # creates or updates the tables
go run ./cmd/admin -id ann    # asks for a password
```

Run the second command again to replace a forgotten password. Then sign in on the
[admin website](../admin/README.md) to create teams, keys and more admins.

To change the tables, add a numbered file to `db/schema` that is safe to run twice,
then run `make migrate`. After changing `db/`, run `make generate-db`. After changing an `/admin` operation
in the OpenAPI file, run `make generate-admin`. To run the admin tests, set
`TEST_DATABASE_URL`; they use a temporary schema and are skipped without it.

## Chat from the terminal

With the server running, create a team and a key on the admin website. Then chat with
that key:

```sh
export GATEWAY_KEY=gk_...
go run ./cmd/client -model auto
```

Type `/help` for commands. Set `-url` or `-system` to change the gateway
or the system prompt.
