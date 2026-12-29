import { useQuery } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';

export function useContractImportAccess() {
  const { session, api } = useWorkspace();
  return useQuery({
    queryKey: ['portal', 'contract-import-access', session.bindingId],
    enabled: !session.systemAdmin && !session.systemPreview && !session.previewAdminBindingId &&
      session.role !== 'student' && session.role !== 'guest',
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/me/contract-import-access', { signal, cache: 'no-store' })),
  });
}
