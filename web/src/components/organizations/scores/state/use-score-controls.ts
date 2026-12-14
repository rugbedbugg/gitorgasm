import { useState } from 'react';

import { isApiError } from '@/api';

import { useOwnerAccess } from '../../authorization';
import { canonical, useScores, type ScoreQuery } from '../data';
import { defaultForm, lastYearForm, toQuery } from '../form';
import { DEFAULT_KEY, useDraft } from './draft';
import { formFromUrl, SCORE_PERIODS } from './score-url';
import { useAutoApply } from './use-auto-apply';
import { usePresetActions } from './use-preset-actions';
import { useScoreExport } from './use-score-export';
import { useScoreParams } from './use-score-params';

export function useScoreControls(login: string) {
  const params = useScoreParams();
  // The URL restores the period. A hand-typed invalid range keeps the default board and says why.
  const [restored] = useState(() => {
    const form = formFromUrl(params);
    try {
      const query = toQuery(form);
      return { form, applied: canonical(query) === DEFAULT_KEY ? null : query, error: '' };
    } catch (e) {
      return { form, applied: null, error: (e as Error).message };
    }
  });
  const [applied, setApplied] = useState<ScoreQuery | null>(restored.applied);
  // Set while a restored period waits for final scores behind the default board.
  const [waiting, setWaiting] = useState(false);
  const scores = useScores(login, {
    view: params.view,
    page: params.page,
    per_page: params.perPage,
    q: params.q,
    sort: params.sort,
    order: params.order,
    applied,
  });
  const owner = useOwnerAccess(login);
  const [form, setForm] = useState(restored.form);
  const [message, setMessage] = useState(restored.error);
  const { draft, dirty } = useDraft(form, applied);
  const { board } = scores;
  const presets = usePresetActions({
    scores,
    form,
    setForm,
    setMessage,
    refetchOwner: () => void owner.refetch(),
  });

  const { setPage, setPeriodParams } = params;
  function apply(query: ScoreQuery) {
    setApplied(canonical(query) === DEFAULT_KEY ? null : query);
    setPage(1);
    setPeriodParams({ period: urlPeriod(form.period), start: form.start, end: form.end });
  }
  const exporter = useScoreExport(login, applied, () => setMessage(''));
  // Custom queries wait while scores are early results: the server refuses them until final.
  const held = board.data?.provisional === true;
  // A restored period can meet early results, which the custom query endpoint refuses. Show the
  // default board, which serves them, and apply the period once scores are final. Both adjust
  // state during render, and each condition is false after its own update, so neither repeats.
  const refused = isApiError(board.error) && board.error.code === 'scores_pending';
  if (refused && applied !== null && applied === restored.applied) {
    setApplied(null);
    setWaiting(true);
    setMessage('Showing early results. The selected period applies when scores are final.');
  }
  if (
    waiting &&
    board.isSuccess &&
    !held &&
    board.data.state.scored_generation === board.data.state.generation
  ) {
    setWaiting(false);
    setMessage('');
    if ('query' in draft) setApplied(canonical(draft.query) === DEFAULT_KEY ? null : draft.query);
  }
  const autoPending = useAutoApply(
    draft,
    query => {
      setMessage('');
      apply(query);
    },
    setMessage,
    held
  );
  const shown = board.data;
  const showLastYear = () => {
    const asOf = shown?.state.data_as_of ?? shown?.period.end;
    const next = asOf && lastYearForm(form, asOf);
    if (next) setForm(next);
  };
  return {
    ...scores,
    ...presets,
    params,
    owner,
    form,
    setForm,
    applied,
    dirty,
    autoPending,
    held,
    message,
    setMessage,
    retry: () => void board.refetch(),
    ...exporter,
    showLastYear,
    tabs: {
      view: params.view,
      q: params.q,
      applied,
      onViewChange: params.setView,
      sort: { key: params.sort, order: params.order, onSortChange: params.setSort },
      onPageChange: params.setPage,
      onPerPageChange: params.setPerPage,
      onShowLastYear: showLastYear,
    },
    shown,
    stale: Boolean(shown && shown.state.scored_generation !== shown.state.generation),
    calculating: applied !== null && board.isFetching && board.isPlaceholderData,
    // Export sends the applied query. It must match the form and the board on screen.
    exportReady: !autoPending && !dirty && 'query' in draft && !board.isPlaceholderData,
    reset: () => {
      setApplied(null);
      setWaiting(false);
      setForm(defaultForm);
      setPage(1);
      setPeriodParams({ period: null, start: null, end: null });
      setMessage('Showing default scores.');
    },
  };
}

function urlPeriod(period: string) {
  return (SCORE_PERIODS as readonly string[]).includes(period)
    ? (period as (typeof SCORE_PERIODS)[number])
    : null;
}
