# Gateway admin

A website to manage the LLM gateway's teams, members, users and API keys. It uses
Next.js, [Saas UI](https://saas-ui.dev/) and Bun.

## Run it

Start the gateway with Postgres first; see
[`llm-gateway/README.md`](../llm-gateway/README.md). Then:

```sh
bun install
bun run dev
```

Open http://localhost:3000 and sign in with your admin ID and password.
`go run ./cmd/admin -id <your ID>` in `llm-gateway` creates the first admin, or sets a
new password if you forgot yours. Add more admins on the Users page.

If the gateway is not on `http://localhost:8080`, create `.env.local`
and set `GATEWAY_URL`.

## How it works

The browser talks only to the Next.js server, and that server calls the gateway's
`/admin` endpoints. Signing in gives a session that lasts 8 hours, kept in a cookie
that page scripts cannot read. The gateway checks the session on every request. API
keys cannot sign in; they only call models.

On the internet, serve the site over HTTPS. The production build marks the cookie as
HTTPS-only; browsers make an exception for `localhost`, but Safari does not.

| Path | Contents |
|---|---|
| `app/` | Pages, and the changes they can make (`actions.ts`) |
| `components/admin/` | Tables and dialogs |
| `components/ui/`, `components/setup/` | Saas UI source, added with `bunx saas-ui add <name>` |
| `lib/gateway.ts` | Calls to the gateway |
| `lib/api.d.ts` | Types from the gateway's OpenAPI file; run `bun run generate` to update them |

Before you commit, run `bun run typecheck`, `bun run lint`, `bun test` and `bun run build`.
