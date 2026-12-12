# ADR 0009: Webhooks as hints plus periodic reconciliation

- Status: Accepted
- Date: 2026-10-26

## Context

GitHub webhooks can arrive twice, out of order, or not at all. GitHub does not redeliver failed deliveries automatically ([Redelivering webhooks](https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/redelivering-webhooks)). GitHub expects a 2XX response within 10 seconds ([Best practices](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks)). Webhook payloads have no timestamp for replay protection.

## Decision

- Verify `X-Hub-Signature-256` (HMAC-SHA256, constant-time) ([Validating webhook deliveries](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries)). Cap the body at 25 MB.
- In one transaction: store the raw body in `webhook_deliveries` (primary key = `X-GitHub-Delivery`) and insert a `process_webhook` job. Return 202.
- Treat events as hints. Handlers enqueue a sync that re-reads GitHub. They do not apply payload state directly (exceptions: installation deletion, installation suspension and authorization revocation, which only remove access). A payload never clears a deletion or a suspension; the sync reads the installation from GitHub for that.
- Run `reconcile_installations` every 6 h and when the worker starts. It enqueues a refresh sync for every active installation outside its sync gap. For every installation stored as suspended, it enqueues a sync that re-reads the installation from GitHub, outside the sync gap, unless a sync is already queued or running. This is how a suspension clears when the unsuspend webhook's own sync fails for good and no member signs in. That sync stops after the read while GitHub still reports the suspension, so nothing is collected until GitHub lifts it.
- Replay protection = signature + delivery id deduplication.

Implementation: **Verified** `core/internal/httpapi/routes.go` (route), `internal/httpapi/webhook/deliveries.go` (handler, `maxWebhookBytes = 25 << 20`), `internal/jobs/webhook` (worker), `internal/jobs/maintenance` (reconcile).

## Consequences

- Duplicates and reordering converge to GitHub's state.
- Missed events are corrected within one reconcile interval.
- Each event costs a sync (more GitHub requests than applying the payload). Unique jobs collapse bursts.
- Raw bodies in the database need a retention job (**Planned**).

## Alternatives

- Apply payloads directly as the source of truth: rejected. Ordering and loss make state drift.
- Polling only: rejected. Slower updates and more API cost.
