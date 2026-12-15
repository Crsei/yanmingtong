-- +goose Up
-- Existing passwords were not marked temporary. Do not invalidate deployed
-- logins; new account writers must explicitly opt into a permanent password.
ALTER TABLE users ADD COLUMN must_change_password boolean NOT NULL DEFAULT false;
ALTER TABLE users ALTER COLUMN must_change_password SET DEFAULT true;

-- +goose Down
-- Older servers cannot restrict a temporary credential to password changes.
-- Invalidate it and its sessions; the operator can issue a fresh password.
DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE must_change_password)
    OR preview_admin_binding_id IN (SELECT b.id FROM role_bindings b JOIN users u ON u.id = b.user_id WHERE u.must_change_password);
UPDATE users SET password_hash = 'reset-required', version = version + 1 WHERE must_change_password;
ALTER TABLE users DROP COLUMN must_change_password;
