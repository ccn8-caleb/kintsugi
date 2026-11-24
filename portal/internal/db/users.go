package db

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrEmailTaken    = errors.New("a user with this email already exists")
	ErrIdentityTaken = errors.New("this sign-in identity is already linked to another user")
	ErrInviteInvalid = errors.New("invitation link is invalid, expired or already used")
)

const (
	InviteEnroll = "enroll" // creates a new user
	InviteReset  = "reset"  // replaces an existing user's credentials
)

// UserSummary is a user as shown on the admin page (no secrets).
type UserSummary struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	Disabled    bool       `json:"disabled"`
	HasPassword bool       `json:"hasPassword"`
	TOTPEnabled bool       `json:"totpEnabled"`
	Providers   []string   `json:"providers"` // e.g. ["local", "oidc:https://idp.example"]
	LastLoginAt *time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// Invite is a pending enrollment or credential-reset link.
type Invite struct {
	ID                string    `json:"id"`
	Purpose           string    `json:"purpose"`
	Email             string    `json:"email"`
	Role              string    `json:"role"`
	UserID            *string   `json:"userId,omitempty"`
	CreatedBy         string    `json:"createdBy"`
	ExpiresAt         time.Time `json:"expiresAt"`
	CreatedAt         time.Time `json:"createdAt"`
	PendingTOTPSecret string    `json:"-"`
}

const userSummaryColumns = `
	u.id, u.email, u.role, u.disabled_at IS NOT NULL, u.password_hash IS NOT NULL,
	u.totp_enabled AND u.totp_secret IS NOT NULL,
	COALESCE((SELECT array_agg(i.provider ORDER BY i.provider) FROM auth_identities i WHERE i.user_id = u.id), '{}'),
	u.last_login_at, u.created_at`

func scanUserSummary(row pgx.Row) (UserSummary, error) {
	var u UserSummary
	err := row.Scan(&u.ID, &u.Email, &u.Role, &u.Disabled, &u.HasPassword, &u.TOTPEnabled,
		&u.Providers, &u.LastLoginAt, &u.CreatedAt)
	return u, err
}

// ClaimTOTPStep records that the user's authenticator code for time step
// (Unix time / 30 s) has been used. It reports false if that step, or a later
// one, was already used: the code is a replay. The check and the update are a
// single statement, so two concurrent sign-ins with one code can't both win.
func (s *Store) ClaimTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET totp_last_step = $2
		WHERE id = $1 AND (totp_last_step IS NULL OR totp_last_step < $2)`, userID, step)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]UserSummary, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userSummaryColumns+` FROM users u ORDER BY lower(u.email)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserSummary{}
	for rows.Next() {
		u, err := scanUserSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) GetUser(ctx context.Context, id string) (UserSummary, error) {
	u, err := scanUserSummary(s.pool.QueryRow(ctx, `SELECT `+userSummaryColumns+` FROM users u WHERE u.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return UserSummary{}, ErrNotFound
	}
	return u, err
}

// CountOtherActiveAdmins counts enabled admins other than userID.
func (s *Store) CountOtherActiveAdmins(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM users
		WHERE role = 'admin' AND disabled_at IS NULL AND id <> $1`, userID).Scan(&n)
	return n, err
}

func (s *Store) UpdateUserRole(ctx context.Context, id, role string) error {
	return s.execOne(ctx, `UPDATE users SET role = $2 WHERE id = $1`, id, role)
}

// SetUserDisabled disables (ending all sessions) or re-enables a user.
func (s *Store) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if disabled {
			if err := execOneTx(ctx, tx, `UPDATE users SET disabled_at = COALESCE(disabled_at, NOW()) WHERE id = $1`, id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id)
			return err
		}
		return execOneTx(ctx, tx, `UPDATE users SET disabled_at = NULL WHERE id = $1`, id)
	})
}

// DeleteUser permanently removes a user, their identities and sessions.
// Audit log entries keep the email as plain text and are not affected.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.execOne(ctx, `DELETE FROM users WHERE id = $1`, id)
}

// CreateInvite stores a new one-time link and returns its raw token (shown
// once, never stored). Earlier pending links for the same email are revoked.
func (s *Store) CreateInvite(ctx context.Context, inv Invite, ttl time.Duration) (string, Invite, error) {
	raw := auth.RandomToken()
	inv.Email = strings.ToLower(strings.TrimSpace(inv.Email))
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if inv.Purpose == InviteEnroll {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(email) = $1)`, inv.Email).Scan(&exists); err != nil {
				return err
			}
			if exists {
				return ErrEmailTaken
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE user_invites SET expires_at = NOW()
			WHERE lower(email) = $1 AND used_at IS NULL AND expires_at > NOW()`, inv.Email); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO user_invites (token_hash, purpose, email, role, user_id, created_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW() + make_interval(secs => $7))
			RETURNING id, expires_at, created_at`,
			auth.HashToken(raw), inv.Purpose, inv.Email, inv.Role, inv.UserID, inv.CreatedBy, ttl.Seconds(),
		).Scan(&inv.ID, &inv.ExpiresAt, &inv.CreatedAt)
	})
	if err != nil {
		return "", Invite{}, err
	}
	return raw, inv, nil
}

const inviteColumns = `id, purpose, email, role, user_id, created_by, expires_at, created_at, COALESCE(pending_totp_secret, '')`

func scanInvite(row pgx.Row) (Invite, error) {
	var inv Invite
	err := row.Scan(&inv.ID, &inv.Purpose, &inv.Email, &inv.Role, &inv.UserID, &inv.CreatedBy,
		&inv.ExpiresAt, &inv.CreatedAt, &inv.PendingTOTPSecret)
	return inv, err
}

func (s *Store) ListPendingInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+inviteColumns+` FROM user_invites
		WHERE used_at IS NULL AND expires_at > NOW()
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// RevokeInvite expires a pending link immediately and returns it.
func (s *Store) RevokeInvite(ctx context.Context, id string) (Invite, error) {
	inv, err := scanInvite(s.pool.QueryRow(ctx, `
		UPDATE user_invites SET expires_at = NOW()
		WHERE id = $1 AND used_at IS NULL AND expires_at > NOW()
		RETURNING `+inviteColumns, id))
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return Invite{}, ErrNotFound
	}
	return inv, err
}

// OpenInvite looks up a usable link by raw token. On first open it stores
// newTOTPSecret as the pending enrollment secret; later opens keep the first one.
func (s *Store) OpenInvite(ctx context.Context, rawToken, newTOTPSecret string) (Invite, error) {
	inv, err := scanInvite(s.pool.QueryRow(ctx, `
		UPDATE user_invites
		SET pending_totp_secret = COALESCE(pending_totp_secret, $2)
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW()
		RETURNING `+inviteColumns, auth.HashToken(rawToken), newTOTPSecret))
	if errors.Is(err, pgx.ErrNoRows) {
		return Invite{}, ErrInviteInvalid
	}
	return inv, err
}

// Credentials to attach when an invite is accepted. Exactly one of the two
// forms is used: a local password + TOTP, or an external (OIDC) identity.
type Credentials struct {
	PasswordHash string // local: bcrypt hash
	TOTPSecret   string // local: verified enrollment secret
	Provider     string // external: e.g. "oidc:https://idp.example"
	Subject      string // external: the provider's stable user ID
}

// AcceptInvite consumes a link and creates (enroll) or updates (reset) the
// user with the given credentials, all in one transaction.
func (s *Store) AcceptInvite(ctx context.Context, rawToken string, creds Credentials) (*User, Invite, error) {
	return s.AcceptInviteByHash(ctx, auth.HashToken(rawToken), creds)
}

// AcceptInviteByHash is AcceptInvite for callers that only kept the token's hash
// (the OIDC flow, which must not store raw invite tokens while the user is at the IdP).
func (s *Store) AcceptInviteByHash(ctx context.Context, tokenHash string, creds Credentials) (*User, Invite, error) {
	var user User
	var inv Invite
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		inv, err = scanInvite(tx.QueryRow(ctx, `
			SELECT `+inviteColumns+` FROM user_invites
			WHERE token_hash = $1 AND used_at IS NULL AND expires_at > NOW()
			FOR UPDATE`, tokenHash))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInviteInvalid
		}
		if err != nil {
			return err
		}

		local := creds.Provider == ""
		var pwHash, totpSecret *string
		if local {
			pwHash, totpSecret = &creds.PasswordHash, &creds.TOTPSecret
		}

		switch inv.Purpose {
		case InviteEnroll:
			err = tx.QueryRow(ctx, `
				INSERT INTO users (email, password_hash, role, totp_secret, totp_enabled)
				VALUES ($1, $2, $3, $4, $5)
				RETURNING id`, inv.Email, pwHash, inv.Role, totpSecret, local).Scan(&user.ID)
			if isUniqueViolation(err) {
				return ErrEmailTaken
			}
		case InviteReset:
			user.ID = *inv.UserID
			if local {
				err = execOneTx(ctx, tx, `
					UPDATE users SET password_hash = $2, totp_secret = $3, totp_enabled = TRUE, totp_last_step = NULL
					WHERE id = $1`, user.ID, *pwHash, *totpSecret)
			}
		}
		if err != nil {
			return err
		}

		provider, subject := creds.Provider, creds.Subject
		if local {
			provider, subject = "local", inv.Email
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth_identities (user_id, provider, subject) VALUES ($1, $2, $3)
			ON CONFLICT (provider, subject) DO NOTHING`, user.ID, provider, subject); err != nil {
			return err
		}
		var owner string
		if err := tx.QueryRow(ctx, `SELECT user_id FROM auth_identities WHERE provider = $1 AND subject = $2`,
			provider, subject).Scan(&owner); err != nil {
			return err
		}
		if owner != user.ID {
			return ErrIdentityTaken
		}

		if _, err := tx.Exec(ctx, `UPDATE user_invites SET used_at = NOW() WHERE id = $1`, inv.ID); err != nil {
			return err
		}
		// A reset ends every existing session for that user.
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, user.ID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			SELECT email, role, COALESCE(totp_secret, ''), totp_enabled FROM users WHERE id = $1`, user.ID,
		).Scan(&user.Email, &user.Role, &user.TOTPSecret, &user.TOTPEnabled)
	})
	if err != nil {
		return nil, Invite{}, err
	}
	return &user, inv, nil
}

// ResetCredentials removes a user's local password and TOTP and ends their
// sessions. External (SSO) identities are kept. Pair it with a reset invite.
func (s *Store) ResetCredentials(ctx context.Context, userID string) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		if err := execOneTx(ctx, tx, `
			UPDATE users SET password_hash = NULL, totp_secret = NULL, totp_enabled = FALSE, totp_last_step = NULL
			WHERE id = $1`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_identities WHERE user_id = $1 AND provider = 'local'`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
		return err
	})
}

// FindUserByIdentity returns the enabled user linked to an external identity, or nil.
func (s *Store) FindUserByIdentity(ctx context.Context, provider, subject string) (*User, error) {
	var u User
	var disabled bool
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.email, u.role, COALESCE(u.totp_secret, ''), u.totp_enabled, u.disabled_at IS NOT NULL
		FROM auth_identities i JOIN users u ON u.id = i.user_id
		WHERE i.provider = $1 AND i.subject = $2`, provider, subject,
	).Scan(&u.ID, &u.Email, &u.Role, &u.TOTPSecret, &u.TOTPEnabled, &disabled)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && disabled) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// --- helpers ---

func (s *Store) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// execOne runs a statement that must affect exactly one row (else ErrNotFound).
func (s *Store) execOne(ctx context.Context, sql string, args ...any) error {
	tag, err := s.pool.Exec(ctx, sql, args...)
	return checkOne(tag, err)
}

func execOneTx(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	tag, err := tx.Exec(ctx, sql, args...)
	return checkOne(tag, err)
}

func checkOne(tag pgconn.CommandTag, err error) error {
	if isInvalidUUID(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func isUniqueViolation(err error) bool { return pgCode(err) == "23505" }

// isInvalidUUID reports a malformed UUID parameter (treated as "not found").
func isInvalidUUID(err error) bool { return pgCode(err) == "22P02" }
