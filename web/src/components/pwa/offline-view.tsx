import { EmptyState, PageBody } from '@/components/common';

export function OfflineView() {
  return (
    <PageBody width="narrow">
      <EmptyState
        pose="sleep"
        title="You are offline"
        description="Pages you opened before still work. New data arrives when the connection returns."
      />
    </PageBody>
  );
}
