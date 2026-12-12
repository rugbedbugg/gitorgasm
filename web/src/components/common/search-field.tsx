'use client';

import { useId } from 'react';
import { Search, X } from 'lucide-react';

import {
  Field,
  FieldLabel,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui';

import { StatusLabel } from './status-label';

interface Props {
  label: string;
  value: string;
  updating?: boolean;
  onChange(value: string): void;
  onClear(): void;
}

export function SearchField({ label, value, updating = false, onChange, onClear }: Props) {
  const inputId = useId();
  const statusId = useId();
  return (
    <Field className="w-auto min-w-64 flex-1 sm:max-w-md">
      <FieldLabel htmlFor={inputId}>{label}</FieldLabel>
      <div className="flex flex-wrap items-center gap-3">
        <InputGroup className="min-w-0 flex-1">
          <InputGroupAddon>
            <Search aria-hidden="true" />
          </InputGroupAddon>
          <InputGroupInput
            id={inputId}
            type="search"
            maxLength={100}
            value={value}
            aria-describedby={updating ? statusId : undefined}
            onChange={event => onChange(event.target.value)}
            className="[&::-webkit-search-cancel-button]:appearance-none"
          />
          {value !== '' && (
            <InputGroupAddon align="inline-end">
              <InputGroupButton size="icon-xs" aria-label="Clear search" onClick={onClear}>
                <X aria-hidden="true" />
              </InputGroupButton>
            </InputGroupAddon>
          )}
        </InputGroup>
        {/* Stays mounted so screen readers announce the text when it arrives. Idle, it takes no space. */}
        <div
          id={statusId}
          role="status"
          aria-label="Search progress"
          className={updating ? undefined : 'sr-only'}
        >
          {updating && <StatusLabel tone="working">Updating</StatusLabel>}
        </div>
      </div>
    </Field>
  );
}
