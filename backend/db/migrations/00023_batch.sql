-- +goose Up
CREATE TABLE data_batches (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), department_id uuid NOT NULL REFERENCES departments,
 operator_name text NOT NULL CHECK (length(operator_name) BETWEEN 1 AND 128),
 approval text NOT NULL CHECK (length(approval) BETWEEN 1 AND 256),
 recorded_by name NOT NULL DEFAULT session_user, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 applied int NOT NULL, archived int NOT NULL, skipped int NOT NULL,
 UNIQUE(id,department_id)
);
CREATE INDEX data_batches_time ON data_batches(created_at DESC,id DESC);
CREATE TABLE batch_rows (
 department_id uuid NOT NULL, batch_id uuid NOT NULL,
 book text NOT NULL, sheet text NOT NULL, external_key text NOT NULL, line int NOT NULL,
 digest bytea NOT NULL CHECK(octet_length(digest)=32), data jsonb NOT NULL, meta jsonb NOT NULL,
 target_id text NOT NULL, review_only boolean NOT NULL,
 PRIMARY KEY(department_id,sheet,external_key),
 FOREIGN KEY(batch_id,department_id) REFERENCES data_batches(id,department_id)
);
CREATE INDEX batch_rows_page ON batch_rows(batch_id,book,sheet,line,external_key);
CREATE INDEX batch_person ON batch_rows(external_key) WHERE sheet='人员';
CREATE INDEX batch_grant ON batch_rows(department_id,target_id) WHERE sheet='岗位授权' AND NOT review_only;
-- Keep original evidence for historical rows without minting a live upload,
-- public download URL, or a false payment/approval. Live evidence uses S3.
CREATE TABLE batch_evidence (
 department_id uuid NOT NULL, sheet text NOT NULL, external_key text NOT NULL,
 field text NOT NULL, content bytea NOT NULL CHECK(octet_length(content) BETWEEN 1 AND 16777216),
 PRIMARY KEY(department_id,sheet,external_key,field),
 FOREIGN KEY(department_id,sheet,external_key) REFERENCES batch_rows
);
CREATE TABLE batch_fee_holds (
 kind text NOT NULL, source_id uuid NOT NULL, department_id uuid NOT NULL REFERENCES departments,
 external_key text NOT NULL, PRIMARY KEY(kind,source_id)
);
REVOKE ALL ON data_batches,batch_rows,batch_evidence,batch_fee_holds FROM PUBLIC;
CREATE TRIGGER batch_history_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON data_batches FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER batch_rows_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON batch_rows FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER batch_evidence_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON batch_evidence FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
-- Several ordered facts can now be added inside one transaction. now() would
-- tie them all and leave the current progress/due date up to random UUIDs.
ALTER TABLE edu_weekly_facts ALTER COLUMN created_at SET DEFAULT statement_timestamp();
ALTER TABLE edu_progress_facts ALTER COLUMN created_at SET DEFAULT statement_timestamp();
ALTER TABLE fin_receipts ALTER COLUMN created_at SET DEFAULT clock_timestamp();

-- +goose Down
LOCK TABLE data_batches,batch_fee_holds IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM data_batches) OR EXISTS(SELECT FROM batch_fee_holds) THEN
  RAISE EXCEPTION 'Imported records exist. Restore a coordinated snapshot instead of losing references or releasing financial holds.';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE edu_weekly_facts ALTER COLUMN created_at SET DEFAULT now();
ALTER TABLE edu_progress_facts ALTER COLUMN created_at SET DEFAULT now();
ALTER TABLE fin_receipts ALTER COLUMN created_at SET DEFAULT now();
DROP TABLE batch_fee_holds,batch_evidence,batch_rows,data_batches;
