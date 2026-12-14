import type {
  CategoryPreference,
  NotificationCategory,
  NotificationPreferences,
  NotificationPreferencesInput,
} from '../data';
import type { ORG_CATEGORIES } from './copy';

export type Choice = Pick<CategoryPreference, 'push' | 'inbox'>;
export type ChoiceMap = Partial<Record<NotificationCategory, Choice>>;

export interface PreferenceState {
  defaults: ChoiceMap;
  overrides: Record<string, ChoiceMap>;
}

function toMap(list: CategoryPreference[]): ChoiceMap {
  return Object.fromEntries(list.map(({ category, push, inbox }) => [category, { push, inbox }]));
}

export function fromPreferences(prefs: NotificationPreferences): PreferenceState {
  return {
    defaults: toMap(prefs.defaults),
    overrides: Object.fromEntries(prefs.organizations.map(o => [o.login, toMap(o.overrides)])),
  };
}

function toList(map: ChoiceMap): CategoryPreference[] {
  return Object.entries(map).map(([category, choice]) => ({
    category: category as NotificationCategory,
    push: choice.push,
    inbox: choice.inbox,
  }));
}

export function toInput(state: PreferenceState): NotificationPreferencesInput {
  return {
    defaults: toList(state.defaults),
    organizations: Object.entries(state.overrides)
      .filter(([, map]) => Object.keys(map).length > 0)
      .map(([login, map]) => ({ login, overrides: toList(map) })),
  };
}

const ON: Choice = { push: true, inbox: true };

export function defaultChoice(state: PreferenceState, category: NotificationCategory): Choice {
  return state.defaults[category] ?? ON;
}

export function effectiveChoice(
  state: PreferenceState,
  login: string,
  category: NotificationCategory
): Choice {
  return state.overrides[login]?.[category] ?? defaultChoice(state, category);
}

export function setDefault(
  state: PreferenceState,
  category: NotificationCategory,
  choice: Choice
): PreferenceState {
  return { ...state, defaults: { ...state.defaults, [category]: choice } };
}

export function setOverride(
  state: PreferenceState,
  login: string,
  category: (typeof ORG_CATEGORIES)[number],
  choice: Choice
): PreferenceState {
  return {
    ...state,
    overrides: { ...state.overrides, [login]: { ...state.overrides[login], [category]: choice } },
  };
}

export function clearOverrides(state: PreferenceState, login: string): PreferenceState {
  const overrides = { ...state.overrides };
  delete overrides[login];
  return { ...state, overrides };
}
