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
	if session := state(ctx).session; session.SystemPreview || session.PreviewAdminID != "" {
		for i := range page.Items {
			page.Items[i].Cost = nil
			page.Items[i].ProofURL = nil
			page.Items[i].ProofFileID = nil
		}
	}
	return GetAcademicPlanLessons200JSONResponse(page), nil
}
