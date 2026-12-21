-- +goose Up
-- enabled and period_seconds remain operator controls. Editors may only pause
-- or choose a longer interval. An entry is data from a feed, never a GET target.
ALTER TABLE pub_sources
 ADD COLUMN mode text NOT NULL DEFAULT 'document' CHECK (mode IN ('document','feed','entry')),
 ADD COLUMN paused boolean NOT NULL DEFAULT false,
 ADD COLUMN schedule_seconds integer CHECK (schedule_seconds BETWEEN 60 AND 31536000),
 ADD COLUMN schedule_version bigint NOT NULL DEFAULT 0,
 ADD COLUMN feed_id uuid REFERENCES pub_sources,
 ADD COLUMN feed_batch uuid REFERENCES pub_batches,
 ADD COLUMN entry_hash bytea,
 ADD COLUMN entry_classifier text,
 ADD COLUMN pending_body text,
 ADD CONSTRAINT pub_feed_shape CHECK (
   (mode='entry' AND feed_id IS NOT NULL AND feed_id<>id AND feed_batch IS NOT NULL
     AND entry_hash IS NOT NULL AND octet_length(entry_hash)=32 AND entry_classifier IS NOT NULL)
   OR (mode<>'entry' AND feed_id IS NULL AND feed_batch IS NULL AND entry_hash IS NULL
     AND entry_classifier IS NULL AND pending_body IS NULL));
CREATE INDEX pub_sources_department ON pub_sources(department_id,id);
CREATE INDEX pub_sources_feed ON pub_sources(feed_id) WHERE feed_id IS NOT NULL;
CREATE INDEX pub_batches_latest ON pub_batches(source_id,started_at DESC,id DESC);
CREATE INDEX pub_batches_timeline ON pub_batches(started_at DESC,id DESC);
-- Preserve which index snapshot supplied each classification, even after corrections.
ALTER TABLE pub_batches ADD COLUMN feed_batch uuid REFERENCES pub_batches;

-- +goose Down
-- Older workers must never fetch a feed or a discovered link as a document.
UPDATE pub_sources SET enabled=false,next_run=now() WHERE mode<>'document';
ALTER TABLE pub_batches DROP COLUMN feed_batch;
DROP INDEX pub_batches_timeline, pub_batches_latest, pub_sources_feed, pub_sources_department;
ALTER TABLE pub_sources DROP CONSTRAINT pub_feed_shape,
 DROP COLUMN mode, DROP COLUMN paused, DROP COLUMN schedule_seconds, DROP COLUMN schedule_version,
 DROP COLUMN feed_id, DROP COLUMN feed_batch, DROP COLUMN entry_hash, DROP COLUMN entry_classifier, DROP COLUMN pending_body;
