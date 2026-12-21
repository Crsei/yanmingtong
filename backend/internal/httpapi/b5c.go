package httpapi

import (
	"context"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/publishing"
)

func b5cPage(c *string, l *int) publishing.Page {
	p := publishing.Page{After: optionalString(c), Limit: 20}
	if l != nil {
		p.Limit = *l
	}
	return p
}
func (s *server) B5CBatches(ctx context.Context, req B5CBatchesRequestObject) (B5CBatchesResponseObject, error) {
	v, err := publishing.Batches(ctx, s.workflow, state(ctx).session.Actor, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CBatches200JSONResponse(v), nil
}
func (s *server) B5CCandidates(ctx context.Context, req B5CCandidatesRequestObject) (B5CCandidatesResponseObject, error) {
	v, err := publishing.Candidates(ctx, s.workflow, state(ctx).session.Actor, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CCandidates200JSONResponse(v), nil
}
func (s *server) B5CReview(ctx context.Context, req B5CReviewRequestObject) (B5CReviewResponseObject, error) {
	v, err := publishing.ReviewCandidate(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CReview200JSONResponse(v), nil
}
func (s *server) B5CReviews(ctx context.Context, req B5CReviewsRequestObject) (B5CReviewsResponseObject, error) {
	v, err := publishing.Reviews(ctx, s.workflow, state(ctx).session.Actor, req.Id, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CReviews200JSONResponse(v), nil
}
func (s *server) B5CPublish(ctx context.Context, req B5CPublishRequestObject) (B5CPublishResponseObject, error) {
	v, err := publishing.Publish(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CPublish200JSONResponse(v), nil
}
func (s *server) B5CWithdraw(ctx context.Context, req B5CWithdrawRequestObject) (B5CWithdrawResponseObject, error) {
	v, err := publishing.Withdraw(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CWithdraw200JSONResponse(v), nil
}
func (s *server) B5CHistory(ctx context.Context, req B5CHistoryRequestObject) (B5CHistoryResponseObject, error) {
	v, err := publishing.History(ctx, s.workflow, state(ctx).session.Actor, req.Id, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CHistory200JSONResponse(v), nil
}
func (s *server) B5COpportunities(ctx context.Context, req B5COpportunitiesRequestObject) (B5COpportunitiesResponseObject, error) {
	v, err := publishing.Catalogue(ctx, s.workflow, state(ctx).session.Actor, false, publishing.Filter{Page: b5cPage(req.Params.Cursor, req.Params.Limit), Topic: optionalString(req.Params.Topic), School: optionalString(req.Params.School), Kind: optionalString(req.Params.Kind), From: req.Params.From, Until: req.Params.Until})
	if err != nil {
		return nil, err
	}
	return B5COpportunities200JSONResponse(v), nil
}
func (s *server) B5CPublicCatalogue(ctx context.Context, req B5CPublicCatalogueRequestObject) (B5CPublicCatalogueResponseObject, error) {
	v, err := publishing.Catalogue(ctx, s.workflow, core.Actor{}, true, publishing.Filter{Page: b5cPage(req.Params.Cursor, req.Params.Limit), Topic: optionalString(req.Params.Topic), School: optionalString(req.Params.School), Kind: optionalString(req.Params.Kind), From: req.Params.From, Until: req.Params.Until})
	if err != nil {
		return nil, err
	}
	return B5CPublicCatalogue200JSONResponse(v), nil
}
func (s *server) B5CPreview(ctx context.Context, req B5CPreviewRequestObject) (B5CPreviewResponseObject, error) {
	v, err := publishing.PublicPreview(ctx, s.workflow, req.Id)
	if err != nil {
		return nil, err
	}
	return B5CPreview200JSONResponse(v), nil
}
func (s *server) B5CPublicContent(ctx context.Context, req B5CPublicContentRequestObject) (B5CPublicContentResponseObject, error) {
	v, err := publishing.PublicContent(ctx, s.workflow, req.Id)
	if err != nil {
		return nil, err
	}
	return B5CPublicContent200JSONResponse(v), nil
}
func (s *server) B5CPublicAttachment(ctx context.Context, req B5CPublicAttachmentRequestObject) (B5CPublicAttachmentResponseObject, error) {
	v, err := publishing.PublicAttachment(ctx, s.workflow, req.Id)
	if err != nil {
		return nil, err
	}
	return B5CPublicAttachment200JSONResponse(v), nil
}
func (s *server) B5CReadContent(ctx context.Context, req B5CReadContentRequestObject) (B5CReadContentResponseObject, error) {
	v, err := publishing.ReadContent(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return B5CReadContent200JSONResponse(v), nil
}
func (s *server) B5CReadAttachment(ctx context.Context, req B5CReadAttachmentRequestObject) (B5CReadAttachmentResponseObject, error) {
	v, err := publishing.ReadAttachment(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return B5CReadAttachment200JSONResponse(v), nil
}
func (s *server) B5CFollow(ctx context.Context, req B5CFollowRequestObject) (B5CFollowResponseObject, error) {
	v, err := publishing.Subscribe(ctx, s.workflow, state(ctx).session.Actor, req.Id, false, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CFollow200JSONResponse(v), nil
}
func (s *server) B5CLecture(ctx context.Context, req B5CLectureRequestObject) (B5CLectureResponseObject, error) {
	v, err := publishing.Subscribe(ctx, s.workflow, state(ctx).session.Actor, req.Id, true, *req.Body)
	if err != nil {
		return nil, err
	}
	return B5CLecture200JSONResponse(v), nil
}
func (s *server) B5CFollows(ctx context.Context, req B5CFollowsRequestObject) (B5CFollowsResponseObject, error) {
	v, err := publishing.Subscriptions(ctx, s.workflow, state(ctx).session.Actor, false, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CFollows200JSONResponse(v), nil
}
func (s *server) B5CLectures(ctx context.Context, req B5CLecturesRequestObject) (B5CLecturesResponseObject, error) {
	v, err := publishing.Subscriptions(ctx, s.workflow, state(ctx).session.Actor, true, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CLectures200JSONResponse(v), nil
}
func (s *server) B5COffers(ctx context.Context, req B5COffersRequestObject) (B5COffersResponseObject, error) {
	v, err := publishing.Offers(ctx, s.workflow, state(ctx).session.Actor, b5cPage(req.Params.Cursor, req.Params.Limit), optionalString(req.Params.ResourceId), optionalString(req.Params.OfferId))
	if err != nil {
		return nil, err
	}
	return B5COffers200JSONResponse(v), nil
}
func (s *server) B5COrder(ctx context.Context, req B5COrderRequestObject) (B5COrderResponseObject, error) {
	v, err := publishing.Checkout(ctx, s.workflow, state(ctx).session.Actor, *req.Body, req.Params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	return B5COrder200JSONResponse(v), nil
}
func (s *server) B5CEntitlements(ctx context.Context, req B5CEntitlementsRequestObject) (B5CEntitlementsResponseObject, error) {
	v, err := publishing.Entitlements(ctx, s.workflow, state(ctx).session.Actor, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5CEntitlements200JSONResponse(v), nil
}
func (s *server) B5CStripe(ctx context.Context, req B5CStripeRequestObject) (B5CStripeResponseObject, error) {
	err := publishing.HandleWebhook(ctx, s.workflow, state(ctx).stripeBody, req.Params.StripeSignature)
	if err != nil {
		return nil, err
	}
	return B5CStripe204Response{}, nil
}
