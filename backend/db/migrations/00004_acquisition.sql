-- +goose Up
CREATE TABLE acq_promotions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments(id),
    blogger_id uuid NOT NULL REFERENCES users(id),
    platform text NOT NULL,
    account text NOT NULL,
    url text NOT NULL,
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (department_id, blogger_id, id)
);
CREATE TABLE acq_referrals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments(id),
    blogger_id uuid NOT NULL REFERENCES users(id),
    promotion_id uuid,
    wechat_name text NOT NULL,
    customer_name text NOT NULL DEFAULT '',
    grouped_at timestamptz NOT NULL,
    direction text NOT NULL CHECK (direction IN ('设计','理工','经管')),
    intention text NOT NULL,
    source text NOT NULL CHECK (source IN ('学弟学妹','图文','视频')),
    unit_price numeric(22,4) NOT NULL CHECK (unit_price >= 0),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    UNIQUE (department_id, id),
    FOREIGN KEY (department_id, blogger_id, promotion_id) REFERENCES acq_promotions(department_id, blogger_id, id)
);
CREATE INDEX acq_referrals_blogger_idx ON acq_referrals(department_id, blogger_id, id);
CREATE TABLE acq_leads (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments(id),
    sales_id uuid NOT NULL REFERENCES users(id),
    customer_name text NOT NULL,
    nickname text NOT NULL DEFAULT '',
    business_date date NOT NULL,
    source text NOT NULL,
    project text NOT NULL,
    school_major text NOT NULL,
    teacher_id uuid REFERENCES users(id),
    quoted_amount numeric(22,4) CHECK (quoted_amount >= 0),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    referral_id uuid UNIQUE,
    match_reason text NOT NULL DEFAULT '',
    CHECK ((referral_id IS NULL AND match_reason = '') OR (referral_id IS NOT NULL AND btrim(match_reason) <> '')),
    status text NOT NULL DEFAULT '待接待' CHECK (status IN ('待接待','一咨','试听课进行中','方案沟通第一轮','方案沟通第二轮','方案沟通第三轮','合同修改敲定','逼单','暂缓跟进','放弃签单','已签单')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    UNIQUE (department_id,id),
    UNIQUE (department_id,sales_id,id),
    FOREIGN KEY (department_id,referral_id) REFERENCES acq_referrals(department_id,id)
);
CREATE TABLE acq_follows (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    lead_id uuid NOT NULL REFERENCES acq_leads(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    status text NOT NULL,
    note text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    version bigint NOT NULL CHECK (version > 0),
    UNIQUE (lead_id,version)
);
CREATE INDEX acq_follows_page_idx ON acq_follows(lead_id,id);
CREATE TABLE acq_plans (
    lead_id uuid PRIMARY KEY,
    department_id uuid NOT NULL,
    level text NOT NULL DEFAULT '',
    target_school text NOT NULL DEFAULT '',
    destination text NOT NULL DEFAULT '',
    entry_date date,
    cohort text NOT NULL DEFAULT '',
    class_type text NOT NULL DEFAULT '',
    major_id uuid,
    advisor_id uuid REFERENCES users(id),
    service_status text NOT NULL DEFAULT '',
    FOREIGN KEY (department_id,lead_id) REFERENCES acq_leads(department_id,id),
    FOREIGN KEY (department_id,major_id) REFERENCES majors(department_id,id)
);
CREATE TABLE acq_deliveries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    lead_id uuid NOT NULL REFERENCES acq_plans(lead_id),
    position integer NOT NULL CHECK (position >= 0),
    content text NOT NULL,
    target text NOT NULL,
    deadline date,
    status text NOT NULL,
    notes text NOT NULL,
    UNIQUE (lead_id,position) DEFERRABLE INITIALLY DEFERRED
);

-- +goose Down
DROP TABLE acq_deliveries, acq_plans, acq_follows, acq_leads, acq_referrals, acq_promotions;
