-- +goose Up
-- A waiver is an explicit, scoped, versioned rule. Missing configuration
-- continues to block signing. Store the exact waiver applied to a contract.
ALTER TABLE acq_fee_policies
 ADD COLUMN no_commission boolean NOT NULL DEFAULT false,
 ADD COLUMN replaces_id uuid UNIQUE REFERENCES acq_fee_policies,
 DROP CONSTRAINT acq_fee_policies_lines_check,
 ADD CONSTRAINT fee_lines_or_waiver CHECK (jsonb_typeof(lines)='array' AND
   CASE WHEN no_commission THEN jsonb_array_length(lines)=0 ELSE jsonb_array_length(lines) BETWEEN 1 AND 64 END);

-- PostgreSQL shortens the generated constraint name on long column lists.
-- +goose StatementBegin
DO $$
DECLARE key_name name;
BEGIN
 SELECT conname INTO STRICT key_name FROM pg_constraint
 WHERE conrelid='acq_fee_policies'::regclass AND contype='u'
 AND pg_get_constraintdef(oid)='UNIQUE (department_id, origin, currency, effective_from)';
 EXECUTE format('ALTER TABLE acq_fee_policies DROP CONSTRAINT %I',key_name);
END $$;
-- +goose StatementEnd
CREATE UNIQUE INDEX acq_fee_first_publication ON acq_fee_policies(department_id,origin,currency,effective_from)
 WHERE replaces_id IS NULL;
CREATE TABLE acq_fee_waivers (
 contract_id uuid PRIMARY KEY REFERENCES acq_contracts,
 policy_id uuid NOT NULL REFERENCES acq_fee_policies
);
CREATE TRIGGER acq_waiver_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_fee_waivers
 FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- The prior publication and claims that reference it remain immutable.
-- Only lookups by business date see the shortened interval.
ALTER TABLE fin_policies ADD COLUMN replaces_id uuid UNIQUE REFERENCES fin_policies;
CREATE VIEW fin_effective_policies AS
 SELECT p.id,p.department_id,p.kind,p.category,p.track,p.version,p.approval_ref,
 p.valid_from,least(p.valid_until,n.valid_from) AS valid_until,
 p.currency,p.rate,p.minutes_per_unit,p.digits,p.rounding,p.allow_partial,p.allow_cross_month
 FROM fin_policies p LEFT JOIN fin_policies n ON n.replaces_id=p.id
 WHERE n.id IS NULL OR n.valid_from>p.valid_from;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_price_delivery_lesson(task uuid,dept uuid,teacher uuid,cat text,business_day date,duration integer,hours numeric,course text)
RETURNS TABLE(policy_id uuid,rate_id uuid,rate numeric,currency text,version text,units numeric,minutes_per_unit integer,amount numeric,message text)
LANGUAGE sql STABLE AS $$
 WITH eligible AS (
  SELECT EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL
   WHERE y.department_id=dept AND y.user_id=teacher AND y.kind='teacher') ok
 ), scope AS (
  SELECT (SELECT track FROM fin_task_categories WHERE delivery_id=task AND department_id=dept) track,
         CASE WHEN cat='other' AND nullif(course,'') IS NOT NULL THEN fin_delivery_key(course) ELSE cat END exact_key
 ), applicable AS (
  SELECT p.*,p.category=s.exact_key exact_match
  FROM fin_effective_policies p CROSS JOIN scope s
  WHERE p.department_id=dept AND p.kind='lesson' AND (s.track IS NULL OR fin_track(p.track)=s.track)
    AND p.category IN (cat,s.exact_key) AND business_day>=p.valid_from AND business_day<p.valid_until
 ), preferred AS (
  SELECT * FROM applicable WHERE exact_match OR NOT EXISTS(SELECT FROM applicable WHERE exact_match)
 ), chosen_policy AS (
  -- For a historic plan without a specialty, a reviewed task-specific
  -- agreement may identify one applicable direction. Never guess otherwise.
  SELECT p.* FROM preferred p WHERE (SELECT count(*) FROM preferred)=1 OR EXISTS(
   SELECT FROM fin_lesson_rates r JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id AND v.decision='approve'
   WHERE r.policy_id=p.id AND r.delivery_id=task AND r.teacher_id=teacher
     AND business_day>=r.valid_from AND business_day<r.valid_until)
 ), matching AS (
  SELECT r.policy_id,r.id personal_id,r.rate personal_rate,r.version personal_version,
    CASE WHEN r.delivery_id IS NOT NULL THEN 3 WHEN r.course_label IS NOT NULL THEN 2 ELSE 1 END precedence
  FROM fin_lesson_rates r JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id AND v.decision='approve'
  JOIN chosen_policy p ON p.id=r.policy_id
  WHERE r.department_id=dept AND r.teacher_id=teacher AND (r.delivery_id IS NULL OR r.delivery_id=task)
    AND (r.course_label IS NULL OR (hours IS NOT NULL AND r.course_label=course))
    AND business_day>=r.valid_from AND business_day<r.valid_until
 ), chosen AS (
  SELECT p.id,m.personal_id,coalesce(m.personal_rate,p.rate) personal_rate,p.currency,
    p.version||coalesce(' / '||m.personal_version,'') AS version,p.minutes_per_unit,p.digits,p.rounding
  FROM chosen_policy p LEFT JOIN matching m ON m.policy_id=p.id AND m.precedence=(SELECT max(precedence) FROM matching)
  WHERE (SELECT count(*) FROM chosen_policy)=1
 )
 SELECT CASE WHEN e.ok THEN p.id END,CASE WHEN e.ok THEN p.personal_id END,
  CASE WHEN e.ok THEN CASE WHEN hours IS NULL THEN p.personal_rate ELSE fin_hourly_rate(p.personal_rate,p.minutes_per_unit) END END,CASE WHEN e.ok THEN p.currency END,CASE WHEN e.ok THEN p.version END,
  coalesce(hours,div(duration::numeric*100000000,coalesce(p.minutes_per_unit,60))*0.00000001),
  CASE WHEN e.ok THEN CASE WHEN hours IS NULL THEN p.minutes_per_unit ELSE 60 END END,
  CASE WHEN e.ok AND hours IS NOT NULL THEN fin_amount('lesson',hours,fin_hourly_rate(p.personal_rate,p.minutes_per_unit),p.digits,p.rounding)
       WHEN e.ok THEN round(div(duration::numeric*p.personal_rate*power(10::numeric,p.digits)
    + CASE WHEN p.rounding='half_up' THEN p.minutes_per_unit*0.5 ELSE 0 END,p.minutes_per_unit)
    / power(10::numeric,p.digits),p.digits) END,
  CASE WHEN NOT e.ok THEN '尚未配置有效的教师收款关系；可先登记授课，暂不能申报。'
   WHEN p.id IS NULL THEN '业务日未匹配唯一核准的课时费率；可先登记授课，待财务核价后申报。' END
 FROM eligible e LEFT JOIN chosen p ON true
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM acq_fee_policies WHERE no_commission OR replaces_id IS NOT NULL)
 OR EXISTS(SELECT FROM fin_policies WHERE replaces_id IS NOT NULL) THEN
   RAISE EXCEPTION 'Fee revisions or signed waivers require migration 65';
 END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_price_delivery_lesson(task uuid,dept uuid,teacher uuid,cat text,business_day date,duration integer,hours numeric,course text)
RETURNS TABLE(policy_id uuid,rate_id uuid,rate numeric,currency text,version text,units numeric,minutes_per_unit integer,amount numeric,message text)
LANGUAGE sql STABLE AS $$
 WITH eligible AS (
  SELECT EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL
   WHERE y.department_id=dept AND y.user_id=teacher AND y.kind='teacher') ok
 ), scope AS (
  SELECT (SELECT track FROM fin_task_categories WHERE delivery_id=task AND department_id=dept) track,
         CASE WHEN cat='other' AND nullif(course,'') IS NOT NULL THEN fin_delivery_key(course) ELSE cat END exact_key
 ), applicable AS (
  SELECT p.*,p.category=s.exact_key exact_match
  FROM fin_policies p CROSS JOIN scope s
  WHERE p.department_id=dept AND p.kind='lesson' AND (s.track IS NULL OR fin_track(p.track)=s.track)
    AND p.category IN (cat,s.exact_key) AND business_day>=p.valid_from AND business_day<p.valid_until
 ), preferred AS (
  SELECT * FROM applicable WHERE exact_match OR NOT EXISTS(SELECT FROM applicable WHERE exact_match)
 ), chosen_policy AS (
  -- For a historic plan without a specialty, a reviewed task-specific
  -- agreement may identify one applicable direction. Never guess otherwise.
  SELECT p.* FROM preferred p WHERE (SELECT count(*) FROM preferred)=1 OR EXISTS(
   SELECT FROM fin_lesson_rates r JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id AND v.decision='approve'
   WHERE r.policy_id=p.id AND r.delivery_id=task AND r.teacher_id=teacher
     AND business_day>=r.valid_from AND business_day<r.valid_until)
 ), matching AS (
  SELECT r.policy_id,r.id personal_id,r.rate personal_rate,r.version personal_version,
    CASE WHEN r.delivery_id IS NOT NULL THEN 3 WHEN r.course_label IS NOT NULL THEN 2 ELSE 1 END precedence
  FROM fin_lesson_rates r JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id AND v.decision='approve'
  JOIN chosen_policy p ON p.id=r.policy_id
  WHERE r.department_id=dept AND r.teacher_id=teacher AND (r.delivery_id IS NULL OR r.delivery_id=task)
    AND (r.course_label IS NULL OR (hours IS NOT NULL AND r.course_label=course))
    AND business_day>=r.valid_from AND business_day<r.valid_until
 ), chosen AS (
  SELECT p.id,m.personal_id,coalesce(m.personal_rate,p.rate) personal_rate,p.currency,
    p.version||coalesce(' / '||m.personal_version,'') AS version,p.minutes_per_unit,p.digits,p.rounding
  FROM chosen_policy p LEFT JOIN matching m ON m.policy_id=p.id AND m.precedence=(SELECT max(precedence) FROM matching)
  WHERE (SELECT count(*) FROM chosen_policy)=1
 )
 SELECT CASE WHEN e.ok THEN p.id END,CASE WHEN e.ok THEN p.personal_id END,
  CASE WHEN e.ok THEN CASE WHEN hours IS NULL THEN p.personal_rate ELSE fin_hourly_rate(p.personal_rate,p.minutes_per_unit) END END,CASE WHEN e.ok THEN p.currency END,CASE WHEN e.ok THEN p.version END,
  coalesce(hours,div(duration::numeric*100000000,coalesce(p.minutes_per_unit,60))*0.00000001),
  CASE WHEN e.ok THEN CASE WHEN hours IS NULL THEN p.minutes_per_unit ELSE 60 END END,
  CASE WHEN e.ok AND hours IS NOT NULL THEN fin_amount('lesson',hours,fin_hourly_rate(p.personal_rate,p.minutes_per_unit),p.digits,p.rounding)
       WHEN e.ok THEN round(div(duration::numeric*p.personal_rate*power(10::numeric,p.digits)
    + CASE WHEN p.rounding='half_up' THEN p.minutes_per_unit*0.5 ELSE 0 END,p.minutes_per_unit)
    / power(10::numeric,p.digits),p.digits) END,
  CASE WHEN NOT e.ok THEN '尚未配置有效的教师收款关系；可先登记授课，暂不能申报。'
   WHEN p.id IS NULL THEN '业务日未匹配唯一核准的课时费率；可先登记授课，待财务核价后申报。' END
 FROM eligible e LEFT JOIN chosen p ON true
$$;
-- +goose StatementEnd

DROP VIEW fin_effective_policies;
ALTER TABLE fin_policies DROP COLUMN replaces_id;
DROP TABLE acq_fee_waivers;
DROP INDEX acq_fee_first_publication;
ALTER TABLE acq_fee_policies DROP CONSTRAINT fee_lines_or_waiver,
 DROP COLUMN replaces_id, DROP COLUMN no_commission,
 ADD CONSTRAINT acq_fee_policies_lines_check CHECK (jsonb_typeof(lines)='array' AND jsonb_array_length(lines) BETWEEN 1 AND 64),
 ADD UNIQUE(department_id,origin,currency,effective_from);
