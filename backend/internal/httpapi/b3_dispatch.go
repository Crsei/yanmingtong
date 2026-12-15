package httpapi

import (
	"context"

	"yanmingtong/backend/internal/academic"
)

func (s *server) ListMaterialRecipients(ctx context.Context, _ ListMaterialRecipientsRequestObject) (ListMaterialRecipientsResponseObject, error) {
	v, err := academic.ListMaterialRecipients(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return ListMaterialRecipients200JSONResponse(v), nil
}

func (s *server) SendMaterialDispatch(ctx context.Context, req SendMaterialDispatchRequestObject) (SendMaterialDispatchResponseObject, error) {
	v, err := academic.SendMaterialDispatch(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return SendMaterialDispatch201JSONResponse(v), nil
}

func (s *server) ListMaterialDispatches(ctx context.Context, req ListMaterialDispatchesRequestObject) (ListMaterialDispatchesResponseObject, error) {
	v, err := academic.ListMaterialDispatches(ctx, s.workflow, state(ctx).session.Actor, optionalString(req.Params.Cursor))
	if err != nil {
		return nil, err
	}
	return ListMaterialDispatches200JSONResponse(v), nil
}
