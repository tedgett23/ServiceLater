# ServiceLater web UI

This SvelteKit application provides the service desk, requester portal, and administration screens. Vite proxies development traffic to the Go API on port 8080. A production build writes static assets to `backend/internal/webui/dist/` for the Go binary to embed.

See the [contributor guide](../CONTRIBUTING.md) for local setup, browser tests, and production builds.
