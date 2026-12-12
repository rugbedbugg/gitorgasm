import type { QueryParams } from '@/api/transport';

import type { KINDS, VISIBILITIES } from './repository-url';

export type RepositoryParams = QueryParams<'/v1/organizations/{login}/repositories'>;
export type Visibility = (typeof VISIBILITIES)[number];
export type RepositoryKind = (typeof KINDS)[number];
