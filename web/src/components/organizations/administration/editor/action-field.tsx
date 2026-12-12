import { ACTION_LABELS, type Draft } from '../draft';
import { OptionGroup } from './option-group';

const KINDS = Object.keys(ACTION_LABELS) as Draft['kind'][];

function helpText(kind: Draft['kind'], org: string): string {
  switch (kind) {
    case 'invite':
      return `GitHub invites each person to join ${org} as a member.`;
    case 'team_membership':
      return `People join the team. GitHub invites anyone who isn't in ${org} yet.`;
    case 'organization_role':
      return 'Make current members owners, or members again.';
    case 'member_removal':
      return `Remove current members from ${org}.`;
    case 'team_member_removal':
      return 'Remove people from the team you pick.';
    case 'invitation_cancellation':
      return 'Cancel one pending invitation.';
    case 'team_create':
      return 'Create a team with a name and privacy.';
    case 'team_update':
      return 'Change only the team fields you pick.';
    case 'team_delete':
      return 'Delete the team you pick and its memberships.';
  }
}

interface Props {
  kind: Draft['kind'];
  org: string;
  onChange: (kind: Draft['kind']) => void;
}

export function ActionField({ kind, org, onChange }: Props) {
  return (
    <OptionGroup
      legend="Action"
      value={kind}
      onChange={onChange}
      options={KINDS.map(option => ({
        value: option,
        label: ACTION_LABELS[option],
        description: helpText(option, org),
      }))}
    />
  );
}
