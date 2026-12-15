-- +goose Up
-- This is a separate grant, never an attribute of all department directors.
-- Ending the binding or disabling the account does not remove the grant.
CREATE TABLE system_administrators (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    binding_id uuid NOT NULL UNIQUE REFERENCES role_bindings(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- One row serializes issuance / redemption. Retain the completion marker even
-- if the administrator grant is later withdrawn.
CREATE TABLE system_bootstrap (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    code_hash bytea CHECK (octet_length(code_hash) = 32),
    expires_at timestamptz,
    completed_at timestamptz,
    CHECK ((code_hash IS NULL) = (expires_at IS NULL)),
    CHECK (completed_at IS NULL OR code_hash IS NULL)
);
INSERT INTO system_bootstrap DEFAULT VALUES;
REVOKE ALL ON system_administrators, system_bootstrap FROM PUBLIC;

-- +goose Down
DROP TABLE system_bootstrap, system_administrators;
