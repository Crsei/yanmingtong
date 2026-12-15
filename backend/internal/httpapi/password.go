package httpapi

import "context"

func (s *server) ChangePassword(ctx context.Context, req ChangePasswordRequestObject) (ChangePasswordResponseObject, error) {
	rs := state(ctx)
	if err := s.auth.ChangePassword(ctx, rs.session, *req.Body.OldPassword, *req.Body.NewPassword, rs.remoteIP); err != nil {
		return nil, err
	}
	return ChangePassword204Response{Headers: ChangePassword204ResponseHeaders{SetCookie: expiredSessionCookie()}}, nil
}
