package httpapi

import (
	"context"

	"yanmingtong/backend/internal/academic"
)

func (s *server) ListAcademicBulkTeachers(ctx context.Context, req ListAcademicBulkTeachersRequestObject) (ListAcademicBulkTeachersResponseObject, error) {
	v, err := academic.ListBulkTeachers(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return ListAcademicBulkTeachers200JSONResponse(v), nil
}

func (s *server) AssignAcademicDeliveries(ctx context.Context, req AssignAcademicDeliveriesRequestObject) (AssignAcademicDeliveriesResponseObject, error) {
	v, err := academic.AssignDeliveries(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return AssignAcademicDeliveries200JSONResponse(v), nil
}

func (s *server) AdjustAcademicDeadlines(ctx context.Context, req AdjustAcademicDeadlinesRequestObject) (AdjustAcademicDeadlinesResponseObject, error) {
	v, err := academic.AdjustDeadlines(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return AdjustAcademicDeadlines200JSONResponse(v), nil
}
