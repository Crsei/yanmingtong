package httpapi

import (
	"context"

	"yanmingtong/backend/internal/academic"
)

func (s *server) GetAcademicPlanLessons(ctx context.Context, req GetAcademicPlanLessonsRequestObject) (GetAcademicPlanLessonsResponseObject, error) {
	cursor, limit := "", 20
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	page, err := academic.PlanLessons(ctx, s.workflow, state(ctx).session.Actor, req.Id, cursor, limit)
	if err != nil {
		return nil, err
	}
	return GetAcademicPlanLessons200JSONResponse(page), nil
}
