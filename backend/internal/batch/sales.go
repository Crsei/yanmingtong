package batch

import (
	"slices"
	"strings"
	"unicode/utf8"

	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/core"
)

func (r *run) sales() error {
	if err := r.each("宣发登记", r.salesPromotion); err != nil {
		return err
	}
	if err := r.each("博主转介", r.salesReferral); err != nil {
		return err
	}
	if err := r.salesFees(); err != nil {
		return err
	}

	// A previously imported open lead can receive a contract in a later
	// packet. A new lead's explicit snapshot must agree with this packet.
	contracts := make(map[string]*row, len(r.rows["签约合同"]))
	for _, x := range r.rows["签约合同"] {
		contracts[x.get("线索编号")] = x
	}
	if err := r.each("客户线索", func(x *row) (string, error) {
		if (x.get("当前状态") == "已签单") != (contracts[x.Key] != nil) {
			return "", x.fail("当前状态", "已签单须有对应合同；未签线索不能同时登记合同")
		}
		return r.salesLead(x)
	}); err != nil {
		return err
	}

	// Within this department the workbook uses one local time zone. Keep
	// equal-minute records distinct and preserve their submitted order.
	slices.SortStableFunc(r.rows["跟进明细"], func(a, b *row) int { return strings.Compare(a.get("发生时间"), b.get("发生时间")) })
	if err := r.each("跟进明细", func(x *row) (string, error) {
		return r.salesFollow(x, contracts[x.get("线索编号")])
	}); err != nil {
		return err
	}
	return r.salesContracts(contracts)
}

func (r *run) salesPromotion(x *row) (string, error) {
	a, err := r.actor(x.get("博主身份号"), "blogger")
	if err != nil {
		return "", err
	}
	if x.get("原发布日期") > x.Meta["数据截至"] {
		return "", x.fail("原发布日期", "发布日期不能晚于统计截止日")
	}
	// created_at is the registration time. 原发布日期 is a civil date, kept
	// as submitted in the source ledger rather than inventing an instant.
	p, err := r.acq.CreatePromotion(r.ctx, a, acquisition.PromotionInput{
		Platform: x.get("平台"), Account: x.get("发布账号"), URL: x.get("发布链接"), Notes: x.get("备注"),
	})
	return p.ID, err
}

func (r *run) salesReferral(x *row) (string, error) {
	a, err := r.actor(x.get("博主身份号"), "blogger")
	if err != nil {
		return "", err
	}
	if x.get("拉群时间") > x.Meta["数据截至"] {
		return "", x.fail("拉群时间", "拉群时间不能晚于统计截止时间")
	}
	id, err := r.optional("宣发登记", x.get("宣发编号"))
	if err != nil {
		return "", err
	}
	if id != "" {
		promotion, err := r.source("宣发登记", x.get("宣发编号"))
		if err != nil {
			return "", err
		}
		if promotion.get("原发布日期") > x.get("拉群时间") {
			return "", x.fail("宣发编号", "关联宣发的原发布日期不能晚于拉群日")
		}
	}
	p, err := r.acq.CreateReferral(r.ctx, a, acquisition.ReferralInput{
		PromotionID: id, WechatName: x.get("微信显示名"), CustomerName: x.get("客户姓名"), GroupedAt: x.instant("拉群时间"),
		Direction: x.get("方向"), Intention: x.get("报班意愿"), Source: x.get("获客来源"), UnitPrice: x.get("转介单价"), Currency: x.get("币种"),
	})
	return p.ID, err
}

func (r *run) salesLead(x *row) (string, error) {
	a, err := r.actor(x.get("销售身份号"), "sales")
	if err != nil {
		return "", err
	}
	if x.get("接待日期") > x.Meta["数据截至"] {
		return "", x.fail("接待日期", "接待日不能晚于统计截止日")
	}
	fromBlogger := x.get("来源类型") == "博主转介"
	if fromBlogger != (x.get("转介编号") != "") || fromBlogger != (x.get("认领依据") != "") {
		return "", x.fail("转介编号", "博主转介须填转介编号及认领依据，销售自建须同时留空")
	}
	referral, err := r.optional("博主转介", x.get("转介编号"))
	if err != nil {
		return "", err
	}
	var teacher core.Actor
	if code := x.get("意向教师身份号"); code != "" {
		teacher, err = r.actor(code, "teacher")
		if err != nil {
			return "", err
		}
	}
	lead, err := r.acq.CreateLead(r.ctx, a, acquisition.LeadInput{
		CustomerName: x.get("客户姓名"), Nickname: x.get("客户网名"), Date: x.get("接待日期"),
		Source: x.get("来源说明"), Project: x.get("项目"), SchoolMajor: x.get("院校及专业"), TeacherID: teacher.UserID,
		QuotedAmount: x.get("报价"), Currency: x.get("币种"), ReferralID: referral, MatchReason: x.get("认领依据"),
	})
	if err != nil {
		return "", err
	}
	// A stage is not evidence of a follow-up. Only initialize a just-created
	// open lead here; Sign performs the actual transition to 已签单.
	if status := x.get("当前状态"); status != "已签单" && status != lead.Status {
		var version int64
		err = r.tx.QueryRow(r.ctx, `UPDATE acq_leads SET status=$4,version=version+1
			WHERE id=$1 AND department_id=$2 AND sales_id=$3 AND version=1 RETURNING version`, lead.ID, r.dept, a.UserID, status).Scan(&version)
		if err != nil {
			return "", err
		}
		err = core.Audit(r.ctx, r.tx, a, "lead.import_status", "lead", lead.ID, "导入线索当前阶段", version)
	}
	return lead.ID, err
}

// Resolve by the external lead key and the exact original sales binding. The
// service checks live ownership again, including for a prior packet's lead.
func (r *run) salesOwned(x *row) (core.Actor, acquisition.Lead, error) {
	key := x.get("线索编号")
	var a core.Actor
	var l acquisition.Lead
	id, err := r.id("客户线索", key)
	if err != nil {
		return a, l, err
	}
	src, err := r.source("客户线索", key)
	if err != nil {
		return a, l, err
	}
	if x.Sheet == "跟进明细" && x.get("销售身份号") != src.get("销售身份号") {
		return a, l, x.fail("销售身份号", "跟进必须使用该线索的销售身份号")
	}
	a, err = r.actor(src.get("销售身份号"), "sales")
	if err != nil {
		return a, l, err
	}
	l, err = r.acq.GetLead(r.ctx, a, id)
	if err != nil {
		return a, l, err
	}
	// A sales user can link a referral after the original snapshot. Never
	// silently switch the fee policy and payee of a subsequent import.
	referral, err := r.optional("博主转介", src.get("转介编号"))
	if err != nil {
		return a, l, err
	}
	if referral != l.ReferralID {
		return a, l, x.fail("线索编号", "线索转介归属已变更，须人工核实")
	}
	if referral != "" && x.Sheet == "签约合同" {
		ref, err := r.source("博主转介", src.get("转介编号"))
		if err != nil {
			return a, l, err
		}
		if ref.get("拉群时间")[:10] > x.get("签署日期") {
			return a, l, x.fail("签署日期", "签署日期不能早于关联转介的拉群日")
		}
	}
	return a, l, nil
}

func (r *run) salesFollow(x, contract *row) (string, error) {
	a, l, err := r.salesOwned(x)
	if err != nil {
		return "", err
	}
	when := x.get("发生时间")
	if when < l.Date || when > x.Meta["数据截至"] || (contract != nil && when[:10] > contract.get("签署日期")) {
		return "", x.fail("发生时间", "跟进不能早于接待日、晚于签署日或超过统计截止时间")
	}
	note := x.get("跟进内容")
	if next := x.get("下一步"); next != "" {
		note += "\n下一步：" + next
	}
	if utf8.RuneCountInString(note) > 2048 {
		return "", x.fail("跟进内容", "跟进内容和下一步（含分隔提示）合计不能超过 2048 字")
	}
	return r.acq.ImportFollow(r.ctx, a, l.ID, acquisition.FollowInput{ExpectedVersion: l.Version, Status: x.get("跟进后阶段"), Note: note}, x.instant("发生时间"))
}
