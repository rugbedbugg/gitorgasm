'use client';

import { useId } from 'react';

import {
  Field,
  FieldDescription,
  FieldLabel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui';

const PERIODS = [
  { value: 'last30_days', label: 'Last 30 days' },
  { value: 'last7_days', label: 'Last 7 days' },
  { value: 'last90_days', label: 'Last 90 days' },
  { value: 'last365_days', label: 'Last 12 months' },
  { value: 'today', label: 'Today' },
  { value: 'this_week', label: 'This week' },
  { value: 'this_month', label: 'This month' },
  { value: 'all', label: 'All time' },
  { value: 'custom', label: 'Custom range' },
];

// The server defines these periods by UTC calendar days.
const UTC_PERIODS = new Set(['today', 'this_week', 'this_month']);

interface Props {
  value: string;
  onChange: (value: string) => void;
}

export function PeriodField({ value, onChange }: Props) {
  const id = useId();
  return (
    <Field className="w-auto">
      <FieldLabel htmlFor={id}>Period</FieldLabel>
      <Select items={PERIODS} value={value} onValueChange={next => next && onChange(next)}>
        <SelectTrigger id={id} className="w-44">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {PERIODS.map(period => (
            <SelectItem key={period.value} value={period.value}>
              {period.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {UTC_PERIODS.has(value) && <FieldDescription>Named periods use UTC days.</FieldDescription>}
    </Field>
  );
}
