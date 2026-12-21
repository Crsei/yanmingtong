package httpapi

import (
	"context"

	"yanmingtong/backend/internal/finance"
)

func (s *server) B4ImportReviews(ctx context.Context, req B4ImportReviewsRequestObject) (B4ImportReviewsResponseObject, error) {
	v, err := finance.ListImportReviews(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if err != nil {
		return nil, err
	}
	return B4ImportReviews200JSONResponse(v), nil
}

func (s *server) B4QueueImportReview(ctx context.Context, req B4QueueImportReviewRequestObject) (B4QueueImportReviewResponseObject, error) {
	v, err := finance.QueueImportReview(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return B4QueueImportReview200JSONResponse(v), nil
}
