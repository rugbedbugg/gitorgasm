import { useState } from 'react';

import type { Actor, Draft, Person } from '../draft';
import { ImportPeople } from './import-people';
import { MemberDirectory } from './member-directory';
import { OptionGroup } from './option-group';
import { UserSearch } from './user-search';

type Source = 'members' | 'search' | 'paste';

const LABELS: Record<Source, string> = {
  members: 'Current members',
  search: 'GitHub search',
  paste: 'Paste or import',
};

// The members endpoint cannot search, and invites target people outside the organization.
const ALLOWED: Record<Draft['kind'], readonly Source[]> = {
  invite: ['search', 'paste'],
  team_membership: ['members', 'search', 'paste'],
  organization_role: ['members', 'paste'],
  member_removal: ['members', 'paste'],
  team_member_removal: ['members', 'paste'],
  invitation_cancellation: [],
  team_create: [],
  team_update: [],
  team_delete: [],
};

interface Props {
  login: string;
  kind: Draft['kind'];
  actor: Actor;
  people: readonly Person[];
  max: number;
  onChange: (people: Person[]) => void;
}

export function SourceField({ login, kind, actor, people, max, onChange }: Props) {
  const [chosen, setChosen] = useState<Source>('members');
  const allowed = ALLOWED[kind];
  const source = allowed.includes(chosen) ? chosen : (allowed[0] ?? 'members');

  return (
    <div className="space-y-6">
      <OptionGroup
        legend="Add people from"
        value={source}
        onChange={setChosen}
        columns={3}
        options={allowed.map(option => ({ value: option, label: LABELS[option] }))}
      />
      {source === 'members' && (
        <MemberDirectory
          login={login}
          kind={kind}
          actor={actor}
          people={people}
          max={max}
          onChange={onChange}
        />
      )}
      {source === 'search' && (
        <UserSearch login={login} people={people} max={max} onChange={onChange} />
      )}
      {source === 'paste' && <ImportPeople people={people} max={max} onChange={onChange} />}
    </div>
  );
}
