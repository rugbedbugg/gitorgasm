import { render, screen } from '@testing-library/react';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { describe, expect, it, vi } from 'vitest';

import { daily } from '@/test/fixtures/scores';
import { checkpoint, processing, syncStatus } from '@/test/fixtures/sync';

import { processingProgress } from '../../sync';
import { ScoreResults } from '../results';

// The search field keeps its own status region mounted; these tests are about the score notice.
const NOTICE = { name: (name: string) => name !== 'Search progress' };

const progress = processingProgress(
  syncStatus({
    processing: processing({
      ingestion: { state: 'running', retry_at: null },
      active_repositories: [checkpoint({ phase: 'pulls' })],
    }),
  })
);

function show(overrides: {
  pending?: boolean;
  stale?: boolean;
  provisional?: boolean;
  idle?: boolean;
}) {
  render(
    <NuqsTestingAdapter>
      <ScoreResults
        login="acme"
        result={{ ...daily, fresh: false, provisional: overrides.provisional ?? true }}
        processing={overrides.idle ? null : progress}
        stale={overrides.stale ?? false}
        pending={overrides.pending ?? false}
        board={{
          view: 'contributors',
          q: '',
          applied: null,
          onViewChange: vi.fn(),
          sort: { key: 'rank', order: 'asc', onSortChange: vi.fn() },
          onPageChange: vi.fn(),
          onPerPageChange: vi.fn(),
          onShowLastYear: vi.fn(),
        }}
        onReset={vi.fn()}
      />
    </NuqsTestingAdapter>
  );
}

describe('ScoreResults early results under pending and stale copy', () => {
  it.each([
    ['pending', { pending: true }, 'Calculating new scores. Previous results stay visible.'],
  ])(
    'keeps %s copy, adds the early-results notice, and lists checkpoints once',
    (_, flags, copy) => {
      show(flags);
      expect(screen.getAllByRole('status', NOTICE)).toHaveLength(1);
      expect(screen.getByRole('status', NOTICE)).toHaveTextContent(copy);
      expect(screen.getByRole('status', NOTICE)).toHaveTextContent(
        'Final scores will replace them.'
      );
      const group = screen.getByRole('group', { name: 'Repositories being collected now' });
      expect(screen.getByRole('status', NOTICE)).not.toContainElement(group);
      expect(group).toHaveTextContent('Pull requests');
      expect(screen.getByText('alice')).toBeInTheDocument();
    }
  );

  it('keeps stale copy and the early-results notice when nothing is processing', () => {
    show({ stale: true, idle: true });
    expect(screen.getByRole('status', NOTICE)).toHaveTextContent(
      'These results use older data. New scores load when they are ready.'
    );
    expect(screen.getByRole('status', NOTICE)).toHaveTextContent('Final scores will replace them.');
  });

  it('labels early results in the header badge', () => {
    show({});
    expect(screen.getByText('Early results')).toBeInTheDocument();
  });

  it('adds no provisional wording for non-provisional pending results', () => {
    show({ pending: true, provisional: false });
    expect(screen.getByRole('status', NOTICE)).not.toHaveTextContent(/early results/i);
    expect(screen.queryByText('Early results')).not.toBeInTheDocument();
    expect(screen.getByText('Updating')).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Repositories being collected now' })).toBeVisible();
  });
});
