package httpapi

import (
	"context"

	"yanmingtong/backend/internal/publishing"
)

func (s *server) B5CSources(ctx context.Context, req B5CSourcesRequestObject) (B5CSourcesResponseObject, error) {
	v, err := publishing.Sources(ctx, s.workflow, state(ctx).session.Actor, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CSources200JSONResponse(v), nil
}

func (s *server) B5CRegisterSource(ctx context.Context, req B5CRegisterSourceRequestObject) (B5CRegisterSourceResponseObject, error) {
	v, err := publishing.RegisterSource(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CRegisterSource201JSONResponse(v), nil
}

func (s *server) B5CSourceSchedule(ctx context.Context, req B5CSourceScheduleRequestObject) (B5CSourceScheduleResponseObject, error) {
	v, err := publishing.ScheduleSource(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CSourceSchedule200JSONResponse(v), nil
}
