-- +goose Up
-- Personal rates are immutable proposals, independently approved against an
-- existing departmental lesson policy. Date intervals are half-open.
CREATE TABLE fin_lesson_rates (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), department_id uuid NOT NULL REFERENCES departments,
 teacher_id uuid NOT NULL REFERENCES users, policy_id uuid NOT NULL REFERENCES fin_policies,
 version text NOT NULL CHECK(length(btrim(version)) BETWEEN 1 AND 120),
 valid_from date NOT NULL, valid_until date NOT NULL CHECK(valid_until>valid_from),
 rate numeric NOT NULL CHECK(rate>0 AND rate<1e18 AND scale(rate)<=8),
 approval_ref text NOT NULL CHECK(length(btrim(approval_ref)) BETWEEN 1 AND 256),
 creator_id uuid NOT NULL REFERENCES users, creator_binding_id uuid NOT NULL REFERENCES role_bindings,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(department_id,teacher_id,version)
);
CREATE TABLE fin_lesson_rate_reviews (
 rate_id uuid PRIMARY KEY REFERENCES fin_lesson_rates, decision text NOT NULL CHECK(decision IN ('approve','reject')),
 reviewer_id uuid NOT NULL REFERENCES users, reviewer_binding_id uuid NOT NULL REFERENCES role_bindings,
 reason text NOT NULL CHECK(length(btrim(reason)) BETWEEN 1 AND 2048), created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE fin_lesson_claim_quotes (
 claim_id uuid PRIMARY KEY REFERENCES fin_claims, rate_id uuid REFERENCES fin_lesson_rates,
 version text NOT NULL, units numeric NOT NULL CHECK(units>0), amount fin_money NOT NULL CHECK(amount>0)
);
-- +goose StatementBegin
CREATE FUNCTION fin_lesson_rate_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER fin_lesson_rate_validate BEFORE INSERT ON fin_lesson_rates FOR EACH ROW EXECUTE FUNCTION fin_lesson_rate_guard();
CREATE TRIGGER fin_lesson_rate_review_validate BEFORE INSERT ON fin_lesson_rate_reviews FOR EACH ROW EXECUTE FUNCTION fin_lesson_rate_guard();
CREATE TRIGGER fin_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_lesson_rates FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER fin_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_lesson_rate_reviews FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER fin_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_lesson_claim_quotes FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
-- No lesson snapshot columns are referenced here: they are added by 00037.
-- Money uses the exact minute ratio; the displayed quantity is truncated to
-- eight decimals and must never become the input to a full-lesson calculation.
-- +goose StatementBegin
CREATE FUNCTION fin_lesson_quote(dept uuid,teacher uuid,cat text,business_day date,duration integer)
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

-- +goose Down
DROP FUNCTION fin_lesson_quote(uuid,uuid,text,date,integer);
DROP TABLE fin_lesson_claim_quotes,fin_lesson_rate_reviews,fin_lesson_rates;
DROP FUNCTION fin_lesson_rate_guard();
