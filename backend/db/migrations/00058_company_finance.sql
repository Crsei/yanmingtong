-- +goose Up
-- Classify at creation/upgrade only. Directors may rename their own department,
-- but cannot change its financial authority by doing so.
ALTER TABLE departments ADD COLUMN finance_department boolean NOT NULL DEFAULT false;
UPDATE departments SET finance_department=true WHERE code IN ('FIN','FINANCE') OR btrim(name) IN ('财务部','财务部门','财务中心','财务');
-- +goose StatementBegin
CREATE FUNCTION classify_finance_department() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.finance_department := NEW.code IN ('FIN','FINANCE') OR btrim(NEW.name) IN ('财务部','财务部门','财务中心','财务');
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER classify_finance_department BEFORE INSERT ON departments
    FOR EACH ROW EXECUTE FUNCTION classify_finance_department();

-- Keep the previous grant history for rollback. Nothing in the company book
-- depends on individual grants or on a user's other appointments.
CREATE VIEW fin_company_readers AS
SELECT b.binding_id,b.user_id,b.department_id,b.role FROM system_workspace_targets b
JOIN departments d ON d.id=b.department_id
WHERE b.role='finance' OR (b.role='director' AND d.finance_department);

-- +goose Down
DROP VIEW fin_company_readers;
DROP TRIGGER classify_finance_department ON departments;
DROP FUNCTION classify_finance_department();
ALTER TABLE departments DROP COLUMN finance_department;
