package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

// ImportLogin uses precisely the same namespace and spelling as sign-in. A
// lookup is not authorization to link the account to a new personnel record.
type ImportLogin struct{ id identifier }

func ImportIdentifier(raw string) (ImportLogin, bool) {
	id, ok := normalize(raw)
	return ImportLogin{id}, ok
}

func ParseImportLogin(raw, namespace string) (ImportLogin, bool) {
	login, ok := ImportIdentifier(raw)
	return login, ok && login.id.kind == namespace
}

// Lookup locks the owner through the import transaction. An empty user ID
// means the identifier is available, subject to the unique index at creation.
func (l ImportLogin) Lookup(ctx context.Context, tx pgx.Tx) (userID, name string, disabled bool, err error) {
	err = tx.QueryRow(ctx, `SELECT u.id::text,u.display_name,u.disabled_at IS NOT NULL
		FROM login_identifiers i JOIN users u ON u.id=i.user_id
		WHERE i.namespace=$1 AND i.normalized=$2 FOR UPDATE OF u,i`, l.id.kind, l.id.value).Scan(&userID, &name, &disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

// Create inserts only the account, never any implicit role. The operator must
// reset its password before first use. Rollback-only previews skip the KDF.
func (l ImportLogin) Create(ctx context.Context, tx pgx.Tx, name, reason string, disabled, commit bool) (string, error) {
	if !validName(name) || l.id.kind == "" || !validName(reason) {
		return "", inputError("账号名称、标识或核准依据无效")
	}
	hash := dummyHash
	if commit {
		hash = hashPassword(newToken().encode())
	}
	q := idstore.New(tx)
	uid, err := q.NewAccount(ctx, idstore.NewAccountParams{DisplayName: name, PasswordHash: hash, MustChangePassword: true})
	if err != nil {
		return "", err
	}
	if err = q.AddIdentifier(ctx, idstore.AddIdentifierParams{UserID: uid, Namespace: l.id.kind, Normalized: l.id.value}); err != nil {
		return "", err
	}
	if err = core.Audit(ctx, tx, core.Actor{}, "account.provision", "user", uid, reason, 1); err != nil {
		return "", err
	}
	if disabled {
		version, err := q.DisableAccount(ctx, uid)
		if err != nil {
			return "", err
		}
		if err = core.Audit(ctx, tx, core.Actor{}, "account.disable", "user", uid, reason, version); err != nil {
			return "", err
		}
	}
	return uid, nil
}
