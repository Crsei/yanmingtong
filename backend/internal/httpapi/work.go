package httpapi

import "context"

func (s *server) ListWorkIdentities(ctx context.Context, _ ListWorkIdentitiesRequestObject) (ListWorkIdentitiesResponseObject, error) {
	rows, err := s.auth.WorkIdentities(ctx, state(ctx).session)
	if err != nil {
		return nil, err
	}
	return ListWorkIdentities200JSONResponse(rows), nil
}

func (s *server) SwitchWorkIdentity(ctx context.Context, req SwitchWorkIdentityRequestObject) (SwitchWorkIdentityResponseObject, error) {
	token, expires, err := s.auth.SwitchWorkIdentity(ctx, state(ctx).session, req.Body.BindingId)
	if err != nil {
		return nil, err
	}
	cookie := sessionCookie(token, expires).String()
	return SwitchWorkIdentity204Response{Headers: SwitchWorkIdentity204ResponseHeaders{SetCookie: &cookie}}, nil
}
