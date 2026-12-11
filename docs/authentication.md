# Authentication & Single Sign-On

How people sign in to the Kintsugi portal, and how to connect it to Authentik and Microsoft 365 (Entra ID).

## How sign-in works

- **Accounts are invitation-only.** An admin creates an invitation on **Settings → Users & Access** (`/settings#users`; the old `/admin` URL redirects there). The invitee opens the one-time link and either sets a password plus an authenticator app (TOTP), or clicks **Continue with \<provider\>** to link their SSO account.
- **SSO accounts are matched by the provider's user ID, never by email.** Signing in with an SSO account that hasn't been linked through an invitation is refused, even if its email matches an existing user.
- **Roles:** `viewer` (read-only), `operator` (+ run audits, rotate secrets), `admin` (+ manage users).
- **Break-glass admin:** the admin created from `ADMIN_EMAIL` / `ADMIN_PASSWORD` / `ADMIN_TOTP_SECRET` signs in with a password and TOTP. Keep it, so an identity provider outage can't lock everyone out.
- **Authenticator codes are single-use.** A code is accepted for up to 90 seconds (to tolerate clock drift), but only once: signing in again, or confirming an admin action, needs the next code. Reusing one shows "already used; wait for the next code".
- **Failed attempts lock out** an account after 5 failures and a client address after 20, for 15 minutes. Behind a reverse proxy, set `TRUSTED_PROXIES` to the proxy's address or network (for Traefik on the `proxy` network, its subnet); otherwise every visitor shares the proxy's address and one person's failures lock everyone out.

Several providers can be enabled at once. Each gets its own button on the sign-in page and its own callback URL:

```
${PUBLIC_URL}/api/v1/auth/oidc/<provider-id>/callback
```

All settings are environment variables; see [`portal/.env.example`](../portal/.env.example).

To test a provider end to end after setting it up, follow [`sso-verification.md`](./sso-verification.md). Microsoft 365 was verified with a real tenant on 2026-12-11. Authentik hasn't been verified with a real sign-in yet: its automated tests use a fake provider.

---

## Authentik

### 1. Create the provider

In the Authentik admin interface: **Applications → Providers → Create → OAuth2/OpenID Provider**.

| Setting | Value |
|---|---|
| Name | `Kintsugi Portal` |
| Authorization flow | your usual authorization flow (explicit or implicit consent) |
| Client type | **Confidential** |
| Redirect URIs | **Strict**: `https://<portal-host>/api/v1/auth/oidc/authentik/callback` |
| Signing Key | **Select a certificate** (e.g. the default self-signed one) |
| Encryption Key | leave empty |
| Subject mode | keep the default (*Based on the User's hashed ID*) |
| Scopes | `openid`, `email`, `profile` (the defaults) |

Two settings matter more than they look:

- **Signing Key must be set.** Without one, Authentik signs tokens with the client secret (HS256), which the portal does not accept. Sign-in then fails with `invalid_token` in the portal log.
- **Don't change Subject mode later.** The portal identifies users by the `sub` claim. Changing the subject mode changes every user's `sub`, and everyone would have to be re-linked.

### 2. Create the application

**Applications → Applications → Create**: give it a name and slug (e.g. `kintsugi`) and select the provider from step 1. Optionally bind a policy or group so that only intended users can access it.

### 3. Configure the portal

Copy **Client ID**, **Client Secret** and **OpenID Configuration Issuer** from the provider's page:

```sh
OIDC_PROVIDERS=authentik
OIDC_AUTHENTIK_ISSUER_URL=https://authentik.example.com/application/o/kintsugi/   # exact, including the trailing slash
OIDC_AUTHENTIK_CLIENT_ID=...
OIDC_AUTHENTIK_CLIENT_SECRET=...
OIDC_AUTHENTIK_DISPLAY_NAME=Authentik
```

Restart the portal. It logs `OIDC provider enabled` with the redirect URL it expects. If discovery fails, it refuses to start and names the provider.

### 4. Require MFA (recommended)

Enforce MFA in the Authentik authentication flow (an *Authenticator Validation* stage). To have the portal also **refuse** sign-ins where Authentik didn't use MFA, set:

```sh
OIDC_AUTHENTIK_REQUIRED_AMR=mfa
```

The portal then requires `mfa` in the ID token's `amr` claim. Check what your Authentik version and flow actually send before relying on this: enable the setting and sign in. If the sign-in is refused, the portal log shows what Authentik sent:

```
SSO sign-in failed provider=authentik code=mfa_required reason="ID token amr [pwd] lacks required \"mfa\""
```

Adjust the flow, or the required value, to match.

---

## Microsoft 365 (Entra ID)

### 1. Register the application

In the [Microsoft Entra admin center](https://entra.microsoft.com): **Identity → Applications → App registrations → New registration**.

| Setting | Value |
|---|---|
| Name | `Kintsugi Portal` |
| Supported account types | **Accounts in this organizational directory only** (single tenant) |
| Redirect URI | platform **Web**: `https://<portal-host>/api/v1/auth/oidc/microsoft/callback` |

Then, in the new registration:

- **Certificates & secrets → New client secret.** Copy the **Value** (not the Secret ID). Secrets expire (24 months at most), so add the expiry date to your calendar and rotate the secret before it lapses.
- **Token configuration → Add optional claim → ID → `email`** (required for invitations). The portal accepts an invitation only when the ID token's email matches the invitation's email. Entra sends an email only for users with a mailbox (a license with Exchange Online), so invite users who have one. Users without one are refused with `invite_email_missing`.
- **API permissions:** the default *Microsoft Graph → User.Read* is enough. `openid`, `email` and `profile` are requested at sign-in.

### 2. Restrict who can sign in (recommended)

**Enterprise applications → Kintsugi Portal → Properties → Assignment required? = Yes**, then assign the users or groups that should have access under **Users and groups**. Kintsugi still requires an invitation; this adds a second gate at Microsoft.

### 3. Require MFA

Create a **Conditional Access** policy targeting the Kintsugi Portal app that requires multi-factor authentication. Conditional Access needs Entra ID P1, which is included in Microsoft 365 Business Premium, E3 and E5.

Leave `OIDC_MICROSOFT_REQUIRED_AMR` empty: Entra's v2.0 ID tokens don't reliably include the `amr` claim, so requiring it would block every sign-in.

### 4. Configure the portal

The tenant ID is shown on the app registration's **Overview** as *Directory (tenant) ID*.

```sh
OIDC_PROVIDERS=authentik,microsoft
OIDC_MICROSOFT_ISSUER_URL=https://login.microsoftonline.com/<tenant-id>/v2.0
OIDC_MICROSOFT_CLIENT_ID=<Application (client) ID>
OIDC_MICROSOFT_CLIENT_SECRET=<secret value>
OIDC_MICROSOFT_DISPLAY_NAME=Microsoft 365
OIDC_MICROSOFT_SUBJECT_CLAIM=oid
```

- **Use `SUBJECT_CLAIM=oid`.** `oid` is the user's object ID in your tenant. Entra's `sub` is different for every app registration, so re-creating the registration would otherwise unlink every user.
- **The issuer must be tenant-specific.** The portal refuses `common`, `organizations` and `consumers`, which would accept accounts from any Microsoft tenant.

---

## Moving users from Authentik to Microsoft 365

Identities are per provider: a user linked through Authentik is not automatically known to Microsoft. To migrate:

1. Enable both providers (`OIDC_PROVIDERS=authentik,microsoft`) and restart.
2. For each user, on **Users & Access** click **Reset Sign-in** and send them the link.
3. The user opens the link and clicks **Continue with Microsoft 365**. The Microsoft account is linked to their existing Kintsugi account, keeping the same role and audit history. Their Authentik sign-in keeps working.
4. Once everyone has linked Microsoft (the **Sign-in** column on **Users & Access** shows each user's methods), remove `authentik` from `OIDC_PROVIDERS`.

**Reset Sign-in** also signs the user out everywhere and removes any portal password and authenticator they had. For users who only use SSO, nothing else changes.

If an SSO provider is removed from the configuration, users linked only through it can no longer sign in. The admin page shows their sign-in method as *no longer configured*.

---

## Troubleshooting

Failed SSO sign-ins send the user back to the login page with a short message. The portal log has the details (`SSO sign-in failed …`, with `provider`, `code` and `reason`).

| Code | Usual cause |
|---|---|
| `not_linked` | The SSO account isn't linked to a Kintsugi user, or the user is disabled. Send an invitation or a Reset Sign-in link. |
| `invite_email_mismatch` | The provider's email for this account differs from the invitation's email. |
| `invite_email_missing` | The ID token has no email, so the invitation can't be checked. On Entra, add the optional `email` claim, and check that the user has a mailbox. |
| `identity_taken` | That SSO account is already linked to a different Kintsugi user. |
| `mfa_required` | `REQUIRED_AMR` is set and the token's `amr` claim lacks it (see the log line for what was sent). |
| `invalid_token` | Signature, issuer, audience or nonce check failed, or the subject claim is missing. On Authentik, check that a Signing Key is set. On Entra, check that `SUBJECT_CLAIM=oid` and that the issuer is tenant-specific. |
| `exchange_failed` | Wrong client secret, expired Entra secret, or a redirect URI mismatch. |
| `state_mismatch` / `expired` | The sign-in took longer than 10 minutes, was replayed, or was started in another browser. Start again. |
| `provider_error` | The provider refused or the user cancelled. Entra usually refuses unassigned users ("Assignment required") on its own page with `AADSTS50105` instead, without returning to the portal; Entra's sign-in logs show it. |
