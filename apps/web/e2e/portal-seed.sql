-- Disposable PostgreSQL only, before Playwright. No contracts, receipts, reviews,
-- publications, payments or student projections are manufactured by this seed.
BEGIN;
SELECT id AS dept FROM departments WHERE code = 'E2EA' \gset
SELECT id AS teacher, user_id AS payee FROM role_bindings WHERE department_id = :'dept' AND role = 'teacher' \gset
CALL edu_publish_policy(:'dept',1,'portal synthetic department','UTC',3,false,
    ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null');
CALL edu_set_teacher_eligibility(:'teacher','paper',true,'portal synthetic department');
CALL edu_set_teacher_eligibility(:'teacher','patent',true,'portal synthetic department');
CALL edu_set_teacher_eligibility(:'teacher','competition',true,'portal synthetic department');
CALL edu_set_teacher_eligibility(:'teacher','portfolio',true,'portal synthetic department');
INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES (:'dept',:'payee','teacher','portal synthetic department');
INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month)
VALUES (:'dept','lesson','paper','engineering','portal','portal synthetic department',CURRENT_DATE-31,CURRENT_DATE+31,'CNY',80,60,2,'half_up',true,true);

-- Approved sources only. Claims, independent reviews and settlement are entered in the browser.
SELECT user_id AS staff FROM role_bindings WHERE department_id=:'dept' AND role='advisor' \gset
SELECT user_id AS vendor FROM role_bindings WHERE department_id=:'dept' AND role='director' \gset
INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES
    (:'dept',:'staff','fixed','portal synthetic department'),(:'dept',:'vendor','vendor','portal synthetic department');
INSERT INTO fin_books(department_id,name) VALUES(:'dept','教学支出') RETURNING id AS teaching_book \gset
INSERT INTO fin_budgets(department_id,kind,category,payee_id,book_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail)
SELECT :'dept',kind,category,payee::uuid,:'teaching_book','out',CURRENT_DATE,'CNY',amount,'browser-'||kind,'isolated portal approval',detail
FROM (VALUES
    ('fixed','personnel',:'staff',4800,'教务组固定劳务工资'),
    ('extra','operations',:'staff',200,'招生宣讲现场支持'),
    ('expense','department_public',:'vendor',60,'教学资料印制'),
    ('project','paper',:'payee',600,'论文专项指导'),
    ('labor','consulting',:'payee',300,'讲座答疑')
) AS x(kind,category,payee,amount,detail);
INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,digits,rounding,allow_partial,allow_cross_month)
SELECT :'dept',kind,category,'engineering','portal','isolated portal approval',CURRENT_DATE-31,CURRENT_DATE+31,'CNY',2,'half_up',true,false
FROM (SELECT kind,category FROM fin_budgets WHERE department_id=:'dept' UNION SELECT 'frontend','sales') AS x;
INSERT INTO fin_dividend_grants(slot,user_id,department_id,approval_ref)
SELECT 'engineering',user_id,department_id,'isolated named grant' FROM role_bindings WHERE department_id=:'dept' AND role='director';
INSERT INTO fin_dividends(department_id,currency,amount,evidence_ref,approval_ref)
VALUES (:'dept','CNY',27.50,'PORTAL-DIV-001','isolated named grant');

-- An unpublished input for the editorial UI, not an assertion that an external
-- crawler/classifier ran. No outside network or live payment credentials.
INSERT INTO pub_resources(kind) VALUES('material') RETURNING id AS resource \gset
INSERT INTO pub_sources(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,enabled,next_run)
VALUES (:'resource',:'dept','https://portal-source.invalid/sample','test input',86400,3600,true,now()+interval '1 year') RETURNING id AS source \gset
INSERT INTO pub_batches(source_id,url,policy_ref,finished_at,status,detail)
VALUES (:'source','https://portal-source.invalid/sample','test input',now(),'collected','offline input fixture') RETURNING id AS batch \gset
INSERT INTO pub_candidates(source_id,batch_id,version,fingerprint,body,classifier,title,topic,school)
VALUES (:'source',:'batch',1,sha256(convert_to('隔离候选正文：资料仅供本次验收','UTF8')),'隔离候选正文：资料仅供本次验收','offline input fixture','隔离验收资料候选','学习规划','示例院校');
INSERT INTO pub_offers(product,version,title,amount,currency,duration_seconds,refund_policy,approval_ref,available,resources)
VALUES ('portal-reading',1,'验收资料通行证',1700,'usd',7200,'revoke_any','test input',true,ARRAY[:'resource'::uuid]);
INSERT INTO pub_resources(kind) VALUES('summer_camp') RETURNING id AS camp \gset
INSERT INTO pub_sources(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,enabled,next_run)
VALUES (:'camp',:'dept','https://portal-source.invalid/camp','test input',86400,3600,true,now()+interval '1 year') RETURNING id AS camp_source \gset
INSERT INTO pub_batches(source_id,url,policy_ref,finished_at,status,detail)
VALUES (:'camp_source','https://portal-source.invalid/camp','test input',now(),'collected','offline input fixture') RETURNING id AS camp_batch \gset
INSERT INTO pub_candidates(source_id,batch_id,version,fingerprint,body,classifier,title,topic,school,deadline)
VALUES (:'camp_source',:'camp_batch',1,sha256(convert_to('合成夏令营通知','UTF8')),'合成夏令营通知','offline input fixture','隔离夏令营候选','工科','示例院校',now()+interval '14 days');
COMMIT;
