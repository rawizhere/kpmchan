package store

import (
	"context"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/identity"
)

// SessionLifetime is how long a staff login lasts.
const SessionLifetime = 14 * 24 * time.Hour

const minPassword = 12

var accountName = regexp.MustCompile(`^[a-z0-9_]{2,20}$`)

func checkPasswordRule(password string) error {
	if n := utf8.RuneCountInString(password); n < minPassword || n > 200 {
		return board.Invalid("The password must have 12 to 200 characters.")
	}
	return nil
}

// CreateAccount adds a staff member. by is nil when the command line does it.
func (s *Store) CreateAccount(ctx context.Context, by *board.Staff, name, password string, admin bool) error {
	if !accountName.MatchString(name) {
		return board.Invalid("The name must have 2 to 20 characters: a-z, 0-9 and _.")
	}
	if err := checkPasswordRule(password); err != nil {
		return err
	}
	hash := identity.HashPassword(password)
	return s.runTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO accounts (name, password_hash, is_admin) VALUES ($1, $2, $3)`, name, hash, admin)
		if isUnique(err) {
			return board.Invalid("This name is already taken.")
		}
		if err != nil {
			return err
		}
		if by == nil {
			by = &board.Staff{Name: "console"}
		}
		return logAction(ctx, tx, by, "New account", nil, nil, name)
	})
}

// SetPassword also ends every session of the account.
func (s *Store) SetPassword(ctx context.Context, name, password string) error {
	if err := checkPasswordRule(password); err != nil {
		return err
	}
	hash := identity.HashPassword(password)
	return s.runTx(ctx, func(tx pgx.Tx) error {
		id, err := value[int64](ctx, tx, `UPDATE accounts SET password_hash = $2 WHERE name = $1 RETURNING id`, name, hash)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE account_id = $1`, id)
		return err
	})
}

// Login returns a session token, or board.ErrForbidden for a wrong name or password.
func (s *Store) Login(ctx context.Context, name, password string) (string, error) {
	type account struct {
		ID           int64
		PasswordHash string
	}
	accounts, err := list[account](ctx, s.pool, `SELECT id, password_hash FROM accounts WHERE name = $1`, name)
	if err != nil {
		return "", err
	}
	var found account
	if len(accounts) == 1 {
		found = accounts[0]
	}
	if !identity.CheckPassword(found.PasswordHash, password) {
		return "", board.ErrForbidden
	}
	token := identity.NewToken()
	_, err = s.pool.Exec(ctx, `INSERT INTO sessions (token_hash, account_id, expires_at) VALUES ($1, $2, now() + $3::interval)`,
		identity.TokenHash(token), found.ID, SessionLifetime)
	return token, err
}

func (s *Store) Logout(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, identity.TokenHash(token))
	return err
}

// StaffByToken returns ErrNotFound for an unknown or expired session.
func (s *Store) StaffByToken(ctx context.Context, token string) (*board.Staff, error) {
	return s.staff(ctx, `JOIN sessions s ON s.account_id = a.id WHERE s.token_hash = $1 AND s.expires_at > now()`, identity.TokenHash(token))
}

func (s *Store) staff(ctx context.Context, where string, arg any) (*board.Staff, error) {
	members, err := s.staffList(ctx, where, arg)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, board.ErrNotFound
	}
	return &members[0], nil
}

// AllStaff lists every account.
func (s *Store) AllStaff(ctx context.Context) ([]board.Staff, error) {
	return s.staffList(ctx, ``)
}

func (s *Store) staffList(ctx context.Context, where string, args ...any) ([]board.Staff, error) {
	return list[board.Staff](ctx, s.pool, `SELECT a.id, a.name, a.is_admin,
		(SELECT coalesce(jsonb_object_agg(r.board, r.role), '{}') FROM staff_roles r WHERE r.account_id = a.id) AS roles
		FROM accounts a `+where+` ORDER BY a.name`, args...)
}

// SetRole changes a board role. board.Visitor takes it away.
func (s *Store) SetRole(ctx context.Context, by *board.Staff, accountID int64, slug string, role board.Role) error {
	if role < board.Visitor || role > board.Owner {
		return board.Invalid("Unknown role.")
	}
	if _, err := s.Board(ctx, slug); err != nil {
		return err
	}
	return s.runTx(ctx, func(tx pgx.Tx) error {
		name, err := value[string](ctx, tx, `SELECT name FROM accounts WHERE id = $1`, accountID)
		if err != nil {
			return err
		}
		if role == board.Visitor {
			_, err = tx.Exec(ctx, `DELETE FROM staff_roles WHERE account_id = $1 AND board = $2`, accountID, slug)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO staff_roles (account_id, board, role) VALUES ($1, $2, $3)
				ON CONFLICT (account_id, board) DO UPDATE SET role = excluded.role`, accountID, slug, role)
		}
		if err != nil {
			return err
		}
		detail := name + ": removed"
		if role != board.Visitor {
			detail = name + ": " + role.String()
		}
		return logAction(ctx, tx, by, "Role", &slug, nil, detail)
	})
}

func (s *Store) DeleteAccount(ctx context.Context, by *board.Staff, accountID int64) error {
	if by.ID == accountID {
		return board.Invalid("You cannot delete your own account.")
	}
	return s.runTx(ctx, func(tx pgx.Tx) error {
		name, err := value[string](ctx, tx, `DELETE FROM accounts WHERE id = $1 RETURNING name`, accountID)
		if err != nil {
			return err
		}
		return logAction(ctx, tx, by, "Account deleted", nil, nil, name)
	})
}
