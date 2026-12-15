-- +goose Up
CREATE TABLE departments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,47}$'),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 128)
);
CREATE TABLE majors (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments(id),
    code text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,47}$'),
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 128),
    UNIQUE (department_id, code), UNIQUE (department_id, id)
);
CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name text NOT NULL CHECK (length(btrim(display_name)) BETWEEN 1 AND 128),
    password_hash text NOT NULL,
    disabled_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE login_identifiers (
    namespace text NOT NULL CHECK (namespace IN ('email','phone','employee')),
    normalized text NOT NULL CHECK (length(normalized) BETWEEN 1 AND 254),
    user_id uuid NOT NULL REFERENCES users(id),
    PRIMARY KEY (namespace, normalized)
);
CREATE INDEX login_identifiers_user_idx ON login_identifiers(user_id);
CREATE TABLE role_bindings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id),
    department_id uuid NOT NULL REFERENCES departments(id),
    major_id uuid,
    role text NOT NULL CHECK (role IN ('sales','blogger','academic','advisor','teacher','finance','director','student')),
    valid_from timestamptz NOT NULL DEFAULT now(),
    valid_until timestamptz,
    CHECK (valid_until IS NULL OR valid_until > valid_from),
    FOREIGN KEY (department_id, major_id) REFERENCES majors(department_id, id),
    UNIQUE (user_id, id)
);
CREATE INDEX role_bindings_grants_idx ON role_bindings(user_id, department_id, role, valid_from);
CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    user_id uuid NOT NULL,
    binding_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    FOREIGN KEY (user_id, binding_id) REFERENCES role_bindings(user_id, id)
);
CREATE INDEX sessions_user_idx ON sessions(user_id);
CREATE INDEX sessions_expiry_idx ON sessions(expires_at);
CREATE TABLE login_rate_limits (
    bucket bytea PRIMARY KEY CHECK (octet_length(bucket) = 32),
    attempts integer NOT NULL CHECK (attempts >= 0),
    expires_at timestamptz NOT NULL
);
CREATE INDEX login_rate_expiry_idx ON login_rate_limits(expires_at);
CREATE TABLE audit_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id uuid REFERENCES users(id),
    binding_id uuid REFERENCES role_bindings(id),
    role text,
    action text NOT NULL,
    object_type text NOT NULL,
    object_id text NOT NULL,
    reason text NOT NULL,
    version bigint NOT NULL,
    database_actor name NOT NULL DEFAULT session_user,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_object_idx ON audit_log(object_type, object_id, id);

-- +goose Down
DROP TABLE audit_log, login_rate_limits, sessions, role_bindings, login_identifiers, users, majors, departments;
