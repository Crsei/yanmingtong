package httpapi

import (
	"context"
	"yanmingtong/backend/internal/finance"
)

func (s *server) B4LessonCategories(ctx context.Context, _ B4LessonCategoriesRequestObject) (B4LessonCategoriesResponseObject, error) {
	v, err := finance.ListLessonCategories(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return B4LessonCategories200JSONResponse(v), nil
}
