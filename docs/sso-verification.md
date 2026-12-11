# Verifying single sign-on with Authentik and Microsoft 365

A checklist for testing the portal's SSO against real identity providers. The automated tests (`portal/internal/server/oidc_test.go`) only run against a fake provider (`mockoidc`). These checks cover what a fake can't: each provider's real tokens, claims and settings.

Set up each provider first as described in [`authentication.md`](./authentication.md). Then work through the checks for that provider, and record the results at the end.

**Status:** Microsoft 365 verified on 2026-12-11. The two problems it found are fixed (see [Results](#results)). Authentik not yet verified.

## Before you start

- [ ] **The portal runs where your browser and the provider can both reach it.**
  - Locally: `PUBLIC_URL=http://localhost:9500`, with the VSCode port forward.
  - Both providers accept `http://localhost` redirect URIs. Microsoft only allows `http` for `localhost`, so any other host needs HTTPS.
- [ ] **The break-glass admin can sign in** (`ADMIN_EMAIL`, password and authenticator). Keep a browser window signed in as this admin for the whole test.
- [ ] **A second browser profile or private window** for the test users, so their sessions don't mix with the admin's.
- [ ] **Two test accounts at the provider:**
  - **user A** gets invited to Kintsugi;
  - **user B** never does.

  For Microsoft:
  - **User A** can be an existing licensed account with a mailbox. That's the realistic case, because its ID token includes `email`.
  - **User B** can be a cloud-only user with no license (`…@<tenant>.onmicrosoft.com`), which costs nothing.
- [ ] **The settings** for the provider in the gitignored `portal/.env` (`OIDC_PROVIDERS`, `OIDC_<ID>_*`), then restart the portal.

## Checks for each provider

Do these once for Authentik (`<id>` = `authentik`) and once for Microsoft 365 (`<id>` = `microsoft`).

### Start-up and sign-in page

- [ ] **The portal starts** and logs `OIDC provider enabled` with the redirect URL. It matches the redirect URI registered at the provider exactly.
- [ ] **The sign-in page** shows *Continue with \<display name\>*.

### First sign-in through an invitation

- [ ] **Invite user A:** as the admin, on *Settings → Users & Access*, invite user A's email as **viewer**.
- [ ] **Accept the invitation:** in the private window, open the link and click *Continue with \<provider\>*. Sign in at the provider.
  - **Expected:** you're back in the portal, signed in as user A, with the viewer role.
- [ ] **Users & Access** shows user A's sign-in method as the provider.
- [ ] **The audit log** shows the invitation and user A's first sign-in.

### Signing in again

- [ ] **Sign out, then sign in again** with *Continue with \<provider\>*.
  - **Expected:** the same user A, with no new account and no invitation step.
- [ ] **Restart the portal and sign in again.** The account stays linked. This shows the subject claim is stable: `sub` for Authentik, `oid` for Microsoft.

### Refusals

- [ ] **Not invited:** in a fresh private window, sign in as **user B**.
  - **Expected:** back on the sign-in page with the `not_linked` message.
- [ ] **Wrong email:** invite `someone-else@example.org`, open that link, and sign in as user B.
  - **Expected:** `invite_email_mismatch`.
  - **Microsoft:** this only works if the ID token includes `email`. A user without a mailbox may have no email claim, and then the portal can't compare. Note which happened.
- [ ] **No email:** invite someone, open that link, and sign in as an account that sends no email (on Microsoft, a user without a mailbox such as user B).
  - **Expected:** `invite_email_missing`, and the invitation stays open.
  - Before the fix (seen on 2026-12-11), the portal skipped the comparison and accepted the invitation as that account.
- [ ] **Disabled:** as the admin, disable user A, then sign in as user A.
  - **Expected:** `not_linked`. Enable user A again afterwards.

### Checking who you are before admin actions

- [ ] **Make user A an admin.** As user A, sign in again, then within 10 minutes change another user's role. **Expected:** it works without an authenticator code, because SSO-only accounts are checked by how recently they signed in. **[guess]** The confirmation prompt may still appear; leave the code empty.
- [ ] **Wait more than 10 minutes** and try again. **Expected:** "sign in again to confirm this action".
  - The *Sign in again to continue* dialog explains that the change wasn't made, and offers to sign you out. The role stays as it was.
  - Before the fix (seen on 2026-12-11), the server refused correctly, but the message appeared in the *Invite a User* card and the dropdown went back without comment.

### MFA

- [ ] **Authentik:** set `OIDC_AUTHENTIK_REQUIRED_AMR=mfa`, restart, and sign in as user A.
  - If it's refused, the portal log shows what Authentik sent (`ID token amr [...]`). Note the values.
  - Adjust the flow (an *Authenticator Validation* stage) until a sign-in with MFA passes and one without is refused.
- [ ] **Microsoft:** leave `OIDC_MICROSOFT_REQUIRED_AMR` empty (see [`authentication.md`](./authentication.md)). Turn on MFA at Microsoft:
  - with **security defaults**, which is free but applies to the whole tenant;
  - or with a **Conditional Access** policy for the app, which needs Entra ID P1.

  Confirm user A is asked for a second factor.

  Any of these is enough for this check, including MFA the account already has. Kintsugi doesn't read Microsoft's MFA claim, so Conditional Access isn't needed to test Kintsugi. It's only how you'd *require* MFA for this one app in production.

### Re-authentication on request (for decision 004)

Decision 004 makes SSO-only users sign in again before a secret rotation, by sending `prompt=login`. The portal doesn't send it yet, so test the provider by hand:

- [ ] **Copy the authorize URL:** start a sign-in as user A, and copy the provider URL the browser was sent to (it contains `client_id=` and `state=`).
- [ ] **Add `&prompt=login`** to the end and open it while still signed in at the provider.
  - **Expected:** the provider asks for credentials again instead of signing you straight in.
  - The sign-in back at the portal may then fail with `state_mismatch`. That's fine: the check here is the provider's prompt.

### Microsoft 365 only

- [ ] **Assignment required:** set *Enterprise applications → Kintsugi Portal → Properties → Assignment required? = Yes*, then sign in as user B, who isn't assigned.
  - Entra assigns the user who first consents to the app automatically, so user A is usually already assigned. Check *Users and groups* before relying on that.
  - **Expected:** Microsoft refuses the sign-in with `AADSTS50105`. It usually shows this on its own error page and never returns to the portal, so the portal logs nothing. Check *Entra → Sign-in logs* for the app instead.
  - If Microsoft does return to the portal, the portal shows `provider_error`.
  - Keep assignment required on in production, and assign the users or groups who should have access.
- [ ] **Expired or wrong secret:** change `OIDC_MICROSOFT_CLIENT_SECRET` to a wrong value, restart and sign in.
  - **Expected:** `exchange_failed`. Put the right value back.
- [ ] **Note the secret's expiry date** for rotation.

### Authentik only

- [ ] **Signing Key:** temporarily clear the provider's *Signing Key* in Authentik and sign in.
  - **Expected:** `invalid_token`. This confirms the documented failure.
  - Set the key again afterwards.

## Results

Record here, and update the README's status table when both pass.

| | Authentik | Microsoft 365 |
|---|---|---|
| Date | | 2026-12-11 |
| Provider version or tenant type | | Entra ID, free tenant, security defaults on |
| All checks passed | | Yes, after fixing the two problems below |
| `amr` values seen | | n/a |
| `email` claim present | | Yes for a licensed user with a mailbox (optional claim `email`); empty for a cloud-only user with no mailbox |
| `prompt=login` honoured | | Yes: Microsoft asked for credentials again, and the sign-in completed |
| Problems found (and pull requests) | | 1. An invitation was accepted when the ID token had no `email` claim (security). 2. The "sign in again" refusal after 10 minutes was shown in the *Invite a User* card, not next to the change (UI). Both fixed in #21, and both fixes re-checked live with the same tenant on 2026-12-11. |
