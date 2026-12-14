'use client';

import { Checkbox } from '@/components/ui/checkbox';
import { Switch } from '@/components/ui/switch';

import type { NotificationCategory } from '../data';
import { CATEGORY_COPY } from './copy';
import type { Choice } from './preference-state';

interface Props {
  category: NotificationCategory;
  choice: Choice;
  onChange: (choice: Choice) => void;
  scope?: string;
}

export function ChoiceRow({ category, choice, onChange, scope }: Props) {
  const { label, description } = CATEGORY_COPY[category];
  const name = scope ? `${label} for ${scope}` : label;
  return (
    <li className="grid grid-cols-[1fr_4rem_4rem] items-center gap-3 py-3">
      <span className="grid gap-0.5">
        <span className="font-medium">{label}</span>
        <span className="text-sm text-muted-foreground">{description}</span>
      </span>
      <span className="flex justify-center">
        <Checkbox
          aria-label={`${name}: in app`}
          checked={choice.inbox}
          onCheckedChange={inbox => onChange({ inbox, push: inbox && choice.push })}
        />
      </span>
      <span className="flex justify-center">
        <Switch
          aria-label={`${name}: push`}
          checked={choice.push}
          disabled={!choice.inbox}
          onCheckedChange={push => onChange({ ...choice, push })}
        />
      </span>
    </li>
  );
}

export function ChoiceHeader() {
  return (
    <div
      aria-hidden="true"
      className="grid grid-cols-[1fr_4rem_4rem] gap-3 border-b pb-2 text-sm text-muted-foreground"
    >
      <span>Notification</span>
      <span className="text-center">In app</span>
      <span className="text-center">Push</span>
    </div>
  );
}
