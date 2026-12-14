'use client';

import { SectionCard } from '@/components/common';

import { CATEGORIES } from '../data';
import { ChoiceHeader, ChoiceRow } from './choice-row';
import { defaultChoice, setDefault, type PreferenceState } from './preference-state';

interface Props {
  state: PreferenceState;
  onChange: (state: PreferenceState) => void;
}

export function CategoryTable({ state, onChange }: Props) {
  return (
    <SectionCard
      title="What to send"
      description="Push reaches this and your other devices. It needs In app turned on."
    >
      <ChoiceHeader />
      <ul className="divide-y">
        {CATEGORIES.map(category => (
          <ChoiceRow
            key={category}
            category={category}
            choice={defaultChoice(state, category)}
            onChange={choice => onChange(setDefault(state, category, choice))}
          />
        ))}
      </ul>
    </SectionCard>
  );
}
