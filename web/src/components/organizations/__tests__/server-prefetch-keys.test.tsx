import type { ReactNode } from 'react';
import { hashKey, QueryClient, type QueryKey } from '@tanstack/react-query';
import { createLoader } from 'nuqs/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { pageNumber, pageParsers, periodParsers } from '@/components/common';
import { renderWithProviders } from '@/test/render';

import { memberRequest, membersQueryOptions, memberUrlParsers } from '../administration';
import { PeopleDirectory } from '../administration/workspace/people-directory';
import { contributorQueryOptions, ContributorView } from '../contributors';
import {
  publicRepositoriesQueryOptions,
  publicScoreRequest,
  publicScoresQueryOptions,
  publicScoreUrlParsers,
} from '../public';
import { PublicRepositoryList } from '../public/repositories/public-repository-list';
import { PublicScoresView } from '../public/scores/public-scores-view';
import {
  publicRepositoryRequest,
  repositoriesQueryOptions,
  repositoryRequest,
  repositoryUrlParsers,
} from '../repositories';
import { RepositoryDirectory } from '../repositories/repository-directory';
import { scoresQueryOptions, ScoresView, scoreUrlParsers } from '../scores';

// Each data page prefetches on the server from the URL. The client must read that same cache entry,
// or SSR waits for rows nobody shows and the client fetches again.

afterEach(() => vi.restoreAllMocks());

function observedKeys(ui: ReactNode, search: string): string[] {
  vi.spyOn(api, 'request').mockImplementation(() => new Promise(() => {}));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  renderWithProviders(ui, { search, client });
  return client
    .getQueryCache()
    .getAll()
    .filter(query => query.getObserversCount() > 0)
    .map(query => query.queryHash);
}

const hash = (key: QueryKey) => hashKey(key);

describe('server prefetch keys match the client', () => {
  it.each(['', '?role=admin&sort=login&order=desc&page=2&per_page=50&q=al'])(
    'people directory at %j',
    search => {
      const server = membersQueryOptions(
        'acme',
        memberRequest(createLoader(memberUrlParsers)(search))
      );
      expect(observedKeys(<PeopleDirectory login="acme" />, search)).toContain(
        hash(server.queryKey)
      );
    }
  );

  it.each(['', '?page=2&per_page=10&q=api&sort=stars&order=desc&visibility=private&kind=fork'])(
    'repositories at %j',
    search => {
      const url = createLoader(repositoryUrlParsers)(search);
      const server = repositoriesQueryOptions('acme', repositoryRequest(url));
      expect(
        observedKeys(<RepositoryDirectory login="acme" status={undefined} />, search)
      ).toContain(hash(server.queryKey));
      const open = publicRepositoriesQueryOptions('acme', publicRepositoryRequest(url));
      expect(observedKeys(<PublicRepositoryList login="acme" />, search)).toContain(
        hash(open.queryKey)
      );
    }
  );

  it.each(['', '?view=teams&page=3&per_page=50&q=al&sort=commits&order=desc', '?page=0'])(
    'scores at %j',
    search => {
      const url = createLoader(scoreUrlParsers)(search);
      const server = scoresQueryOptions('acme', { ...url, page: pageNumber(url.page) });
      expect(observedKeys(<ScoresView login="acme" />, search)).toContain(hash(server.queryKey));
    }
  );

  it.each(['', '?view=repositories&page=2&q=al&sort=name&order=desc'])(
    'public scores at %j',
    search => {
      const server = publicScoresQueryOptions(
        'acme',
        publicScoreRequest(createLoader(publicScoreUrlParsers)(search))
      );
      expect(observedKeys(<PublicScoresView login="acme" />, search)).toContain(
        hash(server.queryKey)
      );
    }
  );

  it.each(['', '?page=2&per_page=50'])('contributor profile at %j', search => {
    const url = createLoader({ ...pageParsers, ...periodParsers })(search);
    const server = contributorQueryOptions(
      'acme',
      '42',
      {},
      { page: pageNumber(url.page), perPage: url.per_page }
    );
    expect(observedKeys(<ContributorView login="acme" userID="42" />, search)).toContain(
      hash(server.queryKey)
    );
  });
});
