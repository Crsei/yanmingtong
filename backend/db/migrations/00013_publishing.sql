-- +goose Up
-- Operator-approved sources, policies and commercial terms. Intentionally no seeds.
CREATE TABLE pub_resources (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), kind text NOT NULL CHECK(kind IN ('summer_camp','pre_admission','lecture','material')),
 active_review uuid, revision bigint NOT NULL DEFAULT 0
);
CREATE TABLE pub_sources (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), resource_id uuid NOT NULL UNIQUE REFERENCES pub_resources,
 department_id uuid NOT NULL REFERENCES departments, canonical_url text NOT NULL UNIQUE, approval_ref text NOT NULL CHECK(trim(approval_ref)<>''),
 period_seconds int NOT NULL CHECK(period_seconds BETWEEN 60 AND 31536000), reminder_seconds int NOT NULL CHECK(reminder_seconds BETWEEN 1 AND 31536000),
 enabled boolean NOT NULL DEFAULT false, next_run timestamptz NOT NULL DEFAULT now(), lease uuid, lease_until timestamptz
);
CREATE TABLE pub_batches (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), source_id uuid NOT NULL REFERENCES pub_sources, url text NOT NULL, policy_ref text NOT NULL,
 started_at timestamptz NOT NULL DEFAULT now(), finished_at timestamptz, status text NOT NULL CHECK(status IN ('running','failed','unchanged','collected')), detail text NOT NULL DEFAULT ''
);
CREATE INDEX pub_sources_due ON pub_sources(next_run,id) WHERE enabled;
CREATE TABLE pub_candidates (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), source_id uuid NOT NULL REFERENCES pub_sources, batch_id uuid NOT NULL UNIQUE REFERENCES pub_batches,
 version bigint NOT NULL CHECK(version>0), fingerprint bytea NOT NULL CHECK(octet_length(fingerprint)=32), body text NOT NULL CHECK(trim(body)<>''),
 classifier text NOT NULL, title text NOT NULL, topic text NOT NULL, school text NOT NULL, deadline timestamptz,
 UNIQUE(source_id,version)
);
CREATE TABLE pub_assets (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), department_id uuid NOT NULL REFERENCES departments, name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 data bytea NOT NULL CHECK(octet_length(data) BETWEEN 1 AND 16777216), approval_ref text NOT NULL CHECK(trim(approval_ref)<>'')
);
CREATE TABLE pub_reviews (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), candidate_id uuid NOT NULL REFERENCES pub_candidates, seq bigint NOT NULL, actor_id uuid NOT NULL REFERENCES users,
 binding_id uuid NOT NULL REFERENCES role_bindings, decision text NOT NULL CHECK(decision IN ('approve','reject')), reason text NOT NULL CHECK(trim(reason)<>''),
 title text NOT NULL, topic text NOT NULL, school text NOT NULL, deadline timestamptz, preview text NOT NULL, public_listed boolean NOT NULL,
 public_full boolean NOT NULL DEFAULT false CHECK (NOT public_full OR (public_listed AND decision='approve')),
 asset_id uuid REFERENCES pub_assets, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(candidate_id,seq)
);
ALTER TABLE pub_resources ADD FOREIGN KEY(active_review) REFERENCES pub_reviews;
CREATE TABLE pub_history (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), resource_id uuid NOT NULL REFERENCES pub_resources, review_id uuid NOT NULL REFERENCES pub_reviews,
 revision bigint NOT NULL, action text NOT NULL CHECK(action IN ('publish','withdraw')), reason text NOT NULL, binding_id uuid NOT NULL REFERENCES role_bindings,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(resource_id,revision)
);
CREATE VIEW pub_live AS SELECT p.id,p.kind,p.revision,r.id AS review_id,r.title,r.school,r.topic,r.deadline,r.preview,r.public_listed,r.public_full,r.asset_id,c.id AS candidate_id,s.reminder_seconds FROM pub_resources p JOIN pub_reviews r ON p.active_review=r.id AND r.decision='approve' JOIN pub_candidates c ON c.id=r.candidate_id JOIN pub_sources s ON s.id=c.source_id AND s.resource_id=p.id;
CREATE VIEW pub_opportunities AS SELECT id,kind,title,school,topic,deadline FROM pub_live WHERE kind IN ('summer_camp','pre_admission');
CREATE TABLE pub_subscriptions (
 resource_id uuid NOT NULL REFERENCES pub_resources,binding_id uuid NOT NULL REFERENCES role_bindings,student_id uuid NOT NULL REFERENCES acq_students,PRIMARY KEY(binding_id,resource_id)
);
CREATE TABLE pub_offers (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), product text NOT NULL, version int NOT NULL CHECK(version>0), title text NOT NULL CHECK(trim(title)<>''),
 amount bigint NOT NULL CHECK(amount BETWEEN 1 AND 99999999),currency text NOT NULL CHECK(currency ~ '^[a-z]{3}$'), duration_seconds int NOT NULL CHECK(duration_seconds>0),
 refund_policy text NOT NULL CHECK(refund_policy='revoke_any'), approval_ref text NOT NULL CHECK(trim(approval_ref)<>''), available boolean NOT NULL DEFAULT false,
 resources uuid[] NOT NULL CHECK(cardinality(resources)>0 AND array_position(resources,NULL) IS NULL), UNIQUE(product,version)
);
CREATE UNIQUE INDEX pub_available_product ON pub_offers(product) WHERE available;
CREATE TABLE pub_orders (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), binding_id uuid NOT NULL REFERENCES role_bindings, offer_id uuid NOT NULL REFERENCES pub_offers,
 request_key text NOT NULL CHECK(octet_length(request_key) BETWEEN 1 AND 128), live_mode boolean NOT NULL, amount bigint NOT NULL,currency text NOT NULL,duration_seconds int NOT NULL,resources uuid[] NOT NULL,
 intent text UNIQUE,client_secret text, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(binding_id,request_key)
);
CREATE TABLE pub_payment_events (
 id text PRIMARY KEY, order_id uuid NOT NULL REFERENCES pub_orders, kind text NOT NULL, provider_created timestamptz NOT NULL, digest bytea NOT NULL, received_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE pub_entitlements (
 order_id uuid PRIMARY KEY REFERENCES pub_orders, starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL CHECK(ends_at>starts_at), grant_event text UNIQUE NOT NULL REFERENCES pub_payment_events
);
CREATE TABLE pub_revocations (
 order_id uuid PRIMARY KEY REFERENCES pub_orders, reason text NOT NULL CHECK(trim(reason)<>''), event_id text UNIQUE REFERENCES pub_payment_events, created_at timestamptz NOT NULL DEFAULT now(), database_actor name NOT NULL DEFAULT session_user
);
-- +goose StatementBegin
CREATE FUNCTION pub_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'immutable publication/commercial fact'; END $$;
-- +goose StatementEnd
CREATE TRIGGER pub_asset_fixed BEFORE UPDATE OR DELETE ON pub_assets FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_candidate_fixed BEFORE UPDATE OR DELETE ON pub_candidates FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_review_fixed BEFORE UPDATE OR DELETE ON pub_reviews FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_offer_fixed BEFORE UPDATE OF id,product,version,title,amount,currency,duration_seconds,refund_policy,approval_ref,resources ON pub_offers FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_offer_retained BEFORE DELETE ON pub_offers FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_publication_history_fixed BEFORE UPDATE OR DELETE ON pub_history FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_verified_event_fixed BEFORE UPDATE OR DELETE ON pub_payment_events FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_grant_fixed BEFORE UPDATE OR DELETE ON pub_entitlements FOR EACH ROW EXECUTE FUNCTION pub_immutable();
CREATE TRIGGER pub_revoke_fixed BEFORE UPDATE OR DELETE ON pub_revocations FOR EACH ROW EXECUTE FUNCTION pub_immutable();
-- +goose Down
DROP VIEW pub_opportunities,pub_live;
ALTER TABLE pub_resources DROP CONSTRAINT pub_resources_active_review_fkey;
DROP TABLE pub_revocations,pub_entitlements,pub_payment_events,pub_orders,pub_offers,pub_subscriptions,pub_history,pub_reviews,pub_assets,pub_candidates,pub_batches,pub_sources,pub_resources;
DROP FUNCTION pub_immutable();
