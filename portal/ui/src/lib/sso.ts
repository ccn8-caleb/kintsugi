// Renders "Sign in with <provider>" buttons for the OIDC providers the server reports.

export interface SSOInfo {
  enabled: boolean;
  providers?: { id: string; name: string }[];
}

/**
 * Fills `container` with one POST form per provider and un-hides `section`.
 * When inviteToken is given, each form carries it so the sign-in accepts that
 * invitation. Built with DOM APIs (not innerHTML) since names come from config.
 */
export function renderSSOButtons(
  sso: SSOInfo,
  section: HTMLElement,
  container: HTMLElement,
  inviteToken?: string
): void {
  const providers = sso.enabled ? (sso.providers ?? []) : [];
  container.replaceChildren(
    ...providers.map((p) => {
      const form = document.createElement('form');
      form.method = 'post';
      form.action = `/api/v1/auth/oidc/${encodeURIComponent(p.id)}/start`;

      if (inviteToken) {
        const input = document.createElement('input');
        input.type = 'hidden';
        input.name = 'invite';
        input.value = inviteToken;
        form.append(input);
      }

      const button = document.createElement('button');
      button.type = 'submit';
      button.className = 'btn-ceramic';
      button.style.width = '100%';
      button.style.padding = '0.6rem';
      button.textContent = inviteToken ? `Continue with ${p.name}` : `Sign in with ${p.name}`;
      form.append(button);
      return form;
    })
  );
  section.hidden = providers.length === 0;
}
