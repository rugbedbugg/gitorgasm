// Canned Gitorgasm API for browser tests. Serves just enough of /v1 to render the pages under test.
import { createServer } from 'node:http';

const PORT = Number(process.env.FIXTURE_API_PORT ?? 3199);
const DATA_AS_OF = '2026-12-04T00:00:00Z';
const LAST_ACTIVITY = '2026-03-15T00:00:00Z';
const ROWS = 9421;

const counts = {
  commits: 3,
  pullRequests: 1,
  reviews: 2,
  reviewComments: 0,
  issues: 1,
  comments: 4,
};
const breakdown = { ...counts, penalties: 0 };
const totals = index => ({
  rank: index + 1,
  score: (ROWS - index) * 1.5,
  counts,
  breakdown,
  additions: 120,
  deletions: 40,
});
const boards = {
  contributors: Array.from({ length: ROWS }, (_, i) => ({
    ...totals(i),
    userId: i + 1,
    userLogin: `user-${String(i + 1).padStart(5, '0')}`,
  })),
  repositories: Array.from({ length: 140 }, (_, i) => ({
    ...totals(i),
    repoName: `acme/repo-${i + 1}`,
  })),
  teams: Array.from({ length: 12 }, (_, i) => ({
    ...totals(i),
    teamSlug: `team-${i + 1}`,
    teamName: `Team ${i + 1}`,
    memberCount: 5,
  })),
};
const searchKey = { contributors: 'userLogin', repositories: 'repoName', teams: 'teamName' };

const scoringState = {
  generation: 1,
  scored_generation: 1,
  last_ingested_at: DATA_AS_OF,
  last_scored_at: DATA_AS_OF,
  ingestion_failed: false,
  input_version: 3,
  data_as_of: DATA_AS_OF,
  pending_work: false,
};
const people = {
  last_started_at: DATA_AS_OF,
  last_succeeded_at: DATA_AS_OF,
  last_finished_at: DATA_AS_OF,
  last_error_code: null,
};
const kinds = {
  commit: 0,
  pr_open: 0,
  pr_merge: 0,
  pr_close_no_merge: 0,
  review: 0,
  review_comment: 0,
  comment: 0,
  issue_open: 0,
  issue_close: 0,
};

function holdsLastActivity(url) {
  const from = url.searchParams.get('from');
  return from !== null && Date.parse(from) <= Date.parse(LAST_ACTIVITY);
}

function paged(list, url, extra = {}) {
  const perPage = Number(url.searchParams.get('per_page') ?? 25);
  const page = Number(url.searchParams.get('page') ?? 1);
  const q = (url.searchParams.get('q') ?? '').toLowerCase();
  const matched = q ? list.filter(row => (row.login ?? '').toLowerCase().includes(q)) : list;
  const totalPages = Math.ceil(matched.length / perPage);
  return {
    data: matched.slice((page - 1) * perPage, page * perPage),
    page: { page, per_page: perPage, total_items: matched.length, total_pages: totalPages },
    ...extra,
  };
}

function scores(url, period) {
  const view = url.searchParams.get('view') ?? 'contributors';
  const perPage = Number(url.searchParams.get('per_page') ?? 25);
  const page = Number(url.searchParams.get('page') ?? 1);
  const q = (url.searchParams.get('q') ?? '').toLowerCase();
  const key = searchKey[view];
  const board = boards[view];
  const matched = q ? board.filter(row => row[key].toLowerCase().includes(q)) : board;
  return {
    data: matched.slice((page - 1) * perPage, page * perPage),
    page: {
      page,
      per_page: perPage,
      total_items: matched.length,
      total_pages: Math.ceil(matched.length / perPage),
    },
    totals: {
      contributors: boards.contributors.length,
      repositories: boards.repositories.length,
      teams: boards.teams.length,
    },
    period,
    state: scoringState,
    fresh: true,
  };
}

const members = Array.from({ length: 30 }, (_, i) => ({
  id: i + 1,
  login: `member-${String(i + 1).padStart(2, '0')}`,
  role: i === 0 ? 'admin' : 'member',
}));
const repositories = Array.from({ length: 60 }, (_, i) => ({
  github_id: i + 1,
  name: `repo-${i + 1}`,
  full_name: `acme/repo-${i + 1}`,
  description: 'A repository',
  // repo-1 is private and repo-2 archived, so the table shows both badges on its first page.
  private: i === 0,
  fork: false,
  archived: i === 1,
  visibility: i === 0 ? 'private' : 'public',
  default_branch: 'main',
  language: 'Go',
  stargazers: i,
  pushed_at: DATA_AS_OF,
  synced_at: DATA_AS_OF,
}));

const requests = [];
const org = '/v1/organizations/acme';

// A route answers with a bare payload (200) or a Reply carrying another status.
// Matches the API error envelope that the client normalizes into ApiError.
function apiError(status, code, message) {
  return new Reply(status, { error: { code, message, request_id: 'fixture' } });
}

class Reply {
  constructor(status, body) {
    this.status = status;
    this.body = body;
  }
}

const CATEGORIES = [
  'product_update',
  'release_note',
  'org_sync_failed',
  'org_scores_ready',
  'org_access_changed',
  'org_repositories_changed',
  'org_weekly_digest',
];
const notifications = [1, 2, 3].map(id => ({
  id,
  category: 'org_scores_ready',
  organization: 'acme',
  title: `New scores for acme ${id}`,
  body: 'Contributor, repository and team scores are up to date.',
  url: '/organizations/acme/scores',
  created_at: DATA_AS_OF,
  read_at: null,
}));
const preferences = {
  push_supported: false,
  defaults: CATEGORIES.map(category => ({ category, push: true, inbox: true })),
  organizations: [],
};

function notificationRoute(req, pathname) {
  if (pathname === '/v1/notifications') {
    const unread = notifications.filter(n => n.read_at === null).length;
    return {
      data: notifications,
      page: { page: 1, per_page: 10, total_items: notifications.length, total_pages: 1 },
      unread_count: unread,
    };
  }
  if (pathname === '/v1/notifications/preferences') return preferences;
  if (pathname === '/v1/notifications/push-key') {
    return new Reply(503, {
      error: { code: 'push_not_configured', message: 'off', request_id: 'e2e' },
    });
  }
  if (req.method === 'POST') return new Reply(204, undefined);
  return undefined;
}

// Public data: globex has a finished report, initech has none until one is requested.
const GLOBEX_PERIOD = { start: '2026-11-04T00:00:00Z', end: DATA_AS_OF };
const SORTERS = {
  rank: row => row.rank,
  name: row => (row.userLogin ?? row.repoName).toLowerCase(),
  commits: row => row.counts.commits,
  pull_requests: row => row.counts.pullRequests,
  reviews: row => row.counts.reviews,
  issues: row => row.counts.issues,
  lines: row => row.additions + row.deletions,
};
const publicBoards = {
  contributors: Array.from({ length: 30 }, (_, i) => ({
    ...totals(i),
    counts: { ...counts, commits: (i * 5) % 7 },
    userId: i + 1,
    userLogin: `dev-${String(i + 1).padStart(2, '0')}`,
  })),
  repositories: Array.from({ length: 5 }, (_, i) => ({
    ...totals(i),
    repoName: `globex/repo-${i + 1}`,
  })),
};
const publicRepositories = Array.from({ length: 40 }, (_, i) => ({
  github_id: i + 1,
  name: `public-${i + 1}`,
  full_name: `globex/public-${i + 1}`,
  description: 'A public repository',
  fork: i % 5 === 0,
  archived: i % 7 === 0,
  language: 'Go',
  stargazers: (i * 3) % 11,
  pushed_at: DATA_AS_OF,
}));
const REPOSITORY_SORTERS = {
  name: row => row.name,
  pushed: row => row.pushed_at,
  stars: row => row.stargazers,
};
const KIND_FILTERS = {
  all: () => true,
  source: row => !row.fork && !row.archived,
  fork: row => row.fork,
  archived: row => row.archived,
};
const readyReport = {
  status: 'ready',
  error_code: null,
  requested_at: DATA_AS_OF,
  finished_at: DATA_AS_OF,
  data_as_of: DATA_AS_OF,
};
// Becomes a collecting report once the home form requests it.
let initechReport = null;

function sorted(list, sorters, url, fallback) {
  const key = url.searchParams.get('sort') ?? fallback.key;
  const order = url.searchParams.get('order') ?? fallback.order;
  const pick = sorters[key];
  const direction = order === 'desc' ? -1 : 1;
  const compare = (a, b) => (pick(a) < pick(b) ? -1 : pick(a) > pick(b) ? 1 : 0);
  return [...list].sort((a, b) => compare(a, b) * direction);
}

function publicPage(list, url) {
  const perPage = Number(url.searchParams.get('per_page') ?? 25);
  const page = Number(url.searchParams.get('page') ?? 1);
  return {
    data: list.slice((page - 1) * perPage, page * perPage),
    page: {
      page,
      per_page: perPage,
      total_items: list.length,
      total_pages: Math.ceil(list.length / perPage),
    },
  };
}

const publicOverview = {
  login: 'globex',
  source: 'report',
  data_as_of: DATA_AS_OF,
  from: GLOBEX_PERIOD.start,
  to: DATA_AS_OF,
  repository_count: 40,
  repositories_scanned: 20,
  member_count: 12,
  member_count_capped: false,
  active_contributors: 30,
  counts: { ...kinds, commit: 120, pr_merge: 14, review: 31 },
  top_contributors: publicBoards.contributors.slice(0, 5).map(row => ({
    user_id: row.userId,
    user_login: row.userLogin,
    event_count: 40 - row.userId,
  })),
};

function publicRoute(req, login, rest, url) {
  if (login !== 'globex' && login !== 'initech') {
    return rest === ''
      ? { login, source: 'none', reports_enabled: true, data_as_of: null, report: null }
      : apiError(404, 'public_data_not_found', 'no public data');
  }
  if (rest === '') {
    if (login === 'globex') {
      return {
        login,
        source: 'report',
        reports_enabled: true,
        data_as_of: DATA_AS_OF,
        report: readyReport,
      };
    }
    return {
      login,
      source: initechReport ? 'report' : 'none',
      reports_enabled: true,
      data_as_of: null,
      report: initechReport,
    };
  }
  if (rest === '/report' && req.method === 'POST') {
    if (login === 'globex') return readyReport;
    initechReport ??= {
      status: 'collecting',
      error_code: null,
      requested_at: DATA_AS_OF,
      finished_at: null,
      data_as_of: null,
    };
    return new Reply(202, initechReport);
  }
  if (login === 'initech') {
    return apiError(404, 'public_data_not_found', 'no public data');
  }
  if (rest === '/overview') return publicOverview;
  if (rest === '/scores') {
    const view = url.searchParams.get('view') ?? 'contributors';
    const q = (url.searchParams.get('q') ?? '').toLowerCase();
    const key = view === 'repositories' ? 'repoName' : 'userLogin';
    const matched = publicBoards[view].filter(row => row[key].toLowerCase().includes(q));
    return {
      login,
      source: 'report',
      ...publicPage(sorted(matched, SORTERS, url, { key: 'rank', order: 'asc' }), url),
      totals: {
        contributors: publicBoards.contributors.length,
        repositories: publicBoards.repositories.length,
      },
      period: GLOBEX_PERIOD,
      data_as_of: DATA_AS_OF,
    };
  }
  if (rest === '/repositories') {
    const q = (url.searchParams.get('q') ?? '').toLowerCase();
    const kind = KIND_FILTERS[url.searchParams.get('kind') ?? 'all'] ?? KIND_FILTERS.all;
    const matched = publicRepositories.filter(
      row => kind(row) && row.full_name.toLowerCase().includes(q)
    );
    return publicPage(sorted(matched, REPOSITORY_SORTERS, url, { key: 'name', order: 'asc' }), url);
  }
  return undefined;
}

function route(req, url, body) {
  const { pathname } = url;
  if (pathname.startsWith('/v1/notifications')) return notificationRoute(req, pathname);
  if (pathname === '/v1/me') {
    // A browser context may sign in as someone else through this cookie; parallel specs keep octocat.
    const other = /(?:^|;\s*)fixture_user=(\d+)/.exec(req.headers.cookie ?? '')?.[1];
    return {
      github_id: other ? Number(other) : 1,
      login: other ? `user-${other}` : 'octocat',
      name: other ? null : 'Octo Cat',
      avatar_url: null,
    };
  }
  if (pathname === '/v1/organizations') {
    return {
      data: [
        {
          login: 'acme',
          github_id: 10,
          avatar_url: null,
          repository_count: repositories.length,
          suspended: false,
          last_synced_at: DATA_AS_OF,
        },
      ],
    };
  }
  // These organizations exist only publicly, so the private API does not know them.
  if (/^\/v1\/organizations\/(globex|initech)(\/|$)/.test(pathname)) {
    return apiError(404, 'organization_not_found', 'organization not found');
  }
  const publicMatch = /^\/v1\/public\/organizations\/([^/]+)(\/.*)?$/.exec(pathname);
  if (publicMatch) return publicRoute(req, publicMatch[1], publicMatch[2] ?? '', url);
  if (!pathname.startsWith(`${org}/`)) return undefined;
  const rest = pathname.slice(org.length);
  if (rest === '/sync') {
    return {
      state: 'succeeded',
      requested_at: DATA_AS_OF,
      started_at: DATA_AS_OF,
      finished_at: DATA_AS_OF,
      succeeded_at: DATA_AS_OF,
      next_sync_at: null,
      repositories_seen: repositories.length,
      error: null,
      people,
      scoring: scoringState,
    };
  }
  if (rest === '/scores' && req.method === 'GET') {
    const end = DATA_AS_OF;
    return scores(url, { start: '2026-11-04T00:00:00Z', end });
  }
  if (rest === '/scores/query' && req.method === 'POST') {
    const period = body?.period ?? {};
    return scores(url, { start: period.start ?? null, end: period.end ?? null });
  }
  if (rest === '/scores/presets') return { data: [] };
  if (rest === '/analytics/overview') {
    return {
      // Without a range the real API answers with its default 30-day window.
      from: url.searchParams.get('from') ?? '2026-11-04T00:00:00Z',
      to: url.searchParams.get('to') ?? DATA_AS_OF,
      state: { ...scoringState, fresh: true, pending: false },
      repository_count: repositories.length,
      member_count: members.length,
      team_count: 3,
      // Only a range that reaches the last activity has events, so the chart renders there.
      ...(holdsLastActivity(url)
        ? { active_contributors: 4, counts: { ...kinds, commit: 42, pr_open: 6, review: 9 } }
        : { active_contributors: 0, counts: kinds }),
      top_contributors: [],
      last_activity_at: LAST_ACTIVITY,
    };
  }
  if (rest === '/repositories')
    return paged(
      repositories.map(r => ({ ...r, login: r.name })),
      url
    );
  // One granted and one missing permission, and one subscribed and one missing event, so every
  // status word on the access page renders.
  if (rest === '/access') {
    return {
      installation_id: 7,
      repository_selection: 'all',
      suspended: false,
      permissions: { contents: 'read', metadata: 'read' },
      events: ['push'],
      requirements: [
        { key: 'contents', required: 'read', granted: 'read', satisfied: true, feature: 'sync' },
        { key: 'issues', required: 'read', granted: '', satisfied: false, feature: 'ingest' },
        {
          key: 'pull_request',
          required: 'subscribed',
          granted: '',
          satisfied: false,
          feature: 'incremental_ingest',
        },
      ],
      capabilities: { sync: true, ingest: false, team_scores: false, people: true },
      checked_at: '2026-12-04T09:00:00Z',
    };
  }
  if (rest === '/administration') {
    return {
      data: {
        organization: 'acme',
        actor: { github_id: 1, login: 'octocat' },
        can_manage: true,
        reason: null,
        max_batch_size: 100,
      },
    };
  }
  if (rest === '/administration/members') return paged(members, url, { state: people });
  if (rest === '/administration/invitations') {
    return paged([], url, { state: people });
  }
  if (rest === '/administration/operations' || rest === '/administration/audit') {
    return paged([], url);
  }
  return undefined;
}

createServer((req, res) => {
  const url = new URL(req.url ?? '/', `http://${req.headers.host}`);
  const chunks = [];
  req.on('data', chunk => chunks.push(chunk));
  req.on('end', () => {
    const send = (status, payload) => {
      res.writeHead(status, { 'content-type': 'application/json', 'cache-control': 'no-store' });
      res.end(JSON.stringify(payload));
    };
    // Test hooks: read and clear the request log.
    if (url.pathname === '/__requests') {
      if (req.method === 'DELETE') requests.length = 0;
      return send(200, requests);
    }
    let body;
    try {
      body = chunks.length ? JSON.parse(Buffer.concat(chunks).toString()) : undefined;
    } catch {
      return send(400, { code: 'invalid_json' });
    }
    requests.push({
      method: req.method,
      path: url.pathname,
      query: Object.fromEntries(url.searchParams),
    });
    const payload = route(req, url, body);
    if (payload === undefined) return send(404, { code: 'not_found', message: 'not found' });
    if (payload instanceof Reply) return send(payload.status, payload.body);
    send(200, payload);
  });
}).listen(PORT, '127.0.0.1', () => console.log(`fixture API on ${PORT}`));
