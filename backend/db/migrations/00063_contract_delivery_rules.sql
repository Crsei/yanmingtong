-- +goose Up
-- The three built-ins are defaults. A department publishes a new immutable
-- version, never modifies the built-in or another department's copy.
CREATE TABLE acq_delivery_templates (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 department_id uuid REFERENCES departments,
 track text NOT NULL CHECK(track IN ('设计','文科','理工')),
 name text NOT NULL CHECK(length(btrim(name)) BETWEEN 1 AND 80),
 version bigint NOT NULL CHECK(version>0),
 project_only boolean NOT NULL DEFAULT false,
 terms jsonb NOT NULL CHECK(jsonb_typeof(terms->'items')='array'),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE NULLS NOT DISTINCT(department_id,track,version)
);

CREATE TABLE acq_contract_specs (
 lead_id uuid PRIMARY KEY REFERENCES acq_contracts(lead_id),
 template_id uuid NOT NULL REFERENCES acq_delivery_templates,
 terms jsonb NOT NULL CHECK(jsonb_typeof(terms->'items')='array')
);
-- Ordinals link the immutable contract items to independently assigned services.
-- No contract or settlement money is copied into teaching tables.
ALTER TABLE acq_deliveries ADD CONSTRAINT acq_delivery_for_plan UNIQUE(lead_id,id);
CREATE TABLE acq_priced_tasks (
 delivery_id uuid PRIMARY KEY REFERENCES edu_services(id),
 lead_id uuid NOT NULL REFERENCES acq_contract_specs(lead_id),
 item_no integer NOT NULL CHECK(item_no>=0),
 task_no integer NOT NULL CHECK(task_no>=0),
 FOREIGN KEY(lead_id,delivery_id) REFERENCES acq_deliveries(lead_id,id),
 UNIQUE(lead_id,item_no,task_no)
);
CREATE TABLE fin_delivery_prices (
 delivery_id uuid NOT NULL REFERENCES acq_priced_tasks,
 revision bigint NOT NULL CHECK(revision>0),
 teacher_binding_id uuid NOT NULL REFERENCES role_bindings,
 method text NOT NULL CHECK(method IN ('hourly','project')),
 price fin_money, approval_ref text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(delivery_id,revision),
 CHECK((method='hourly' AND price IS NULL) OR (method='project' AND price IS NOT NULL AND price>0))
);
CREATE TABLE fin_delivery_budgets (
 delivery_id uuid PRIMARY KEY, revision bigint NOT NULL,
 budget_id uuid NOT NULL UNIQUE REFERENCES fin_budgets,
 FOREIGN KEY(delivery_id,revision) REFERENCES fin_delivery_prices
);
CREATE TRIGGER delivery_template_history BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_delivery_templates FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER contract_terms_history BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_contract_specs FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER contract_task_history BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_priced_tasks FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER delivery_price_history BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_delivery_prices FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER delivery_budget_history BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_delivery_budgets FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

CREATE VIEW acq_signed_templates AS
 SELECT s.lead_id,jsonb_build_object('id',t.id,'name',t.name,'track',t.track,'version',t.version,
  'projectOnly',t.project_only,'terms',s.terms) AS snapshot
 FROM acq_contract_specs s JOIN acq_delivery_templates t ON t.id=s.template_id;

CREATE VIEW fin_delivery_methods AS
 SELECT m.delivery_id, t.project_only,
 CASE WHEN t.project_only OR b.budget_id IS NOT NULL OR p.method='project' THEN 'project' ELSE 'hourly' END AS method,
 p.revision,p.teacher_binding_id,p.price,p.approval_ref,b.budget_id
 FROM acq_priced_tasks m JOIN acq_contract_specs c USING(lead_id)
 JOIN acq_delivery_templates t ON t.id=c.template_id
 LEFT JOIN LATERAL (SELECT * FROM fin_delivery_prices f WHERE f.delivery_id=m.delivery_id ORDER BY revision DESC LIMIT 1) p ON true
 LEFT JOIN fin_delivery_budgets b ON b.delivery_id=m.delivery_id;

-- +goose StatementBegin
CREATE FUNCTION fin_guard_project_lesson() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM 1 FROM edu_services WHERE id=NEW.delivery_id FOR SHARE;
 IF EXISTS(SELECT FROM fin_delivery_methods WHERE delivery_id=NEW.delivery_id AND method='project') THEN
  RAISE EXCEPTION 'Project delivery cannot accrue lesson charges' USING ERRCODE='23514',CONSTRAINT='project_not_lesson';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER guard_project_lesson BEFORE INSERT ON edu_lesson_facts FOR EACH ROW EXECUTE FUNCTION fin_guard_project_lesson();

INSERT INTO acq_delivery_templates(track,name,version,project_only,terms) VALUES
('设计','作品集与升学辅导',1,false,'{
 "paymentTerms":"签约后 3 日内付 60%，余款 40% 于签约后 3 个月内支付。尾款核对作品集开题定稿及论文选题、写作框架定稿，未达成时按合同核对顺延。",
 "refund":{"termination":"中途终止时，已完成项按合同分项金额，未完成项按已确认课时扣费。每课时含 45 分钟授课与 15 分钟讨论，通知及闲聊不计。核对 72 小时课时异议期及更正证据。依据第 5.1、5.2、5.4 条核对解除协议及 7 个工作日退费期限。","hourlyDeduction":"1000","outcome":"辅导期满且授课完成后，非学员原因导致作品集或论文未达约定最低成果，按适用项目合同价退费，该项不重复扣课时。按第 5.3 条及附件二核对责任和证据。首次拒稿可继续修改转投，最终核对大四（五年制为大五）上学期 11 月 1 日的成果。","tiers":[]},
 "items":[
  {"title":"个人作品集辅导","amount":"24000","gift":false,"tasks":[
   {"category":"作品集","name":"完整作品 1","quantity":1,"unit":"件","acceptance":"完成专业相关的完整作品，收入作品集。"},
   {"category":"作品集","name":"完整作品 2","quantity":1,"unit":"件","acceptance":"完成专业相关的完整作品，收入作品集。"},
   {"category":"作品集","name":"完整作品 3","quantity":1,"unit":"件","acceptance":"完成专业相关的完整作品，收入作品集。"},
   {"category":"作品集","name":"小作品 1","quantity":1,"unit":"件","acceptance":"完成小作品并在作品集中展示。"},
   {"category":"作品集","name":"小作品 2","quantity":1,"unit":"件","acceptance":"完成小作品并在作品集中展示。"}]},
  {"title":"论文撰写辅导","amount":"8000","gift":false,"tasks":[{"category":"论文","name":"一作会议论文","quantity":1,"unit":"篇","acceptance":"第一作者录用，符合 IEEE／ACM 出版的 EI 会议或清华、同济、上海交大认定的 A 类会议等合同要求。保留录用证明。"}]},
  {"title":"专利软著辅导","amount":"0","gift":true,"tasks":[{"category":"软著","name":"软件著作权申请","quantity":1,"unit":"项","acceptance":"申请与专业相关的软件著作权，提交申请记录。"}]},
  {"title":"竞赛辅导","amount":"1000","gift":false,"tasks":[{"category":"竞赛","name":"竞赛展板辅导","quantity":4,"unit":"块","acceptance":"完成 1 主、3 附展板的指导和修改建议，按辅导范围验收，不以获奖为条件。"}]},
  {"title":"文书材料与面试辅导","amount":"7000","gift":false,"tasks":[
   {"category":"文书","name":"申请材料与成果集","quantity":1,"unit":"套","acceptance":"核对简历、本人陈述、专家推荐信、研究计划、面试 PPT 和定制论文专利集。"},
   {"category":"面试","name":"模拟面试与申请指导","quantity":1,"unit":"项","acceptance":"投递前不限次数及院校的模拟面试、资源链接、套辞指导，进入面试后全程陪同指导。"}]}
 ]}'::jsonb),
('文科','法学专项与履历提升',1,false,'{
 "paymentTerms":"签约后 3 日内首付 40,000 元，余款 39,800 元。请按本次合同核对尾款日期和金额。",
 "refund":{"termination":"学员书面申请提前解除，已付款且升学结果未公布，符合第 4.2.4 条的已发生服务及支出条件时，按实付总项目费用计算违约金，另核对已发生服务、课时或成果，避免重复扣费。","terminationPercent":"20","outcome":"按第 4.2 条核对顶级院校范围（含五院四系、C9、中山大学等）、本校推免资格及录取证明。核查拒绝录取、复试缺席及例外，逐条排除第 4.2.5 条情形。符合条件时按已付服务总费用选择一个档位，不叠加。","tiers":[{"condition":"未获约定顶级院校，获其他 985 录取","percent":"5"},{"condition":"未获 985，获 211 录取","percent":"10"},{"condition":"未获 211 及以上院校录取","percent":"20"}]},
 "items":[
  {"title":"论文撰写辅导","amount":"10000","gift":false,"tasks":[
   {"category":"论文","name":"一作论文 1","quantity":1,"unit":"篇","acceptance":"第一作者录用专业领域 EI 会议或中文核心期刊论文，核对录用证明。两篇合计加分目标 20 分。"},
   {"category":"论文","name":"一作论文 2","quantity":1,"unit":"篇","acceptance":"第一作者录用专业领域 EI 会议或中文核心期刊论文，核对录用证明。两篇合计加分目标 20 分。"}]},
  {"title":"专利成果课","amount":"5000","gift":false,"tasks":[
   {"category":"专利","name":"发明专利 1","quantity":1,"unit":"项","acceptance":"专业相关发明专利达到公开阶段，核对公开记录。两项合计加分目标 20 分。"},
   {"category":"专利","name":"发明专利 2","quantity":1,"unit":"项","acceptance":"专业相关发明专利达到公开阶段，核对公开记录。两项合计加分目标 20 分。"}]},
  {"title":"竞赛奖项","amount":"16800","gift":false,"tasks":[{"category":"竞赛","name":"竞赛奖项累计加分","quantity":60,"unit":"分","acceptance":"核对教育部学科竞赛一级、二级、特级奖项及广东工业大学保研加分认定材料，累计达到 60 分。"}]},
  {"title":"文书材料专项课","amount":"3000","gift":false,"tasks":[{"category":"文书","name":"文书材料包","quantity":1,"unit":"套","acceptance":"简历、本人陈述、专家推荐信模板、个人材料与面试 PPT 齐备。"}]},
  {"title":"实习资源链接","amount":"16000","gift":false,"tasks":[{"category":"实习","name":"科研或企业实习","quantity":1,"unit":"段","acceptance":"落实一段第 4.2.1 条约定的顶级院校科研实习或注册资本为 1,000 万元的企业实习经历。"}]},
  {"title":"学习能力综合提升","amount":"11000","gift":false,"tasks":[{"category":"绩点辅导","name":"学习能力提升课程","quantity":1,"unit":"项","acceptance":"完成基础公共课、期末冲刺、前后期绩点提升等约定辅导。"}]},
  {"title":"学习计划定制","amount":"4000","gift":false,"tasks":[{"category":"学习规划","name":"学习计划与督学","quantity":1,"unit":"项","acceptance":"核对院校情况讲解、月度计划、推免先导课、政策分析、定位及分流规划，保留全程督学、24 小时在线答疑及伴学跟进记录。"}]},
  {"title":"科研项目辅导","amount":"3000","gift":false,"tasks":[{"category":"科研","name":"科研项目申报（含大创）","quantity":1,"unit":"套","acceptance":"完成项目申报材料并提供不限次申报全流程一对一辅导。"}]},
  {"title":"大三申请指导","amount":"4000","gift":false,"tasks":[{"category":"申请指导","name":"大三申请规划","quantity":1,"unit":"项","acceptance":"大三定制化不限次数院校方案及预推免面试全流程一对一辅导。"}]},
  {"title":"夏令营与预推免专项","amount":"5000","gift":false,"tasks":[{"category":"面试","name":"夏令营、预推免面试及院校规划","quantity":1,"unit":"项","acceptance":"提供不限次院校方案定制、预推免面试全流程辅导和导师链接。"}]},
  {"title":"英语口语辅导","amount":"2000","gift":false,"tasks":[{"category":"英语口语","name":"口语专项","quantity":1,"unit":"项","acceptance":"提供不限次数的英语口语全流程一对一辅导及导师链接。"}]}
 ]}'::jsonb),
('理工','发明专利初稿交付',1,true,'{
 "paymentTerms":"签约后 3 日内一次付清，收款后开始制作。仅交付成果，不安排授课。",
 "refund":{"termination":"委托方提前终止时，按已开展的撰写工作与已形成的阶段成果协商结算。约定初稿已交付后按合同核对。","outcome":"因服务方原因逾期未交付，书面催告后 3 个工作日仍未交付的，依约解除后 5 个工作日内退还已收服务费。不得以未受理、未授权或未采用初稿作为退费条件。","tiers":[]},
 "items":[{"title":"发明专利申请文件初稿","amount":"3000","gift":false,"tasks":[{"category":"专利","name":"中文发明专利初稿","quantity":1,"unit":"份","time":"23:59","acceptance":"通过双方确认的电子渠道发送文件或可访问的下载链接。交付可正常打开、符合约定技术主题的可编辑 Word（.docx）文档，含说明书、权利要求书和摘要等主要内容。收稿后 3 个工作日内核对，原范围内一次合理补充或修正。无需正式申请、受理或授权。"}]}]}'::jsonb);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM acq_contract_specs) OR EXISTS(SELECT FROM acq_delivery_templates WHERE department_id IS NOT NULL)
 THEN RAISE EXCEPTION 'Contract rule history exists. Restore a coordinated backup to downgrade.'; END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER guard_project_lesson ON edu_lesson_facts;
DROP FUNCTION fin_guard_project_lesson();
DROP VIEW fin_delivery_methods,acq_signed_templates;
DROP TABLE fin_delivery_budgets,fin_delivery_prices,acq_priced_tasks,acq_contract_specs,acq_delivery_templates;
ALTER TABLE acq_deliveries DROP CONSTRAINT acq_delivery_for_plan;
