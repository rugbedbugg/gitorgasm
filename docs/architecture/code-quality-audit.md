# Code-quality audit: core, scoring and web

Audit date: static review at commit `97a91c0ad808fdcd3f0d67d8e9d31269f6743025`; production checks 2026-12-12 (11:00–11:25 UTC); local runtime checks 2026-12-12. Scope: the Go `core`, the Rust `scoring` crate and the Next.js `web` app, with their tests, `tests/performance/lang-bench`, the CI workflows and the Makefile, reviewed against 20 skills. The findings were written against that commit, and their Evidence line numbers still refer to it. Each finding now ends with a **Disposition** line from the fix branch `fix/code-quality-audit` (section 10 lists them by outcome). Sources: static reading; local runs (§9); read-only production through `kubectl` on the production context (get, logs, top, events) and the signed-in browser (navigation, GET requests and axe only).

Labels:

- **Verified**: a file path or a command proves the statement.
- **Assumption**: not proven. Check before you rely on it.
- **Decision**: a choice that this document makes for Gitorgasm.
- **Proposal**: a recommendation for the owner to accept or reject.
- **Decision needed**: the fix depends on an owner choice.

Severity:

- P0: exploitable security hole, cross-tenant exposure, data loss or corruption, or a crash or hang on a normal production path.
- P1: a correctness bug with a user-visible wrong result, a resource leak, a missing timeout that can hang, an a11y blocker, or a large performance problem on a main path.
- P2: a robustness gap likely to cause a future bug, a missing test on a critical path, a CI gap, or a significant maintainability or cost problem.
- P3: a minor consistency, idiom or style issue that linters miss.

No tokens, cookies, secret values, request IDs, webhook payloads, contributor logins or GitHub user IDs appear in this document.

## 1. Summary

| Tier | P0 | P1 | P2 | P3 | Total |
|---|---|---|---|---|---|
| Go core | 0 | 0 | 16 | 24 | 40 |
| Rust scoring | 0 | 0 | 6 | 8 | 14 |
| Web | 0 | 2 | 16 | 17 | 35 |
| Total | 0 | 2 | 38 | 49 | 89 |

Labels: Verified 80, Assumption 8, Decision needed 1.

Top findings:

- **WP-01** (P1) Score bars use the wrong scale when the board is not sorted by rank ascending
- **WP-08** (P1) Search box state never resyncs with URL `q`, so it can undo navigation
- **GS-01** (P2) The per-source public report limit is off in production
- **WP-06** (P2) Session → organizations request chain on every shell mount and on the home page
- **WP-17** (P2) Prefetch amplification on dynamic routes
- **WP-18** (P2) Owner probe uses a members-list read that 403s for non-org accounts and refetches on every focus
- **WP-19** (P2) About 1.9–2.0 MiB of first-party JS loads on every route

Decisions needed, and how the fix branch settled them:

- **RS-02** Kept: an empty repository list means no repositories. Go always sends the list, and sync publishes only after full pagination, so a missing list does not happen in practice. `scoring/README.md` documents it and a Go test locks it.
- **GS-01** Not enabled. Forwarded headers stay untrusted. Missing evidence: an origin lock to Cloudflare, Traefik's trusted ranges, and a header Cloudflare overwrites (it appends to `X-Forwarded-For`, so the leftmost entry stays client-controlled). See the GS-01 disposition.
- **GS-04** App-enforced. Owner checks stay live in the API; no database owner marker was added. Documented and tested.
- **RS-05** Removed, after every production, test and benchmark caller was moved to the one remaining entry point.
- **WA-01** (raised during the fix) Owner chose the visible word. Every status label shows it; only the top-bar sync button stays icon-only, with the state in its accessible name.

## 2. Skill coverage

| Skill | Findings |
|---|---|
| rust-async-patterns | Checked `tests/performance/lang-bench/rust/src/bin/hello.rs`; no blocking calls or locks across await; `scoring` is synchronous by design; no finding |
| rust-best-practices | RS-05, RS-10, RS-11 |
| rust-patterns | RS-02 |
| rust-skills | RS-01, RS-03, RS-04, RS-06, RS-12, RS-13 |
| rust-testing | RS-07, RS-08, RS-09, RS-14 |
| golang-benchmark | GT-06 |
| golang-code-style | GT-09, GT-14, GT-15, GT-16, GT-20, GT-21 |
| golang-concurrency | GC-02, GC-06 |
| golang-context | GC-01, GC-05, GC-08, GC-09, GC-10, GC-12 |
| golang-continuous-integration | GT-04, GT-07, GT-18 |
| golang-testing | GT-01, GT-02, GT-03, GT-05, GT-08, GT-10, GT-11, GT-12, GT-13, GT-19 |
| golang-troubleshooting | GC-03, GC-04, GC-07, GC-11 |
| golang-security | GS-01, GS-02, GS-03, GS-04, GS-05, GS-06, GS-07, GS-08 |
| react-patterns | WP-01, WP-10, WP-12 |
| react-performance | WP-02, WP-03, WP-05, WP-06, WP-07, WP-11, WP-15, WP-17, WP-19 |
| react-state-management | WP-04, WP-08, WP-09, WP-16, WP-18 |
| react-testing | WA-05, WA-07, WA-08, WA-09, WA-10, WA-15 |
| frontend-a11y | WA-01, WA-06, WA-12, WA-13, WA-14, WA-16 |
| frontend-patterns | WP-13, WP-14 |
| typescript-advanced-types | WA-02, WA-03, WA-04, WA-11 |

## 3. Production evidence

All items were gathered read-only on 2026-12-12 between 11:00 and 11:25 UTC, and all are Verified.

- **PROD-1** (2026-12-12) Workloads are healthy: `api`, `worker` and `pgbouncer` run 1/1, and `postgres-0` runs 1/1 on a digest-pinned `postgres:18.7-alpine`. `pgbouncer` restarted twice, last at 07:17Z, at the same time as `postgres-0`; that is a node event, not a code issue. No WARN or ERROR log lines since the 10:49Z deploy.
- **PROD-2** (2026-12-12) Server-side median `duration_ms` from the api access log: `/v1/me` 3 ms, `/v1/organizations` 13.5 ms, `/sync` 15.5 ms, `/scores` 31 ms, `/analytics/overview` 61 ms. The GitHub-bound routes are slower: `/access` 491 ms, `/administration` 253 ms, `/administration/members` 270 ms, `/administration/invitations` 254 ms.
- **PROD-3** (2026-12-12) In the browser each API call takes about 330–450 ms through the Vercel rewrite, against 3–15 ms on the server. On every org page `/api/v1/me` and `/api/v1/organizations` run one after the other (on one org page: `me` at 1993 ms, `organizations` at 2381 ms), and both start only after hydration, 1.0–3.6 s after navigation. Evidence for WP-06.
- **PROD-4** (2026-12-12) Every route loads about 1.9–2.0 MiB of decoded first-party JS in 22–24 `/_next/static` chunks, the plain organization list included. The largest chunk is 402 KiB. Document TTFB plus SSR takes 0.65–2.15 s per org page. Evidence for WP-19.
- **PROD-5** (2026-12-12) The scores page fired 28 RSC `?_rsc=` prefetches (6 sidebar links, 10 contributor rows fetched twice). Other pages: overview 24, analytics 29, people 26, repositories 15, access 15, contributor 17. Every prefetched route is dynamic (`private, no-store`), and the api log shows bursts of 5 sync GETs, one per prefetched org card. Evidence for WP-17.
- **PROD-6** (2026-12-12) For a personal-account installation the owner probe (`GET …/administration/members?page=1&per_page=10`) returns 403 `unsupported_account` with the message "organization owner access is required" on every load and every window focus. It costs 752 ms in the browser and about 270 ms on the server. Evidence for WP-18 and GT-21.
- **PROD-7** (2026-12-12) The console is clean apart from extension noise and aborted prefetches. The shell has a skip link, `main`, `banner`, a breadcrumb navigation, a named sidebar landmark and one `h1` per page.
- **PROD-8** (2026-12-12) An axe-core 4.14 sweep in dark theme (wcag2a/2aa/21a/21aa/22aa/best-practice) found 0 violations on `/`, `/organizations`, scores, repositories, people and access. Overview (org `kspcommunity`) and analytics each had 1 serious `scrollable-region-focusable` on the sr-only chart table container. Evidence for WA-06 and WA-16.
- **PROD-9** (2026-12-12) On the scores page the first six bar widths were 100%, 2.07%, 1.16%, 1.16%, 1.16%, 0% with `?sort=rank&order=asc`, and all 0% with `?sort=rank&order=desc`, the leader (score 773.4) included. Evidence for WP-01.
- **PROD-10** (2026-12-12) On the repositories page, typing `git` and then clicking the sidebar "Repositories" link gave the URL timeline 0 ms `?q=git`, 1020 ms no `q`, 1335 ms `?q=git` again. The input still held `git`. Evidence for WP-08.
- **PROD-11** (2026-12-12) The api reads its config from one ConfigMap, one Secret (key names only were read) and three explicit env vars. No source sets `TRUST_FORWARDED_CLIENT_IP`. Evidence for GS-01.
- **PROD-12** (2026-12-12) In the last-30-days teams view every team scores 0 in the three orgs that have teams (2, 7 and 2 teams). Activity in that period is near zero, so this fits RS-02 but does not prove it.

## 4. Go core

### 4.1 Concurrency, context and troubleshooting

### GC-01 Open SSE receipt streams block API graceful shutdown

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-context
- **Evidence**: `core/internal/httpapi/administration/events.go:40` `context.WithTimeout(r.Context(), receiptEventsTiming.lifetime)` with `core/internal/httpapi/administration/events.go:27` `lifetime: 15 * time.Minute`; `core/cmd/gitorgasm/server.go:41` `errs = append(errs, s.Shutdown(shutdownCtx))`; `core/cmd/gitorgasm/api.go:74-82` builds the `http.Server` with no `BaseContext` or `RegisterOnShutdown` (rg for both in `core` finds nothing).
- **Failure**: `Shutdown` never cancels active request contexts, and a non-terminal receipt stream stays open up to 15 minutes. With one stream open, SIGTERM waits the full 25 s (`core/internal/config/config.go:66`), then the metrics `Shutdown` and `shutdownTracing` get an expired ctx, spans can be dropped, and `core/cmd/gitorgasm/main.go:42` exits 1.
- **Proposal**: Register `httpServer.RegisterOnShutdown(cancelStreams)` and derive the stream ctx from that signal (or set `BaseContext`). Give tracing its own small deadline that is not shared with the HTTP drain.
- **Check**: `make dev-api`, hold `curl -N …/operations/{id}/events` open, `kill -TERM <pid>`, then measure exit time and code.
- **Disposition**: Fixed. api.go RegisterOnShutdown + Draining ctx; events.go streamContext; tracing flush own 5s; test TestStreamContextEndsWhenServerDrains
- **Runtime result**: RT-D2 (2026-12-12): https://pkg.go.dev/net/http#Server.Shutdown says Shutdown works by "waiting indefinitely for connections to return to idle and then shut down", and `RegisterOnShutdown` "can be used to gracefully shutdown connections that have undergone ALPN protocol upgrade or that have been hijacked." An open SSE stream never goes idle, so the drain waits for the deadline.

### GC-02 Score requests hold a pooled DB transaction while they wait for a scorer slot

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-concurrency
- **Evidence**: `core/internal/httpapi/scores/queries.go:79` `scorer.ReadOnlyUser(ctx, s.Pool, userID, id, …` → `core/internal/httpapi/scores/queries.go:126` `s.Scorer.PrepareUserInput(ctx, tx, id, userID, login, query)` → `core/internal/scorer/input.go:130-131` `release, err := r.acquire(ctx, installationID, userID)`; `core/internal/scorer/scorer.go:78-84` waits on `r.slots`; `core/cmd/gitorgasm/api.go:23-24` (2 slots, 2 s wait); `core/internal/config/config.go:48` `defaultConns := 10`.
- **Failure**: Uncached score queries from several users each check out one of the 10 API connections inside a transaction and then wait up to 2 s for one of 2 scorer slots. Other routes then block on pool acquire.
- **Proposal**: Reserve the scorer slots (a new `Runner.Reserve`) before `ReadOnlyUser` opens the transaction, and pass the reservation into `prepareInput`.
- **Check**: production-only; not run (read-only audit) `hey -n 200 -c 20 -m POST …/v1/organizations/<org>/scores/query` with distinct sessions, then `curl :9090/metrics | grep gitorgasm_db_pool_empty_acquire`
- **Disposition**: Fixed. scorer.go Reserve/TryReserve; input.go PrepareUserInput takes reservation; queries.go snapshotRun; tests TestTryReserveNeverWaits, TestPrepareUserInputRequiresReservation, TestScoreRequestWaitsForScorerWithoutHoldingConnection

### GC-03 GitHub transport discards the context cancellation cause

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-troubleshooting
- **Evidence**: `core/internal/github/transport.go:36-39` `return nil, &APIError{Operation: op, Kind: KindTransient, Message: err.Error()}`; `core/internal/github/errors.go:26-38` defines `APIError` with only an `Error()` method (rg `Unwrap` under `core/internal/github` finds nothing); `core/internal/jobs/internal/execution/failure.go:16,30` checks `APIError` before `errors.Is(err, context.Canceled)`.
- **Failure**: A job cancelled mid-request by shutdown or its timeout records `github_unavailable`, never `interrupted`. Callers that test `errors.Is(err, context.DeadlineExceeded)`, such as `core/internal/httpapi/scores/errors.go:36`, cannot see the cause.
- **Proposal**: In `do`, return the wrapped `ctx.Err()` when `ctx.Err() != nil`, or add an `Err error` field and `Unwrap()` to `APIError`.
- **Check**: static; unit test that cancels ctx during a slow `httptest` handler and asserts `GitHubFailureCode(err) == "interrupted"`.
- **Disposition**: Fixed. github/errors.go Err+Unwrap, transport.go; test TestTransportErrorKeepsContextCause

### GC-04 Administration job failures are discarded without any log

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-troubleshooting
- **Evidence**: `core/internal/jobs/administration/worker.go:53` `return errExecution`; `core/internal/jobs/administration/execute.go:87,103,124` and every other DB or GitHub error path in the package return `errExecution`; `core/internal/jobs/administration/worker.go:27` `Log *slog.Logger` is wired at `core/internal/jobs/jobs.go:58` but never read in the package (rg `\.Log\b` finds nothing).
- **Failure**: When an admin operation fails, River logs only "organization administration execution failed". No root cause, operation ID or job ID is recorded.
- **Proposal**: Before returning `errExecution`, call `w.Log.ErrorContext` with `job_id`, `operation_id`, `installation_id` and a redacted classification (APIError Kind/Status or pg SQLSTATE), never the raw message.
- **Check**: static
- **Disposition**: Fixed. jobs/administration/worker.go executionFailure + failureAttrs; callers use failed(err); test TestFailureAttrsUseFixedCodesOnly

### GC-05 Admin worker drops a known GitHub write outcome when ctx ends right after the write

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-context
- **Evidence**: `core/internal/jobs/administration/execute.go:263` `outcome = r.worker.writeTarget(r.ctx, &r.op, access, prepared)` then `core/internal/jobs/administration/execute.go:265-267` `if !r.active() { return false, nil }`; `core/internal/jobs/administration/execute.go:268-286` runs `FinishTarget` on `r.ctx`; `core/internal/store/administration/queries/execution.sql:48-51` sets interrupted targets still `running` to `unknown` / `outcome_unknown`.
- **Failure**: If the job ctx expires (15 min timeout or soft stop) after GitHub accepted the write, the success is never stored. `interrupt()` then runs `FinalizeOperation(..., "interrupted", ...)`, whose SQL turns the target (left `running` by `StartTarget`) into `unknown` with code `outcome_unknown`, and queued targets into `not_attempted`. The user sees "Check GitHub before retrying" for a write known to have succeeded.
- **Proposal**: After `writeTarget` returns a status, persist it with `context.WithTimeout(context.WithoutCancel(r.ctx), 5*time.Second)` before checking `active()`.
- **Check**: static; test that cancels ctx inside a fake GitHub write handler after it responds 2xx.
- **Disposition**: Fixed. jobs/administration/execute.go recordOutcome before active(); test TestAdministrationKeepsWriteOutcomeWhenJobEndsRightAfter (fails on old code)

### GC-06 Public report limiter scans every key on each request

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-concurrency
- **Evidence**: `core/internal/httpapi/middleware/admission/window.go:35` `for k, times := range l.events { // Bounds memory: …` inside `Reserve` while holding `l.mu`; `core/internal/httpapi/publicdata/report.go:70` `h.Sources.Allow(source)` keyed per network source; `core/internal/httpapi/publicdata/handler.go:38` `ReportWindow = time.Hour`.
- **Failure**: Unauthenticated requests from many source IPs grow the map to N keys, and each request is then O(N) under one global mutex, which serializes and slows every report request. It has no effect in production while GS-01 keeps every source key empty, so the map holds at most one key. It becomes P2 once GS-01 is fixed.
- **Proposal**: Sweep expired keys at most once per interval (store `lastSweep`), or keep a min-heap or ring of expiries, and cap the map size.
- **Check**: `go test -bench . ./internal/httpapi/middleware/admission` after adding a 100k-key benchmark.
- **Disposition**: Fixed. core/internal/httpapi/middleware/admission/window.go sweeps expired keys once per window; test window_sweep_test.go

### GC-07 Panics skip the access log and metrics, and the panic log has no request_id

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-troubleshooting
- **Evidence**: `core/internal/httpapi/server.go:43-45` wraps `observability.AccessLog` inside `observability.Recoverer`; `core/internal/httpapi/middleware/observability/recover.go:20` `log.ErrorContext(r.Context(), "panic", "value", v, "stack", string(debug.Stack()))` has no `request_id`, while `core/internal/httpapi/response/errors.go:27` adds it.
- **Failure**: A handler panic unwinds through `httpsnoop.CaptureMetrics` (`core/internal/httpapi/middleware/observability/access_log.go:25`), so the 500 is missing from `gitorgasm_http_requests_total` and the access log. The panic record carries only trace_id, so it cannot be joined to the `request_id` the client receives.
- **Proposal**: Move `Recoverer` inside `AccessLog` (just above the mux) and add `"request_id", requestid.From(r.Context())` to the panic log.
- **Check**: static
- **Disposition**: Fixed. server.go middleware order; recover.go request_id; tests TestRecoverer, TestRecovererInsideAccessLogRecordsThePanic

### GC-08 Scorer subprocess has no WaitDelay, and Validate has no deadline

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-context
- **Evidence**: `core/internal/scorer/scorer.go:98` `exec.CommandContext(ctx, r.bin, "--validate-query")` with `bytes.NewReader` stdin; `core/internal/scorer/scorer.go:112` `exec.CommandContext(ctx, r.bin)`; rg `WaitDelay` in `core` finds nothing; `core/internal/httpapi/scores/query_input.go:83` `s.Scorer.Validate(r.Context(), installationID, userID, query)`.
- **Failure**: A hanging validation holds a scorer slot until the client disconnects. If the binary ever leaves a descendant holding the pipes, `Wait` blocks after the kill.
- **Proposal**: Set `cmd.WaitDelay` (for example 2 s) on both commands and wrap `Validate` in `context.WithTimeout` (for example 5 s).
- **Check**: static
- **Disposition**: Fixed. core/internal/scorer/scorer.go adds validateTimeout and cmd.WaitDelay; test TestValidateDoesNotWaitForStrayChildPipes

### GC-09 Tenant transaction rollback has no deadline

- **Severity**: P3 · **Label**: Assumption · **Skill**: golang-context
- **Evidence**: `core/internal/store/context.go:106` `defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()`
- **Failure**: On a half-open PgBouncer connection the rollback can block until the TCP timeout. That pins the request or job goroutine and its connection after the caller was cancelled.
- **Proposal**: Use `rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`, matching `core/internal/jobs/internal/execution/lock.go:53`.
- **Check**: static; needs a network-partition test (for example `iptables DROP` to pgbouncer during a request).
- **Disposition**: Fixed. core/internal/store/context.go rolls back on a detached context with rollbackTimeout; covered by existing store tests (no deterministic failing test)

### GC-10 A second SIGINT/SIGTERM cannot force exit during the drain

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-context
- **Evidence**: `core/cmd/gitorgasm/main.go:24-25` `signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)` / `defer stop()`; no other signal handling in `core` (rg `signal\.` finds only this line).
- **Failure**: `stop` runs only after the role returns, so further signals are swallowed and an operator cannot cut the 25 s drain short.
- **Proposal**: Call `stop()` as soon as `ctx.Done()` fires (for example `context.AfterFunc(ctx, stop)`) to restore default signal behavior.
- **Check**: static
- **Disposition**: Fixed. main.go context.AfterFunc(ctx, stop)

### GC-11 Webhook worker discards errors from Deliveries.Finish

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-troubleshooting
- **Evidence**: `core/internal/jobs/webhook/worker.go:38` `_ = w.Deliveries.Finish(ctx, d.DeliveryID, "invalid payload: "+err.Error())`; `core/internal/jobs/webhook/worker.go:42` `_ = w.Deliveries.Finish(ctx, d.DeliveryID, err.Error())`
- **Failure**: If the job ctx is cancelled or the DB is down, `last_error` is silently not written, so the delivery shows no failure reason.
- **Proposal**: Return `errors.Join(err, finishErr)` and write with a `WithoutCancel` plus short-timeout ctx, as `core/internal/jobs/ingest/worker.go:41` and other workers do.
- **Check**: static
- **Disposition**: Fixed. core/internal/jobs/webhook/worker.go finishFailed records on a detached context; test TestFinishFailedRecordsAfterContextEnds

### GC-12 targetRunner stores the job context in a struct

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-context
- **Evidence**: `core/internal/jobs/administration/execute.go:19` `ctx            context.Context`, used by every method as `r.ctx`.
- **Failure**: The context lifetime is hidden from method signatures. This made the GC-05 cancellation gap easy to miss and makes a scoped cleanup ctx awkward.
- **Proposal**: Pass `ctx context.Context` as the first parameter of `open/claim/runTargets/withWorker/finalize`.
- **Check**: static
- **Disposition**: Intentional. targetRunner holds ctx for one Work call and never escapes it; documented in report

### 4.2 Security

### GS-01 The per-source public report limit is off in production

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-security
- **Evidence**: `core/internal/config/config.go:93` `c.TrustForwardedClientIP = get("TRUST_FORWARDED_CLIENT_IP", "false") == "true"`; `core/internal/httpapi/internal/clientip/clientip.go:18-20` `if !trustForwarded { return "" }`; `core/internal/httpapi/publicdata/report.go:68-72` `charge` only spends `h.Sources` when `source != ""`; `core/internal/httpapi/publicdata/handler.go:35` documents the per-source bound. `deploy/kustomize/base/config.env` does not set the variable; a repo-wide `rg TRUST_FORWARDED_CLIENT_IP` finds it only in `.env.example:49` and `core/internal/config/config.go:93`.
- **Failure**: Production sets no TRUST_FORWARDED_CLIENT_IP (PROD-11), so every request gets source key "" and only the global limit of 30 reports per hour per process (`core/internal/httpapi/publicdata/handler.go:36`) applies. One anonymous client that sends `POST /v1/public/organizations/{random}/report` with the expected `Origin` header can spend that allowance, and everyone else gets 429. Whether the edge (Cloudflare/Traefik) overwrites X-Forwarded-For stays an Assumption; owner decision needed before enabling TRUST_FORWARDED_CLIENT_IP.
- **Proposal**: Set `TRUST_FORWARDED_CLIENT_IP=true` in `deploy/kustomize/base/config.env` once the edge is confirmed to overwrite X-Forwarded-For. Or key on `CF-Connecting-IP` when the Cloudflare edge is trusted.
- **Check**: `PROD-11`
- **Disposition**: Blocked. Per-visitor limit stays off; forwarded headers stay untrusted. Global 30/hour limit and the 4-request public concurrency bound read no headers. Missing evidence, none of it in the repo: (1) origin lock, proof the VPS accepts :443 only from Cloudflare (firewall to Cloudflare ranges, or authenticated origin pulls enforced at Traefik); without it a direct connection sets any header. (2) Traefik websecure forwardedHeaders.trustedIPs set to Cloudflare ranges (k3s HelmChartConfig in kube-system). (3) Cloudflare appends to a client-sent X-Forwarded-For, so the leftmost entry that TRUST_FORWARDED_CLIENT_IP reads stays client-controlled even after (1) and (2); a safe key needs CF-Connecting-IP, which only becomes trustworthy with (1). (4) The web app's /api rewrite to API_ORIGIN is a second path whose forwarded header from the Vercel proxy is unverified

### GS-03 Anonymous public read routes have no rate or concurrency limit

- **Severity**: P2 · **Label**: Assumption · **Skill**: golang-security
- **Evidence**: `core/internal/httpapi/routes.go:81-83` public `Overview`/`Scores`/`Repositories` are registered with no `admission` wrapper; `core/internal/httpapi/publicdata/handler.go:98` `tenancy.GetPublicInstallation(ctx, h.SystemPool, login)` on every request; `core/internal/store/context.go:90` a RepeatableRead read-only transaction with `statement_timeout` from `core/internal/httpapi/publicdata/handler.go:32` (10 s); `deploy/kustomize/overlays/production/ingress.yaml:11-14` routes `api-gitorgasm.upayan.dev` `/v1` straight to the API with no rate-limit middleware.
- **Failure**: An unauthenticated flood of `?q=a&page=…&per_page=100` requests holds API and system pool connections, each for up to 10 s. Signed-in tenants and `/readyz` then fail.
- **Proposal**: Wrap the public handlers in `admission.LimitConcurrent(n, …)` and add a per-source `WindowLimiter` keyed by `clientip.Key`. Validate the query before `resolve` (today `core/internal/httpapi/publicdata/scores.go:37-41` resolves first) so bad requests use no DB connection.
- **Check**: production-only; not run (read-only audit) `hey -z 30s -c 200 https://<staging>/v1/public/organizations/<org>/scores?q=a` while timing an authenticated `GET /v1/me`
- **Disposition**: Fixed. core/internal/httpapi/routes.go shares admission.NewConcurrency(publicdata.MaxConcurrent=4) across public routes; queries validated before resolve; contract documents 503 busy; TestConcurrencyIsSharedByWrappedHandlers. Per-source limit depends on GS-01

### GS-02 Any member can trigger unthrottled GitHub calls that use the App's JWT

- **Severity**: P3 · **Label**: Assumption · **Skill**: golang-security
- **Evidence**: `core/internal/httpapi/organization/access.go:51` `inst, err := s.GitHub.GetInstallation(r.Context(), stored.InstallationID)`; `core/internal/administration/access.go:169` `inst, instErr = a.GitHub.GetInstallation(ctx, tenant.InstallationID)`; `core/internal/github/installations.go:13` `token, err := c.appJWT()` on every call; `core/internal/github/tokens.go:25` a new RS256 `SignedString` per JWT. `core/internal/httpapi/routes.go:54,66` expose `GET /access` and `GET /administration` to members; `core/internal/httpapi/administration/handler.go:75` `h.authorize(w, r, u, false)` (no owner requirement).
- **Failure**: A member loops `GET /v1/organizations/{login}/access` with no limit. Each request signs an RSA JWT and calls `apps/get-installation`. The cost is one RSA signature and one GitHub round trip per request; no documented JWT quota. If GitHub's undocumented or secondary limits do apply to these calls, syncs for all tenants could fail.
- **Proposal**: Cache the `GetInstallation` result per installation for about 30 to 60 s and cache `appJWT` until near expiry. Add a per-user `admission.WindowLimiter` (as in `SearchGuard`) to `Access` and `Capabilities`.
- **Check**: production-only; not run (read-only audit) `loop GET /v1/organizations/<org>/access at about 100 req/s and watch the apps/get-installation metric`
- **Disposition**: Fixed (partial). App JWT reused until a minute before expiry (core/internal/github/tokens.go, TestAppJWTIsReusedUntilNearExpiry). GetInstallation cache not added: it would weaken the live suspension and owner checks. Per-user limit not added: no documented quota and the web refetches access with staleTime 0
- **Runtime result**: RT-D1 (2026-12-12): https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api does not mention JWT-authenticated requests. Its GitHub App limit is for installation access tokens ("minimum rate limit of 5,000 requests per hour"), and its secondary limits ("In addition to primary rate limits, GitHub enforces secondary rate limits in order to prevent abuse and keep the API available for all users.") are not tied to an authentication type. So GS-02 is P3 (was P2) and stays an Assumption.

### GS-04 RLS is broader than the owner-only app checks for audit and presets

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-security
- **Evidence**: `core/internal/db/migrations/00013_tenant_isolation.sql:215-217` `audit_events` USING checks only `installation_id` and `app_tenant_allowed()`; `core/internal/db/migrations/00013_tenant_isolation.sql:151,157` `scoring_presets` gets the generic `tenant_scope`; `core/internal/db/roles/grants.sql:21,24` grant the API INSERT/UPDATE/DELETE on presets and SELECT on audit. The owner rule lives only in the app: `core/internal/httpapi/administration/audit.go:39` `h.readOwner(w, r, u)` and `core/internal/httpapi/scores/presets.go:85` `s.presetOwner(w, r, u)`. No later migration changes either policy.
- **Failure**: If a handler skips the owner check (a refactor or a new route), the database still lets any granted member read the full audit trail or rewrite presets. RLS gives no second layer for these rules.
- **Proposal**: Decision needed by owner (ADR): either document that owner rules are app-only, or add a DB-level owner marker (for example a verified role on `user_installations`) and reference it in these policies.
- **Check**: static
- **Disposition**: Intentional. Owner rule stays app-enforced with live checks, no stale DB marker. Documented in docs/architecture/authentication-authorization.md; tests TestAdministrationAuditIsOwnerOnlyByLiveRole and TestPresetMutationsRecheckLiveOwnerAndHideOtherTenants

### GS-05 The `installation` webhook applies payload state, which contradicts ADR 0009

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-security
- **Evidence**: `core/internal/jobs/webhook/apply.go:68` `tenancy.UpsertInstallation(ctx, tx, p.Installation)` for every non-deleted `installation` action; `core/internal/store/tenancy/queries/installations.sql:14-15` `suspended_at = EXCLUDED.suspended_at, … deleted_at = NULL`; `docs/adr/0009-webhooks-as-hints-reconciliation.md:14` `They do not apply payload state directly`; `core/internal/httpapi/webhook/deliveries.go:55` the dedupe key is the unsigned `X-GitHub-Delivery` header. The worker RLS helper `core/internal/db/migrations/00013_tenant_isolation.sql:11-14` does not filter `deleted_at`, so the upsert reaches soft-deleted rows.
- **Failure**: A late, redelivered or replayed `installation created/unsuspend` body (signed but old, with a new delivery ID) clears `deleted_at`/`suspended_at` after uninstall or suspension. `GetPublicInstallation` (`core/internal/store/tenancy/queries/installations.sql:73-77`) then exposes the org publicly again until the sync's 404 revokes it.
- **Proposal**: Do not upsert from the payload for existing rows. Enqueue a sync that reads `GetInstallation` live, or make `UpsertInstallation` refuse to clear `deleted_at`.
- **Check**: Integration test: deliver `installation deleted`, then a `created` body with a new delivery ID, and assert `deleted_at IS NOT NULL` before the sync runs. GitHub redelivery GUID behavior: not documented.
- **Disposition**: Fixed. core/internal/jobs/webhook/apply.go no longer upserts payload state; suspend applies only suspension (new SuspendInstallation query); ADR 0009 updated; TestInstallationWebhooksNeverRestoreAccessFromThePayload fails on old code. Follow-up from independent review of bb1816a: with the payload no longer clearing a suspension, reconciliation skipped suspended installations, so a failed unsuspend sync left them suspended until a member signed in. core/internal/jobs/maintenance/reconcile.go now queues a GitHub re-read for each stored-suspended installation with no live sync, outside the sync gap, and queues no collection for it; TestReconcileRecoversAnUnsuspendWhoseFollowUpSyncFailed fails on bb1816a and passes after
- **Runtime result**: RT-D3 (2026-12-12): https://docs.github.com/en/webhooks/webhook-events-and-payloads describes `X-GitHub-Delivery` as "A globally unique identifier (GUID) to identify the event." https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/redelivering-webhooks mentions the GUID only as "Click the delivery GUID for the delivery that you want to redeliver." Neither page says whether a redelivery keeps the GUID, so the replay vector stays.

### GS-06 Base images are pinned by tag, not by digest

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-security
- **Evidence**: `core/Dockerfile` is the only Dockerfile in the repo. `core/Dockerfile:2` `FROM golang:1.27.5-alpine AS build-go`; `core/Dockerfile:11` `FROM rust:1.99-bookworm AS build-score`; `core/Dockerfile:19` `FROM gcr.io/distroless/cc-debian12:nonroot`. By contrast CI Postgres is digest-pinned (`.github/workflows/core.yml:58` `postgres:18.7-alpine@sha256:4239b4ee…`), as are `deploy/kustomize/base/postgres.yaml:54`, `deploy/kustomize/base/pgbouncer.yaml:52` and `compose.yaml:18`. Also reported as GT-17.
- **Failure**: A re-pushed or compromised tag silently changes the toolchain or the runtime base, and image signing still attests to the result.
- **Proposal**: Pin each stage with `@sha256:…`. Dependabot's `docker` ecosystem already covers `/core` (`.github/dependabot.yml:28-29`) and will then bump the digests.
- **Check**: static
- **Disposition**: Fixed. core/Dockerfile pins all three stages by index digest; Dependabot docker ecosystem bumps them. Local image build hit Docker Hub 429 (environment)

### GS-07 The GitHub base URLs accept `http://`

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-security
- **Evidence**: `core/internal/config/github.go:49` `web := strings.TrimRight(get("GITHUB_WEB_BASE_URL", "https://github.com"), "/")`; `core/internal/config/github.go:56` `APIBaseURL: strings.TrimRight(get("GITHUB_API_BASE_URL", …), "/")`. `rg` finds no scheme check on either value in `core/internal/config` or `core/internal/github`, while `core/internal/config/config.go:86` enforces https for `APP_ORIGIN` in production.
- **Failure**: A misconfigured override sends `client_secret`, refresh tokens and installation tokens in cleartext.
- **Proposal**: In `loadGitHub`, parse both URLs and require `https` when `Env == "production"`. Add a case to `core/internal/config/production_test.go`.
- **Check**: static
- **Disposition**: Fixed. core/internal/config/github.go requires absolute URLs and https in production; TestGitHubBaseURLsMustUseHTTPSInProduction

### GS-08 The threat model says the post-login redirect is fixed, but the code honours `return_to`

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-security
- **Evidence**: `docs/architecture/security-threat-model.md:73` `Post-login redirect is the fixed APP_ORIGIN/organizations`; `docs/architecture/security-threat-model.md:86` SEC-5 `Fixed redirect to APP_ORIGIN/organizations`; `core/internal/httpapi/auth/oauth.go:94-95` `if p, ok := validReturnPath(returnTo); ok { dest = s.Cfg.AppOrigin.ResolveReference(…) }`. `rg Fuzz core/` finds no fuzz test.
- **Failure**: Reviewers trust a control that no longer exists. Any future loosening of `validReturnPath` would reopen SEC-5 without anyone noticing.
- **Proposal**: Update row 20 and SEC-5 to describe `validReturnPath` (`core/internal/httpapi/auth/return_path.go:12-27`: same-origin path, not `/api/`, at most 512 bytes) and add a fuzz test for it.
- **Check**: static
- **Disposition**: Fixed. docs/architecture/security-threat-model.md row 20 and SEC-5 describe validReturnPath; FuzzValidReturnPath

### 4.3 Testing, benchmarks and CI

### GT-01 Revocation webhook test ignores query errors, so it can pass when it should fail

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `core/internal/jobs/webhook_test.go:72` `_ = pool.QueryRow(ctx, ...sessions).Scan(&sessions)`; `core/internal/jobs/webhook_test.go:73,83` `_ = pool.QueryRow(ctx, ...user_installations).Scan(&grants)`; `core/internal/jobs/webhook_test.go:74` `if sessions != 0 || grants != 0 {`. Same pattern at `core/internal/jobs/webhook_test.go:88`, `core/internal/jobs/sync_test.go:75` and `core/internal/httpapi/integration/webhooks_test.go:40-41`.
- **Failure**: A failing query (bad SQL, role or RLS change, closed pool) leaves the zero value, which equals the expected 0. The revocation and uninstall security checks then pass.
- **Proposal**: Check every `Scan` error with `t.Fatal` in these tests.
- **Check**: static
- **Disposition**: Fixed. webhook_test.go countRows helper, sync_test.go and integration/webhooks_test.go now fail on Scan errors

### GT-02 Most webhook event branches in `apply` have no test

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `core/internal/jobs/webhook/apply.go:74` `case "organization":`; `core/internal/jobs/webhook/apply.go:80` `case "membership", "member", "team", "team_add":`; `core/internal/jobs/webhook/apply.go:88` `case "push", "pull_request", ...`. Tests deliver only `installation_repositories`, `github_app_authorization` and `installation` (`core/internal/jobs/webhook_test.go:59,70,82`, `core/internal/httpapi/integration/grants_test.go:272`, `core/internal/httpapi/integration/webhooks_test.go:22`) and `issue_comment` (`core/internal/httpapi/integration/incremental_test.go:65`).
- **Failure**: A regression in the people-sync enqueue for team or membership events, or in the dirtying path for push and pull_request events, ships with no failing test.
- **Proposal**: Add a table-driven `TestWebhookWorkerAppliesEvents` with one case per event and action. Each case asserts the enqueued `river_job` kind or the dirty source, plus `grantsChanged`.
- **Check**: `go test -coverpkg=./internal/jobs/webhook -coverprofile=c.out ./internal/jobs/... && go tool cover -func=c.out | grep apply.go` (core)
- **Disposition**: Fixed. core/internal/jobs/webhook_events_test.go TestWebhookEventsEnqueueTheirFollowUp covers organization, membership, team, team_add, repository, pull_request, issues, push off default branch, ping
- **Runtime result**: RT-G2 (2026-12-12): `go tool cover -func` shows `apply` at 54.8% and `grantsChanged` at 50.0% in `core/internal/jobs/webhook/apply.go`. Total statement coverage for `core` is 82.1%.

### GT-03 Subtests call `h.do`, which reports failures on the parent test's `t`

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `core/internal/httpapi/integration/test_helpers_test.go:123` `h.t.Fatalf("%s %s is not in the contract: %v", ...)` (also `:135`); subtests call `h.do` at `core/internal/httpapi/integration/score_export_test.go:48-49`, `core/internal/httpapi/integration/repositories_search_test.go:39-40`, `core/internal/httpapi/integration/analytics_test.go:180-181`, `core/internal/httpapi/integration/administration_events_test.go:219-220`.
- **Failure**: When the contract check fails inside a subtest, `FailNow` runs on the parent `t` from the subtest goroutine. Go reports "subtest may have called FailNow on a parent test" and the failure is not tied to the broken case.
- **Proposal**: Give `do` a `t testing.TB` parameter, or add `h.with(t)` that returns a copy bound to the subtest's `t`, and use it in every `t.Run`.
- **Check**: static
- **Disposition**: Fixed. integration harness.with(t); every subtest that uses the outer harness rebinds it

### GT-04 The Go test job has no `-shuffle`, no coverage report and no `go mod tidy` drift check

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-continuous-integration
- **Evidence**: `.github/workflows/core.yml:86` `- run: go test -race -count=1 ./...`; `Makefile:112` `go test -race -count=1 ./...`. The lint job (`.github/workflows/core.yml:14-34`) and every other workflow and Makefile target lack `go mod tidy`.
- **Failure**: Order-dependent tests, future go.mod/go.sum drift and coverage loss on critical paths all merge without a signal.
- **Proposal**: Run `go test -race -shuffle=on -count=1 -coverprofile=cover.out ./...` and upload the profile. Add `go mod tidy -diff` to the lint job for `core` and `tests/performance/lang-bench/go`.
- **Check**: `go mod tidy -diff` (core)
- **Disposition**: Fixed (partial). core.yml runs -shuffle=on and go mod tidy -diff; coverage upload not added (no consumer of the profile, would add an action)
- **Runtime result**: RT-G1 (2026-12-12): `go test -race -shuffle=on -count=1 ./...` passed in all 42 packages with tests. A second shuffled run with `-v` also passed; no order-dependent failure at seed(s) 1797077242164648975 through 1797077326820005615 (42 per-package seeds). RT-G3: `go mod tidy -diff` printed nothing (exit 0), so the module files are tidy today; the gap is that CI does not check it.

### GT-05 No fuzz targets for the request, webhook and cursor parsers

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: no `func Fuzz` in `core`. Unfuzzed parsers: `core/internal/github/signature.go:11` `VerifySignature`; `core/internal/github/pagination.go:10` `nextLink`; `core/internal/httpapi/administration/cursors.go:52` `decodeCursor`; `core/internal/httpapi/scores/period.go:27,95` `resolvePeriod`/`periodInstant`; `core/internal/httpapi/internal/paging/paging.go:39` `Parse`.
- **Failure**: These take untrusted input and do manual index and slice work (`core/internal/httpapi/scores/period.go:100` `text[17:19]`, `core/internal/github/pagination.go:18` `strings.Trim(strings.TrimSpace(segs[0]), "<>")`). Example tests cover hand-picked strings only, with no panic or round-trip check.
- **Proposal**: Add `FuzzDecodeCursor` (round trip through `encodeCursor`, never panics), `FuzzPeriodInstant`, `FuzzNextLink`, `FuzzVerifySignature` and `FuzzPagingParse`, seeded with the existing test values.
- **Check**: `go test -fuzz=FuzzDecodeCursor -fuzztime=60s ./internal/httpapi/administration` (core)
- **Disposition**: Fixed. Fuzz targets FuzzVerifySignature, FuzzNextLink, FuzzParse, FuzzDecodeCursor, FuzzPeriodInstant, each run 15s locally
- **Runtime result**: RT-G2 (2026-12-12): statement coverage is high but example-based: `VerifySignature` 100%, `nextLink` 100%, `GetInstallationPage` 86.7%, `decodeCursor` 92.3%, `resolvePeriod` 92.6%, `periodInstant` 69.2%, paging `Parse` 100%. Coverage does not show panic safety on arbitrary input.

### GT-06 Core has no Go benchmarks, so CI cannot detect performance regressions

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-benchmark
- **Evidence**: no `func Benchmark` in `core`. Hot paths: `core/internal/scorer/signals.go:53` `writeSignals` (`json.Marshal` plus `enc.Encode` per event); `core/internal/scorer/input.go:21` `writeInput`; `core/internal/httpapi/scores/export.go:106,136` `selectedExportRows`/`writeExport`; `core/internal/httpapi/middleware/admission/window.go:31` `Reserve` (sweeps every key under the mutex at `:35-39`).
- **Failure**: Scorer input for 100k events, large CSV exports and the O(keys) limiter sweep can regress in allocations or latency with nothing measuring them.
- **Proposal**: Add `_bench_test.go` files with `b.Loop()` and `b.ReportAllocs()` (`BenchmarkWriteSignals`, `BenchmarkSelectedExportRows`, `BenchmarkWriteExport`, `BenchmarkWindowLimiterReserve`, `BenchmarkVerifySignature`) and compare with `benchstat` against the base branch in `bench.yml`.
- **Check**: `go test -run=^$ -bench=. -benchmem -count=10 ./internal/scorer ./internal/httpapi/... | tee new.txt && benchstat old.txt new.txt` (core)
- **Disposition**: Fixed (partial). BenchmarkWriteSignals, BenchmarkWindowLimiterReserve, BenchmarkVerifySignature; CI runs benchmarks once. benchstat comparison against base not added: shared runners are too noisy for a gate

### GT-07 The lang-bench Go tests and benchmarks never run, and its lint step checks nothing

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-continuous-integration
- **Evidence**: `.github/workflows/bench.yml:25-26` `- run: go vet ./...` / `- run: go build ./...` (no `go test`); `Makefile:115-118` `test` runs `cd $(BENCH)/rust && cargo test --locked` with no bench Go step; `tests/performance/lang-bench/go/.golangci.yml:3` `default: none`.
- **Failure**: `TestParsersAgree`, `TestTimestamp` and the `Benchmark*` functions in `tests/performance/lang-bench/go/lb/bench_test.go:42-64` can break unnoticed. The golangci-lint step passes because no linter is enabled.
- **Proposal**: Add `go test -race ./...` and `go test -run=^$ -bench=. -benchtime=1x ./...` to the bench Go job and to `make test`, and set `default: standard` in that config.
- **Check**: `go test ./...` (tests/performance/lang-bench/go)
- **Disposition**: Fixed. bench.yml and make test run lang-bench go test and benchmarks; .golangci.yml default standard; 3 errcheck fixes

### GT-10 `testdb.New` leaks databases on early failure and runs every migration for each test

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `core/internal/testdb/testdb.go:44-45` `if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil { t.Fatalf(...)` (`admin` is not closed); `core/internal/testdb/testdb.go:52-57` `db.Open` can fail before the `t.Cleanup` at `core/internal/testdb/testdb.go:61`, so the database is never dropped; `core/internal/testdb/testdb.go:77` `db.Migrate(ctx, pool, ...)` runs per test.
- **Failure**: A failed open leaves `gitorgasm_test_*` databases and admin connections on the shared Postgres. Full migrations per test (29 test files call `testdb.New`) push CI time toward the 15-minute job timeout.
- **Proposal**: Register cleanup right after `pgx.Connect` and again after `CREATE DATABASE`. Migrate a template database once (under `sync.Once` plus an advisory lock), then use `CREATE DATABASE … TEMPLATE`.
- **Check**: `go test -count=1 -json ./... | jq 'select(.Action=="pass" and .Test) | .Elapsed' | sort -n | tail` (core)
- **Disposition**: Fixed (partial). testdb registers admin close and database drop right after each resource exists; template database not added (speed only)

### GT-08 Timing tests use real clocks and tight wall-clock limits under `-race`

- **Severity**: P3 · **Label**: Assumption · **Skill**: golang-testing
- **Evidence**: `core/internal/httpapi/webhook/intake_limits_test.go:74` `if rejectedIn > 200*time.Millisecond {`; `core/internal/httpapi/webhook/intake_limits_test.go:89` `elapsed > 3*time.Second`; `core/internal/httpapi/middleware/observability/access_log_transport_test.go:83` `time.Sleep(150 * time.Millisecond)`; `core/internal/scorer/tenant_test.go:46,115` polling loop and `time.Sleep(50 * time.Millisecond)`.
- **Failure**: On a loaded shared runner with the race detector, the 200 ms and 3 s limits can fail at random. The 50 ms "not yet ran" check can pass without proving anything.
- **Proposal**: Move these tests to `synctest.Test`. For the scorer, wait on a channel from a fake runner, not on a sleep.
- **Check**: `stress-ng -c $(nproc) & go test -race -count=50 -run 'TestStalledBodies|TestAccessLogResponseController|TestTenantWaiter' ./internal/httpapi/webhook ./internal/httpapi/middleware/observability ./internal/scorer` (core, local)
- **Disposition**: Refuted (as flaky). RT-G6: the five timing tests passed 30 loaded runs each with -race; they use a real subprocess (scorer) and real sockets (intake), which synctest cannot fake; the 50ms negative check in tenant_test.go can only miss a bug, never fail falsely
- **Runtime result**: RT-G6 (2026-12-12): the five timing tests ran 30 times each with `-race` while 4 busy loops loaded every CPU; no failure in 30 loaded runs. So GT-08 is P3 (was P2) and stays an Assumption.

### GT-11 Packages that start goroutines have no goroutine-leak detection

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `core/go.mod:58` `go.uber.org/goleak v1.3.0 // indirect`. No `TestMain` or `goleak` call exists in any `core` test. Goroutines start at `core/internal/obs/jobs_observe.go:57,76` `wg.Go(func() {`, `core/internal/jobs/publicreport/collect.go:60` and `core/internal/administration/access.go:168,172`.
- **Failure**: A sampler or worker goroutine that outlives `stop()` or the request goes undetected. Today only an ad-hoc counter checks it (`core/internal/obs/jobs_test.go:220-223`).
- **Proposal**: Make goleak a direct dependency and add `goleak.VerifyTestMain(m)` in `obs`, `jobs/publicreport` and `administration`, ignoring pgx and River pool goroutines where needed.
- **Check**: `go test -race -count=1 ./internal/obs ./internal/jobs/publicreport ./internal/administration` after adding it (core)
- **Disposition**: Fixed. goleak.VerifyTestMain in core/internal/obs, jobs/publicreport, administration main_test.go; goleak v1.3.0 was already an indirect module, now direct (no new module); passes -race -shuffle=on -count=3

### GT-12 Almost no test calls `t.Parallel`, and no linter enforces test hygiene

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `t.Parallel()` appears 11 times in 7 files, e.g. `core/internal/secure/keyring_test.go:9`, `core/internal/obs/jobs_test.go:56`, `core/internal/jobs/queue/refresh_test.go:14`, `core/internal/store/administration/outcomes_test.go:10`. `core/.golangci.yml:2-23` does not enable `thelper`, `tparallel` or `paralleltest`.
- **Failure**: Pure unit tests (github client, paging, period, clientip) run one after another, and nothing stops a helper from missing `t.Helper()`.
- **Proposal**: Enable `thelper` and `tparallel` and add `t.Parallel()` to pure tests. For DB tests, first size the testdb pools (8+2+3+2 = 15 connections per test, `core/internal/testdb/testdb.go:53,122-125`) against `max_connections`.
- **Check**: static
- **Disposition**: Fixed (partial). thelper and tparallel enabled in core/.golangci.yml, 14 issues fixed; broad t.Parallel conversion not done: DB tests open 15 connections each (testdb.go) and pure tests already run in under 2s per package

### GT-13 `usetesting` is enabled, yet tests still use `context.Background()` in 58 files

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-testing
- **Evidence**: `core/.golangci.yml:23` `- usetesting`; `core/cmd/gitorgasm/rotate_key_test.go:21` `ctx := context.Background()`; `core/internal/scorer/tenant_test.go:45` `go func() { done <- r.Validate(context.Background(), ...`. 261 occurrences in 58 test files.
- **Failure**: When a test times out these contexts are never cancelled, so goroutines and queries outlive the test. The linter that should catch this does not fire: usetesting's `context-background` check is off by default and `core/.golangci.yml` does not turn it on.
- **Proposal**: Replace them with `t.Context()` (keep `context.Background()` inside `t.Cleanup`), then set `context-background: true` and `context-todo: true` under `linters.settings.usetesting` in `core/.golangci.yml`.
- **Check**: `golangci-lint run --enable-only usetesting ./...` (core)
- **Disposition**: Fixed. 255 test sites now use t.Context(); 5 Cleanup sites use context.WithoutCancel(t.Context()); core/.golangci.yml sets usetesting context-background and context-todo; golangci-lint 0 issues; full suite passes -race -shuffle=on
- **Runtime result**: RT-G5 (2026-12-12): golangci-lint v2.15.0 `run --enable-only usetesting ./...` reported 0 issues. `core/.golangci.yml` sets no `linters.settings.usetesting`, and v2.15.0 defaults `context-background` and `context-todo` to false, so the check is not set. No exclusion is involved.

### GT-18 `make verify` claims to run what CI runs, but skips sqlc drift and lang-bench lint

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-continuous-integration
- **Evidence**: `.github/workflows/core.yml:29` `- run: sqlc diff && sqlc compile`; `Makefile:102` `cd $(CORE) && $(GOLANGCI) fmt --diff ./... && go vet ./... && $(GOLANGCI) run ./...` (no sqlc); `Makefile:103` bench has no `$(GOLANGCI) run`; `Makefile:159` `verify: ... ## Everything CI runs`.
- **Failure**: A developer whose `make verify` passes locally can still fail CI on sqlc drift or bench lint.
- **Proposal**: Add `cd $(CORE) && $(SQLC) diff && $(SQLC) compile` to `lint` (or a `generate-check` target) and add `$(GOLANGCI) run ./...` for bench.
- **Check**: static
- **Disposition**: Fixed. make lint runs sqlc diff, sqlc compile, go mod tidy -diff and golangci-lint for lang-bench

### GT-19 Test fixtures redo expensive setup per test and are copied across packages

- **Severity**: P3 · **Label**: Assumption · **Skill**: golang-testing
- **Evidence**: `core/internal/httpapi/integration/test_helpers_test.go:89-95` `loader.LoadFromFile("../../../../contracts/openapi/v1.yaml")` plus `doc.Validate` on every harness; `rsa.GenerateKey(rand.Reader, 2048)` at 15 sites in 9 packages (e.g. `core/internal/jobs/fixtures_test.go:26`, `core/internal/httpapi/integration/score_helpers_test.go:70`, `core/internal/github/graphql_test.go:41`).
- **Failure**: Every integration test pays for parsing and validating the contract and for a 2048-bit key generation, which is slow under `-race`. The fake GitHub App setup is duplicated across packages.
- **Proposal**: Cache the router with `sync.OnceValues` in the integration package. Add an `internal/testgithub` helper (shared key via `sync.OnceValue`, fake App server) next to `testdb`.
- **Check**: `go test -race -count=1 -cpuprofile=cpu.out ./internal/httpapi/integration && go tool pprof -top cpu.out | head -30` (core)
- **Disposition**: Fixed (partial). integration test_helpers_test.go contractRouter via sync.OnceValues; integration package ran in 135s with -race alone (242s inside the full shuffled suite before; not a like-for-like timing); shared RSA key helper not added: each package generates its key once per fake and the cost was not measured as significant

### 4.4 Code style

### GT-09 Query allowlist validation is copied into six handlers with different rules

- **Severity**: P2 · **Label**: Verified · **Skill**: golang-code-style
- **Evidence**: `core/internal/httpapi/publicdata/params.go:26-27` `if err != nil || len(r.URL.RawQuery) > 4096`; `core/internal/httpapi/organization/repositories.go:24-25` `q, err := url.ParseQuery(...)` (no length cap); `core/internal/httpapi/analytics/query.go:12-13` (no length cap); also `core/internal/httpapi/administration/cursors.go:33-35`, `core/internal/httpapi/scores/export.go:50-53`, `core/internal/httpapi/scores/snapshots.go:49-51`.
- **Failure**: The rule already differs: two handlers lack the 4096-byte cap, analytics rejects empty values, and administration returns `invalid_request` where the others return `invalid_query`. Any fix has to be made six times.
- **Proposal**: Move this into one `httpapi/internal/query.Allowed(r, maxLen, keys...)` returning `url.Values, error`. Move the repeated `q` UTF-8 and length check (`core/internal/httpapi/publicdata/params.go:39`, `core/internal/httpapi/organization/repositories.go:36`) with it.
- **Check**: static
- **Disposition**: Fixed. core/internal/httpapi/internal/query (Allowed, Search) used by publicdata, organization repositories, analytics, administration, scores export and snapshots; 4096-byte cap now applies to organization repositories and analytics (regressions in repositories_search_test.go and analytics_test.go fail on old code); codes and messages unchanged

### GT-14 Purge workers log a success line even when the purge failed

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-code-style
- **Evidence**: `core/internal/jobs/maintenance/sessions.go:23-25` `n, err := w.Maintenance.PurgeExpiredSessions(...)` / `w.Log.InfoContext(ctx, "purged expired sessions", "rows", n)` / `return err`; same at `core/internal/jobs/maintenance/webhooks.go:30-32`.
- **Failure**: A database error writes an INFO line saying "purged … rows=0" before River records the failure, which misleads log readers.
- **Proposal**: Check `err` first and return early; log only on success.
- **Check**: static
- **Disposition**: Fixed. maintenance/sessions.go and webhooks.go log only on success

### GT-15 Job errors are returned bare, without `%w` context

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-code-style
- **Evidence**: in non-test `core/internal/jobs` code, `%w` appears only at `core/internal/jobs/publicreport/worker.go:140`. Bare `return err` at `core/internal/jobs/people/worker.go:65,75,119,125,137`, `core/internal/jobs/ingest/run.go:41,54,71,89`, `core/internal/jobs/scoring/provisional.go:38,74,78`.
- **Failure**: River records messages such as "no rows in result set" or "timeout" with no hint of which step failed (`StartRun`, `RunTeams`, `Publish` at `core/internal/jobs/people/worker.go:71,115,140`).
- **Proposal**: Wrap errors at step boundaries, e.g. `fmt.Errorf("people sync %d: start run: %w", id, err)`, keeping sentinels intact for `errors.Is`.
- **Check**: static
- **Disposition**: Fixed. people/worker.go, ingest/run.go, scoring/provisional.go wrap step errors with %w; River uses errors.As for snooze/cancel (job_executor.go reportResult), jobs suite passes

### GT-16 The linter does not require doc comments on exported identifiers

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-code-style
- **Evidence**: `core/.golangci.yml:34-35` `- name: exported` / `disabled: true`. Undocumented examples: `core/internal/administration/request.go:226` `func ParseIdempotencyKey`, `core/internal/httpapi/middleware/admission/window.go:19,94,106` `NewWindowLimiter`/`TTLCache.Get`/`Set`, `core/internal/jobs/webhook/worker.go:25` `Work`. A line heuristic finds about 100 non-test files with at least one undocumented exported func or method.
- **Failure**: After the 97a91c0 file split, the cross-package API surface (store, admission) has no documented contracts, so callers must read the implementation.
- **Proposal**: Re-enable revive `exported` with `disableStutteringCheck`, exclude sqlc output and `_test.go`, then add the missing comments.
- **Check**: `golangci-lint run --enable-only revive ./...` with the rule enabled (core)
- **Disposition**: Intentional (partial fix). doc comments added for the cited ParseIdempotencyKey, NewWindowLimiter, NewTTLCache, TTLCache.Get/Set, webhook Worker.Work; revive exported stays off: about 100 files of comment-only churn with no behavior gain, left for a docs pass

### GT-20 The scorer input envelope is written by two separate functions

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-code-style
- **Evidence**: `core/internal/scorer/input.go:40` `fmt.Fprintf(w, ... {"organization":%s,"query":%s,"signals":[ ..., name, query)`; `core/internal/scorer/signals.go:58` the identical `fmt.Fprintf`; separate comma and closing logic at `core/internal/scorer/input.go:53-58,67-85` and `core/internal/scorer/signals.go:73-83`.
- **Failure**: If the scorer input schema changes (e.g. a new top-level field), one path can be updated and the other missed, and public reports then fail in scoring.
- **Proposal**: Extract a `signalWriter` with `begin(org, query)`, `write(signal)` and `end(teams bool)`, used by both `writeInput` and `writeSignals`.
- **Check**: static
- **Disposition**: Fixed. scorer/signals.go signalWriter (beginSignals, write, openTeams, endWithoutPeople) used by writeInput and writeSignals; test signal_writer_test.go; BenchmarkWriteSignals unchanged (8.7ms/op, 25017 allocs)

### GT-21 The 403 message ignores the denial reason

- **Severity**: P3 · **Label**: Verified · **Skill**: golang-code-style
- **Evidence**: PROD-6 (for a personal-account installation the owner probe returns 403 with code `unsupported_account` and message "organization owner access is required"). `core/internal/httpapi/administration/handler.go:60-65` copies `*access.Reason` into `code` but always sends `"organization owner access is required"`. Reasons come from `core/internal/administration/access.go:189-198` (`unsupported_account`, `installation_suspended`, `members_permission_required`, `not_owner`); their texts already exist at `core/internal/store/administration/outcomes.go:74-78`, e.g. `"Organization administration is not supported for this account."`.
- **Failure**: The client gets a reason code that disagrees with the fixed message.
- **Proposal**: Derive the message from the reason code with one `reasonMessage(code)` helper that shares the texts in `core/internal/store/administration/outcomes.go:74-78` (`OutcomeMessage` at `core/internal/store/administration/outcomes.go:15` already maps these codes).
- **Check**: `PROD-6`
- **Disposition**: Fixed. administration/handler.go denialMessage; TestDenialMessageMatchesReason

## 5. Rust scoring

### RS-01 Input structs other than the envelope accept unknown keys, so a renamed key changes scores silently

- **Severity**: P2 · **Label**: Verified · **Skill**: rust-skills
- **Evidence**: `scoring/src/bin/score_command/protocol.rs:7` `#[serde(deny_unknown_fields)]` sits on `Request` only. `scoring/src/model/signal.rs:73-75`, `scoring/src/model/leaderboard.rs:34-36` and `scoring/src/model/leaderboard.rs:47-49` derive `Deserialize` with `#[serde(rename_all = "camelCase")]` and no deny. `scoring/src/model/leaderboard.rs:42-43` `#[serde(default)] pub repository_names: Option<Vec<String>>`. Go writes the key at `core/internal/scorer/teams.go:31` `json:"repositoryNames"`. A grep for `deny_unknown_fields` in `scoring/` finds it on `Request`, the query, period, filter and rules types, but not on `Signal`, `TeamDefinition` or `TeamMembership`.
- **Failure**: If Go renames or misspells `repositoryNames`, Rust drops the key and reads `None` (unrestricted). Every team then scores all repositories and the process still exits 0.
- **Proposal**: Add `deny_unknown_fields` to `Signal`, `TeamDefinition` and `TeamMembership`. Leave it off `Metadata`, which receives open-ended jsonb. Add a CLI test that an extra team key exits 2.
- **Check**: static
- **Disposition**: Fixed. deny_unknown_fields on Signal, TeamDefinition, TeamMembership (Metadata left open); tests/cli.rs misspelled_input_keys_are_rejected fails before, passes after; Go scorer/jobs/httpapi tests pass against rebuilt binary

### RS-02 Go always sends `repositoryNames: []`, and Rust reads that as "no repositories"

- **Severity**: P2 · **Label**: Decision needed · **Skill**: rust-patterns
- **Evidence**: `core/internal/store/people/scoring.go:11-12` `COALESCE(array_agg(r.full_name …) FILTER (…), '{}'::text[])`. `core/internal/scorer/teams.go:36-38` `if team.Repositories == nil { team.Repositories = []string{} }`. `scoring/src/model/leaderboard.rs:41-43` `None allows all repositories; an empty list allows none`. `scoring/src/engine/teams.rs:31-32` sets `repositories_restricted: definition.repository_names.is_some()`. `scoring/README.md:57` documents `[]` as "no repositories", and `scoring/tests/cli.rs:39` with `scoring/tests/cli.rs:62` asserts that a `[]` team scores 0.
- **Failure**: A GitHub team with no `team_repositories` rows (for example, access only through org base permissions) always scores 0 on the team board while still showing its member count. The legacy semantics at `docs/architecture/legacy-audit.md:448` ("If the team has repositories, also keep only signals in those repos") treat a team with no repositories as unrestricted; Go now sends `[]`, which Rust reads as no repositories. PROD-12 (every team scores 0 in the last 30 days in three orgs) fits this but does not prove it.
- **Proposal**: Decide the semantics and record them in an ADR. If "no repos means unrestricted" is intended (the legacy behaviour), send `null` from Go when the aggregate is empty by dropping the nil-to-`[]` coercion and the COALESCE. This becomes P1 if the owner confirms the legacy semantics.
- **Check**: production-only; not run (read-only audit) `SELECT t.slug FROM teams t LEFT JOIN team_repositories tr ON tr.team_id=t.github_id WHERE tr.team_id IS NULL;` then compare those teams' scores.
- **Disposition**: Intentional. Kept [] = no repositories (scoring/README.md, cli.rs); Go always sends the list and sync publishes only after full pagination; scoring/README.md explains; core/internal/scorer/teams_test.go locks [] for empty and deleted-repo teams (mutation-checked)
- **Runtime result**: RT-R4 (2026-12-12): the same one-signal input scored the `backend` team 0 (all counts 0) with `"repositoryNames":[]`, and 4 (one `pr_open`, `pullRequests` 4.0) with the key absent. The mechanism is Verified; the label stays Decision needed because the intended semantics are the owner's choice.

### RS-04 Hand-maintained `COUNT` constants can panic with an index error when an enum variant is added

- **Severity**: P2 · **Label**: Verified · **Skill**: rust-skills
- **Evidence**: `scoring/src/model/signal.rs:39` `pub(crate) const COUNT: usize = 10;` and `scoring/src/model/signal.rs:42` `self as usize`. `scoring/src/model/rules/mod.rs:93` `pub(crate) const COUNT: usize = 5;`. `scoring/src/engine/points.rs:52` `base[r.kind.index()] = r.points;`. `scoring/src/query/filter.rs:84` `kinds[kind.index()] = true;`. A grep of `scoring/src` finds no `const { assert!(…) }` or `ALL` array tying `COUNT` to the variants.
- **Failure**: Adding an 11th `SignalType` (for example `release`) without bumping `COUNT` still compiles once the exhaustive matches are updated. Any signal of that kind then panics with index out of bounds, and Go sees exit 101 and reports a server error.
- **Proposal**: Derive `COUNT` from a `const ALL: [SignalType; N]` array (`ALL.len()`). Add `const { assert!(SignalType::Spam as usize + 1 == SignalType::COUNT) }` and the same for `ZeroPointKind::PrClosedNoMerge`.
- **Check**: static
- **Disposition**: Fixed. SignalType::ALL and ZeroPointKind::ALL; COUNT = ALL.len(); const block asserts order and an exhaustive match fails the build on a new variant (checked by adding one)

### RS-05 The catalog's multi-org cache, presets and two leaderboard functions are public API with no production caller

- **Severity**: P2 · **Label**: Verified · **Skill**: rust-best-practices
- **Evidence**: `scoring/src/bin/score_command/mod.rs:40-47` builds a fresh `ScoringCatalog::default()` per process and runs one query. `docs/adr/0004-daily-organization-scoring.md:26` "Custom results are cached per generation" (in Go). `scoring/src/engine/mod.rs:16` `pub fn contributor_leaderboard` and `scoring/src/engine/mod.rs:24` `pub fn repository_leaderboard` are referenced only by the re-export at `scoring/src/lib.rs:8` (repo-wide grep). `save_preset`, `query_preset`, `cache_stats` and `clear_cache` (`scoring/src/query/catalog/mod.rs:82`, `scoring/src/query/catalog/mod.rs:107`, `scoring/src/query/catalog/mod.rs:121`, `scoring/src/query/catalog/mod.rs:133`) are called only from tests.
- **Failure**: Production never hits the FIFO cache, presets, `cache_stats` or `clear_cache`. The code and its tests still add surface that can drift from the real one-shot path and duplicate the Go cache.
- **Proposal**: Decision needed by owner: delete the unused catalog, cache and presets API. If approved, replace `ScoringCatalog` with a single `score(&Snapshot, &ScoreQuery)` entry point, delete `scoring/src/query/catalog/cache.rs`, presets, `CacheStats` and the unused leaderboard adapters, then update the README and tests.
- **Check**: static
- **Disposition**: Fixed. scoring/src/query/mod.rs score(); catalog module, cache, presets, three leaderboard adapters and four error variants removed; every caller (score command, benchmark, tests) migrated; cargo test 44 pass

### RS-07 The input-size cap and the exit-1 and broken-pipe paths have no tests

- **Severity**: P2 · **Label**: Verified · **Skill**: rust-testing
- **Evidence**: `scoring/src/bin/score_command/protocol.rs:35-51` `impl<R: Read> Read for Capped<R>`. `scoring/src/bin/score_command/mod.rs:49` `Err(error) if error.kind() != io::ErrorKind::BrokenPipe`. `scoring/src/bin/score_command/protocol.rs:47` hard-codes `"input exceeds 512 MiB"` while the cap lives in `scoring/src/bin/score_command/mod.rs:12`. A grep of `scoring/tests` finds only `Some(2)` exit assertions, no `Some(1)`, and no oversize, `Capped` or `BrokenPipe` case; there is no `#[cfg(test)]` in the binary.
- **Failure**: Nothing catches an off-by-one in `Capped`, or oversized input misclassified as exit 2, which Go maps to HTTP 400 (`core/internal/scorer/scorer.go:144`). The message can drift from the real cap.
- **Proposal**: Add `#[cfg(test)]` tests for `Capped::new(&[u8], n)` with inputs of n, n+1 and 0 bytes. Add a CLI test with a small cap through a `const` or cfg seam that expects exit 1. Format the message from `cap`.
- **Check**: static
- **Disposition**: Fixed (partial). protocol.rs Capped stores cap and formats the message from it; unit tests for n, n+1, 0 and oversized JSON -> Failure::Internal; no end-to-end exit-1 CLI test because it needs >512 MiB on stdin or a test-only flag in the shipped binary

### RS-08 No test checks full output, so the golden fixtures being unread leaves output changes unguarded

- **Severity**: P2 · **Label**: Verified · **Skill**: rust-testing
- **Evidence**: `AGENTS.md:18` "`scoring/tests/golden` holds legacy fixtures that no test reads". `scoring/tests/cli.rs:53-65` asserts a dozen selected fields (`userId`, `score`, `counts.commits`, `repoName`, team slugs, scores and member counts) and never the whole document. `docs/adr/0003-go-core-rust-for-scoring.md:24` names the bit-for-bit golden comparison as the original guard. Greps of `scoring` Rust files find no `golden`, `include_str`, `insta` or `breakdown` reference in tests.
- **Failure**: Changes to renames, flattening, the breakdown object or float formatting in `Scoreboards` JSON can reach the Go and web consumers with all tests green.
- **Proposal**: Add a few new fixtures under `scoring/tests/fixtures/` (not `golden/`) with a checked-in expected JSON, compared byte-exact through the `score` binary. Alternatively use `insta::assert_json_snapshot!`.
- **Check**: static
- **Disposition**: Fixed. scoring/tests/fixtures.rs with two fixtures (default rules; code preset, custom window, repository filter) compared byte-exact; expected output generated by the origin/main 97a91c0 binary and identical with the branch binary; edit to expected file makes the test fail

### RS-03 Rank ties depend on the order in which floats are added

- **Severity**: P3 · **Label**: Assumption · **Skill**: rust-skills
- **Evidence**: `scoring/src/model/totals.rs:74` `*score += points;` adds in event order. `scoring/src/engine/aggregation.rs:15` `rows.sort_by(|a, b| score(b).total_cmp(&score(a)));` and `scoring/src/engine/aggregation.rs:20` `last.total_cmp(&value).is_eq()` compare exact bits. `scoring/src/model/rules/defaults.rs:47` `decay_factor: 0.05`.
- **Failure**: Two contributors with the same multiset of decayed or multiplied points, added in a different order, can differ by 1 ulp and get ranks 1 and 2 instead of 1 and 1. The output also carries unrounded values. Severity is P3 because the mismatch needs two contributors with identical point multisets added in a different order, and the web display rounds the values.
- **Proposal**: Round each finished `Totals` field in `finish()` to a fixed precision (for example 1e-9), or accumulate in fixed-point integer micro-points. Compare the rounded values in `rank`.
- **Check**: A proptest that permutes one user's same-category events (distinct timestamps, same day) and asserts `score.to_bits()` stays equal.
- **Disposition**: Intentional. No rounding: user said not to round floats mechanically. Engine sorts events, so input order does not change output (new property input_order_does_not_change_the_output). The remaining case needs two contributors with identical point multisets added in different timestamp order; web rounds for display

### RS-06 CI never checks the declared MSRV

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-skills
- **Evidence**: `scoring/Cargo.toml:7` `rust-version = "1.88"`. `scoring/rust-toolchain.toml:2` `channel = "1.99"`. `.github/workflows/scoring.yml:24` and `.github/workflows/scoring.yml:42` `toolchain: 1.99`. A grep for `1.88`, `msrv` and `rust-version` under `.github/` finds nothing.
- **Failure**: The code needs at least 1.88 for let-chains (`scoring/src/engine/points.rs:139-140`, `scoring/src/engine/teams.rs:59-60`), and the locked deps (serde 1.0.230, time 0.3.55 in `scoring/Cargo.lock`) may need a newer rustc. It builds with 1.88.0 today, but CI does not guard it, so a later change can break the claim with no signal.
- **Proposal**: Add an `msrv` job using `dtolnay/rust-toolchain` with toolchain 1.88 that runs `cargo +1.88 check --locked --all-targets`.
- **Check**: `cargo +1.88 check --locked --all-targets` (scoring)
- **Disposition**: Fixed. .github/workflows/scoring.yml msrv job: cargo +1.88 check --locked --all-targets; passed locally on rustc 1.88.0; actionlint v1.7.12 clean
- **Runtime result**: RT-R3 (2026-12-12): `cargo +1.88.0 check --locked --all-targets` passed (exit 0). Builds today; CI does not guard it.

### RS-09 Property tests miss the cross-view and order invariants

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-testing
- **Evidence**: `scoring/tests/properties.rs:127`, `scoring/tests/properties.rs:144`, `scoring/tests/properties.rs:177` and `scoring/tests/properties.rs:190` define four properties (finite scores, period monotonicity, rank shape, JSON round-trip). `scoring/tests/properties.rs:107-110` `score()` always calls `replace_organization("org", signals, vec![], vec![])`. A grep for `Team`, `shuffle` or `permut` in that file finds nothing.
- **Failure**: Nothing checks that per-category counts sum the same across contributors and repositories, that shuffling distinct-timestamp input leaves the output unchanged, or that team totals are at most the member sums.
- **Proposal**: Add properties for those three invariants, plus a team and membership strategy, to the `proptest!` block.
- **Check**: static
- **Disposition**: Fixed. scoring/tests/properties.rs: input_order_does_not_change_the_output, contributor_and_repository_views_count_the_same_events, team_counts_never_exceed_their_members_counts, with a team/membership strategy

### RS-10 Test-wide `float_cmp` allows have no justification and bypass the bitwise helper

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-best-practices
- **Evidence**: `scoring/tests/ordering.rs:2`, `scoring/tests/properties.rs:2`, `scoring/tests/semantics.rs:2` and `scoring/tests/teams.rs:2` each have `#![allow(clippy::float_cmp)]` with no comment. `scoring/tests/common/mod.rs:1` `#![allow(dead_code)]`. `scoring/tests/common/mod.rs:20-22` `assert_score` already compares `to_bits()`.
- **Failure**: Exact `==` on f64 spreads across the test files and no comment says why. The suppressions also never fail once they become unnecessary.
- **Proposal**: Use `common::assert_score` everywhere and remove the four allows. Make the `dead_code` one `#[expect(dead_code, reason = "shared across test binaries")]`.
- **Check**: `cargo clippy --all-targets --locked -- -D warnings` (scoring) after removal
- **Disposition**: Fixed. four float_cmp allows removed; 17 exact asserts moved to assert_score; rank-tie check uses to_bits; common/mod.rs keeps allow(dead_code) with a reason because expect is unfulfilled in binaries that use every helper (checked)

### RS-11 The clippy config does not lock in the crate's current no-panic state

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-best-practices
- **Evidence**: `scoring/Cargo.toml:24-25` `[lints.clippy] pedantic = { level = "warn", priority = -1 }` only, and there is no `scoring/clippy.toml`. A grep for `.unwrap()`, `.expect(`, `panic!`, `unreachable!`, `todo!` and `unimplemented!` in `scoring/src` finds only `scoring/src/bin/benchmark/workload.rs:21` in the bench binary.
- **Failure**: A later `unwrap()` or slice index in `engine/` or `query/` passes CI, even though the binary must exit 1 or 2 with one stderr line for Go.
- **Proposal**: Add `unwrap_used`, `expect_used`, `panic` and `indexing_slicing` as `warn`, plus a `clippy.toml` with `allow-unwrap-in-tests = true` and `allow-expect-in-tests = true`.
- **Check**: `cargo clippy --all-targets --locked -- -D warnings` (scoring)
- **Disposition**: Fixed (partial). Cargo.toml clippy unwrap_used, expect_used, panic; clippy.toml allows them in unit tests; test crates allow them with a reason; one bench expect gets a scoped expect; indexing_slicing not enabled (27 sites, all enum positions into COUNT-sized arrays or map-derived positions; rewriting with get() adds no safety)

### RS-12 lang-bench `unsafe` blocks have no SAFETY comments, and `iters=0` panics

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-skills
- **Evidence**: `tests/performance/lang-bench/rust/src/bin/bench.rs:24` `unsafe impl GlobalAlloc for Counting {` and `tests/performance/lang-bench/rust/src/bin/bench.rs:27` `unsafe { System.alloc(l) }`; a grep for `SAFETY` in that crate finds nothing. `tests/performance/lang-bench/rust/src/bin/bench.rs:60-61` `times[((iters - 1) as f64 * p)…]` and `/ iters as u32`. `tests/performance/lang-bench/rust/src/bin/bench.rs:33` `record(new);`.
- **Failure**: Running `bench <path> 0` divides a `Duration` by zero (and underflows `iters - 1`) and panics. `realloc` records the full `new` size, so `B/op` overstates bytes compared with Go's `-benchmem`.
- **Proposal**: Add `// SAFETY:` comments that defer to `System`. Reject `iters == 0` and use `u32::try_from(iters)`. Record `new.saturating_sub(l.size())`, or document why the full size is counted.
- **Check**: `cargo run --release --bin bench -- ../fixtures/repos.json 0` (tests/performance/lang-bench/rust)
- **Disposition**: Fixed. bench.rs: SAFETY comments on the impl and each unsafe block; iters==0 or >u32::MAX exits 2 (ran: exit 2); u32::try_from for the mean; realloc full-size count kept and documented as matching Go -benchmem; 3-iteration run passed

### RS-13 lang-bench CI and builds use a floating `stable` toolchain

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-skills
- **Evidence**: `.github/workflows/bench.yml:46` `toolchain: stable`. A repo-wide `find` for `rust-toolchain*` finds only `scoring/rust-toolchain.toml`, and `tests/performance/lang-bench/rust/Cargo.toml:1` starts a `[package]` with no `rust-version`.
- **Failure**: Recorded Go-vs-Rust results cannot be reproduced against a known compiler. A new stable clippy lint can also turn the bench job red with no code change.
- **Proposal**: Add a `rust-toolchain.toml` with `channel = "1.99"` (matching `scoring`) and set the bench workflow toolchain to 1.99.
- **Check**: static
- **Disposition**: Fixed. tests/performance/lang-bench/rust/rust-toolchain.toml channel 1.99; .github/workflows/bench.yml toolchain 1.99; clippy, fmt, tests pass; actionlint clean

### RS-14 The public API has no doctests

- **Severity**: P3 · **Label**: Verified · **Skill**: rust-testing
- **Evidence**: A grep for triple-backtick fences and `# Examples` in `scoring/src` finds nothing, and no `include_str!` pulls the README into docs. `scoring/README.md:81` and `scoring/README.md:83` show inline `catalog.query(...)` and `.parse::<PeriodInstant>()?` usage that is never compiled. Candidate targets exist at `scoring/src/query/mod.rs:23` `pub fn validate` and `scoring/src/query/instant.rs:77` `impl FromStr for PeriodInstant`.
- **Failure**: README and API examples can rot without CI noticing.
- **Proposal**: Add `# Examples` doctests to `ScoreQuery::validate`, `PeriodInstant` (`FromStr`), and the scoring entry point that remains after RS-05.
- **Check**: `cargo test --doc --locked` (scoring)
- **Disposition**: Fixed. doctests on score, ScoreQuery::validate and PeriodInstant (FromStr); cargo test --doc 3 pass and run in CI via cargo test --locked

## 6. Web

### 6.1 Patterns, performance and state

### WP-01 Score bars use the wrong scale when the board is not sorted by rank ascending

- **Severity**: P1 · **Label**: Verified · **Skill**: react-patterns
- **Evidence**: `web/src/components/organizations/scores/results/use-top-score.ts:8` `const first = page === 1 ? rows[0]?.score : undefined;` · `web/src/components/organizations/scores/results/score-columns.tsx:51` `const width = max > 0 ? Math.max(0, (score / max) * 100) : 0;` · the public board shares the hook at `web/src/components/organizations/public/scores/public-score-tabs.tsx:47-48`. Production (PROD-9): on the scores page with `?sort=rank&order=asc` the first six bars were 100%, 2.07%, 1.16%, 1.16%, 1.16%, 0%; with `?sort=rank&order=desc` every bar is 0%, including the leader (score 773.4), because `rows[0].score` (0) is used as the maximum.
- **Failure**: Sort by rank desc, name or commits → `rows[0]` is not the leader → widths exceed 100% and are clipped by `overflow-hidden`, so rows look full. When the first row scores 0 (rank desc in production), the maximum is 0 and every bar is 0%, the leader included.
- **Proposal**: Cache the leader only when `sort.key === 'rank' && order === 'asc'`. Otherwise use the max over the rows, or a top-score field from the API.
- **Check**: `PROD-9`
- **Disposition**: Fixed. use-top-score.ts, score-tabs.tsx, public-score-tabs.tsx; test use-top-score.test.ts

### WP-08 Search box state never resyncs with URL `q`, so it can undo navigation

- **Severity**: P1 · **Label**: Verified · **Skill**: react-state-management
- **Evidence**: `web/src/components/common/pagination/use-search-param.ts:14` `const [text, setText] = useState(params.q);` · `web/src/components/common/pagination/use-search-param.ts:16-23` `if (text === params.q) return;` … `setParams({ q: text === '' ? null : text, page: null })`. Production (PROD-10): on the repositories page, typing `git` then clicking the sidebar "Repositories" link gave the URL timeline 0 ms `?q=git`, 1020 ms with no `q`, 1335 ms `?q=git` again, because the hook wrote the stale text back; the input still holds `git`.
- **Failure**: Type a query, then click the sidebar Scores/Repositories link (same route, no `q`) → `text` keeps the old value. The effect writes `q` back after 300 ms, so the navigation is reverted.
- **Proposal**: Track the last committed `q`. If URL `q` changes from outside, reset `text` during render (`if (params.q !== lastQ) { setLastQ(params.q); setText(params.q); }`).
- **Check**: `PROD-10`
- **Disposition**: Fixed. use-search-param.ts; test use-search-param.test.tsx (fails on old code)

### WP-02 People page server prefetch uses a key the client never reads

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/src/app/organizations/[login]/people/page.tsx:29` `{ role: 'all', page: 1, per_page: DEFAULT_PER_PAGE },` · `web/src/components/organizations/administration/workspace/people-directory.tsx:67-68` `...(role !== 'all' ? { role } : {}), sort, order,` · both go through `memberKeys.list({ login, ...params })` at `web/src/components/organizations/administration/data/use-member-directory.ts:23`; server timeout `web/src/api/server.ts:10` `SERVER_TIMEOUT_MS = 5_000`.
- **Failure**: The server key `{login, role:'all', page, per_page}` differs from the client key `{login, sort:'role', order:'asc', page, per_page}`. SSR waits up to 5 s for data that is thrown away, then the client fetches again.
- **Proposal**: Build both sides from one helper, e.g. `defaultMemberParams()`: omit `role`, include `sort:'role', order:'asc'`. Use it in `page.tsx` and `PeopleDirectory`.
- **Check**: Load `/organizations/<org>/people` locally with the Network tab open: one SSR call plus a duplicate client `GET …/administration/members`.
- **Disposition**: Fixed. member-url.ts memberRequest shared by people/page.tsx and PeopleDirectory; server-prefetch-keys.test.tsx (mutation-checked)

### WP-03 Server prefetch ignores URL search params on every data page

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/src/app/organizations/[login]/scores/page.tsx:48` `{ view: 'contributors', page: 1, per_page: DEFAULT_PER_PAGE, q: '' }` · `web/src/app/organizations/[login]/repositories/page.tsx:31` `const firstPage = { page: 1, per_page: DEFAULT_PER_PAGE } as const;` · `web/src/app/organizations/[login]/contributors/[userID]/page.tsx:31` `{ page: 1, perPage: DEFAULT_PER_PAGE }`. `rg 'searchParams|createLoader' web/src/app` finds no match: no page reads search params.
- **Failure**: A deep link such as `?view=teams&page=3`, `?q=` or `?sort=` → SSR blocks on a default-board fetch that cannot be used. The client then shows a skeleton and fetches again.
- **Proposal**: Accept `searchParams` in these pages, parse it with nuqs `createLoader` and the same parsers as `useScoreParams`/`usePageParams`, and prefetch the matching key.
- **Check**: Load `/organizations/<org>/scores?page=2` locally and see two `/scores` requests (SSR page=1, then client page=2).
- **Disposition**: Fixed. repository-url.ts, public-score-url.ts, score-url.ts loaders+builders used by pages and hooks; server-prefetch-keys.test.tsx

### WP-04 Three different implementations of "refetch when publication changes"

- **Severity**: P2 · **Label**: Verified · **Skill**: react-state-management
- **Evidence**: `web/src/components/organizations/scores/data/use-scores.ts:14-21` `if (revision && revision !== previous.current)` · `web/src/components/organizations/sync/use-publication-refetch.ts:12` `if (previous.current === undefined) previous.current = revision;` · `web/src/components/organizations/repositories/use-repositories.ts:51-56` (third variant keyed on `syncedAt`).
- **Failure**: `useScores` lacks the undefined-first guard → when sync status arrives after mount (e.g. `getOrgAccess` failed with 5xx, so nothing was seeded), the board refetches right after its first load.
- **Proposal**: Delete the inline copy in `useScores` and call `usePublicationRefetch(sync.isError ? undefined : sync.data, board.refetch)`, as `web/src/components/organizations/overview/overview-view.tsx:22-23` and `web/src/components/organizations/analytics/analytics-view.tsx:30` do.
- **Check**: static
- **Disposition**: Fixed. use-scores.ts uses usePublicationRefetch; scores-processing.test.tsx pins one load (fails on old code). repositories syncedAt variant kept: it invalidates per checkpoint on purpose

### WP-05 Home route bundles recharts through feature barrels

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/src/components/home/report/home-report.tsx:7` `import { useRequestReport } from '@/components/organizations/public';` · `web/src/components/organizations/public/index.ts:9` (exports `PublicOverviewView`) → `web/src/components/organizations/public/overview/public-overview-activity.tsx:8` `import { eventsLabel } from '../../analytics';` · `web/src/components/organizations/analytics/index.ts:1` `export { eventTotal } from './activity-chart';` · recharts at `web/src/components/organizations/analytics/activity-chart.tsx:3`. See WP-19.
- **Failure**: The `/` route loads recharts in its initial chunks although the marketing page renders no chart. `web/package.json` has no `sideEffects` flag, so the barrel re-exports are not pruned, and first-load JS grows for every visitor.
- **Proposal**: Import `useRequestReport`/`eventsLabel` from their own files. Move `eventTotal` to `analytics/model/`. Load `ActivityChart` with `next/dynamic`.
- **Check**: `pnpm analyze` (web): check whether the `/` client chunks contain `recharts`.
- **Disposition**: Fixed. package.json sideEffects ["*.css"], analytics/model/event-total.ts. next build: / HTML chunks 2,014,121 B with recharts -> 1,163,533 B without. No automated bundle guard added
- **Runtime result**: RT-W5 static substitute (2026-12-12; no browser could run here, see §9): a `/_next/static` chunk referenced in the server HTML of `/` contains the `recharts-wrapper` signature. Chunks in the HTML are loaded by every browser, so recharts is in a chunk every browser loads on `/`. A browser run would only add lazy chunks.

### WP-06 Session → organizations request chain on every shell mount and on the home page

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/src/components/organizations/authorization/use-organization-authorization.ts:31` `enabled: !!session.data,` (both queries `staleTime: 0` at lines 24 and 33) · `web/src/components/home/hero/dashboard-button.tsx:14` `const { signedOut } = useOrganizationAuthorization();` · `web/src/components/shell/sidebar-nav.tsx:63`, `web/src/components/shell/org-switcher.tsx:26`. No server code seeds the `session` or `organizations` keys. Production (PROD-3): on every org page `/api/v1/me` and `/api/v1/organizations` run sequentially (e.g. `me` starts at 1993 ms, `organizations` at 2381 ms, only after `me` ends), both only after hydration, 1.0–3.6 s after navigation, at about 330–450 ms per call through the rewrite at `web/next.config.ts:41-47`.
- **Failure**: `/v1/me` must finish before `/v1/organizations` starts, and nothing is seeded on the server. On the home page, a signed-in visitor fetches the whole org list just so the hero button can compute `signedOut`.
- **Proposal**: Split the hook into `useSession()` and `useOrganizations()`, and use only `useSession` in `DashboardButton`. Prefetch both in the `(directory)` and `[login]` layouts with `serverClient()`.
- **Check**: `PROD-3`
- **Disposition**: Fixed (partial). useSession split; DashboardButton reads session only; dashboard-button.test.tsx (fails on old code). Not done: server seeding of session/orgs. Both queries use staleTime 0 so revoked sessions show at once; seeded data would refetch on mount anyway. The me->organizations order stays because the organizations key is scoped to the user id

### WP-07 Contributor heatmap waits for the profile on the client

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/src/components/organizations/contributors/data/use-contributor.ts:33-36` `const start = profile.data?.from ?? undefined;` … `enabled: enabled && profile.isSuccess,` · `web/src/app/organizations/[login]/contributors/[userID]/page.tsx:26-35` prefetches the profile only.
- **Failure**: The heatmap request can only start after hydration plus one round trip, so the profile page always shows a second loading state.
- **Proposal**: In `page.tsx`, after the profile prefetch, read `qc.getQueryData(...)?.from` and `prefetchQuery(heatmapQueryOptions(login, userID, from, client))`.
- **Check**: Load a contributor profile locally: `/heatmap` starts only after the client mounts.
- **Disposition**: Fixed. contributors/[userID]/page.tsx prefetches heatmap for default period from prefetched profile

### WP-17 Prefetch amplification on dynamic routes

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: Production (PROD-5): the scores page fired 28 RSC `?_rsc=` prefetches (6 sidebar links plus 10 contributor rows each fetched twice with different `_rsc` hashes); every prefetched route is dynamic (`cache-control: private, no-store`); the API log shows bursts of 5 sync GETs, one per prefetched org card. `web/src/app/organizations/[login]/layout.tsx:19` `const { mode, sync } = await getOrgAccess(login);` runs on every layout render, prefetch renders included. Default-prefetch links: `web/src/components/organizations/scores/results/score-columns.tsx:31`, `web/src/components/organizations/administration/workspace/people-directory.tsx:44`, `web/src/components/common/card-link.tsx:15`. `rg 'prefetch=' web/src` finds zero matches.
- **Failure**: Every visible row or card link triggers a dynamic RSC render plus a sync-status API call that cannot be cached, so one page view multiplies into dozens of server renders and API reads.
- **Proposal**: Pass `prefetch={false}` to per-row links (score rows, people rows); keep the default on the sidebar and breadcrumbs. Stop the `[login]` layout from calling the API on prefetch renders: move the `getOrgAccess` seed below `loading.tsx` into the page segments, or skip it when the request is a prefetch.
- **Check**: `PROD-5`
- **Disposition**: Fixed (partial). prefetch={false} on score rows, people rows, CardLink; card-link.test.tsx. Not done: the [login] layout still reads sync status on sidebar-link prefetch renders. Prerequisite: a decision on how the shell learns private/public mode without that read, since detecting prefetch requests relies on Next internals

### WP-18 Owner probe uses a members-list read that 403s for non-org accounts and refetches on every focus

- **Severity**: P2 · **Label**: Verified · **Skill**: react-state-management
- **Evidence**: Production (PROD-6): for a personal-account installation every load and every window focus returns 403 `unsupported_account`; 752 ms in the browser, about 270 ms server-side through the GitHub-bound owner check. `web/src/components/organizations/authorization/use-owner-access.ts:20-47` GET `…/administration/members` with `page: 1, per_page: 10`, `staleTime: 0`, `refetchOnWindowFocus: true`. `contracts/openapi/components/organizations.yaml:20` the org list already returns `type` (enum Organization, User, Enterprise). See also GS-02 (both are GitHub-bound reads without throttling).
- **Failure**: Accounts that can never be owners (User installs) pay a GitHub-bound 403 on every load and focus, and org owners re-read a members page on every focus just to learn a flag.
- **Proposal**: Add `type` to the client `organizationsSchema` (`web/src/components/organizations/model/schemas.ts:12-19` strips it today) and disable the query when the selected organization's `type !== 'Organization'`. Set `staleTime: 60_000` and remove `refetchOnWindowFocus: true`. Later expose an owner flag on `GET /v1/organizations/{login}/administration` so no members page is read.
- **Check**: `PROD-6`
- **Disposition**: Fixed (partial). use-owner-access.ts keeps unsupported_account for the session (staleTime/refetchOnWindowFocus functions); not_owner and owner still re-checked live; use-owner-access.test.tsx (fails on old code). Not done: skipping the first probe by account type (needs org type in the client schema and would chain the probe behind /v1/organizations), and a server owner flag (contract change)

### WP-19 About 1.9–2.0 MiB of first-party JS loads on every route

- **Severity**: P2 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: Production (PROD-4): every route loads about 1.9–2.0 MiB decoded first-party JS in 22–24 `/_next/static` chunks, including the plain organization list; largest chunk 402 KiB; document TTFB + SSR 0.65–2.15 s per org page. Candidate sources: recharts at `web/src/components/organizations/analytics/activity-chart.tsx:3` (WP-05), the React Bits barrel at `web/src/components/react-bits/index.ts:1-2` (WP-15).
- **Failure**: Every route, even ones without charts, date pickers or WebGL effects, downloads and parses the same large bundle before hydration, which also delays the client-only request chain in WP-06.
- **Proposal**: Libraries present on every route: axios, react-day-picker and zod; recharts is on every route except `/organizations`. Move react-day-picker and recharts behind `next/dynamic` and direct file imports (with WP-05 and WP-15), so only the date-range and chart views load them. axios and zod are the API client and schema layer and stay. The WebGL light-rays code (`webgl`) was in no route's initial chunks, so it is not part of the shared first load.
- **Check**: `PROD-4`
- **Disposition**: Fixed. via WP-05/WP-15. Local next start + fixture API, initial chunks from server HTML: / 1136 KiB (was 1964), /organizations 1235 (1792), org overview 1746 (1981), scores 1491 (2025), analytics 1732 (1976), people 1489 (2090). recharts only on overview/analytics, react-day-picker only on scores
- **Runtime result**: RT-W5 static substitute (2026-12-12): local fixture build, chunks taken from each route's server HTML, sizes from disk, libraries from fixed text signatures (`recharts-wrapper`, `rdp-`, `webgl`, `tsqd-`, `AxiosError`, `ZodError`). It counts initial chunks only, not lazy ones, and it is not the browser-measured RT-W5 (no browser could run here, see §9).

| Route | Chunks | Decoded KiB | Libraries present |
|---|---|---|---|
| `/` | 20 | 1964 | axios, react-day-picker, recharts, zod |
| `/organizations` | 20 | 1792 | axios, react-day-picker, zod |
| `/organizations/<org>` | 22 | 1981 | axios, react-day-picker, recharts, zod |
| `/organizations/<org>/scores` | 22 | 2025 | axios, react-day-picker, recharts, zod |
| `/organizations/<org>/analytics` | 21 | 1976 | axios, react-day-picker, recharts, zod |
| `/organizations/<org>/people` | 23 | 2090 | axios, react-day-picker, recharts, zod |

### WP-09 `useScoreParams` duplicates `usePageParams` and `useSortParam`, and has drifted from them

- **Severity**: P3 · **Label**: Verified · **Skill**: react-state-management
- **Evidence**: `web/src/components/organizations/scores/state/use-score-params.ts:34` `per_page: parseAsNumberLiteral(PER_PAGE_OPTIONS).withDefault(25),` · `web/src/components/common/pagination/use-sort-param.ts:29` `page: null` vs `web/src/components/organizations/scores/state/use-score-params.ts:54` `set({ sort, order, page: 1 })`.
- **Failure**: Changing `DEFAULT_PER_PAGE` would silently break the scores SSR prefetch key (`web/src/app/organizations/[login]/scores/page.tsx:48`), since the client hard-codes 25. The scores page also writes `?page=1` where other pages clear it.
- **Proposal**: Compose `usePageParams()` and `useSortParam(SCORE_SORTS, …)`, as `usePublicScoreParams` already does. Keep only `view` and `q` local.
- **Check**: static
- **Disposition**: Fixed. use-score-params.ts composes usePageParams/useSortParam with scoreUrlParsers

### WP-10 Hydration boundary below the shell forces a `useMounted` workaround

- **Severity**: P3 · **Label**: Verified · **Skill**: react-patterns
- **Evidence**: `web/src/app/organizations/[login]/layout.tsx:23-24` `<AppShell …><HydrationBoundary state={dehydrate(qc)}>{children}` · `web/src/components/shell/sync-indicator.tsx:11-14` `return useMounted() ? <SyncIndicatorStatus login={login} /> : null;`
- **Failure**: The sync pill is not in the SSR HTML and pops in after hydration, shifting the header. Any future shell reader of seeded data has to repeat the workaround.
- **Proposal**: Wrap `AppShell` inside `HydrationBoundary` in the layout, then delete the `useMounted` gate and its comment.
- **Check**: static
- **Disposition**: Fixed. [login]/layout.tsx HydrationBoundary wraps AppShell; sync-indicator.tsx drops useMounted; sync-indicator.test.tsx renderToString (fails on old code)

### WP-11 Manual memoization and lint suppressions with React Compiler on

- **Severity**: P3 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/next.config.ts:35` `reactCompiler: true` · `web/src/components/auth/sign-in-context.tsx:16,22` `useCallback(…)`, `useMemo(() => ({ openSignIn }), [openSignIn])` · `web/src/components/organizations/scores/state/draft.ts:11` `useMemo<Draft>` · `web/src/components/organizations/analytics/use-period-fallback.ts:21`, `web/src/components/organizations/authorization/sign-in-section.tsx:12`, `web/src/hooks/use-mounted.ts:7` `eslint-disable… react-hooks/*`
- **Failure**: The compiler already memoizes these. A `react-hooks` suppression makes it skip the function, so those hooks are left unoptimized and the suppressed dependency lists can go stale.
- **Proposal**: Remove `useMemo`/`useCallback`. Use `useEffectEvent` for `setPeriod`/`openSignIn` in the effects. Rewrite `useMounted` as `useSyncExternalStore(noop, () => true, () => false)`.
- **Check**: static
- **Disposition**: Fixed (partial). sign-in-context.tsx, use-period-fallback.ts, sign-in-section.tsx, use-mounted.ts. Compiler run via babel-plugin-react-compiler: all compile; use-period-fallback was skipped before. draft.ts useMemo kept: compiler infer mode does not compile a hook that calls no hooks (checked)

### WP-12 Hand-rolled "latest callback" refs instead of `useEffectEvent`

- **Severity**: P3 · **Label**: Verified · **Skill**: react-patterns
- **Evidence**: `web/src/hooks/use-became.ts:6-10` `const callback = useRef(onBecame);` … `callback.current = onBecame;` · `web/src/components/organizations/scores/state/use-auto-apply.ts:18-21` `const latest = useRef({ draft, apply, invalid });` · React is 19.3.1 (`web/package.json:36`).
- **Failure**: The same pattern is written twice. The ref is updated in an effect, so callers depend on effect order, which is the problem `useEffectEvent` (React 19.2+) solves.
- **Proposal**: Replace both with `const fire = useEffectEvent(onBecame)` and `const run = useEffectEvent(...)`, and drop the refs.
- **Check**: static
- **Disposition**: Fixed. use-became.ts, use-auto-apply.ts use useEffectEvent; existing scores and shell tests pass

### WP-13 Duplicated label and formatting helpers with diverging copy

- **Severity**: P3 · **Label**: Verified · **Skill**: frontend-patterns
- **Evidence**: `web/src/components/organizations/contributors/activity-heatmap.tsx:21-23` `events()` vs `web/src/components/organizations/analytics/model/top-contributors.ts:16` `eventsLabel` (identical bodies) · `web/src/components/organizations/public/overview/public-overview-activity.tsx:11,23-27` vs `web/src/components/organizations/analytics/activity-chart.tsx:18` and `web/src/components/organizations/analytics/model/top-contributors.ts:7-12` · `web/src/components/organizations/access/access-labels.ts:27-30` vs `web/src/components/organizations/administration/audit/audit-actions.ts:15-18`
- **Failure**: The public overview says "Pull requests opened" while the private chart says "PRs opened". Copy fixes need to be made in several places.
- **Proposal**: Reuse `eventsLabel`, `toTopContributorItems` (make its param structural) and one exported `COUNT_LABELS`. Extract a shared `humanizeKey()` for the two label helpers.
- **Check**: static
- **Disposition**: Fixed. analytics/model/count-labels.ts COUNT_LABELS (chart copy kept, public list now matches), toContributorBar, eventsLabel in heatmap, utils/text.ts humanizeKey + text.test.ts

### WP-14 `process.env` read directly; AGENTS documents a missing `constants/env.ts`

- **Severity**: P3 · **Label**: Verified · **Skill**: frontend-patterns
- **Evidence**: `web/src/components/providers/query-provider.tsx:18` `process.env.NODE_ENV === 'development' && <ReactQueryDevtools …/>` · `web/AGENTS.md:222` `Never read process.env directly.` · `web/AGENTS.md:127` `env.ts # IS_PRODUCTION, IS_DEVELOPMENT, IS_TEST` (only `api.ts` and `index.ts` exist in `web/src/constants/`).
- **Failure**: This breaks the stated rule, and the doc points agents at constants that do not exist. `web/eslint.config.mjs` has no `no-restricted-*` rule to catch it (rg finds none).
- **Proposal**: Add `constants/env.ts` (or remove the AGENTS line) and use `IS_DEVELOPMENT`. Add `no-restricted-properties` for `process.env` outside `src/env.ts` and `next.config.ts`.
- **Check**: static
- **Disposition**: Fixed. constants/env.ts IS_DEVELOPMENT, query-provider.tsx, eslint no-restricted-properties (tests excluded; mutation-checked), AGENTS.md lists only IS_DEVELOPMENT

### WP-15 Two code-splitting mechanisms for the React Bits vendor barrel

- **Severity**: P3 · **Label**: Verified · **Skill**: react-performance
- **Evidence**: `web/src/components/home/effects/sunbeam-field.tsx:10-13` `dynamic(() => import('@/components/react-bits')…, { ssr: false })` · `web/src/components/home/effects/spotlight-panel.tsx:9-11` `lazy(() => import('@/components/react-bits')…)` · `web/src/components/react-bits/index.ts:1-2` re-exports both `LightRays` and `SpotlightCard` · `web/src/components/home/effects/spotlight-panel.tsx:27` `` `${styles.surface} ${className}` ``. See WP-19.
- **Failure**: Each lazy import loads the whole barrel, so the light Spotlight card brings in the WebGL LightRays code too. The two mechanisms behave differently on SSR and in Suspense.
- **Proposal**: Use `next/dynamic` in both, importing `@/components/react-bits/spotlight-card` and `/light-rays` directly. Use `cn()` for the class string.
- **Check**: `pnpm analyze` (web): check the chunk that contains `spotlight-card`.
- **Disposition**: Fixed (partial). spotlight-panel.tsx/sunbeam-field.tsx import own files; react-bits/index.ts removed; AGENTS.md updated. next build: spotlight chunk 6,778 B without webgl (was 20 KB with it). lazy kept for the card because its Suspense fallback renders the children, which next/dynamic loading cannot

### WP-16 Query keys built outside the `createQueryKeys` factory

- **Severity**: P3 · **Label**: Verified · **Skill**: react-state-management
- **Evidence**: `web/src/components/organizations/analytics/data/overview-query.ts:16` `[...overviewKeys.detail(login), range] as const` · `web/src/components/organizations/contributors/data/contributor-query.ts:32` `[...contributorKeys.detail(url), range, page, perPage]` · `web/src/components/organizations/administration/data/keys.ts:13` `[...operationKeys.details(), login, id]`
- **Failure**: Positional tuples sit next to `list({…})` object keys. Prefix invalidation and `useLastActivity` depend on how each key happens to be shaped.
- **Proposal**: Add `detail(id, params?)` to `createQueryKeys` (`[entity,'detail',id,params]`) and use it in all three places.
- **Check**: static
- **Disposition**: Fixed. lib/query.ts detail(id, params?); overview-query.ts, contributor-query.ts, administration/data/keys.ts; lib/__tests__/query-keys.test.ts

### 6.2 Accessibility

### WA-01 StatusLabel shows state as an icon only, which contradicts the design system

- **Severity**: P2 · **Label**: Verified · **Skill**: frontend-a11y
- **Evidence**: `web/src/components/common/status-label.tsx:52-53` `<Icon aria-hidden="true" …/>` then `<span className="sr-only">{children}</span>`; `web/src/components/common/status-label.tsx:55` `<TooltipContent>{children}</TooltipContent>`; `web/design-system.md:124` `Inline dot plus text`; `web/design-system.md:229` `capability rows carry status text`; `web/src/components/organizations/access/access-requirements.tsx:25-27` `{row.satisfied ? 'Granted' : 'Missing'}`; also `web/src/components/organizations/access/access-installation.tsx:28-30` (Active/Suspended) and `web/src/components/organizations/access/access-events.tsx:17-19` (Subscribed).
- **Failure**: A sighted mouse or touch user who does not hover sees only a coloured icon for Granted/Missing, Active/Suspended or Subscribed. The words appear only in a hover or focus tooltip.
- **Proposal**: Render `{children}` as visible text beside the `aria-hidden` icon in `StatusLabel` and drop the tooltip and `tabIndex`. Add an explicit `compact` variant for the `SyncIndicator` trigger.
- **Check**: static
- **Disposition**: Fixed. Owner decision 2026-12-12: show the word. status-label.tsx renders icon plus visible word; new compact prop keeps icon-only form for the top-bar sync button only (its accessible name states the state); focusable prop removed. Tests: common/__tests__/status-label.test.tsx, access-view.test.tsx (Granted, Missing, Active, Subscribed, Suspended visible), sync-indicator.test.tsx (icon-only with name); e2e fixture serves /access and a11y.spec.ts sweeps it in both themes. design-system.md updated

### WA-06 The e2e axe sweep misses routes, the dark theme and open overlays

- **Severity**: P2 · **Label**: Verified · **Skill**: frontend-a11y
- **Evidence**: `web/e2e/a11y.spec.ts:4-11` `const pages = { scores, overview, people, repositories, publicOverview, publicScores }`; `web/design-system.md:230` `contrast is at least 4.5:1 … in both themes`; rg for `colorScheme|emulateMedia|dark` in `web/e2e` and `web/playwright.config.ts` finds nothing. PROD-8: production axe sweep in dark theme found 0 violations on most pages, and 1 serious `scrollable-region-focusable` each on overview and analytics; analytics is not in the spec.
- **Failure**: Regressions go unchecked on `/`, `/organizations`, analytics, access and `/organizations/<org>/contributors/{userID}`, in dark mode, and inside the sign-in dialog, the People change Sheet and the presets Sheet. jsdom cannot check contrast, so nothing else covers these.
- **Proposal**: Add the missing routes. Run the loop under `test.use({ colorScheme: 'dark' })` too. Add cases that open the sign-in dialog and the People Sheet before `AxeBuilder.analyze()`.
- **Check**: `PROD-8`; locally `pnpm e2e -- e2e/a11y.spec.ts` (web) after the additions.
- **Disposition**: Fixed (partial). web/e2e/a11y.spec.ts: axe now runs on home, directory, analytics and the people change sheet, in light and dark. Access and contributor pages are left out because the e2e fixture API does not serve them; the sign-in dialog is not covered because the fixture is always signed in. No local browser here, so the run is CI e2e.

### WA-12 The skeleton pulse ignores reduced motion

- **Severity**: P3 · **Label**: Verified · **Skill**: frontend-a11y
- **Evidence**: `web/src/components/ui/skeleton.tsx:7` `className={cn('animate-pulse rounded-lg bg-muted', className)}`; `web/src/components/common/status-label.tsx:26` `'text-info motion-safe:animate-spin'` (the convention elsewhere); `web/src/styles/motion.css:11-17` zeroes only `--motion-*` tokens; rg finds no global `animation: none` under `prefers-reduced-motion`.
- **Failure**: Users with `prefers-reduced-motion: reduce` see infinite pulsing on every pending page (`PageSkeleton`, sidebar, org switcher). This goes against `web/design-system.md:197` "no decorative loops outside the cat".
- **Proposal**: Use `motion-safe:animate-pulse` in `Skeleton`, marked as a local patch to the shadcn primitive.
- **Check**: static
- **Disposition**: Fixed. web/src/components/ui/skeleton.tsx uses motion-safe:animate-pulse, marked as a local patch. Static fix; no browser here to check reduced motion.

### WA-13 SearchField mounts its live region with the text, and the region contains a tab stop

- **Severity**: P3 · **Label**: Verified · **Skill**: frontend-a11y
- **Evidence**: `web/src/components/common/search-field.tsx:53-57` `{updating && (<div id={statusId} role="status"><StatusLabel tone="working">Updating</StatusLabel></div>)}`; `web/src/components/common/status-label.tsx:38,47` `focusable = true` … `tabIndex={focusable ? 0 : undefined}`
- **Failure**: Some screen readers skip a live region inserted already holding its text, so "Updating" may never be announced. A transient tab stop also appears and disappears beside the input while the user types.
- **Proposal**: Keep the `role="status"` container always mounted and toggle only its content. Pass `focusable={false}`.
- **Check**: Manual NVDA plus Chrome on `/organizations/<org>/repositories`: type in search and listen for "Updating".
- **Disposition**: Fixed. web/src/components/common/search-field.tsx: the status region is always mounted (sr-only when idle), named Search progress, and StatusLabel inside it is not focusable. New common/__tests__/search-field.test.tsx fails on the old code. Score and repository tests now name which status they mean. Not checked with NVDA.

### WA-14 A failed sync is never announced from the top bar

- **Severity**: P3 · **Label**: Verified · **Skill**: frontend-a11y
- **Evidence**: `web/src/components/shell/sync-indicator.tsx:25-26` `useBecame(sawPending && !pending && data?.state === 'succeeded', () => celebrate('Sync finished', …))`; `web/src/components/shell/sync-indicator.tsx:42-43` `aria-label={\`Sync status: ${label}. Show details\`}`; rg finds no `role="status"`, `role="alert"` or `aria-live` in `web/src/components/shell` or the non-test sync components.
- **Failure**: Success is announced through the Sonner toast (`web/src/components/mascot/celebrate.tsx:6`). A transition to "Sync failed" changes only the trigger's `aria-label`, which screen readers do not announce, so a blind user is never told the sync stopped.
- **Proposal**: Raise `toast.error` on the transition to `failed` through the same `useBecame`, or add a polite sr-only `role="status"` holding `label`.
- **Check**: static
- **Disposition**: Fixed. web/src/components/shell/sync-indicator.tsx: an sr-only role=status region holds Sync failed when the state turns failed. shell/__tests__/sync-indicator.test.tsx covers the running-to-failed transition and fails on the old code. Not checked with a screen reader.

### WA-16 Screen-reader-only chart table creates an unfocusable scroll region

- **Severity**: P3 · **Label**: Verified · **Skill**: frontend-a11y
- **Evidence**: PROD-8 (element `div.relative.w-full.overflow-x-auto`, clientWidth 1, scrollWidth 232, inside the `div.sr-only` wrapper; it is the chart's text-alternative table); `web/src/components/organizations/analytics/activity-chart.tsx:78` `<div className="sr-only">` wrapping `<DataTable caption="Contributions by type" …>`; `web/src/components/ui/table.tsx:9` `<div data-slot="table-container" className="relative w-full overflow-x-auto">`.
- **Failure**: The 1px sr-only box makes the table container a scrollable region with no focusable content, so axe reports a serious `scrollable-region-focusable` violation on overview and analytics.
- **Proposal**: Give the sr-only wrapper `[&_[data-slot=table-container]]:overflow-visible`, or render that table without the scroll container. Add analytics to `web/e2e/a11y.spec.ts`, and give the e2e fixture non-zero `counts` (`web/e2e/fixture-api.mjs:61`) so the existing overview case (`web/e2e/a11y.spec.ts:6`) renders the chart.
- **Check**: `PROD-8`
- **Disposition**: Fixed. web/src/components/organizations/analytics/activity-chart.tsx: the sr-only wrapper sets the table container to overflow-visible. The e2e fixture now returns non-zero counts for ranges that reach the last activity, so the light and dark axe runs on overview and analytics render the chart. Proof is the CI e2e job; no local browser.

### 6.3 Testing

### WA-07 CI never uploads Playwright traces, and e2e rebuilds the app

- **Severity**: P2 · **Label**: Verified · **Skill**: react-testing
- **Evidence**: `web/playwright.config.ts:11` `use: { baseURL: web, trace: 'retain-on-failure' }`; `.github/workflows/web.yml:114` `- run: pnpm exec playwright test` is the last step; rg finds no `upload-artifact` in `.github/workflows`; `web/playwright.config.ts:20` `command: 'pnpm build && pnpm start -p 3100'`; `.github/workflows/web.yml:93` separate `pnpm build` job.
- **Failure**: A CI e2e failure, including a flake retried under `retries: 1`, leaves no trace or report to inspect. Every run also pays for a second production build.
- **Proposal**: Add `actions/upload-artifact` with `if: failure()` for `web/test-results` and `web/playwright-report`. Optionally pass the `build` job output to e2e and start it with `pnpm start` only.
- **Check**: static
- **Disposition**: Fixed (partial). .github/workflows/web.yml: upload-artifact (pinned v7.0.2) saves web/test-results unless cancelled; actionlint and zizmor 1.33.1 clean. CI reporter is github+list, so there is no HTML report to upload. Reusing the build job output in e2e is not done: it would mean shipping .next between jobs, a CI design change not needed for the bug.

### WA-08 The ESLint config has no test-library rules and no type-aware rules

- **Severity**: P2 · **Label**: Verified · **Skill**: react-testing
- **Evidence**: `web/eslint.config.mjs:8-10` `...nextVitals, ...nextTs, ...tanstackQuery.configs['flat/recommended'],`; rg finds no `testing-library` eslint plugin, `@vitest/eslint-plugin`, `projectService` or `switch-exhaustiveness-check` in `web/eslint.config.mjs` or `web/package.json`; `web/src/components/organizations/contributors/__tests__/activity-heatmap.test.tsx:49` `fireEvent.keyDown(slider, { key: 'Home' });`; `web/src/components/organizations/sync/__tests__/sync-status.test.tsx:136` `container.querySelectorAll('time')`.
- **Failure**: `fireEvent` and `querySelector` patterns sit unchecked in 10 test files. Without type information, `@typescript-eslint/switch-exhaustiveness-check` cannot catch WA-11.
- **Proposal**: Add `eslint-plugin-testing-library` (`flat/react`) and `@vitest/eslint-plugin` for `**/__tests__/**`. Enable typed linting (`projectService: true`) with `switch-exhaustiveness-check`.
- **Check**: static
- **Disposition**: Fixed (partial). web/eslint.config.mjs: type-aware linting (projectService) with switch-exhaustiveness-check on src. The testing-library and vitest ESLint plugins are not added: they would be new dependencies for style only, which the task rules out.

### WA-09 People tests fail on unmocked endpoints, but other suites do not

- **Severity**: P2 · **Label**: Verified · **Skill**: react-testing
- **Evidence**: `web/src/test/helpers/people-test-helpers.tsx:138` `if (!handler) throw new Error(\`Unhandled ${call.method} ${call.route}\`);`; `web/src/components/organizations/scores/__tests__/scores-view.test.tsx:115-117` `return { data: daily };` fallback; `web/src/components/organizations/__tests__/organizations-view.test.tsx:12` `data: config.url === '/v1/me' ? user : { data: organizations }`; `web/src/components/organizations/repositories/__tests__/repository-directory.test.tsx:54-56` and `web/src/components/organizations/sync/__tests__/processing.test.tsx:160` answer every URL. rg finds no `msw` or `onUnhandledRequest` in `web/src` or `web/package.json`.
- **Failure**: In the scores, organizations, repositories and sync suites, an unexpected or renamed request receives fixture data. Tests stay green when a component calls the wrong endpoint.
- **Proposal**: Move the strict route table from `mockApi` into `src/test` and use it in every suite, or adopt MSW `setupServer` with `onUnhandledRequest: 'error'` in `src/test/setup.ts`.
- **Check**: static
- **Disposition**: Fixed. src/test/unhandled.ts plus an afterEach in src/test/setup.ts fail any test with a request its mock did not route. The four cited suites (scores-view, organizations-view, repository-directory, sync processing) now route by URL; this exposed the CSV test answering POST /scores/query through its catch-all. MSW is not added (new dependency).

### WA-05 Score tests cut the async wait from 5 s to 2 s on debounced flows

- **Severity**: P3 · **Label**: Assumption · **Skill**: react-testing
- **Evidence**: `web/src/test/setup.ts:7` `configure({ asyncUtilTimeout: 5_000 });`; `web/src/components/organizations/scores/__tests__/scores-board.test.tsx:57` `{ timeout: 2000 }`; `web/src/components/organizations/scores/__tests__/scores-board.test.tsx:182` `{ timeout: 2000 }`; `web/src/components/organizations/scores/state/use-auto-apply.ts:6` `const AUTO_APPLY_MS = 500;`
- **Failure**: Under full parallel suite load (the reason for the 5 s default), the 500 ms debounce plus Base UI rendering could exceed 2 s. The auto-apply and "Show last 12 months" tests would then flake; 20 runs under CPU load did not show it.
- **Proposal**: Remove both `{ timeout: 2000 }` overrides, or drive the debounce with `vi.useFakeTimers({ shouldAdvanceTime: true })` and `advanceTimersByTimeAsync(500)` as `web/src/components/organizations/repositories/__tests__/repository-directory.test.tsx:78` does.
- **Check**: `pnpm exec vitest run --sequence.concurrent --repeat 20 src/components/organizations/scores/__tests__/scores-board.test.tsx` (web)
- **Disposition**: Fixed. removed both { timeout: 2000 } overrides in scores-board.test.tsx; 8 sequential runs passed
- **Runtime result**: RT-W3 (2026-12-12): `scores-board.test.tsx` ran 20 times in a row under the same CPU load with 0 failures. So WA-05 is P3 Assumption (was P2 Verified).

### WA-10 Spying on `api.request` bypasses the error-normalising interceptor

- **Severity**: P3 · **Label**: Assumption · **Skill**: react-testing
- **Evidence**: `web/src/components/organizations/access/__tests__/access-view-errors.test.tsx:22` `vi.spyOn(api, 'request').mockRejectedValue(new ApiError({ message: 'raw', status: 403 }));`; `web/src/api/transport/client.ts:25` `throw toApiError(error);` inside the response interceptor; only `web/src/api/transport/__tests__/request.test.ts:17` and `web/src/api/transport/__tests__/download-error.test.ts:21` set `client.defaults.adapter`.
- **Failure**: Component tests inject already-normalised `ApiError`s. A regression in the interceptor or `toApiError` mapping, such as a 401 classified as an outage, would pass every screen test.
- **Proposal**: Mock at the adapter level (`api.defaults.adapter`) or with MSW, so screen tests return raw status and body.
- **Check**: Temporarily break `toApiError` status mapping and run `pnpm test` (web); expect only `src/api/**` tests to fail.
- **Disposition**: Fixed (partial). src/test/api-response.ts failWith() installs an axios adapter on the shared client, so tests run the interceptor and toApiError. access-view-errors and contributor-view-errors use it. Ran the audit check (401 mapped to 503 in toApiError): before, only src/api tests would catch it; now contributor-view-errors fails too. The conversion also showed the old 404 test sent no organization_not_found code, which the API always sends for a hidden organization. 16 other files still spy on api.request for success data or other errors.

### WA-15 Negative assertions rely on 50 ms sleeps, and sign-in dialog keyboard behaviour is untested

- **Severity**: P3 · **Label**: Verified · **Skill**: react-testing
- **Evidence**: `web/src/components/organizations/analytics/__tests__/period-fallback.test.tsx:61,68` `await new Promise(resolve => setTimeout(resolve, 50));`; sign-in dialog assertions exist at `web/src/components/organizations/__tests__/organizations-view.test.tsx:22`, `web/src/components/shell/__tests__/nav-user.test.tsx:91-94` and `web/src/components/organizations/contributors/__tests__/contributor-view-errors.test.tsx:34-37`, but rg finds no `Escape` key press anywhere in `web/src` tests.
- **Failure**: The "leaves a period alone" checks pass if the URL update simply lands after 50 ms. Escape-to-close and focus return to the `SignInButton` trigger are untested, and an explicit `returnTo` prop value is only matched by regex.
- **Proposal**: Use fake timers and `advanceTimersByTimeAsync` past the effect, then assert. Add an RTL test that clicks `SignInButton`, presses Escape and asserts focus returns to the trigger.
- **Check**: static
- **Disposition**: Fixed. period-fallback.test.tsx: negative cases run fake timers and advance 1s before asserting, with a control case showing the real update lands in that window. New auth/__tests__/sign-in-button.test.tsx: exact returnTo href, focus inside the dialog, Escape closes it and focus returns to the trigger.

### 6.4 Types

### WA-03 tsconfig stops at `strict` and leaves index-safety flags off

- **Severity**: P2 · **Label**: Verified · **Skill**: typescript-advanced-types
- **Evidence**: `web/tsconfig.json:7` `"strict": true,`; rg finds no `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`, `noImplicitOverride`, `noImplicitReturns` or `noFallthroughCasesInSwitch` in any web tsconfig; `web/src/components/organizations/administration/draft/retry-draft.ts:34` compiles cleanly.
- **Failure**: Array and record index reads type as defined, so `results[0].target_ref` (WA-02) and `web/src/components/organizations/contributors/heatmap-layout.ts:35` `labels[1].column` pass typecheck without a guard the compiler can see. Non-exhaustive switches without a return type return `undefined` silently (WA-11).
- **Proposal**: Enable `noUncheckedIndexedAccess` and `noImplicitReturns`, then fix reported sites with `?.` or guards. Evaluate `exactOptionalPropertyTypes` against the many `.optional()` Zod fields separately.
- **Check**: `pnpm exec tsc --noEmit --noUncheckedIndexedAccess --noImplicitReturns` (web)
- **Disposition**: Fixed (partial). tsconfig noImplicitReturns on; codes.ts, parse-csv.ts, people.ts, source-field.tsx, heatmap-layout.ts clean under noUncheckedIndexedAccess. Flag itself not on: the remaining 82 reports are in tests (45) and the vendored React Bits light-rays.tsx (37), which AGENTS.md keeps unpatched
- **Runtime result**: RT-W2 (2026-12-12): `pnpm exec tsc --noEmit --noUncheckedIndexedAccess --noImplicitReturns` reports 99 `error TS` (TS18048 33, TS2532 32, TS2345 29, TS2322 3, TS2769 1, TS7030 1). The 10 files with the most errors, under `web/src/components/`: `react-bits/light-rays.tsx` 37; `organizations/administration/data/__tests__/use-operation-stream.test.tsx` 18; `organizations/administration/__tests__/people-plans.test.tsx` 6; `organizations/contributors/heatmap-layout.ts` 4; `organizations/administration/__tests__/people-sources.test.tsx` 4; `organizations/administration/__tests__/people-receipts-uncertain.test.tsx` 4; `organizations/administration/draft/people.ts` 3; `organizations/administration/__tests__/people-actions.test.tsx` 3; `organizations/administration/editor/source-field.tsx` 2; and `web/src/hooks/__tests__/use-zod-form.test.ts` 2.

### WA-04 Several Zod response schemas are not bound to the generated OpenAPI types

- **Severity**: P2 · **Label**: Verified · **Skill**: typescript-advanced-types
- **Evidence**: `web/src/components/organizations/sync/schemas.ts:46` `export const syncStatusSchema = z.object({` (no `satisfies`); `web/src/components/organizations/access/schemas.ts:3` `export const installationAccessSchema = z.object({`; `web/src/components/organizations/model/schemas.ts:3,10` `userSchema`, `organizationsSchema`; compare `web/src/components/organizations/analytics/data/schemas.ts:56` `}) satisfies z.ZodType<components['schemas']['AnalyticsOverview']>;`. Generated types exist at `web/src/api/generated/schema.ts:1923,1930,2075,2103` (`User`, `Organization`, `InstallationAccess`, `InstallationSyncStatus`).
- **Failure**: These schemas are hand-written copies. A contract change passes the `gen:api` drift check and fails only at runtime parsing, or the schema silently drops new fields.
- **Proposal**: Add `satisfies z.ZodType<components['schemas']['InstallationSyncStatus']>` and the matching type for each of the others, as the analytics, contributors and public schemas do.
- **Check**: static
- **Disposition**: Fixed. sync/schemas.ts, access/schemas.ts, model/schemas.ts satisfy generated types (organizations as a Pick of the fields read); found next_sync_at required in contract (sync.go always sends it), schema tightened, fixtures updated; mutation-checked

### WA-02 Unguarded index read relies on a server invariant

- **Severity**: P3 · **Label**: Verified · **Skill**: typescript-advanced-types
- **Evidence**: `web/src/components/organizations/administration/draft/retry-draft.ts:34-35` `slug: operation.team_slug ?? operation.results[0].target_ref`; `web/src/components/organizations/administration/progress/plan-controls.tsx:38` `const draft = draftFromPlan(operation);`; `web/src/components/organizations/administration/progress/operation-body.tsx:45` `operation.results[0]?.target_ref` (guarded copy of the same read); `contracts/openapi/components/administration.yaml:289-291` `results` has `maxItems: 50` and no `minItems`. RT-W2 flags `web/src/components/organizations/administration/draft/retry-draft.ts:34,35` (TS2532) under `noUncheckedIndexedAccess`.
- **Failure**: `team_update`/`team_delete` always carry `team_slug = null` (`core/internal/store/administration/queries/operations.sql:7` stores it only for team membership kinds), so the read falls through to `results[0]`. The server never returns zero results (see Notes), but the client depends on that unstated invariant; an empty `results` would throw a TypeError while rendering `PlanControls`.
- **Proposal**: Use `operation.results[0]?.target_ref` and return `null` from `draftFromPlan` when no team ref exists, as the `invitation_cancellation` branch does. Optionally add `minItems: 1` to `results` in the contract.
- **Check**: Vitest case rendering `PeopleView` with `operation({ mode: 'plan', kind: 'team_update', status: 'planning', results: [] })`, asserting no throw.
- **Disposition**: Fixed. retry-draft.ts returns null for a team plan with no ref; draft/__tests__/retry-draft.test.ts (throws TypeError on old code). Contract minItems not added: server never returns zero results and the client now handles it
- **Runtime result**: RT-W2 (2026-12-12): `tsc --noUncheckedIndexedAccess` reports TS2532 ("Object is possibly undefined") at lines 34 and 35 of `retry-draft.ts`.

### WA-11 Switches with no return type and no `never` guard are not exhaustive

- **Severity**: P3 · **Label**: Verified · **Skill**: typescript-advanced-types
- **Evidence**: `web/src/components/organizations/administration/editor/action-field.tsx:6-7` `function helpText(kind: Draft['kind'], org: string) { switch (kind) {`; `web/src/components/organizations/administration/draft/operation-input.ts:5,9` `export function draftBody(draft: Draft) {` … `switch (kind) {`; rg for `: never|assertNever|satisfies never` outside generated code finds only type-level uses (`web/src/api/transport/types.ts:4`, `web/src/components/ui/chart.tsx:21-22`), no exhaustiveness guards.
- **Failure**: Adding a tenth People action makes `helpText` render nothing and `draftBody` return `undefined`. That surfaces only as a vague `invalid_fields` error (`web/src/components/organizations/administration/draft/operation-input.ts:51-52`), with no compile error.
- **Proposal**: Add explicit return types (`string`, the request input type) or a `default: { const _: never = kind; }` branch.
- **Check**: static
- **Disposition**: Fixed. Lint now fails on a switch missing a union member (checked with a scratch three-member union), and noImplicitReturns (WA-03 commit) fails tsc for draftBody and helpText; helpText also has an explicit string return. error-message.ts gains an explicit default for its open string switch.

## 7. Checked with no finding

### Go core

- `serve` goroutines: `errCh` is buffered to `len(servers)` (`core/cmd/gitorgasm/server.go:17`) and `ErrServerClosed` is filtered (`core/cmd/gitorgasm/server.go:21`), so there is no leak.
- River shutdown: cancelling Start's ctx performs a soft stop bounded by `SoftStopTimeout`, set to 80% of the budget (`core/cmd/gitorgasm/worker.go:66`, passed at `core/internal/jobs/jobs.go:71`). `core/cmd/gitorgasm/worker_lifecycle_test.go:35-36` covers both the drain and the escalation.
- Shutdown order (servers, then River, then tracing, one shared deadline; `core/cmd/gitorgasm/server.go:37-43`, `core/cmd/gitorgasm/worker.go:84-88`) matches `docs/architecture/observability.md:118-123` and `docs/architecture/deployment-topology.md:203`.
- `ObserveJobs`: unsubscribe closes the channel and it is drained (`core/internal/obs/jobs_observe.go:62-67`). The ticker is stopped (`core/internal/obs/jobs_observe.go:78`) and the stop function is idempotent, `cancel(); wg.Wait()` (`core/internal/obs/jobs_observe.go:106`).
- `http.Server` timeouts on the API (`core/cmd/gitorgasm/api.go:77-81`) and the metrics server (`core/internal/obs/obs.go:78-81`) are all set. Body limits use `MaxBytesReader` for webhook (`core/internal/httpapi/webhook/deliveries.go:101`), scores (`core/internal/httpapi/scores/query_input.go:20`) and admin submit (`core/internal/httpapi/administration/decode_submit.go:36`).
- The GitHub `http.Client` has `Timeout` (`core/internal/github/client.go:32`, `GITHUB_REQUEST_TIMEOUT` validated > 0 at `core/internal/config/github.go:45-47`). The body is read through a 32 MiB `LimitReader` and closed (`core/internal/github/transport.go:19,41,46`).
- Token singleflight: `DoChan` plus a select on `ctx.Done()` (`core/internal/github/tokens.go:37-49`). The detached mint is bounded by the client timeout. The map is under `mu` and never held across I/O (`core/internal/github/tokens.go:31-33,73-75`).
- Scorer output: `limitedBuffer` (`core/internal/scorer/scorer.go:150-163`) makes the exec copy goroutine fail and close the pipe, so the child gets EPIPE and does not hang. stderr uses a non-blocking truncating writer (`core/internal/scorer/scorer.go:168-170`), and `rows.Err()` is checked (`core/internal/scorer/input.go:63`).
- Sync tombstones run only after `ListInstallationRepositories` returns nil (`core/internal/jobs/sync/worker.go:120-127`, then `core/internal/jobs/sync/sync_followups.go:21`). People publishes only after the cursor reaches `ResourceComplete` (`core/internal/jobs/people/worker.go:89,140`).
- Every API and job enqueue after a data change uses `InsertTx` in the same transaction; rg for `.Insert(` in non-test Go files under `core` finds nothing.
- Pool sizing: `minWorkerConns` (`core/internal/config/config.go:110`) covers the 2·C+3 River queue workers (`core/internal/jobs/jobs.go:73-78`) plus River connections and is enforced at config load (`core/internal/config/config.go:73-75`, tested in `core/internal/config/worker_test.go`).
- CI runs `go test -race -count=1 ./...` (`.github/workflows/core.yml:86`). River recovers panics in workers (River v0.51.2 job executor, from the module cache).
- **Webhook intake:** `core/internal/httpapi/webhook/deliveries.go:51` verifies the signature (`core/internal/github/signature.go:22` `hmac.Equal`) before `json.Unmarshal` at `core/internal/httpapi/webhook/deliveries.go:66`. The body is capped at 25 MB (`core/internal/httpapi/webhook/deliveries.go:18,101`), with 2 read slots (`core/internal/httpapi/webhook/deliveries.go:24,113`) and a 5 s deadline (`core/internal/httpapi/webhook/deliveries.go:29`); edge buffering is in `deploy/kustomize/overlays/production/webhook.yaml:8-11`. The worker uses an event allowlist (`core/internal/jobs/webhook/apply.go:66-92` switch), and the secret is required when the App is configured (`core/internal/config/github.go:15-35`).
- **OAuth:** PKCE S256 is used (`core/internal/github/oauth.go:19-20`). The state is compared with `subtle.ConstantTimeCompare` (`core/internal/httpapi/auth/oauth.go:57`) and the state cookie is cleared before validation (`core/internal/httpapi/auth/oauth.go:40`). Session IDs are 256-bit `crypto/rand` (`core/internal/secure/secure.go:48-51`, used at `core/internal/httpapi/auth/oauth.go:84`), stored only as SHA-256 hashes (`core/internal/httpapi/auth/sessions.go:21`).
- **Cookies:** `HttpOnly`, `SameSite=Lax`, `Path=/` and `__Host-` are set when Secure (`core/internal/httpapi/auth/cookies.go:9-25`). Production startup rejects `COOKIE_SECURE=false` (`core/internal/config/config.go:90-91`), and the default is true (`core/internal/config/config.go:61`).
- **CSRF:** `CheckOrigin` requires an exact `Origin` on every non-GET/HEAD/OPTIONS request except `/webhooks/github` (`core/internal/httpapi/middleware/security/origin.go:12-13`). No state-changing GET routes were found.
- **AES-GCM keyring:** 32-byte keys are validated (`core/internal/secure/secure.go:17`, `core/internal/config/tokens.go:16`), and each seal uses a random 96-bit nonce (`core/internal/secure/secure.go:33-34`). AAD is the user ID (`core/internal/authn/tokens.go:63`). Versioned previous keys are rejected if they duplicate the active version (`core/internal/secure/keyring.go:26`, `core/internal/config/tokens.go:37`).
- **App JWT:** RS256 with iat−60 s and exp+9 min (`core/internal/github/tokens.go:20-25`). The app issues and parses no JWTs of its own (`rg "jwt\.(Parse|NewParser)" core/` finds nothing), so there is no algorithm-pinning surface.
- **Tenant authz:** Every `{login}` handler goes through `ResolveOrganization` (`core/internal/httpapi/internal/access/organization.go:33`) or the `Authorizer` (`core/internal/administration/access.go:102-111`); `GetAccessibleInstallationID` joins `user_installations` (`core/internal/store/tenancy/queries/installations.sql:53-60`) and misses return 404 `organization_not_found`. Operations are scoped by `actor_user_id` in RLS (`core/internal/db/migrations/00013_tenant_isolation.sql:198-208`).
- **Public data RLS:** `app_public_installation_allowed` requires the `gitorgasm_api` session user (`core/internal/db/migrations/00020_public_data.sql:7-15`), the policies use `WITH CHECK (false)` (`core/internal/db/migrations/00020_public_data.sql:21-23`), and `WithPublic` opens a read-only transaction (`core/internal/store/context.go:90`). `GetPublicInstallation` returns only the ID and login, and only for `type='Organization'` (`core/internal/store/tenancy/queries/installations.sql:73-77`).
- **Injection:** No SQL is built from request input outside sqlc; the only `fmt.Sprintf` SQL is in `core/internal/testdb/testdb.go:72`, and hand-written static queries such as `core/internal/store/people/scoring.go:20-22` use `$n` placeholders. LIKE input is escaped through `store.LikePattern` (`core/internal/store/helpers.go:14-18`). `exec.CommandContext` uses only the configured binary with fixed arguments (`core/internal/scorer/scorer.go:98,112`). CSV export guards against formula injection (`core/internal/httpapi/scores/export.go:129-133` `csvText`).
- **Input bounds:** `MaxBytesReader` is used on the score query (`core/internal/httpapi/scores/query_input.go:20`), administration submit (`core/internal/httpapi/administration/decode_submit.go:36`) and webhook bodies (`core/internal/httpapi/webhook/deliveries.go:101`). Paging is bounded (`core/internal/httpapi/internal/paging/paging.go:18,43` page ≤ 1e6; `core/internal/httpapi/internal/paging/paging.go:54` `per_page` allowlist), public query keys are allowlisted with no repeats (`core/internal/httpapi/publicdata/params.go:31-37`), and `contributorID` accepts digits only (`core/internal/httpapi/analytics/query.go:70-81`).
- **Secrets in logs and errors:** The access log has no headers or bodies (`core/internal/httpapi/middleware/observability/access_log.go:35-36`). GitHub read errors log only status and kind (`core/internal/httpapi/administration/handler.go:85`). OAuth secrets are sent in POST bodies (`core/internal/github/oauth.go:41-49`). `SessionUser.SessionHash` (`core/internal/store/identity/sessions.go:45`) and `Access.Token` (`core/internal/administration/access.go:35`) are tagged `json:"-"`.
- **Headers and Dockerfile:** The headers include `nosniff`, `no-store`, `CSP default-src 'none'; frame-ancestors 'none'` and `no-referrer` (`core/internal/httpapi/middleware/security/headers.go:9-12`). No CORS headers are sent (`rg Access-Control core/internal/httpapi` finds nothing), so browsers default to same-origin. The image runs as distroless `nonroot` with `USER 65532` (`core/Dockerfile:19,22`).
- Actions pinning: every external `uses:` in `.github/workflows/ci.yml`, `core.yml`, `bench.yml`, `image.yml` and `image-publish.yml` is pinned by commit SHA with a version comment; the only unpinned `uses:` are local reusable workflows (`.github/workflows/ci.yml:183-227`).
- Permissions: top-level `contents: read` in every workflow. `packages: write` and `id-token: write` appear only for the image-publish job (`.github/workflows/image-publish.yml:26-29` and its caller `.github/workflows/ci.yml:223-226`, push to main only). `persist-credentials: false` is set on every checkout.
- Timeouts: every job has `timeout-minutes` (5–20).
- `-race`: CI `.github/workflows/core.yml:86` and `make test-go` (`Makefile:112`) both use `-race -count=1`.
- govulncheck: pinned at `v1.9.0` in `.github/workflows/core.yml:48` and `Makefile:30` (used by `make vuln`, `Makefile:150`).
- golangci-lint: pinned at v2.15.0 in CI (`.github/workflows/core.yml:32`) and the Makefile (`Makefile:25`). Standard linters plus errorlint, gosec, bodyclose, noctx, sqlclosecheck and modernize are enabled (`core/.golangci.yml:3-23`).
- sqlc drift: CI runs `sqlc diff && sqlc compile` (`.github/workflows/core.yml:29`). OpenAPI drift: the web job reruns on `contracts/**` changes (`.github/workflows/ci.yml:55`) and regenerates with `git diff --exit-code` (`.github/workflows/web.yml:34`); `core/internal/httpapi/contract_test.go` checks the contract.
- Go cache: `setup-go` uses `cache-dependency-path: core/go.sum` (`.github/workflows/core.yml:25`); the Dockerfile uses BuildKit cache mounts (`core/Dockerfile:5,8`); image builds use the gha cache (`.github/workflows/image.yml:28-29`).
- testdb isolation: each test gets its own randomly named database (`core/internal/testdb/testdb.go:43`), dropped `WITH (FORCE)` in cleanup (`core/internal/testdb/testdb.go:72`). CI fails rather than skips when `TEST_DATABASE_URL` is missing (`core/internal/testdb/testdb.go:27-28`).
- synctest: already used correctly in `core/internal/httpapi/administration/events_test.go:34` and `core/internal/obs/jobs_test.go:172`.
- `%v` error formatting: no `fmt.Errorf(..., %v, err)` in non-test, non-generated code (rg found none).
- Table-driven tests: they use named subtests (`t.Run(tc.name, ...)`) in config, scorer, scores (period), obs and github.
- RT-G1, RT-G2, RT-G5 clean results: the full `core` suite passes with `-race -shuffle=on`, total coverage is 82.1%, and `golangci-lint` v2.15.0 reports 0 usetesting issues (§9). govulncheck could not run (§9), so no vulnerability statement is made.

### Rust scoring

- Panics on non-test paths: every index (`scoring/src/engine/aggregation.rs:81`, `scoring/src/engine/aggregation.rs:95`, `scoring/src/engine/aggregation.rs:98`, `scoring/src/engine/teams.rs:55`, `scoring/src/query/instant/parse.rs:16`, `scoring/src/query/instant/parse.rs:31-32`, `scoring/src/query/instant/parse.rs:36`, `scoring/src/query/catalog/cache.rs:42`, `scoring/src/query/catalog/cache.rs:54`, `scoring/src/bin/score_command/protocol.rs:43`) is bounded by its own push, an ASCII-checked prefix, `get()`, or `position()`. Enum-indexed arrays in `scoring/src/engine/points.rs` are bounded only by `COUNT` (see RS-04).
- Exit codes and stderr: 0, 2 and 1 match `docs/adr/0004-daily-organization-scoring.md:25` and `core/internal/scorer/scorer.go:144` (`scoring/src/bin/score_command/mod.rs:54-69`). `ScoringError` string variants use `{0:?}`, which escapes newlines (`scoring/src/error.rs:8`). Go keeps the first stderr line, up to 300 bytes (`core/internal/scorer/scorer.go:139-142`).
- stdout: `BufWriter` over `stdout().lock()` with an explicit flush (`scoring/src/bin/score_command/mod.rs:21-26`). Stdin goes through `BufReader` plus the 512 MiB `Capped` reader, and `de.end()` rejects trailing data (`scoring/src/bin/score_command/mod.rs:14-19`).
- Output ordering: the `HashMap`s are lookup-only. Rows are in first-seen event order, the stable `sort_by_key` keeps input order for equal timestamps (`scoring/src/engine/aggregation.rs:59`), and Go SQL `ORDER BY e.occurred_at, e.repository_id, e.event_id` makes that input order deterministic (`core/internal/store/contributions/publish.go:78`, `core/internal/store/contributions/publish.go:85`, `core/internal/store/contributions/publish.go:92`).
- Integer overflow: counts and additions use `saturating_add` (`scoring/src/model/totals.rs:75-78`), and rank and member count use `try_from(...).unwrap_or(MAX)` (`scoring/src/engine/aggregation.rs:21`, `scoring/src/engine/teams.rs:67`).
- NaN and infinity: rules are checked with `is_finite` and sign checks (`scoring/src/engine/points.rs:38-49`), and totals are checked in `finish()` (`scoring/src/model/totals.rs:82-104`).
- Period math: ISO week, month start, `checked_sub` and the leap-second key ordering `(unix, leap, nanos)` are correct (`scoring/src/query/instant.rs:28-43`, `scoring/src/query/period.rs:53-62`). Zero-width midnight presets are rejected by design (`scoring/README.md:68`, `scoring/tests/query/periods.rs:174`).
- Go/Rust field alignment: signal and metadata keys match (`core/internal/scorer/signals.go:17-24`, `core/internal/github/models/contributions.go:9-19`). Review states are lowercased in Go (`core/internal/github/contributions/pulls.go:100`). The DB CHECK constrains kinds to the nine non-spam Rust variants (`core/internal/db/migrations/00007_scoring_inputs.sql:7-10`).
- Versioning: Go and Rust are built in lockstep into one image (`core/Dockerfile:11-21`, `--locked`), so a missing protocol version field is acceptable.
- `thiserror` design: `ScoringError` is `#[non_exhaustive]` with lowercase messages (`scoring/src/error.rs:4-6`). `#[must_use]` is on the constructors (`scoring/src/query/catalog/mod.rs:47`, `scoring/src/model/rules/defaults.rs:8`). `pub(crate)` is used for engine internals.
- CI: fmt, `clippy --all-targets --locked -D warnings`, `test --locked` and cargo-deny all run (`.github/workflows/scoring.yml:29-30`, `.github/workflows/scoring.yml:46`, `.github/workflows/scoring.yml:56`), with yanked = deny, a license allowlist and unknown sources denied (`scoring/deny.toml:2`, `scoring/deny.toml:5`, `scoring/deny.toml:11-12`).
- lang-bench async: the axum hello server is an idle-RSS probe with no blocking calls or held locks (`tests/performance/lang-bench/rust/src/bin/hello.rs:5-14`). Scoring is single-threaded, with a deterministic `total_cmp` tie-break that keeps stable input order (`scoring/src/engine/aggregation.rs:13-26`).
- RT-R1 clean result: `cargo test --locked` (47 tests) and `cargo clippy --all-targets --locked -- -D warnings` pass. RT-R3: the crate builds with Rust 1.88.0 (§9).

### Web

- Polling: `useSyncStatus` (`web/src/components/organizations/sync/use-sync-status.ts:32-45`) and `usePublicOrganization` (`web/src/components/organizations/public/data/use-public-organization.ts:18-23`) gate `refetchInterval` on `usePageVisible`, stop on error and set `refetchIntervalInBackground: false`. `useOperation` (`web/src/components/organizations/administration/data/use-operation.ts:46-50`) relies on `refetchIntervalInBackground: false` plus a visibility-gated stream (`web/src/components/organizations/administration/data/use-operation-stream.ts:15-17`), and keeps polling only on 503.
- AbortSignal: every `queryFn` passes `signal` to `request()` (directly or through `adminGet`, `web/src/components/organizations/administration/data/admin-get.ts:24,35`). Mutations deliberately omit it (comment at `web/src/components/organizations/administration/data/use-enqueue-operation.ts:12`).
- Retry policy: the client default is `retry: 1` and mutations `retry: 0` (`web/src/lib/query.ts:13,16`). Server prefetches and public options set `retry: false` (`web/src/components/organizations/public/data/public-queries.ts:28,43,64,85`).
- Invalidation: presets, sync-now, enqueue/confirm/cancel and report-ready invalidate or seed the right keys (not re-traced in full). Logout removes every tenant's cached data (`web/src/components/organizations/authorization/use-organization-authorization.ts:38-44`).
- Timers and listeners: `use-now`, `use-page-visible`, `use-media-query`, `brand-cat`, `plan-controls`, `use-auto-apply` and `operation-stream` all clean up (re-checked: each `setTimeout`/`setInterval`/listener/EventSource has a matching clear, remove or close).
- Server-only boundary: `web/src/api/server.ts:1` and `web/src/components/organizations/sync/org-access.ts:1` import `server-only`. `getOrgAccess` uses `React.cache` (`web/src/components/organizations/sync/org-access.ts:14`), so the layout and page share one probe.
- `'use client'` placement: the `app/` pages are Server Components. Only the error boundaries (`error.tsx`, `global-error.tsx`) are client, and `AppShell` takes `children` (`web/src/components/shell/app-shell.tsx:18`).
- Derived state: `ActivityHeatmap` and `useTopScore` derive during render; neither file uses `useEffect`.
- List keys: in feature code, index keys appear only on the static skeleton (`web/src/components/common/loading.tsx:25`) and the import issue list (`web/src/components/organizations/administration/editor/import-report.tsx:68`); the generated `ui/` primitives (slider, chart, field) also use index keys on fixed-order lists.
- Images and fonts: fonts load once (`web/src/styles/fonts.ts`), avatars request `?s=64` (`web/src/components/common/user-avatar.tsx:12`), and the only raw `<img>` is in `web/src/app/apple-icon.tsx:44`.
- Error and loading UI: `web/src/app/organizations/[login]/loading.tsx`, `web/src/app/organizations/[login]/error.tsx`, `web/src/app/error.tsx` and `web/src/app/global-error.tsx` are present.
- Table size: `per_page` is capped at 100 (`web/src/components/common/pagination/constants.ts:1`; contract enum at `contracts/openapi/components/common.yaml:10`), so no virtualization is needed for `DataTable`.
- Skip links: `web/src/components/shell/app-shell.tsx:22-27` and `web/src/components/home/home-view.tsx:15-19` target a focusable `<main tabIndex={-1}>`. `SidebarInset` renders a `div` (`web/src/components/ui/sidebar.tsx:295-297`), so there is no nested `<main>`.
- Focus-visible: a global `:focus-visible` outline exists in `web/src/styles/base.css:11-14`.
- Sortable headers: `web/src/components/common/data-table.tsx:63` sets `aria-sort` (none/ascending/descending via `web/src/components/common/data-table.tsx:103-107`), `web/src/components/common/sort-header.tsx:18` uses the Base UI `Button` (native `<button>`), and five test suites cover sorting.
- Recharts: `web/src/components/organizations/analytics/activity-chart.tsx:62-64` hides the chart with `aria-hidden` and `accessibilityLayer={false}` and `web/src/components/organizations/analytics/activity-chart.tsx:78-85` adds an sr-only `DataTable` with the same numbers (see WA-16 for its scroll container).
- Heatmap: `web/src/components/organizations/contributors/heatmap-grid.tsx:17-23` is a labelled focusable region, the grid at `web/src/components/organizations/contributors/heatmap-grid.tsx:25` is `aria-hidden`, `web/src/components/organizations/contributors/activity-heatmap.tsx:75` gives the `Slider` `getAriaValueText`, and `web/src/components/organizations/contributors/activity-heatmap.tsx:45` states UTC. `web/src/components/organizations/contributors/__tests__/activity-heatmap.test.tsx` runs axe.
- Icon-only buttons: copy (`web/src/components/common/copy-button.tsx:24`), clear search (`web/src/components/common/search-field.tsx:47`), pagination (`web/src/components/common/pagination/pagination.tsx:46,55`), preset actions (`web/src/components/organizations/scores/presets/preset-row.tsx:41`), theme toggle (`web/src/components/shell/theme-toggle.tsx:25`) and row expansion (`web/src/components/common/data-table-row.tsx:40`) have `aria-label`; dialog and sheet close buttons have sr-only "Close" (`web/src/components/ui/dialog.tsx:71`, `web/src/components/ui/sheet.tsx:74`).
- Dialogs: `SignInDialog` has `DialogTitle` and `DialogDescription` (`web/src/components/auth/sign-in-dialog.tsx:26-30`); Base UI Dialog/Sheet supply the focus trap and Escape handling.
- Live regions: `Working` (`web/src/components/common/working.tsx:20`), `Notice` (`web/src/components/common/notice.tsx:33`), `ErrorState` `role="alert"` (`web/src/components/common/error-state.tsx:15`), the pagination count `aria-live` (`web/src/components/common/pagination/pagination.tsx:37`), `LoadingRows` and `LoadingCards` `role="status"` (`web/src/components/common/loading.tsx:8,22`). Sonner's `Toaster` is mounted in `web/src/app/layout.tsx:40`.
- Reduced motion: mascot keyframes sit in `@media (prefers-reduced-motion: no-preference)` (`web/src/components/mascot/mascot.module.css:45`), `BrandCat`/`WavingMascot` use `useReducedMotion`, the vendored React Bits code checks `matchMedia`, and page entrance uses `motion-safe:` (`web/src/components/common/page-body.tsx:16`).
- Types: rg finds no `any` outside generated code. The `as` casts are narrow (Base UI `onValueChange`, the `Object.keys` record at `web/src/components/organizations/administration/editor/action-field.tsx:4`). `useZodForm`'s double cast is commented (`web/src/hooks/use-zod-form.ts:19-20`). Most response types use `z.infer` plus `satisfies` against `components['schemas']` (seven schema files).
- Discriminated unions: `WorkspaceState.phase` (`web/src/components/organizations/administration/draft/types.ts:52-55`) and the score `Draft` (`'query' in draft`, `web/src/components/organizations/scores/state/draft.ts:19`) narrow correctly. `lineOf` (`web/src/components/organizations/administration/progress/progress-status.tsx:11`) and `workspaceReducer` (`web/src/components/organizations/administration/draft/workspace-reducer.ts:18`) have explicit return types, so TS2366 enforces exhaustiveness.
- CI: `.github/workflows/web.yml` runs gen:api drift (`.github/workflows/web.yml:34`), lint plus duplicate-copy (`.github/workflows/web.yml:35`, `web/package.json:10`), knip, typecheck, format:check (`.github/workflows/web.yml:36-38`), vitest (`.github/workflows/web.yml:57`), `pnpm audit --prod` (`.github/workflows/web.yml:73`), build (`.github/workflows/web.yml:93`) and Playwright e2e (`.github/workflows/web.yml:114`).
- RT-W1 clean result: Vitest passes 447 tests in 68 files and `pnpm typecheck` passes. RT-W4: the production build with the fixture API succeeds (§9).

## 8. Refuted candidates

None at audit time. During the fix, GT-08 was refuted on the RT-G6 evidence (see its Disposition).

At audit time: Re-reading every candidate at HEAD and the runtime checks refuted no candidate. RT-R4 confirmed the RS-02 mechanism, and RT-W5 (static substitute) confirmed WP-05.

## 9. Runtime evidence log

Local runs used a cloud Linux machine with a fresh clone at `97a91c0` (HEAD matched; `git status` was clean), Go 1.27.5, Rust 1.99.1, Node 22 with pnpm 11.28.6, and the Compose `postgres` service on port 55432. The Docker daemon was not running at the start; the audit started it, and no Compose service was running before the audit. All dates are 2026-12-12.

| Check | Command | Date | Result |
|---|---|---|---|
| RT-G1 | `go test -race -shuffle=on -count=1 ./...` (core) | 2026-12-12 | Pass: 42 packages ok, 0 failed. A second run with `-v` recorded the seeds and also passed (GT-04). |
| RT-G2 | `go test -count=1 -coverpkg=./... -coverprofile=cover.out ./...`, `go tool cover -func` | 2026-12-12 | Total 82.1%. `apply` 54.8%, `grantsChanged` 50.0% (GT-02); parser lines in GT-05. |
| RT-G3 | `go mod tidy -diff` (core) | 2026-12-12 | Empty diff, exit 0. Drift sentence removed from GT-04. |
| RT-G4 | `go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...` (core) | 2026-12-12 | Not run. govulncheck v1.9.0 requires go ≥ 1.26, so `go run` switched to go1.26.12, which failed to load the packages; the vulnerability database host vuln.go.dev is also blocked from this machine. No §7 line is added. |
| RT-G5 | `golangci-lint@v2.15.0 run --enable-only usetesting ./...` (core) | 2026-12-12 | 0 issues. The first attempt built the linter with go1.26 and refused the go1.27.5 module; rerun with `GOTOOLCHAIN=go1.27.5`. GT-13 → P3 Verified. |
| RT-R1 | `cargo test --locked`, `cargo clippy --all-targets --locked -- -D warnings` (scoring) | 2026-12-12 | Pass: 47 tests, 0 failed; clippy clean. |
| RT-R2 | `cargo deny check` (scoring) | 2026-12-12 | Not run: cargo-deny not installed. |
| RT-R3 | `rustup toolchain install 1.88.0 --profile minimal`, `cargo +1.88.0 check --locked --all-targets` (scoring) | 2026-12-12 | Pass, exit 0. RS-06 → P3 Verified. |
| RT-R4 | `scoring/target/debug/score < rs02-empty.json` and `< rs02-absent.json`, filtered with `jq` | 2026-12-12 | `backend` team score 0 with `[]`, 4 with the key absent. As expected; RS-02 mechanism Verified. |
| RT-W1 | `SKIP_ENV_VALIDATION=true pnpm test`, `pnpm typecheck` (web) | 2026-12-12 | Pass: 68 files, 447 tests; typecheck exit 0. |
| RT-W2 | `pnpm exec tsc --noEmit --noUncheckedIndexedAccess --noImplicitReturns` (web) | 2026-12-12 | 99 `error TS`; top files in WA-03; `retry-draft.ts` lines 34 and 35 listed (WA-02). |
| RT-W4 | `node e2e/fixture-api.mjs`; `API_ORIGIN=http://127.0.0.1:3199 pnpm build`; `pnpm start -p 3100` (web) | 2026-12-12 | Build exit 0; fixture API on 3199 and app on 3100 served HTTP 200. Both stopped after the web checks. |
| RT-W5 | Browser-measured bundle attribution | 2026-12-12 | Not run as specified: no Chromium is available here (Playwright's browser download is disabled on this machine, and one `playwright install chromium` attempt failed). Static substitute run instead: chunks from each route's server HTML, sizes from disk, fixed text signatures (`recharts-wrapper`, `rdp-`, `webgl`, `tsqd-`, `AxiosError`, `ZodError`). Table in WP-19 and `bundle.md`. WP-05 → Verified on the substitute. |
| RT-W6 | Prefetch count on the scores route | 2026-12-12 | Not run: needs a browser (same reason as RT-W5). WP-17 keeps PROD-5. |
| RT-W7 | axe-core sweep in light and dark theme; `pnpm exec playwright test e2e/a11y.spec.ts` | 2026-12-12 | Not run: no browser. The e2e spec was started once and every test failed at launch with "browserType.launch: Executable doesn't exist" for the Chromium headless shell; that is an environment failure, not a WA finding. No `axe.md`. WA-06 and WA-16 keep PROD-8. |
| RT-D1 | Read the GitHub REST rate-limit page | 2026-12-12 | No documented limit for App-JWT requests. GS-02 → P3 Assumption. Read through a web-fetch tool because the machine's proxy blocks docs.github.com. |
| RT-D2 | Read `net/http` `Server.Shutdown` and `RegisterOnShutdown` docs | 2026-12-12 | Shutdown waits indefinitely for connections to go idle; RegisterOnShutdown exists for upgraded or hijacked connections. GC-01 Verified. |
| RT-D3 | Read GitHub webhook delivery-header and redelivery docs | 2026-12-12 | Redelivery GUID behavior not documented. GS-05 Check updated. |
| RT-G6 | `go test -race -count=30 -run` with the five timing tests named in GT-08, on `./internal/httpapi/webhook ./internal/httpapi/middleware/observability ./internal/scorer`, under CPU load (core) | 2026-12-12 | Pass: 0 failures in 30 runs of each test (3 packages ok). GT-08 → P3 Assumption. |
| RT-W3 | 20 × `SKIP_ENV_VALIDATION=true pnpm exec vitest run src/components/organizations/scores/__tests__/scores-board.test.tsx` under CPU load (web) | 2026-12-12 | Pass: 0 `fail` lines in 20 runs. WA-05 → P3 Assumption. |

The two flake probes (RT-G6, RT-W3) ran last and alone. `stress-ng` was not installed, so the load was `nproc` (4) background `sh -c 'while :; do :; done'` loops, killed afterwards.

## 10. Dispositions

Every finding has one outcome. "Partial" means part was fixed and the Disposition line gives the reason for the rest (intentional, or blocked with its prerequisite).

| Outcome | Count | Findings |
|---|---|---|
| Fixed | 64 | GC-01, GC-02, GC-03, GC-04, GC-05, GC-06, GC-07, GC-08, GC-09, GC-10, GC-11, GS-03, GS-05, GS-06, GS-07, GS-08, GT-01, GT-02, GT-03, GT-05, GT-07, GT-09, GT-11, GT-13, GT-14, GT-15, GT-18, GT-20, GT-21, RS-01, RS-04, RS-05, RS-06, RS-08, RS-09, RS-10, RS-12, RS-13, RS-14, WA-01, WA-02, WA-04, WA-05, WA-09, WA-11, WA-12, WA-13, WA-14, WA-15, WA-16, WP-01, WP-02, WP-03, WP-04, WP-05, WP-07, WP-08, WP-09, WP-10, WP-12, WP-13, WP-14, WP-16, WP-19 |
| Fixed (partial) | 18 | GS-02, GT-04, GT-06, GT-10, GT-12, GT-19, RS-07, RS-11, WA-03, WA-06, WA-07, WA-08, WA-10, WP-06, WP-11, WP-15, WP-17, WP-18 |
| Intentional | 4 | GC-12, GS-04, RS-02, RS-03 |
| Intentional (partial fix) | 1 | GT-16 |
| Refuted (as flaky) | 1 | GT-08 |
| Blocked | 1 | GS-01 |
| Total | 89 | |

Verification run on the fix branch is listed in the pull request. Browser and axe checks run in CI's e2e job, because this machine has no Chromium.
