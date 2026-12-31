package httpapi

import (
	"context"

	"yanmingtong/backend/internal/acquisition"
)

func optionalString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func pageQuery(cursor *string, limit *int) acquisition.PageQuery {
	q := acquisition.PageQuery{Cursor: optionalString(cursor)}
	if limit != nil {
		q.Limit = *limit
	}
	return q
}

func (s *server) ListPromotions(ctx context.Context, req ListPromotionsRequestObject) (ListPromotionsResponseObject, error) {
	v, err := s.acquisition.Promotions(ctx, state(ctx).session.Actor, pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListPromotions200JSONResponse(v), nil
}

func (s *server) CreatePromotion(ctx context.Context, req CreatePromotionRequestObject) (CreatePromotionResponseObject, error) {
	v, err := s.acquisition.CreatePromotion(ctx, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreatePromotion201JSONResponse(v), nil
}

func (s *server) ListBloggerLeads(ctx context.Context, req ListBloggerLeadsRequestObject) (ListBloggerLeadsResponseObject, error) {
	v, err := s.acquisition.Referrals(ctx, state(ctx).session.Actor, pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListBloggerLeads200JSONResponse(v), nil
}

func (s *server) CreateBloggerLead(ctx context.Context, req CreateBloggerLeadRequestObject) (CreateBloggerLeadResponseObject, error) {
	v, err := s.acquisition.CreateReferral(ctx, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateBloggerLead201JSONResponse(v), nil
}

func (s *server) ListReferralOffers(ctx context.Context, req ListReferralOffersRequestObject) (ListReferralOffersResponseObject, error) {
	v, err := s.acquisition.Offers(ctx, state(ctx).session.Actor, optionalString(req.Params.Q), pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListReferralOffers200JSONResponse(v), nil
}

func (s *server) ListSalesLeads(ctx context.Context, req ListSalesLeadsRequestObject) (ListSalesLeadsResponseObject, error) {
	v, err := s.acquisition.Leads(ctx, state(ctx).session.Actor, acquisition.LeadQuery{
		PageQuery:    pageQuery(req.Params.Cursor, req.Params.Limit),
		Search:       optionalString(req.Params.Q),
		Status:       optionalString(req.Params.Status),
		FilterFollow: optionalString(req.Params.StatusScope) == "follow",
		Origin:       optionalString(req.Params.Origin),
	})
	if err != nil {
		return nil, err
	}
	return ListSalesLeads200JSONResponse(v), nil
}

func (s *server) CreateSalesLead(ctx context.Context, req CreateSalesLeadRequestObject) (CreateSalesLeadResponseObject, error) {
	v, err := s.acquisition.CreateLead(ctx, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateSalesLead201JSONResponse(v), nil
}

func (s *server) GetSalesLead(ctx context.Context, req GetSalesLeadRequestObject) (GetSalesLeadResponseObject, error) {
	v, err := s.acquisition.GetLead(ctx, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetSalesLead200JSONResponse(v), nil
}

func (s *server) ListFollowUps(ctx context.Context, req ListFollowUpsRequestObject) (ListFollowUpsResponseObject, error) {
	v, err := s.acquisition.History(ctx, state(ctx).session.Actor, req.Id, pageQuery(req.Params.Cursor, req.Params.Limit), optionalString(req.Params.Order))
	if err != nil {
		return nil, err
	}
	return ListFollowUps200JSONResponse(v), nil
}

func (s *server) CreateFollowUp(ctx context.Context, req CreateFollowUpRequestObject) (CreateFollowUpResponseObject, error) {
	v, err := s.acquisition.FollowUp(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateFollowUp200JSONResponse(v), nil
}

func (s *server) LinkReferral(ctx context.Context, req LinkReferralRequestObject) (LinkReferralResponseObject, error) {
	v, err := s.acquisition.LinkReferral(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return LinkReferral200JSONResponse(v), nil
}

func (s *server) ListStudentCandidates(ctx context.Context, req ListStudentCandidatesRequestObject) (ListStudentCandidatesResponseObject, error) {
	v, err := s.acquisition.Candidates(ctx, state(ctx).session.Actor, req.Id, pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListStudentCandidates200JSONResponse(v), nil
}

func (s *server) GetPlan(ctx context.Context, req GetPlanRequestObject) (GetPlanResponseObject, error) {
	v, err := s.acquisition.GetPlan(ctx, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetPlan200JSONResponse(v), nil
}

func (s *server) PutPlan(ctx context.Context, req PutPlanRequestObject) (PutPlanResponseObject, error) {
	v, err := s.acquisition.PutPlan(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return PutPlan200JSONResponse(v), nil
}

func (s *server) SignLead(ctx context.Context, req SignLeadRequestObject) (SignLeadResponseObject, error) {
	v, err := s.acquisition.Sign(ctx, state(ctx).session.Actor, req.Id, *req.Body, req.Params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	return SignLead201JSONResponse(v), nil
}

func (s *server) ListAcademicIntakes(ctx context.Context, req ListAcademicIntakesRequestObject) (ListAcademicIntakesResponseObject, error) {
	v, err := s.acquisition.AcademicIntakes(ctx, state(ctx).session.Actor, pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListAcademicIntakes200JSONResponse(v), nil
}

func (s *server) GetAcademicIntake(ctx context.Context, req GetAcademicIntakeRequestObject) (GetAcademicIntakeResponseObject, error) {
	v, err := s.acquisition.AcademicIntake(ctx, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAcademicIntake200JSONResponse(v), nil
}

func (s *server) ListFinanceIntakes(ctx context.Context, req ListFinanceIntakesRequestObject) (ListFinanceIntakesResponseObject, error) {
	v, err := s.acquisition.FinanceIntakes(ctx, state(ctx).session.Actor, pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListFinanceIntakes200JSONResponse(v), nil
}

func (s *server) GetFinanceIntake(ctx context.Context, req GetFinanceIntakeRequestObject) (GetFinanceIntakeResponseObject, error) {
	v, err := s.acquisition.FinanceIntake(ctx, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetFinanceIntake200JSONResponse(v), nil
}

func (s *server) GetStudentFees(ctx context.Context, req GetStudentFeesRequestObject) (GetStudentFeesResponseObject, error) {
	v, err := s.acquisition.StudentFees(ctx, state(ctx).session.Actor, req.Id, string(req.Params.Currency), pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return GetStudentFees200JSONResponse(v), nil
}

func (s *server) ListFinanceFees(ctx context.Context, req ListFinanceFeesRequestObject) (ListFinanceFeesResponseObject, error) {
	v, err := s.acquisition.FinanceFees(ctx, state(ctx).session.Actor, string(req.Params.Month), pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListFinanceFees200JSONResponse(v), nil
}

func (s *server) GetSalesChoices(ctx context.Context, req GetSalesChoicesRequestObject) (GetSalesChoicesResponseObject, error) {
	v, err := s.acquisition.Choices(ctx, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return GetSalesChoices200JSONResponse(v), nil
}
func (s *server) UpdateSalesLead(ctx context.Context, req UpdateSalesLeadRequestObject) (UpdateSalesLeadResponseObject, error) {
	v, err := s.acquisition.UpdateLead(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return UpdateSalesLead200JSONResponse(v), nil
}
func (s *server) SaveSalesCollection(ctx context.Context, req SaveSalesCollectionRequestObject) (SaveSalesCollectionResponseObject, error) {
	v, err := s.acquisition.SaveCollection(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return SaveSalesCollection200JSONResponse(v), nil
}
