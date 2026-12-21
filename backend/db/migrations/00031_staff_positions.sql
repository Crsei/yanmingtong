-- +goose Up
-- A person's company title labels one appointment; it is not an access role.
ALTER TABLE role_bindings ADD COLUMN title text NOT NULL DEFAULT '' CHECK (length(title) <= 80);
ALTER TABLE edu_teacher_eligibility DROP CONSTRAINT edu_teacher_eligibility_kind_check,
    ADD CONSTRAINT edu_teacher_eligibility_kind_check CHECK (kind IN ('paper','portfolio','competition','patent','writing','interview','other'));

-- +goose Down
ALTER TABLE edu_teacher_eligibility DROP CONSTRAINT edu_teacher_eligibility_kind_check,
    ADD CONSTRAINT edu_teacher_eligibility_kind_check CHECK (kind IN ('paper','portfolio','competition','patent','writing','interview'));
ALTER TABLE role_bindings DROP COLUMN title;
