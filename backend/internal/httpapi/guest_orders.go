package httpapi

import (
	"context"

	"yanmingtong/backend/internal/publishing"
)

func (s *server) B5COrders(ctx context.Context, req B5COrdersRequestObject) (B5COrdersResponseObject, error) {
	v, err := publishing.Orders(ctx, s.workflow, state(ctx).session.Actor, b5cPage(req.Params.Cursor, req.Params.Limit))
	if err != nil {
		return nil, err
	}
	return B5COrders200JSONResponse(v), nil
}

func (s *server) B5COrderStatus(ctx context.Context, req B5COrderStatusRequestObject) (B5COrderStatusResponseObject, error) {
	v, err := publishing.OrderStatus(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return B5COrderStatus200JSONResponse(v), nil
}

func (s *server) B5CResumeOrder(ctx context.Context, req B5CResumeOrderRequestObject) (B5CResumeOrderResponseObject, error) {
	v, err := publishing.ResumeOrder(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return B5CResumeOrder200JSONResponse(v), nil
}
