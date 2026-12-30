-- +goose Up
-- The existing lesson views deliberately exclude the recording secret.
ALTER TABLE edu_lesson_facts
    ADD COLUMN proof_password text,
    ADD CONSTRAINT lesson_password_link CHECK (proof_password IS NULL OR
        (recorded_by_teacher IS NOT NULL AND proof_url IS NOT NULL AND length(proof_password) BETWEEN 1 AND 128)),
    ADD CONSTRAINT lesson_manual_hours CHECK (NOT (teacher_quote @> '{"manualHours":true}') OR
        (attendance_file_id IS NOT NULL AND units BETWEEN 0.01 AND 24 AND scale(units)<=2
         AND units=(teacher_quote->>'units')::numeric));

-- Extra course names are scoped to the approved 'other' policy. They do not
-- authorize new teaching assignments or create new financial policy keys.
ALTER TABLE fin_lesson_rates ADD COLUMN course_label text
 CHECK (course_label=btrim(course_label) AND length(course_label) BETWEEN 1 AND 32);

-- +goose StatementBegin
CREATE FUNCTION fin_hourly_rate(price numeric,minutes integer) RETURNS numeric
LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT CASE WHEN minutes=60 THEN price ELSE trim_scale(round(price*60/minutes,8)) END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_lesson_rate_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE r fin_lesson_rates; p fin_policies;
BEGIN
 IF TG_TABLE_NAME='fin_lesson_rates' THEN
  r:=NEW;
 ELSE
  SELECT * INTO STRICT r FROM fin_lesson_rates WHERE id=NEW.rate_id;
  IF NEW.reviewer_id IN (r.creator_id,r.teacher_id) THEN
   RAISE EXCEPTION 'Independent reviewer required' USING ERRCODE='23514';
  END IF;
 END IF;
 PERFORM 1 FROM departments WHERE id=r.department_id FOR UPDATE;
 SELECT * INTO p FROM fin_policies WHERE id=r.policy_id AND department_id=r.department_id AND kind='lesson';
 IF NOT FOUND OR (r.course_label IS NOT NULL AND p.category<>'other') OR r.valid_from<p.valid_from OR r.valid_until>p.valid_until
 OR NOT EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL
    WHERE y.department_id=r.department_id AND y.user_id=r.teacher_id AND y.kind='teacher') THEN
  RAISE EXCEPTION 'Approved lesson policy and teacher payee required' USING ERRCODE='23514';
 END IF;
 IF TG_TABLE_NAME='fin_lesson_rate_reviews' THEN
 IF NEW.decision='approve' THEN
  IF EXISTS(SELECT FROM fin_lesson_rates x JOIN fin_lesson_rate_reviews v ON v.rate_id=x.id AND v.decision='approve'
    JOIN fin_policies xp ON xp.id=x.policy_id WHERE x.department_id=r.department_id AND x.teacher_id=r.teacher_id
    AND xp.category=p.category AND x.course_label IS NOT DISTINCT FROM r.course_label
    AND daterange(x.valid_from,x.valid_until,'[)') && daterange(r.valid_from,r.valid_until,'[)')) THEN
   RAISE EXCEPTION 'Approved personal rate overlaps' USING ERRCODE='23P01';
  END IF;
  IF EXISTS(SELECT FROM fin_claims c JOIN edu_lesson_facts l ON l.id=c.source_id WHERE c.kind='lesson' AND c.department_id=r.department_id AND c.payee_id=r.teacher_id
    AND c.category=p.category AND c.occurred_on>=r.valid_from AND c.occurred_on<r.valid_until
    AND ((r.course_label IS NULL AND NOT EXISTS (
        SELECT FROM fin_lesson_claim_quotes saved JOIN fin_lesson_rates specific ON specific.id=saved.rate_id
        WHERE saved.claim_id=c.id AND specific.course_label IS NOT NULL))
      OR (l.teacher_quote @> '{"manualHours":true}' AND l.entry_category=r.course_label))
    AND (c.policy_id<>r.policy_id OR c.unit_rate<>CASE WHEN l.teacher_quote @> '{"manualHours":true}'
      THEN fin_hourly_rate(r.rate,p.minutes_per_unit) ELSE r.rate END)) THEN
   RAISE EXCEPTION 'Existing claim has a different approved calculation' USING ERRCODE='P0001';
  END IF;
 END IF;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd

-- The exact course name takes precedence over the general 'other' price.
-- Manual entries bill the hours supplied. Older entries retain the original
-- exact-minute formula, including the original non-hourly price basis.
-- +goose StatementBegin
CREATE FUNCTION fin_price_lesson(dept uuid,teacher uuid,cat text,business_day date,duration integer,hours numeric,course text)
RETURNS TABLE(policy_id uuid,rate_id uuid,rate numeric,currency text,version text,units numeric,minutes_per_unit integer,amount numeric,message text)
LANGUAGE sql STABLE AS $$
 WITH eligible AS (
  SELECT EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL
   WHERE y.department_id=dept AND y.user_id=teacher AND y.kind='teacher') ok
 ), matching AS (
  SELECT p.*,r.course_label,r.id personal_id,r.rate personal_rate,r.version personal_version FROM fin_lesson_rates r
  JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id AND v.decision='approve'
  JOIN fin_policies p ON p.id=r.policy_id AND p.department_id=r.department_id AND p.kind='lesson' AND p.category=cat
  WHERE r.department_id=dept AND r.teacher_id=teacher
   AND (r.course_label IS NULL OR (hours IS NOT NULL AND r.course_label=course)) AND business_day>=r.valid_from AND business_day<r.valid_until
   AND business_day>=p.valid_from AND business_day<p.valid_until
 ), personal AS (
  SELECT * FROM matching WHERE course_label IS NOT NULL OR NOT EXISTS(SELECT FROM matching WHERE course_label IS NOT NULL)
 ), candidates AS (
  SELECT p.id,p.personal_id,p.personal_rate,p.currency,p.version||' / '||p.personal_version version,p.minutes_per_unit,p.digits,p.rounding FROM personal p
  UNION ALL
  SELECT p.id,NULL::uuid,p.rate,p.currency,p.version,p.minutes_per_unit,p.digits,p.rounding FROM fin_policies p
  WHERE NOT EXISTS(SELECT FROM personal) AND p.department_id=dept AND p.kind='lesson' AND p.category=cat
   AND business_day>=p.valid_from AND business_day<p.valid_until
 ), chosen AS (SELECT * FROM candidates WHERE (SELECT count(*) FROM candidates)=1)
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_lesson_quote(dept uuid,teacher uuid,cat text,business_day date,duration integer)
RETURNS TABLE(policy_id uuid,rate_id uuid,rate numeric,currency text,version text,units numeric,minutes_per_unit integer,amount numeric,message text)
LANGUAGE sql STABLE AS $$
 SELECT * FROM fin_price_lesson(dept,teacher,cat,business_day,duration,NULL,NULL)
$$;
-- +goose StatementEnd

-- +goose Down
-- Older code would recalculate hand-entered hours from clock minutes and
-- merge distinct course prices. Never silently discard these facts.
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM edu_lesson_facts WHERE proof_password IS NOT NULL OR teacher_quote @> '{"manualHours":true}')
    OR EXISTS(SELECT FROM fin_lesson_rates WHERE course_label IS NOT NULL) THEN
    RAISE EXCEPTION 'Cannot downgrade while manual hours, recording passwords or course rates exist';
 END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_lesson_quote(dept uuid,teacher uuid,cat text,business_day date,duration integer)
RETURNS TABLE(policy_id uuid,rate_id uuid,rate numeric,currency text,version text,units numeric,minutes_per_unit integer,amount numeric,message text)
LANGUAGE sql STABLE AS $$
 WITH eligible AS (
  SELECT EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL
   WHERE y.department_id=dept AND y.user_id=teacher AND y.kind='teacher') ok
 ), personal AS (
  SELECT p.*,r.id personal_id,r.rate personal_rate,r.version personal_version FROM fin_lesson_rates r
  JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id AND v.decision='approve'
  JOIN fin_policies p ON p.id=r.policy_id AND p.department_id=r.department_id AND p.kind='lesson' AND p.category=cat
  WHERE r.department_id=dept AND r.teacher_id=teacher AND business_day>=r.valid_from AND business_day<r.valid_until
   AND business_day>=p.valid_from AND business_day<p.valid_until
 ), candidates AS (
  SELECT p.id,p.personal_id,p.personal_rate,p.currency,p.version||' / '||p.personal_version version,p.minutes_per_unit,p.digits,p.rounding FROM personal p
  UNION ALL
  SELECT p.id,NULL::uuid,p.rate,p.currency,p.version,p.minutes_per_unit,p.digits,p.rounding FROM fin_policies p
  WHERE NOT EXISTS(SELECT FROM personal) AND p.department_id=dept AND p.kind='lesson' AND p.category=cat
   AND business_day>=p.valid_from AND business_day<p.valid_until
 ), chosen AS (SELECT * FROM candidates WHERE (SELECT count(*) FROM candidates)=1)
 SELECT CASE WHEN e.ok THEN p.id END,CASE WHEN e.ok THEN p.personal_id END,
  CASE WHEN e.ok THEN p.personal_rate END,CASE WHEN e.ok THEN p.currency END,CASE WHEN e.ok THEN p.version END,
  div(duration::numeric*100000000,coalesce(p.minutes_per_unit,60))*0.00000001,CASE WHEN e.ok THEN p.minutes_per_unit END,
  CASE WHEN e.ok THEN round(div(duration::numeric*p.personal_rate*power(10::numeric,p.digits)
    + CASE WHEN p.rounding='half_up' THEN p.minutes_per_unit*0.5 ELSE 0 END,p.minutes_per_unit)
    / power(10::numeric,p.digits),p.digits) END,
  CASE WHEN NOT e.ok THEN '尚未配置有效的教师收款关系；可先登记授课，暂不能申报。'
   WHEN p.id IS NULL THEN '业务日未匹配唯一核准的课时费率；可先登记授课，待财务核价后申报。' END
 FROM eligible e LEFT JOIN chosen p ON true
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_lesson_rate_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE r fin_lesson_rates; p fin_policies;
BEGIN
 IF TG_TABLE_NAME='fin_lesson_rates' THEN
  r:=NEW;
 ELSE
  SELECT * INTO STRICT r FROM fin_lesson_rates WHERE id=NEW.rate_id;
  IF NEW.reviewer_id IN (r.creator_id,r.teacher_id) THEN
   RAISE EXCEPTION 'Independent reviewer required' USING ERRCODE='23514';
  END IF;
 END IF;
 PERFORM 1 FROM departments WHERE id=r.department_id FOR UPDATE;
 SELECT * INTO p FROM fin_policies WHERE id=r.policy_id AND department_id=r.department_id AND kind='lesson';
 IF NOT FOUND OR r.valid_from<p.valid_from OR r.valid_until>p.valid_until
 OR NOT EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL
    WHERE y.department_id=r.department_id AND y.user_id=r.teacher_id AND y.kind='teacher') THEN
  RAISE EXCEPTION 'Approved lesson policy and teacher payee required' USING ERRCODE='23514';
 END IF;
 IF TG_TABLE_NAME='fin_lesson_rate_reviews' THEN
 IF NEW.decision='approve' THEN
  IF EXISTS(SELECT FROM fin_lesson_rates x JOIN fin_lesson_rate_reviews v ON v.rate_id=x.id AND v.decision='approve'
    JOIN fin_policies xp ON xp.id=x.policy_id WHERE x.department_id=r.department_id AND x.teacher_id=r.teacher_id
    AND xp.category=p.category AND daterange(x.valid_from,x.valid_until,'[)') && daterange(r.valid_from,r.valid_until,'[)')) THEN
   RAISE EXCEPTION 'Approved personal rate overlaps' USING ERRCODE='23P01';
  END IF;
  IF EXISTS(SELECT FROM fin_claims c WHERE c.kind='lesson' AND c.department_id=r.department_id AND c.payee_id=r.teacher_id
    AND c.category=p.category AND c.occurred_on>=r.valid_from AND c.occurred_on<r.valid_until
    AND (c.policy_id<>r.policy_id OR c.unit_rate<>r.rate)) THEN
   RAISE EXCEPTION 'Existing claim has a different approved calculation' USING ERRCODE='P0001';
  END IF;
 END IF;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
DROP FUNCTION fin_price_lesson(uuid,uuid,text,date,integer,numeric,text);
DROP FUNCTION fin_hourly_rate(numeric,integer);
ALTER TABLE fin_lesson_rates DROP COLUMN course_label;
ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_manual_hours, DROP CONSTRAINT lesson_password_link, DROP COLUMN proof_password;
