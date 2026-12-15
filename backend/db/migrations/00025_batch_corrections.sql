-- +goose Up
-- The parent key uniquely identifies an immutable (batch, sheet, line) and
-- target. A correction is a new event, never a replacement workbook row.
CREATE TABLE batch_corrections (
 department_id uuid NOT NULL, sheet text NOT NULL, external_key text NOT NULL,
 revision integer NOT NULL CHECK (revision > 0),
 field text NOT NULL CHECK (btrim(field) <> ''),
 old_value text NOT NULL, new_value text NOT NULL CHECK (new_value <> old_value),
 operator_name text NOT NULL CHECK (length(btrim(operator_name)) BETWEEN 1 AND 128),
 reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 1024),
 recorded_by name NOT NULL DEFAULT session_user,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (department_id,sheet,external_key,revision),
 FOREIGN KEY (department_id,sheet,external_key) REFERENCES batch_rows
);
CREATE TRIGGER batch_correction_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON batch_corrections
 FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- Keep the raw fields/digest separate for evidence and deduplication. The
-- greatest revision wins even for a correction back to the original value.
CREATE VIEW batch_row_history AS
 SELECT b.*,coalesce(c.corrected,'{}'::jsonb) AS corrected,coalesce(c.revision,0) AS revision
 FROM batch_rows b CROSS JOIN LATERAL (
   SELECT jsonb_object_agg(field,new_value ORDER BY revision) AS corrected,max(revision) AS revision
   FROM batch_corrections c WHERE (c.department_id,c.sheet,c.external_key)=(b.department_id,b.sheet,b.external_key)
 ) c;
REVOKE ALL ON batch_corrections,batch_row_history FROM PUBLIC;

-- +goose Down
LOCK TABLE batch_corrections IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM batch_corrections) THEN
  RAISE EXCEPTION 'Corrections exist. Restore a coordinated snapshot instead of losing correction history.';
 END IF;
END $$;
-- +goose StatementEnd
DROP VIEW batch_row_history;
DROP TABLE batch_corrections;
