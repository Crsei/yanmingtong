package httpapi

import (
	"context"

	"yanmingtong/backend/internal/acquisition"
)

func (s *server) GetSalesCommissions(ctx context.Context, req GetSalesCommissionsRequestObject) (GetSalesCommissionsResponseObject, error) {
	p := req.Params
	v, err := s.acquisition.SalesCommissions(ctx, state(ctx).session.Actor, acquisition.CommissionQuery{
		PageQuery: pageQuery(p.Cursor, p.Limit), PayeeCursor: optionalString(p.PayeeCursor),
		Currency: optionalString(p.Currency), Year: optionalString(p.Year), Month: optionalString(p.Month),
		Search: optionalString(p.Q), StudentID: optionalString(p.StudentId), PayeeID: optionalString(p.PayeeId),
		Group: optionalString(p.Group), Category: optionalString(p.Category), Payment: optionalString(p.Payment),
	})
	if err != nil {
		return nil, err
	}
	return GetSalesCommissions200JSONResponse(v), nil
}
