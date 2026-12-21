package httpapi

import (
	"context"
	"yanmingtong/backend/internal/finance"
)

func (s *server) B4LessonRateOptions(ctx context.Context, _ B4LessonRateOptionsRequestObject) (B4LessonRateOptionsResponseObject, error) {
	v, e := finance.RateOptions(ctx, s.workflow, state(ctx).session.Actor)
	if e != nil {
		return nil, e
	}
	return B4LessonRateOptions200JSONResponse(v), nil
}
func (s *server) B4LessonRates(ctx context.Context, req B4LessonRatesRequestObject) (B4LessonRatesResponseObject, error) {
	v, e := finance.ListLessonRates(ctx, s.workflow, state(ctx).session.Actor, finance.Filter{Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit})
	if e != nil {
		return nil, e
	}
	return B4LessonRates200JSONResponse(v), nil
}
func (s *server) B4ProposeLessonRate(ctx context.Context, req B4ProposeLessonRateRequestObject) (B4ProposeLessonRateResponseObject, error) {
	v, e := finance.ProposeLessonRate(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4ProposeLessonRate201JSONResponse(v), nil
}
func (s *server) B4ReviewLessonRate(ctx context.Context, req B4ReviewLessonRateRequestObject) (B4ReviewLessonRateResponseObject, error) {
	v, e := finance.ReviewLessonRate(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return B4ReviewLessonRate200JSONResponse(v), nil
}
