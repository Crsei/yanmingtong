-- +goose Up
-- Reuse immutable education revisions and source dates; no current-state
-- backfill can establish a historical task status or deadline.
CREATE INDEX edu_revisions_report_asof ON edu_revisions(resource,id,created_at DESC,version DESC);
CREATE INDEX edu_policies_report_asof ON edu_policies(department_id,published_at,version DESC);
CREATE INDEX edu_lesson_report_teacher ON edu_lesson_facts(teacher_id,student_id,occurred_on,delivery_id);
CREATE INDEX acq_contracts_report_period ON acq_contracts(department_id,signed_on,lead_id);
CREATE INDEX fin_claims_report_source ON fin_claims(department_id,kind,student_id,payee_id,source_id);

-- +goose Down
DROP INDEX acq_contracts_report_period;
DROP INDEX fin_claims_report_source;
DROP INDEX edu_lesson_report_teacher;
DROP INDEX edu_policies_report_asof;
DROP INDEX edu_revisions_report_asof;
