'use client';

import { ChevronDown } from 'lucide-react';

import { SectionCard } from '@/components/common';
import { useOrganizationAuthorization } from '@/components/organizations/authorization';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';

import { ChoiceHeader, ChoiceRow } from './choice-row';
import { ORG_CATEGORIES } from './copy';
import {
  clearOverrides,
  effectiveChoice,
  setOverride,
  type PreferenceState,
} from './preference-state';

interface Props {
  state: PreferenceState;
  onChange: (state: PreferenceState) => void;
}

export function OrganizationOverrides({ state, onChange }: Props) {
  const { organizations } = useOrganizationAuthorization();
  const list = organizations.data ?? [];
  if (list.length === 0) return null;
  return (
    <SectionCard
      title="Per organization"
      description="Change what one organization sends. Anything you leave follows What to send."
    >
      <ul className="divide-y">
        {list.map(({ login }) => {
          const custom = Object.keys(state.overrides[login] ?? {}).length > 0;
          return (
            <li key={login} className="py-2">
              <Collapsible>
                <div className="flex items-center gap-2">
                  <CollapsibleTrigger
                    render={<Button variant="ghost" className="flex-1 justify-start" />}
                  >
                    <ChevronDown aria-hidden="true" />
                    {login}
                    {custom && <span className="text-sm text-muted-foreground">Custom</span>}
                  </CollapsibleTrigger>
                  {custom && (
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => onChange(clearOverrides(state, login))}
                    >
                      Use defaults
                    </Button>
                  )}
                </div>
                <CollapsibleContent className="pt-2">
                  <ChoiceHeader />
                  <ul className="divide-y">
                    {ORG_CATEGORIES.map(category => (
                      <ChoiceRow
                        key={category}
                        category={category}
                        scope={login}
                        choice={effectiveChoice(state, login, category)}
                        onChange={choice => onChange(setOverride(state, login, category, choice))}
                      />
                    ))}
                  </ul>
                </CollapsibleContent>
              </Collapsible>
            </li>
          );
        })}
      </ul>
    </SectionCard>
  );
}
