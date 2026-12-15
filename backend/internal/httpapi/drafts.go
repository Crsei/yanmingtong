package httpapi

import "context"

func (s *server) ListPromotionDrafts(ctx context.Context, req ListPromotionDraftsRequestObject) (ListPromotionDraftsResponseObject, error) {
	v, err := s.acquisition.PromotionDrafts(ctx, state(ctx).session.Actor, pageQuery(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return ListPromotionDrafts200JSONResponse(v), nil
}

func (s *server) GetPromotionDraft(ctx context.Context, req GetPromotionDraftRequestObject) (GetPromotionDraftResponseObject, error) {
	v, err := s.acquisition.PromotionDraft(ctx, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetPromotionDraft200JSONResponse(v), nil
}

func (s *server) SavePromotionDraft(ctx context.Context, req SavePromotionDraftRequestObject) (SavePromotionDraftResponseObject, error) {
	v, err := s.acquisition.SavePromotionDraft(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return SavePromotionDraft200JSONResponse(v), nil
}

func (s *server) PublishPromotionDraft(ctx context.Context, req PublishPromotionDraftRequestObject) (PublishPromotionDraftResponseObject, error) {
	v, err := s.acquisition.PublishPromotionDraft(ctx, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return PublishPromotionDraft200JSONResponse(v), nil
}
