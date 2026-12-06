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
| `POST` | `/admin/keys` | Create a gateway key | Planned |
| `GET` | `/admin/keys` | List keys, without their secrets | Planned |
| `DELETE` | `/admin/keys/{key_id}` | Revoke a key | Planned |
| `PUT` | `/admin/teams/{team_id}` | Set a team's limits, budget and allowed models | Planned |
| `GET` | `/healthz` | Check that the process is running (not in the OpenAPI file) | Available |
| `GET` | `/readyz` | Check that the gateway can take traffic | Planned |
| `GET` | `/metrics` | Prometheus metrics | Planned |

`/v1` and `/admin` use `Authorization: Bearer gk_…`. The planned `/admin`
endpoints need a key with the `admin` scope. Keep `/readyz` and `/metrics` on
the internal network.

Also planned for chat completions: `max_tokens`, `response_format` and tool calls.

## Mechanisms

**Built**

- Gemini and GLM connectors, chosen by model name
- Streaming (skips the semantic cache)
- Regex guardrail and LLM judge for prompt injection
- Request rate limit per team
- Idempotency keys
- Semantic cache (off by default)
- `auto` model routing with rules and a complexity agent (off by default)

**Planned, in build order**

1. More providers
2. Real API keys, with the team taken from the key
3. Token limits and monthly budgets
4. Judge timeout
5. Retries, provider fallback and circuit breakers
6. Usage records, metrics and tracing
7. Output checks that retry one tier up
8. Evaluation set and feedback loop for routing
9. Routing that considers live latency, price and errors

## Run it locally

```sh
cp .env.example .env   # then add your API keys
go run ./cmd/api
```

The server loads `.env` from the directory you run it in. Variables already set
in your shell take priority.

Send a model name as `model`: `gemini-*` goes to Gemini and `glm-*` to GLM, if its
key is set. Without any key the server starts, but chat requests return `502`. The
prompt judge, complexity agent and semantic cache always need the Gemini key.

The server listens on `:8080`; set `ADDR` to change it. Don't use `make run` or
`make generate` until the planned endpoints have handlers: they regenerate the
Go code from the OpenAPI file, and the build then fails.

## Chat from the terminal

With the server running:

```sh
go run ./cmd/client -model auto
```

Type `/help` for commands. Set `-url`, `-team` or `-system` to change the
gateway, team or system prompt, and `GATEWAY_KEY` to change the key.
