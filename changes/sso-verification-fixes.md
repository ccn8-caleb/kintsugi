### Changed

- **Portal: the Users & Access refusal after 10 minutes is now a dialog.** When an admin who signs in only with single sign-on signed in more than 10 minutes ago, a *Sign in again to continue* dialog explains that the change wasn't made and offers to sign out. Before, the message appeared in the *Invite a User* card. Errors from the Users and Pending Links tables also now show in those cards.

### Security

- **Portal: an SSO invitation now needs an email from the provider.** Accepting an invitation through single sign-on is refused with `invite_email_missing` when the ID token has no email. Before, the portal skipped the email check and accepted the invitation as whoever signed in. **Breaking:** on Microsoft 365, add the optional `email` ID claim to the app registration, and invite only users with a mailbox. See `docs/authentication.md`.
