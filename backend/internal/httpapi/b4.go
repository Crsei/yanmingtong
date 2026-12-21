package httpapi

import (
	"context"
	"yanmingtong/backend/internal/finance"
)

func (s *server) B4MySources(ctx context.Context, req B4MySourcesRequestObject) (B4MySourcesResponseObject, error) {
	v, e := finance.MySources(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4MySources200JSONResponse(v), nil
}
func (s *server) B4FinanceSources(ctx context.Context, req B4FinanceSourcesRequestObject) (B4FinanceSourcesResponseObject, error) {
	v, e := finance.FinanceSources(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4FinanceSources200JSONResponse(v), nil
}
func (s *server) B4TeacherDraft(ctx context.Context, req B4TeacherDraftRequestObject) (B4TeacherDraftResponseObject, error) {
	v, e := finance.TeacherDraft(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4TeacherDraft201JSONResponse(v), nil
}
func (s *server) B4FinanceDraft(ctx context.Context, req B4FinanceDraftRequestObject) (B4FinanceDraftResponseObject, error) {
	v, e := finance.FinanceDraft(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4FinanceDraft201JSONResponse(v), nil
}
func (s *server) B4ListClaims(ctx context.Context, req B4ListClaimsRequestObject) (B4ListClaimsResponseObject, error) {
	v, e := finance.ListClaims(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4ListClaims200JSONResponse(v), nil
}
func (s *server) B4OwnExpenses(ctx context.Context, req B4OwnExpensesRequestObject) (B4OwnExpensesResponseObject, error) {
	v, e := finance.OwnExpenses(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4OwnExpenses200JSONResponse(v), nil
}
func (s *server) B4SubmitClaim(ctx context.Context, req B4SubmitClaimRequestObject) (B4SubmitClaimResponseObject, error) {
	v, e := finance.SubmitClaim(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4SubmitClaim200JSONResponse(v), nil
}
func (s *server) B4ResubmitClaim(ctx context.Context, req B4ResubmitClaimRequestObject) (B4ResubmitClaimResponseObject, error) {
	v, e := finance.ResubmitClaim(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4ResubmitClaim200JSONResponse(v), nil
}
func (s *server) B4ReviewClaim(ctx context.Context, req B4ReviewClaimRequestObject) (B4ReviewClaimResponseObject, error) {
	v, e := finance.ReviewClaim(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4ReviewClaim200JSONResponse(v), nil
}
func (s *server) B4Statement(ctx context.Context, req B4StatementRequestObject) (B4StatementResponseObject, error) {
	v, e := finance.Statement(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4Statement200JSONResponse(v), nil
}
func (s *server) B4CreateSettlement(ctx context.Context, req B4CreateSettlementRequestObject) (B4CreateSettlementResponseObject, error) {
	v, e := finance.CreateSettlement(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4CreateSettlement201JSONResponse(v), nil
}
func (s *server) B4GetSettlement(ctx context.Context, req B4GetSettlementRequestObject) (B4GetSettlementResponseObject, error) {
	v, e := finance.GetSettlement(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return B4GetSettlement200JSONResponse(v), nil
}
func (s *server) B4RecordPayment(ctx context.Context, req B4RecordPaymentRequestObject) (B4RecordPaymentResponseObject, error) {
	v, e := finance.RecordPayment(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4RecordPayment201JSONResponse(v), nil
}
func (s *server) B4RecordReceipt(ctx context.Context, req B4RecordReceiptRequestObject) (B4RecordReceiptResponseObject, error) {
	v, e := finance.RecordReceipt(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4RecordReceipt201JSONResponse(v), nil
}
func (s *server) B4Receipts(ctx context.Context, req B4ReceiptsRequestObject) (B4ReceiptsResponseObject, error) {
	v, e := finance.Receipts(ctx, s.workflow, state(ctx).session.Actor, req.Id, finance.Filter{Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4Receipts200JSONResponse(v), nil
}
func (s *server) B4Expense(ctx context.Context, req B4ExpenseRequestObject) (B4ExpenseResponseObject, error) {
	v, e := finance.Expense(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4Expense201JSONResponse(v), nil
}
func (s *server) B4CreateBook(ctx context.Context, req B4CreateBookRequestObject) (B4CreateBookResponseObject, error) {
	v, e := finance.CreateBook(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4CreateBook201JSONResponse(v), nil
}
func (s *server) B4StudentLedger(ctx context.Context, req B4StudentLedgerRequestObject) (B4StudentLedgerResponseObject, error) {
	v, e := finance.StudentLedger(ctx, s.workflow, state(ctx).session.Actor, req.Id, finance.Filter{Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4StudentLedger200JSONResponse(v), nil
}
func (s *server) B4TeacherLedger(ctx context.Context, req B4TeacherLedgerRequestObject) (B4TeacherLedgerResponseObject, error) {
	v, e := finance.TeacherLedger(ctx, s.workflow, state(ctx).session.Actor, req.Id, finance.Filter{Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4TeacherLedger200JSONResponse(v), nil
}
func (s *server) B4DepartmentLedger(ctx context.Context, req B4DepartmentLedgerRequestObject) (B4DepartmentLedgerResponseObject, error) {
	v, e := finance.DepartmentLedger(ctx, s.workflow, state(ctx).session.Actor, req.Id, finance.Filter{Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4DepartmentLedger200JSONResponse(v), nil
}
func (s *server) B4ManagementPerformance(ctx context.Context, req B4ManagementPerformanceRequestObject) (B4ManagementPerformanceResponseObject, error) {
	v, e := finance.ManagementPerformance(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{DepartmentID: optionalString(req.Params.DepartmentId), MajorID: optionalString(req.Params.MajorId), AdvisorID: optionalString(req.Params.AdvisorId), TeacherID: optionalString(req.Params.TeacherId), ClassType: optionalString(req.Params.ClassType), Cohort: optionalString(req.Params.Cohort), Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4ManagementPerformance200JSONResponse(v), nil
}
func (s *server) B4ServiceQuality(ctx context.Context, req B4ServiceQualityRequestObject) (B4ServiceQualityResponseObject, error) {
	v, e := finance.ServiceQuality(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{DepartmentID: optionalString(req.Params.DepartmentId), MajorID: optionalString(req.Params.MajorId), AdvisorID: optionalString(req.Params.AdvisorId), TeacherID: optionalString(req.Params.TeacherId), ClassType: optionalString(req.Params.ClassType), Cohort: optionalString(req.Params.Cohort), Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4ServiceQuality200JSONResponse(v), nil
}
func (s *server) B4Personnel(ctx context.Context, req B4PersonnelRequestObject) (B4PersonnelResponseObject, error) {
	v, e := finance.Personnel(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{DepartmentID: optionalString(req.Params.DepartmentId), MajorID: optionalString(req.Params.MajorId), AdvisorID: optionalString(req.Params.AdvisorId), TeacherID: optionalString(req.Params.TeacherId), ClassType: optionalString(req.Params.ClassType), Cohort: optionalString(req.Params.Cohort), Month: optionalString(req.Params.Month), Year: optionalString(req.Params.Year), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4Personnel200JSONResponse(v), nil
}
func (s *server) B4DividendAccess(ctx context.Context, _ B4DividendAccessRequestObject) (B4DividendAccessResponseObject, error) {
	v, e := finance.DividendAccess(ctx, s.workflow, state(ctx).session.Actor)
	if e != nil {
		return nil, e
	}
	return B4DividendAccess200JSONResponse(v), nil
}
func (s *server) B4DividendRegister(ctx context.Context, req B4DividendRegisterRequestObject) (B4DividendRegisterResponseObject, error) {
	v, e := finance.DividendRegister(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{DepartmentID: optionalString(req.Params.DepartmentId), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit}, req.Params.Settled)
	if e != nil {
		return nil, e
	}
	return B4DividendRegister200JSONResponse(v), nil
}
func (s *server) B4DividendDetail(ctx context.Context, req B4DividendDetailRequestObject) (B4DividendDetailResponseObject, error) {
	v, e := finance.DividendDetail(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return B4DividendDetail200JSONResponse(v), nil
}
