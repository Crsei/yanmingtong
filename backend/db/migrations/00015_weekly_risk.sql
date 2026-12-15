-- +goose Up
ALTER TABLE edu_weekly_facts ADD COLUMN risk_level text;
-- The migration owns the table lock until commit. Only the new classification is
-- backfilled; the original note, date, author and business week stay immutable.
ALTER TABLE edu_weekly_facts DISABLE TRIGGER edu_weekly_immutable;
UPDATE edu_weekly_facts SET risk_level = CASE
 WHEN lower(btrim(risk)) IN ('', '无', '无风险', '暂无风险', '正常', 'none', 'no risk') THEN 'none'
 WHEN lower(btrim(risk)) IN ('低', '低风险', 'low') THEN 'low'
 WHEN lower(btrim(risk)) IN ('中', '中风险', 'medium') THEN 'medium'
 WHEN lower(btrim(risk)) IN ('高', '高风险', 'high') THEN 'high'
 ELSE 'unrated' END;
ALTER TABLE edu_weekly_facts ENABLE TRIGGER edu_weekly_immutable;
ALTER TABLE edu_weekly_facts ALTER COLUMN risk_level SET NOT NULL,
 ADD CONSTRAINT edu_weekly_risk_level CHECK (risk_level IN ('none','low','medium','high','unrated'));

-- +goose Down
-- A downgrade cannot represent a level separately from the advisor's original note.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM edu_weekly_facts) THEN
  RAISE EXCEPTION 'Downgrade would discard weekly risk classifications; restore a matching backup instead';
 END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE edu_weekly_facts DROP COLUMN risk_level;
