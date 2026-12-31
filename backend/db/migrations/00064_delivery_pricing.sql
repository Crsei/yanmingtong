-- +goose Up
-- Keep the literal codes of previously approved records for audits.
CREATE FUNCTION fin_track(v text) RETURNS text LANGUAGE sql IMMUTABLE STRICT AS
'SELECT CASE v WHEN ''设计'' THEN ''design'' WHEN ''理工'' THEN ''engineering'' WHEN ''文科'' THEN ''humanities'' WHEN ''management'' THEN ''humanities'' ELSE v END';

-- Labels are user data. A custom label must not alias an internal payroll key.
-- +goose StatementBegin
CREATE FUNCTION fin_delivery_key(label text) RETURNS text LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT CASE btrim(label)
  WHEN '论文' THEN 'paper' WHEN '专利' THEN 'patent' WHEN '竞赛' THEN 'competition'
  WHEN '作品集' THEN 'portfolio' WHEN '设计软件' THEN 'design_software'
  WHEN '绩点辅导' THEN 'gpa' WHEN '其他' THEN 'other'
  ELSE 'delivery:' || btrim(label) END
$$;
-- +goose StatementEnd

-- Resolve one template per department and specialty, including the built-in
-- until that department publishes an override. No duplicate price list.
CREATE VIEW fin_template_categories AS
 WITH effective AS (
  SELECT DISTINCT ON (d.id,t.track) d.id department_id,t.track,t.terms
  FROM departments d JOIN acq_delivery_templates t ON t.department_id IS NULL OR t.department_id=d.id
  ORDER BY d.id,t.track,t.version DESC
 )
 SELECT DISTINCT e.department_id,fin_track(e.track) track,fin_delivery_key(task->>'category') category,task->>'category' label
 FROM effective e CROSS JOIN LATERAL jsonb_array_elements(e.terms->'items') item
 CROSS JOIN LATERAL jsonb_array_elements(item->'tasks') task;

-- Contract scope remains stable after a template is replaced. Manual tasks
-- use the professional track on the student's plan when configured.
CREATE VIEW fin_task_categories AS
 SELECT e.id delivery_id,p.department_id,fin_track(coalesce(t.track,h.track)) track,
  k.label,fin_delivery_key(k.label) category,coalesce(t.project_only,false) project_only,
  m.delivery_id IS NOT NULL templated
 FROM edu_services e JOIN edu_plans p USING(lead_id)
 LEFT JOIN edu_major_heads h ON h.major_id=p.major_id AND h.department_id=p.department_id
 LEFT JOIN acq_deliveries o ON o.id=e.id
 LEFT JOIN acq_priced_tasks m ON m.delivery_id=e.id
 LEFT JOIN acq_contract_specs c ON c.lead_id=m.lead_id
 LEFT JOIN acq_delivery_templates t ON t.id=c.template_id
 CROSS JOIN LATERAL (SELECT coalesce(nullif(o.category,''),CASE e.kind
   WHEN 'portfolio' THEN '作品集' WHEN 'paper' THEN '论文' WHEN 'competition' THEN '竞赛'
   WHEN 'patent' THEN '专利' WHEN 'writing' THEN '文书' WHEN 'interview' THEN '面试' ELSE '其他' END) label) k;

CREATE VIEW fin_department_categories AS
 SELECT department_id,track,category,label FROM fin_template_categories
 UNION
 SELECT department_id,track,category,label FROM fin_task_categories WHERE track IS NOT NULL;

ALTER TABLE fin_policies DROP CONSTRAINT fin_policies_check3,
 DROP CONSTRAINT fin_policies_department_id_kind_category_version_key,
 ADD CONSTRAINT lesson_policy_direction CHECK (kind<>'lesson' OR
 (track IN ('design','engineering','humanities') AND
 (category IN ('paper','patent','competition','other','portfolio','design_software','gpa')
  OR (left(category,9)='delivery:' AND length(category) BETWEEN 10 AND 49)))) NOT VALID;
CREATE UNIQUE INDEX fin_version_per_direction ON fin_policies
 (department_id,kind,category,version,(CASE WHEN kind='lesson' THEN fin_track(track) ELSE '' END));

ALTER TABLE fin_delivery_prices DROP CONSTRAINT fin_delivery_prices_delivery_id_fkey,
 ADD FOREIGN KEY (delivery_id) REFERENCES edu_services(id);
CREATE OR REPLACE VIEW fin_delivery_methods AS
 SELECT m.delivery_id,m.project_only,
 CASE WHEN m.project_only OR b.budget_id IS NOT NULL OR p.method='project' THEN 'project' ELSE 'hourly' END AS method,
 p.revision,p.teacher_binding_id,p.price,p.approval_ref,b.budget_id
 FROM fin_task_categories m
 LEFT JOIN LATERAL (SELECT * FROM fin_delivery_prices f WHERE f.delivery_id=m.delivery_id ORDER BY revision DESC LIMIT 1) p ON true
 LEFT JOIN fin_delivery_budgets b ON b.delivery_id=m.delivery_id;

-- A director may quote one assigned delivery. Existing teacher-wide rates
-- remain valid and use the same independent review and claim snapshots.
ALTER TABLE fin_lesson_rates
 ADD COLUMN delivery_id uuid,
 ADD COLUMN delivery_revision bigint,
 ADD FOREIGN KEY (delivery_id,delivery_revision) REFERENCES fin_delivery_prices MATCH FULL,
 ADD UNIQUE(delivery_id,delivery_revision);

ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_entry_source,
    ADD CONSTRAINT lesson_entry_source CHECK (
        num_nonnulls(entry_binding_id,recorded_by_teacher)<=1
        AND (recorded_by_teacher IS NOT NULL)=(teacher_quote IS NOT NULL)
        AND (teacher_note IS NULL OR (recorded_by_teacher IS NOT NULL AND length(teacher_note)<=512))
        AND (entry_binding_id IS NOT NULL OR (entry_hourly_rate IS NULL AND entry_fee IS NULL))
        AND (entry_fee IS NULL OR entry_fee>=0)
        AND (entry_hourly_rate IS NULL OR (entry_hourly_rate>0 AND (minutes IS NULL OR
            (entry_fee IS NOT NULL AND entry_fee=round(entry_hourly_rate*minutes/60,2)))))
        AND ((minutes IS NOT NULL AND units IS NOT NULL) OR (entry_binding_id IS NOT NULL
            AND minutes IS NULL AND units IS NULL AND started_at IS NULL AND ended_at IS NULL))
        AND ((entry_binding_id IS NULL AND recorded_by_teacher IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
                AND started_at IS NOT NULL AND ended_at IS NOT NULL)
            OR (num_nonnulls(entry_binding_id,recorded_by_teacher)=1 AND entry_category IS NOT NULL
                AND length(btrim(entry_category)) BETWEEN 1 AND 40
                AND (attendance_file_id IS NULL OR attendance_file_id IS DISTINCT FROM proof_file_id)
                AND ((started_at IS NULL AND ended_at IS NULL) OR
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at>started_at
                     AND ended_at-started_at<=interval '24 hours'
                     AND date_trunc('minute',ended_at)=ended_at)))));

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
 IF r.delivery_id IS NOT NULL AND (TG_TABLE_NAME='fin_lesson_rates' OR to_jsonb(NEW)->>'decision'='approve') THEN
  IF NOT EXISTS(
   SELECT FROM fin_delivery_prices dp JOIN edu_delivery_scope d ON d.id=dp.delivery_id
   JOIN edu_services locked ON locked.id=d.id AND locked.teacher_binding_id=dp.teacher_binding_id
   JOIN fin_task_categories k ON k.delivery_id=d.id
   WHERE dp.delivery_id=r.delivery_id AND dp.revision=r.delivery_revision AND dp.method='hourly'
     AND d.department_id=r.department_id AND d.teacher_id=r.teacher_id AND d.teacher_binding_id=dp.teacher_binding_id
     AND (k.track IS NULL OR k.track=fin_track(p.track)) AND k.category=p.category AND NOT k.project_only
     AND NOT EXISTS(SELECT FROM fin_delivery_prices n WHERE n.delivery_id=d.id AND n.revision>dp.revision)
     AND NOT EXISTS(SELECT FROM fin_delivery_budgets b WHERE b.delivery_id=d.id)
   FOR SHARE OF locked
  ) THEN RAISE EXCEPTION 'Assignment or pricing method changed' USING ERRCODE='23514'; END IF;
 END IF;
 IF TG_TABLE_NAME='fin_lesson_rate_reviews' THEN
 IF NEW.decision='approve' THEN
  IF EXISTS(SELECT FROM fin_lesson_rates x JOIN fin_lesson_rate_reviews v ON v.rate_id=x.id AND v.decision='approve'
    JOIN fin_policies xp ON xp.id=x.policy_id WHERE x.department_id=r.department_id AND x.teacher_id=r.teacher_id
    AND xp.category=p.category AND (r.delivery_id IS NOT NULL OR fin_track(xp.track)=fin_track(p.track))
    AND x.delivery_id IS NOT DISTINCT FROM r.delivery_id AND x.course_label IS NOT DISTINCT FROM r.course_label
    AND daterange(x.valid_from,x.valid_until,'[)') && daterange(r.valid_from,r.valid_until,'[)')) THEN
   RAISE EXCEPTION 'Approved personal rate overlaps' USING ERRCODE='23P01';
  END IF;
  IF EXISTS(SELECT FROM fin_claims c JOIN edu_lesson_facts l ON l.id=c.source_id WHERE c.kind='lesson' AND c.department_id=r.department_id AND c.payee_id=r.teacher_id
    AND c.policy_id=p.id AND (r.delivery_id IS NULL OR r.delivery_id=l.delivery_id)
    AND c.occurred_on>=r.valid_from AND c.occurred_on<r.valid_until
    AND ((r.course_label IS NULL AND NOT EXISTS (
        SELECT FROM fin_lesson_claim_quotes saved JOIN fin_lesson_rates specific ON specific.id=saved.rate_id
        WHERE saved.claim_id=c.id AND (specific.course_label IS NOT NULL OR (r.delivery_id IS NULL AND specific.delivery_id IS NOT NULL))))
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

-- +goose StatementBegin
CREATE FUNCTION fin_price_delivery_lesson(task uuid,dept uuid,teacher uuid,cat text,business_day date,duration integer,hours numeric,course text)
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_price_lesson(dept uuid,teacher uuid,cat text,business_day date,duration integer,hours numeric,course text)
RETURNS TABLE(policy_id uuid,rate_id uuid,rate numeric,currency text,version text,units numeric,minutes_per_unit integer,amount numeric,message text)
LANGUAGE sql STABLE AS $$
 SELECT * FROM fin_price_delivery_lesson(NULL,dept,teacher,cat,business_day,duration,hours,course)
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM fin_lesson_rates WHERE delivery_id IS NOT NULL)
 OR EXISTS(SELECT FROM fin_policies WHERE kind='lesson' AND (track='humanities' OR left(category,9)='delivery:'))
 OR EXISTS(SELECT FROM fin_delivery_prices p WHERE NOT EXISTS(SELECT FROM acq_priced_tasks a WHERE a.delivery_id=p.delivery_id))
 THEN RAISE EXCEPTION 'Delivery pricing is in use. Restore a coordinated backup to downgrade.'; END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fin_price_lesson(dept uuid,teacher uuid,cat text,business_day date,duration integer,hours numeric,course text)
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

DROP FUNCTION fin_price_delivery_lesson(uuid,uuid,uuid,text,date,integer,numeric,text);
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

ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_entry_source,
    ADD CONSTRAINT lesson_entry_source CHECK (
        num_nonnulls(entry_binding_id,recorded_by_teacher)<=1
        AND (recorded_by_teacher IS NOT NULL)=(teacher_quote IS NOT NULL)
        AND (teacher_note IS NULL OR (recorded_by_teacher IS NOT NULL AND length(teacher_note)<=512))
        AND (entry_binding_id IS NOT NULL OR (entry_hourly_rate IS NULL AND entry_fee IS NULL))
        AND (entry_fee IS NULL OR entry_fee>=0)
        AND (entry_hourly_rate IS NULL OR (entry_hourly_rate>0 AND (minutes IS NULL OR
            (entry_fee IS NOT NULL AND entry_fee=round(entry_hourly_rate*minutes/60,2)))))
        AND ((minutes IS NOT NULL AND units IS NOT NULL) OR (entry_binding_id IS NOT NULL
            AND minutes IS NULL AND units IS NULL AND started_at IS NULL AND ended_at IS NULL))
        AND ((entry_binding_id IS NULL AND recorded_by_teacher IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
                AND started_at IS NOT NULL AND ended_at IS NOT NULL)
            OR (num_nonnulls(entry_binding_id,recorded_by_teacher)=1 AND entry_category IS NOT NULL
                AND length(btrim(entry_category)) BETWEEN 1 AND 32
                AND (attendance_file_id IS NULL OR attendance_file_id IS DISTINCT FROM proof_file_id)
                AND ((started_at IS NULL AND ended_at IS NULL) OR
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at>started_at
                     AND ended_at-started_at<=interval '24 hours'
                     AND date_trunc('minute',ended_at)=ended_at)))));

ALTER TABLE fin_lesson_rates DROP COLUMN delivery_id, DROP COLUMN delivery_revision;
CREATE OR REPLACE VIEW fin_delivery_methods AS
 SELECT m.delivery_id, t.project_only,
 CASE WHEN t.project_only OR b.budget_id IS NOT NULL OR p.method='project' THEN 'project' ELSE 'hourly' END AS method,
 p.revision,p.teacher_binding_id,p.price,p.approval_ref,b.budget_id
 FROM acq_priced_tasks m JOIN acq_contract_specs c USING(lead_id)
 JOIN acq_delivery_templates t ON t.id=c.template_id
 LEFT JOIN LATERAL (SELECT * FROM fin_delivery_prices f WHERE f.delivery_id=m.delivery_id ORDER BY revision DESC LIMIT 1) p ON true
 LEFT JOIN fin_delivery_budgets b ON b.delivery_id=m.delivery_id;

ALTER TABLE fin_delivery_prices DROP CONSTRAINT fin_delivery_prices_delivery_id_fkey,
 ADD FOREIGN KEY (delivery_id) REFERENCES acq_priced_tasks(delivery_id);
DROP INDEX fin_version_per_direction;
ALTER TABLE fin_policies DROP CONSTRAINT lesson_policy_direction,
 ADD UNIQUE (department_id,kind,category,version),
 ADD CONSTRAINT fin_policies_check3 CHECK (kind<>'lesson' OR (track IN ('design','engineering','management') AND
 (category IN ('paper','patent','competition','other') OR (track='design' AND category IN ('portfolio','design_software'))
 OR (track IN ('engineering','management') AND category='gpa'))));
DROP VIEW fin_department_categories, fin_template_categories, fin_task_categories;
DROP FUNCTION fin_delivery_key(text),fin_track(text);
