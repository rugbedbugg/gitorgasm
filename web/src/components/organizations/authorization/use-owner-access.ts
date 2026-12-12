import { useQuery } from '@tanstack/react-query';
import * as z from 'zod';

import { isApiError, request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { pageInfoSchema } from '@/components/common';
import { apiRoutes, createQueryKeys } from '@/lib';

const ownerKeys = createQueryKeys('organization-owner');
const ownerDirectorySchema = z.object({
  data: z.array(z.object({ id: z.number().int().positive(), login: z.string() })),
  page: pageInfoSchema,
});
type OwnerCheck = 'owner' | 'not_owner' | 'unsupported';
const deniedOwnerCodes: Partial<Record<string, OwnerCheck>> = {
  not_owner: 'not_owner',
  installation_suspended: 'not_owner',
  // A personal or enterprise account never has organization owners, so its answer cannot change.
  unsupported_account: 'unsupported',
};
const settled = (data: OwnerCheck | undefined) => data === 'unsupported';

export function useOwnerAccess(login: string) {
  return useQuery({
    queryKey: ownerKeys.detail(login),
    queryFn: async ({ signal }): Promise<OwnerCheck> => {
      try {
        // This existing read uses CheckOwner, independent of Members write.
        // A write-capability failure alone does not establish current ownership.
        await request({
          url: `${apiRoutes.org(login)}/administration/members`,
          params: {
            page: 1,
            per_page: 10,
          } satisfies QueryParams<'/v1/organizations/{login}/administration/members'>,
          signal,
          schema: ownerDirectorySchema,
        });
        return 'owner';
      } catch (error) {
        const denied =
          isApiError(error) && error.status === 403 && deniedOwnerCodes[error.code ?? ''];
        if (denied) return denied;
        throw error;
      }
    },
    select: check => check === 'owner',
    retry: false,
    // Ownership is re-read live, except for accounts that cannot have owners.
    staleTime: query => (settled(query.state.data) ? Infinity : 0),
    refetchOnWindowFocus: query => !settled(query.state.data),
  });
}
