-- +goose Up
-- An explicit choice is attached to the appointment, never the employee's
-- other jobs or a later replacement. Finance has a default, not a bypass.
CREATE TABLE acq_contract_import_access (
    binding_id uuid PRIMARY KEY REFERENCES role_bindings,
    enabled boolean NOT NULL,
    revision bigint NOT NULL CHECK (revision>0)
);
CREATE VIEW acq_contract_import_bindings AS
SELECT b.binding_id,b.user_id,b.department_id,b.role,
       coalesce(a.enabled,b.role='finance' OR (b.role='director' AND d.finance_department)) AS enabled,
       coalesce(a.revision,0) AS revision
FROM system_workspace_targets b JOIN departments d ON d.id=b.department_id
LEFT JOIN acq_contract_import_access a ON a.binding_id=b.binding_id
WHERE b.role IN ('sales','blogger','academic','advisor','teacher','finance','director','editor');

-- +goose Down
DROP VIEW acq_contract_import_bindings;
DROP TABLE acq_contract_import_access;
