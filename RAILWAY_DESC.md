# Deploy and Host Basic Memory on Railway

[Basic Memory](https://github.com/basicmachines-co/basic-memory), created by [Basic Machines](https://www.basicmachines.co/), is an open-source, local-first knowledge tool that gives AI assistants a persistent memory. Notes are plain Markdown files with observations and wikilink relations, indexed in SQLite and exposed to AI clients as MCP tools. This template runs it as a remote MCP server on Railway, protected by a bearer token, so Claude Code, Cursor, coding agents and bots can all share one memory from anywhere.

This is an unofficial community template, not affiliated with or endorsed by Basic Machines. It runs the open-source (AGPL-3.0) release unmodified. If you would rather have a managed service with sync, backups and mobile apps, see [Basic Memory Cloud](https://basicmemory.com).

## About Hosting Basic Memory

The template deploys a single service built on the unmodified upstream `basic-memory` image. A small Go wrapper, `bmwrap`, is the container entrypoint. It prepares the Railway volume, starts Basic Memory on loopback as an unprivileged user, and serves a reverse proxy on the public port.

Upstream Basic Memory has no authentication on its HTTP endpoints. The proxy requires `Authorization: Bearer <AUTH_TOKEN>` on every request except `GET /health`, so the public URL is safe to give to your MCP clients. Responses stream without buffering, which MCP requires. Your token is never passed on to the Basic Memory process.

Everything lives on one volume mounted at `/app/data`: your Markdown notes, the SQLite index (`memory.db`) and `config.json`. Redeploys and restarts keep all of it. The service shuts down gracefully on SIGTERM, so in-flight sessions drain on redeploy.

## Common Use Cases

- A shared long-term memory for Claude Code, Cursor, Codex and other coding agents, across machines and teammates.
- A memory backend for chat bots and automations that speak MCP over HTTP.
- A private, self-hosted knowledge base whose notes stay readable as plain Markdown.
- A read-only knowledge endpoint for a team (set `BASIC_MEMORY_READ_ONLY=true`).

## Dependencies for Basic Memory Hosting

Basic Memory runs as a single Railway service with one persistent volume. It needs no database, cache or object storage, and the only value you must keep safe is the generated `AUTH_TOKEN`.

### Deployment Dependencies

- A Railway volume mounted at `/app/data`. The template includes it.
- `AUTH_TOKEN`: the bearer token your clients send. The template generates it for you. Keep it secret.
- No database, Redis or object storage is needed, so the template adds no database service. Notes are Markdown files and the SQLite index sits beside them on the volume. Upstream has an optional Postgres backend, which needs the pgvector extension, but this template does not use it.
- Upstream project: https://github.com/basicmachines-co/basic-memory (website: https://basicmemory.com, docs: https://docs.basicmemory.com)

Variables:

| Variable | Set by | Purpose |
| --- | --- | --- |
| `AUTH_TOKEN` | Template (generated) | Bearer token required on every MCP request |
| `BM_TRANSPORT` | Optional | `streamable-http` (default) or `sse` for older clients |
| `BASIC_MEMORY_READ_ONLY` | Optional | `true` hides all write tools |
| `BASIC_MEMORY_DEFAULT_PROJECT` | Optional | Default project name (`main`) |
| `LOG_LEVEL` | Optional | Wrapper log level (`info`) |

### Implementation Details

1. Wait for the first deploy to turn healthy. The first start downloads an embedding model, so allow a minute or two.
2. Open **Settings → Networking** on the service and generate a public domain if one is not already set.
3. Copy `AUTH_TOKEN` from the service **Variables** tab.
4. Connect a client. Use the URL `https://<your-domain>/mcp` and the header `Authorization: Bearer <AUTH_TOKEN>`.

   Claude Code:

   ```bash
   claude mcp add --transport http basic-memory https://<your-domain>/mcp \
     --header "Authorization: Bearer <AUTH_TOKEN>"
   ```

   Cursor and other JSON-configured clients:

   ```json
   {
     "mcpServers": {
       "basic-memory": {
         "url": "https://<your-domain>/mcp",
         "headers": { "Authorization": "Bearer <AUTH_TOKEN>" }
       }
     }
   }
   ```

5. Ask your assistant to save a note, then read it back in a new session to confirm persistence.

To use your own domain, such as `memory.example.com`:

1. Go to **Settings → Networking → Custom Domain** on the service and enter the domain.
2. Add the DNS record Railway shows (usually a `CNAME`, sometimes plus a `TXT` verification record) at your DNS provider.
3. Wait for the domain to verify and the TLS certificate to be issued.
4. Point your clients at `https://memory.example.com/mcp`. `AUTH_TOKEN` stays the same.

A root domain needs a DNS provider that supports `CNAME` flattening or `ALIAS` records. A subdomain is simpler.

Notes:

- Leave `PORT` unset. Railway injects it and the proxy listens on it.
- Run a single replica. SQLite allows one writer.
- To rotate the token, change `AUTH_TOKEN` and redeploy, then update your clients.
- Clients that only speak SSE: set `BM_TRANSPORT=sse`. The endpoint stays `/mcp`.
- The health check is `GET /health`. It returns 200 only once Basic Memory accepts connections.
- Your notes are plain Markdown on the volume, so you can export or back them up at any time.
- Basic Memory is AGPL-3.0. This template runs the unmodified upstream image and adds only the wrapper.

## Why Deploy Basic Memory on Railway?

Railway is a singular platform to deploy your infrastructure stack. Railway will host your infrastructure so you don't have to deal with configuration, while allowing you to vertically and horizontally scale it.

By deploying Basic Memory on Railway, you are one step closer to supporting a complete full-stack application with minimal burden. Host your servers, databases, AI agents, and more on Railway.

---

Basic Memory is created by [Basic Machines](https://www.basicmachines.co/) and licensed under AGPL-3.0-or-later. This template runs the published upstream image (v1.1.0) unmodified. All credit for the software goes to its authors and contributors.

This is an unofficial community template. It is not affiliated with, endorsed by, or sponsored by Basic Machines. "Basic Memory" and "Basic Machines" are names of their respective owners, used only to identify the software. The wrapper added by this template is MIT licensed. Template source: https://github.com/evaloote/basicmemory-railway-template
