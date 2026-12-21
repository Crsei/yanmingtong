package httpapi

import (
	"context"
	"yanmingtong/backend/internal/academic"
)

func (s *server) ListAcademicPlans(ctx context.Context, req ListAcademicPlansRequestObject) (ListAcademicPlansResponseObject, error) {
	v, err := academic.Plans(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return ListAcademicPlans200JSONResponse(v), nil
}

func (s *server) PatchAcademicPlan(ctx context.Context, req PatchAcademicPlanRequestObject) (PatchAcademicPlanResponseObject, error) {
	v, err := academic.PatchPlan(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return PatchAcademicPlan200JSONResponse(v), nil
}

func (s *server) GetAcademicPlanHistory(ctx context.Context, req GetAcademicPlanHistoryRequestObject) (GetAcademicPlanHistoryResponseObject, error) {
	v, err := academic.PlanHistory(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAcademicPlanHistory200JSONResponse(v), nil
}

func (s *server) CreateAcademicService(ctx context.Context, req CreateAcademicServiceRequestObject) (CreateAcademicServiceResponseObject, error) {
	v, err := academic.CreateService(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateAcademicService201JSONResponse(v), nil
}

func (s *server) GetAcademicDelivery(ctx context.Context, req GetAcademicDeliveryRequestObject) (GetAcademicDeliveryResponseObject, error) {
	v, err := academic.GetDelivery(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAcademicDelivery200JSONResponse(v), nil
}

func (s *server) PatchAcademicDelivery(ctx context.Context, req PatchAcademicDeliveryRequestObject) (PatchAcademicDeliveryResponseObject, error) {
	v, err := academic.PatchDelivery(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return PatchAcademicDelivery200JSONResponse(v), nil
}

func (s *server) GetAcademicDeliveryHistory(ctx context.Context, req GetAcademicDeliveryHistoryRequestObject) (GetAcademicDeliveryHistoryResponseObject, error) {
	v, err := academic.DeliveryHistoryFor(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAcademicDeliveryHistory200JSONResponse(v), nil
}

func (s *server) AssignAcademicDelivery(ctx context.Context, req AssignAcademicDeliveryRequestObject) (AssignAcademicDeliveryResponseObject, error) {
	v, err := academic.Assign(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return AssignAcademicDelivery200JSONResponse(v), nil
}

func (s *server) GetAcademicPlanningOptions(ctx context.Context, _ GetAcademicPlanningOptionsRequestObject) (GetAcademicPlanningOptionsResponseObject, error) {
	v, e := academic.GetPlanningOptions(ctx, s.workflow, state(ctx).session.Actor)
	if e != nil {
		return nil, e
	}
	return GetAcademicPlanningOptions200JSONResponse(v), nil
}

func (s *server) GetAcademicOverview(ctx context.Context, req GetAcademicOverviewRequestObject) (GetAcademicOverviewResponseObject, error) {
	v, err := academic.GetOverview(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return GetAcademicOverview200JSONResponse(v), nil
}

func (s *server) GetAcademicSupervision(ctx context.Context, req GetAcademicSupervisionRequestObject) (GetAcademicSupervisionResponseObject, error) {
	v, err := academic.GetSupervision(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return GetAcademicSupervision200JSONResponse(v), nil
}

func (s *server) GetDepartmentTickets(ctx context.Context, req GetDepartmentTicketsRequestObject) (GetDepartmentTicketsResponseObject, error) {
	v, err := academic.DepartmentTickets(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return GetDepartmentTickets200JSONResponse(v), nil
}

func (s *server) SendAcademicTicketReminder(ctx context.Context, req SendAcademicTicketReminderRequestObject) (SendAcademicTicketReminderResponseObject, error) {
	v, err := academic.SendTicketReminder(ctx, s.workflow, state(ctx).session.Actor, req.Id, req.Params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	return SendAcademicTicketReminder201JSONResponse(v), nil
}

func (s *server) CreateAcademicTicket(ctx context.Context, req CreateAcademicTicketRequestObject) (CreateAcademicTicketResponseObject, error) {
	v, err := academic.CreateTicket(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateAcademicTicket201JSONResponse(v), nil
}

func (s *server) GetAcademicTicket(ctx context.Context, req GetAcademicTicketRequestObject) (GetAcademicTicketResponseObject, error) {
	v, err := academic.GetTicket(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAcademicTicket200JSONResponse(v), nil
}

func (s *server) CloseAcademicTicket(ctx context.Context, req CloseAcademicTicketRequestObject) (CloseAcademicTicketResponseObject, error) {
	v, err := academic.CloseTicket(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return CloseAcademicTicket200JSONResponse(v), nil
}
