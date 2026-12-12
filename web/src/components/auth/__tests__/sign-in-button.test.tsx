import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';

import { routes } from '@/lib';

import { SignInButton } from '../sign-in-button';
import { SignInProvider } from '../sign-in-context';

describe('SignInButton', () => {
  it('opens the dialog with the exact return path, and Escape closes it back to the button', async () => {
    const user = userEvent.setup();
    render(
      <SignInProvider>
        <SignInButton returnTo="/organizations/acme/scores?page=2">Sign in</SignInButton>
      </SignInProvider>
    );
    const trigger = screen.getByRole('button', { name: 'Sign in' });

    await user.click(trigger);
    const dialog = await screen.findByRole('dialog', { name: 'Sign in to Gitorgasm' });
    expect(screen.getByRole('link', { name: /GitHub/ })).toHaveAttribute(
      'href',
      routes.auth.login('/organizations/acme/scores?page=2')
    );
    expect(dialog).toContainElement(document.activeElement as HTMLElement);

    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(trigger).toHaveFocus();
  });
});
