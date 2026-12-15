-- +goose Up
-- Business sessions already carry actor_id and binding_id. The isolated operator
-- sets these fields only inside the transaction that performs the change.
ALTER TABLE audit_log ADD COLUMN operator_name text NOT NULL DEFAULT '',
                      ADD COLUMN change_summary text NOT NULL DEFAULT '';
ALTER TABLE audit_log ALTER COLUMN operator_name SET DEFAULT coalesce(current_setting('ymt.operator_name',true),''),
                      ALTER COLUMN change_summary SET DEFAULT coalesce(current_setting('ymt.change_summary',true),'');
CREATE INDEX audit_log_time_idx ON audit_log(created_at DESC, id DESC);

-- +goose Down
DROP INDEX audit_log_time_idx;
ALTER TABLE audit_log DROP COLUMN change_summary, DROP COLUMN operator_name;
