package httpapi

import (
	"context"
	"yanmingtong/backend/internal/administration"
)

func (s *server) GetAdvisingEntryOptions(ctx context.Context, req GetAdvisingEntryOptionsRequestObject) (GetAdvisingEntryOptionsResponseObject, error) {
	v, err := administration.AdvisingEntryOptions(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return GetAdvisingEntryOptions200JSONResponse(v), nil
}
func (s *server) RegisterAdvisee(ctx context.Context, req RegisterAdviseeRequestObject) (RegisterAdviseeResponseObject, error) {
	if err := administration.RegisterAdvisee(ctx, s.workflow, state(ctx).session.Actor, *req.Body); err != nil {
		return nil, err
	}
	return RegisterAdvisee204Response{}, nil
}
func (s *server) GetAdvisingPlanProfile(ctx context.Context, req GetAdvisingPlanProfileRequestObject) (GetAdvisingPlanProfileResponseObject, error) {
	v, err := administration.GetAdvisingProfile(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAdvisingPlanProfile200JSONResponse(v), nil
}
func (s *server) UpdateAdvisingPlanProfile(ctx context.Context, req UpdateAdvisingPlanProfileRequestObject) (UpdateAdvisingPlanProfileResponseObject, error) {
	if err := administration.UpdateAdvisingProfile(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body); err != nil {
		return nil, err
	}
	return UpdateAdvisingPlanProfile204Response{}, nil
}
func (s *server) AssignAdvisee(ctx context.Context, req AssignAdviseeRequestObject) (AssignAdviseeResponseObject, error) {
	if err := administration.AssignAdvisee(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body); err != nil {
		return nil, err
	}
	return AssignAdvisee204Response{}, nil
}
