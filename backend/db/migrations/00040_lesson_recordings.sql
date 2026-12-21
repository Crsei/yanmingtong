-- +goose Up
ALTER TABLE private_files
    DROP CONSTRAINT private_files_content_type_check,
    DROP CONSTRAINT private_files_byte_size_check,
    ADD CONSTRAINT private_files_format_size CHECK (
        (content_type IN ('application/pdf','image/png','image/jpeg') AND byte_size BETWEEN 1 AND 10485760)
        OR (content_type='video/mp4' AND purpose IN ('task_evidence','lesson_evidence')
            AND lower(right(filename,4))='.mp4' AND byte_size BETWEEN 1 AND 134217728)
    );

-- +goose Down
LOCK TABLE private_files IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM private_files WHERE content_type='video/mp4') THEN
        RAISE EXCEPTION 'Lesson recordings exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE private_files
    DROP CONSTRAINT private_files_format_size,
    ADD CONSTRAINT private_files_content_type_check CHECK (content_type IN ('application/pdf','image/png','image/jpeg')),
    ADD CONSTRAINT private_files_byte_size_check CHECK (byte_size BETWEEN 1 AND 10485760);
