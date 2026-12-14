import { fireEvent, render, screen, within } from '@testing-library/react';
import axe from 'axe-core';
import { describe, expect, it } from 'vitest';

import { ActivityHeatmap } from '../activity-heatmap';
import type { Heatmap } from '../data';

const state = {
  generation: 1,
  scored_generation: 1,
  last_ingested_at: '2026-12-01T00:00:00Z',
  last_scored_at: '2026-12-01T00:00:00Z',
  ingestion_failed: false,
  input_version: 1,
  data_as_of: '2026-12-01T00:00:00Z',
  pending_work: false,
  fresh: true,
  pending: false,
};

function heatmap(count: (index: number) => number, length = 365): Heatmap {
  const start = Date.UTC(2026, 0, 1);
  return {
    from: '2026-01-01T00:00:00Z',
    to: '2026-12-31T00:00:00Z',
    state,
    days: Array.from({ length }, (_, index) => ({
      date: new Date(start + index * 86_400_000).toISOString().slice(0, 10),
      count: count(index),
    })),
  };
}

async function violations(container: HTMLElement) {
  const results = await axe.run(container, { rules: { 'color-contrast': { enabled: false } } });
  return results.violations.map(violation => violation.id);
}

describe('ActivityHeatmap', () => {
  it('exposes exact UTC days and counts through the slider only', async () => {
    const { container } = render(<ActivityHeatmap heatmap={heatmap(index => index % 4)} />);
    expect(
      screen.getByText(
        'Each square is one day, counted in UTC. Covers Thu, Jan 1, 2026 – Thu, Dec 31, 2026.'
      )
    ).toBeVisible();
    // jsdom has no layout, so base-ui keeps the edge-aligned thumb hidden and nameless to queries.
    const slider = screen.getByRole('slider', { hidden: true });
    const label = document.getElementById(slider.getAttribute('aria-labelledby') ?? '');
    expect(label).toHaveTextContent('Pick a day');
    expect(slider).toHaveAttribute('aria-valuetext', 'Wed, Dec 30, 2026: 3 contributions');

    fireEvent.keyDown(slider, { key: 'Home' });
    fireEvent.keyDown(slider, { key: 'ArrowRight' });
    expect(slider).toHaveAttribute('aria-valuetext', 'Fri, Jan 2, 2026: 1 contribution');
    expect(container.querySelector('time[datetime="2026-01-02"]')).toHaveTextContent(
      'Fri, Jan 2, 2026'
    );
    fireEvent.keyDown(slider, { key: 'ArrowRight' });
    expect(slider).toHaveAttribute('aria-valuetext', 'Sat, Jan 3, 2026: 2 contributions');

    const region = screen.getByRole('region', { name: /Activity heatmap/ });
    expect(region).toHaveAttribute('tabindex', '0');
    expect(within(region).queryAllByRole('listitem')).toEqual([]);
    expect(within(region).getByText('Jan')).toBeInTheDocument();
    expect(within(region).getByText('Dec')).toBeInTheDocument();
    const cells = region.querySelectorAll('li');
    expect(cells).toHaveLength(365);
    expect(region.firstElementChild).toHaveAttribute('aria-hidden', 'true');

    fireEvent.pointerEnter(cells[10]);
    expect(slider).toHaveAttribute('aria-valuetext', 'Sun, Jan 11, 2026: 2 contributions');
    expect(screen.queryAllByRole('img')).toEqual([]);
    expect(await violations(container)).toEqual([]);
  });

  it('renders an all-zero year with an explanation and no violations', async () => {
    const { container } = render(<ActivityHeatmap heatmap={heatmap(() => 0)} />);
    expect(screen.getByText('No contributions in these 365 days.')).toBeInTheDocument();
    expect(screen.getByRole('slider', { hidden: true })).toHaveAttribute(
      'aria-valuetext',
      'Thu, Dec 31, 2026: 0 contributions'
    );
    expect(await violations(container)).toEqual([]);
  });

  it('opens on the latest day that has events', () => {
    render(<ActivityHeatmap heatmap={heatmap(index => (index === 100 ? 1 : 0))} />);
    expect(screen.getByRole('slider', { hidden: true })).toHaveAttribute(
      'aria-valuetext',
      'Sat, Apr 11, 2026: 1 contribution'
    );
  });

  it('shows the sleeping cat instead of a grid before the first sync', async () => {
    const { container } = render(
      <ActivityHeatmap heatmap={{ from: null, to: null, days: [], state }} />
    );
    expect(screen.getByRole('heading', { name: 'No activity yet' })).toBeInTheDocument();
    expect(screen.getByText('Data appears after the first sync.')).toBeInTheDocument();
    expect(screen.queryByRole('slider', { hidden: true })).not.toBeInTheDocument();
    expect(screen.queryByRole('region', { name: /Activity heatmap/ })).not.toBeInTheDocument();
    expect(await violations(container)).toEqual([]);
  });
});
