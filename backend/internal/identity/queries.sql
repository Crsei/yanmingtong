-- name: ReserveAttempt :one
INSERT INTO login_rate_limits (bucket, attempts, expires_at)
VALUES (sqlc.arg(bucket), 1, statement_timestamp() + interval '10 minutes')
ON CONFLICT (bucket) DO UPDATE SET
    attempts = CASE WHEN login_rate_limits.expires_at <= statement_timestamp() THEN 1 ELSE login_rate_limits.attempts + 1 END,
    expires_at = CASE WHEN login_rate_limits.expires_at <= statement_timestamp() THEN EXCLUDED.expires_at ELSE login_rate_limits.expires_at END
WHERE login_rate_limits.attempts < sqlc.arg(capacity)::integer OR login_rate_limits.expires_at <= statement_timestamp()
RETURNING expires_at;

-- name: RefundAttempt :exec
UPDATE login_rate_limits SET attempts = attempts - 1
WHERE bucket = $1 AND expires_at = $2 AND attempts > 0;

-- name: PruneLimits :exec
DELETE FROM login_rate_limits WHERE bucket IN (
    SELECT l.bucket FROM login_rate_limits l WHERE l.expires_at <= statement_timestamp()
    ORDER BY l.expires_at LIMIT 16 FOR UPDATE SKIP LOCKED
);

-- name: PruneSessions :exec
DELETE FROM sessions WHERE id IN (
    SELECT s.id FROM sessions s WHERE s.expires_at <= statement_timestamp()
    ORDER BY s.expires_at LIMIT 16 FOR UPDATE SKIP LOCKED
);

-- name: LookupCredentials :one
SELECT u.id::text AS user_id, u.password_hash FROM login_identifiers i
JOIN users u ON u.id = i.user_id
WHERE i.namespace = $1 AND i.normalized = $2;

-- name: LockEnabledCredentials :one
SELECT display_name, password_hash, must_change_password FROM users
WHERE id = sqlc.arg(user_id)::text::uuid AND disabled_at IS NULL FOR SHARE;

-- name: AccountPassword :one
SELECT password_hash FROM users WHERE id = sqlc.arg(user_id)::text::uuid AND disabled_at IS NULL;

-- name: LockPasswordSession :one
SELECT u.password_hash FROM users u
JOIN role_bindings b ON b.user_id = u.id
JOIN sessions s ON s.user_id = u.id AND s.binding_id = b.id
WHERE u.id = sqlc.arg(user_id)::text::uuid AND u.disabled_at IS NULL
AND b.id = sqlc.arg(binding_id)::text::uuid AND s.token_hash = sqlc.arg(token_hash)::bytea
AND s.preview_admin_binding_id IS NULL AND s.system_preview_owner_id IS NULL AND s.expires_at > statement_timestamp()
AND NOT EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id = b.id)
AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
FOR UPDATE OF u FOR SHARE OF b FOR UPDATE OF s;

-- name: ActiveBindings :many
SELECT b.id::text AS binding_id, b.department_id::text AS department_id, d.name AS department_name, d.code AS department_code, b.role,
       COALESCE(m.name,'')::text AS major_name, COALESCE(m.code,'')::text AS major_code,
       EXISTS (SELECT FROM employee_work_bindings e WHERE e.id=b.id) AS work_identity,
       EXISTS (SELECT FROM work_identity_preferences p WHERE p.user_id=b.user_id AND p.binding_id=b.id) AS preferred,
       EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id = b.id) AS preview_admin
FROM role_bindings b JOIN departments d ON d.id = b.department_id
LEFT JOIN majors m ON m.id=b.major_id AND m.department_id=b.department_id
WHERE b.user_id = sqlc.arg(user_id)::text::uuid
AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
ORDER BY d.name,d.code,b.role,m.name,m.code,b.id FOR SHARE OF b;

-- name: RememberWorkIdentity :exec
INSERT INTO work_identity_preferences(user_id,binding_id)
VALUES (sqlc.arg(user_id)::text::uuid,sqlc.arg(binding_id)::text::uuid)
ON CONFLICT (user_id) DO UPDATE SET binding_id=EXCLUDED.binding_id
WHERE work_identity_preferences.binding_id<>EXCLUDED.binding_id;

-- name: RotateWorkIdentity :one
UPDATE sessions s SET token_hash=sqlc.arg(new_hash)::bytea, binding_id=target.id,
    department_admin=EXISTS (SELECT FROM system_workspace_owners o WHERE o.binding_id=target.id AND NOT o.system_admin),
    expires_at=LEAST(s.expires_at,target.valid_until)
FROM employee_work_bindings target
WHERE s.token_hash=sqlc.arg(old_hash)::bytea AND s.expires_at>statement_timestamp()
  AND s.user_id=sqlc.arg(user_id)::text::uuid AND s.binding_id=sqlc.arg(current_id)::text::uuid
  AND s.preview_admin_binding_id IS NULL AND s.system_preview_owner_id IS NULL AND s.system_login_binding_id IS NULL
  AND EXISTS (SELECT FROM employee_work_bindings owner WHERE owner.id=s.binding_id AND owner.user_id=s.user_id)
  AND target.id=sqlc.arg(target_id)::text::uuid AND target.user_id=s.user_id AND target.id<>s.binding_id
RETURNING s.expires_at;

-- name: IssueSession :one
INSERT INTO sessions(token_hash, user_id, binding_id, expires_at, system_login_binding_id, department_admin)
SELECT sqlc.arg(token_hash)::bytea, b.user_id, b.id, LEAST(statement_timestamp() + interval '8 hours', b.valid_until),
       CASE WHEN o.system_admin THEN b.id END, COALESCE(NOT o.system_admin,false)
FROM role_bindings b LEFT JOIN system_workspace_owners o ON o.binding_id=b.id
WHERE b.id = sqlc.arg(binding_id)::text::uuid
AND b.user_id = sqlc.arg(user_id)::text::uuid AND b.valid_from <= statement_timestamp()
AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
RETURNING id::text AS session_id, expires_at, (system_login_binding_id IS NOT NULL)::boolean AS system_admin, department_admin;

-- name: FindSession :one
SELECT s.user_id::text AS user_id, s.binding_id::text AS binding_id, b.department_id::text AS department_id,
       b.role, u.display_name, d.name AS department_name, s.expires_at, u.must_change_password,
       COALESCE(m.name,'')::text AS major_name, COALESCE(m.code,'')::text AS major_code,
       EXISTS (SELECT FROM employee_work_bindings e WHERE e.user_id=b.user_id AND e.id<>b.id) AS other_work_identity,
       (s.system_login_binding_id IS NOT NULL)::boolean AS system_admin, s.department_admin,
       (s.system_preview_owner_id IS NOT NULL)::boolean AS system_preview,
       (s.system_preview_owner_id IS NOT NULL AND s.system_target_binding_id IS NULL AND s.system_student_id IS NULL)::boolean AS role_only,
       COALESCE(s.system_student_id::text,'')::text AS workspace_student_id,
       COALESCE(w.user_id::text,'')::text AS workspace_user_id,
       COALESCE(w.binding_id::text,'')::text AS workspace_binding_id,
       COALESCE(w.department_id::text,'')::text AS workspace_department_id,
       COALESCE(w.department_name,'')::text AS workspace_department_name,
       COALESCE(w.role,'')::text AS workspace_role,
       COALESCE(w.display_name,'')::text AS workspace_display_name,
       CASE WHEN s.system_preview_owner_id IS NOT NULL THEN s.system_preview_owner_id::text
            WHEN s.preview_admin_binding_id IS NOT NULL THEN s.preview_admin_binding_id::text
            WHEN EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id = s.binding_id) THEN s.binding_id::text
            ELSE '' END::text AS preview_admin_id
FROM sessions s JOIN role_bindings b ON b.id = s.binding_id AND b.user_id = s.user_id JOIN users u ON u.id = s.user_id
JOIN departments d ON d.id = b.department_id
LEFT JOIN majors m ON m.department_id=b.department_id AND m.id=b.major_id
LEFT JOIN system_workspace_sessions w ON w.token_hash = s.token_hash
WHERE s.token_hash = $1 AND s.expires_at > statement_timestamp() AND u.disabled_at IS NULL
AND (s.system_preview_owner_id IS NULL OR w.token_hash IS NOT NULL)
AND ((s.system_login_binding_id IS NULL AND NOT s.department_admin)
     OR EXISTS (SELECT FROM system_workspace_owners o WHERE o.binding_id=b.id AND o.system_admin=(s.system_login_binding_id IS NOT NULL))
     OR EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id=b.id))
AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
AND (s.preview_admin_binding_id IS NULL OR EXISTS (
    SELECT FROM preview_targets t WHERE t.admin_binding_id=s.preview_admin_binding_id AND t.binding_id=s.binding_id
));

-- name: PreviewTargets :many
SELECT binding_id::text, department_id::text, department_name, role, display_name
FROM preview_targets t WHERE admin_binding_id = sqlc.arg(admin_id)::text::uuid
AND EXISTS (SELECT FROM users u WHERE u.id = t.user_id AND NOT u.must_change_password)
ORDER BY department_name, department_id, role, display_name, binding_id;

-- name: LockPreviewTarget :one
SELECT admin_user_id::text, admin_department_id::text, admin_role
FROM preview_targets t
WHERE admin_binding_id = sqlc.arg(admin_id)::text::uuid AND binding_id = sqlc.arg(target_id)::text::uuid
AND EXISTS (SELECT FROM users u WHERE u.id = t.user_id AND NOT u.must_change_password)
FOR SHARE;

-- name: RotatePreview :one
UPDATE sessions s SET token_hash=sqlc.arg(new_hash)::bytea, user_id=t.user_id,
    binding_id=t.binding_id, preview_admin_binding_id=t.admin_binding_id,
    department_admin=false, system_login_binding_id=NULL,
    expires_at=LEAST(s.expires_at,t.valid_until)
FROM preview_targets t
WHERE s.token_hash=sqlc.arg(old_hash)::bytea AND s.expires_at > statement_timestamp()
AND s.system_preview_owner_id IS NULL
AND t.admin_binding_id = COALESCE(s.preview_admin_binding_id,s.binding_id)
AND t.binding_id = sqlc.arg(target_id)::text::uuid
RETURNING s.expires_at;

-- name: RemovePreviousSession :one
DELETE FROM sessions WHERE token_hash = $1 RETURNING id::text AS session_id;

-- name: RemoveActorSession :one
DELETE FROM sessions WHERE token_hash = sqlc.arg(token_hash)::bytea AND user_id = sqlc.arg(user_id)::text::uuid
AND binding_id = sqlc.arg(binding_id)::text::uuid RETURNING id::text AS session_id;

-- name: NewAccount :one
INSERT INTO users(display_name, password_hash, must_change_password) VALUES ($1, $2, $3) RETURNING id::text AS user_id;

-- name: AddIdentifier :exec
INSERT INTO login_identifiers (namespace, normalized, user_id) VALUES ($1, $2, sqlc.arg(user_id)::text::uuid);

-- name: LockAccount :one
SELECT u.id::text AS user_id, (u.disabled_at IS NOT NULL)::boolean AS disabled, u.version,
       EXISTS (SELECT FROM preview_grants g JOIN role_bindings b ON b.id = g.admin_binding_id WHERE b.user_id = u.id) AS preview_admin
FROM users u JOIN login_identifiers i ON i.user_id = u.id
WHERE i.namespace = $1 AND i.normalized = $2 FOR UPDATE OF u;

-- name: EnsureDepartment :one
INSERT INTO departments(code,name) VALUES(sqlc.arg(code), COALESCE(NULLIF(sqlc.arg(name)::text,''),sqlc.arg(code)))
ON CONFLICT (code) DO UPDATE SET code = EXCLUDED.code
WHERE sqlc.arg(name)::text = '' OR departments.name = EXCLUDED.name RETURNING id::text AS department_id;

-- name: EnsureMajor :one
INSERT INTO majors(department_id,code,name) VALUES(sqlc.arg(department_id)::text::uuid, sqlc.arg(code), COALESCE(NULLIF(sqlc.arg(name)::text,''), sqlc.arg(code)))
ON CONFLICT (department_id,code) DO UPDATE SET code = EXCLUDED.code
WHERE sqlc.arg(name)::text = '' OR majors.name = EXCLUDED.name RETURNING id::text AS major_id;

-- name: AddBinding :one
INSERT INTO role_bindings (user_id, department_id, role, major_id, valid_from, valid_until)
SELECT sqlc.arg(user_id)::text::uuid, sqlc.arg(department_id)::text::uuid, sqlc.arg(role)::text,
       NULLIF(sqlc.arg(major_id)::text,'')::uuid, COALESCE(sqlc.narg(valid_from)::timestamptz, statement_timestamp()), sqlc.narg(valid_until)::timestamptz
WHERE NOT EXISTS (
    SELECT 1 FROM role_bindings b WHERE b.user_id = sqlc.arg(user_id)::text::uuid
    AND b.department_id = sqlc.arg(department_id)::text::uuid AND b.role = sqlc.arg(role)::text
    AND b.major_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(major_id)::text,'')::uuid
    AND tstzrange(b.valid_from,b.valid_until,'[)') && tstzrange(COALESCE(sqlc.narg(valid_from)::timestamptz, statement_timestamp()),sqlc.narg(valid_until)::timestamptz,'[)')
) RETURNING id::text AS binding_id;

-- name: ResetPassword :one
UPDATE users SET password_hash = $1, must_change_password = $2, version = version + 1
WHERE id = sqlc.arg(user_id)::text::uuid RETURNING version;

-- name: DisableAccount :one
UPDATE users SET disabled_at = clock_timestamp(), version = version + 1 WHERE id = sqlc.arg(user_id)::text::uuid RETURNING version;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = sqlc.arg(user_id)::text::uuid
OR preview_admin_binding_id IN (SELECT id FROM role_bindings WHERE user_id = sqlc.arg(user_id)::text::uuid)
OR system_target_binding_id IN (SELECT id FROM role_bindings WHERE user_id = sqlc.arg(user_id)::text::uuid);
