package httpapi

import "context"

func (s *server) GetAdvisingStudentLogin(ctx context.Context, req GetAdvisingStudentLoginRequestObject) (GetAdvisingStudentLoginResponseObject, error) {
	v, err := s.admin.StudentLogin(ctx, state(ctx).session, req.Id, nil)
	if err != nil {
		return nil, err
	}
	return GetAdvisingStudentLogin200JSONResponse(v), nil
}

func (s *server) SetAdvisingStudentLogin(ctx context.Context, req SetAdvisingStudentLoginRequestObject) (SetAdvisingStudentLoginResponseObject, error) {
	v, err := s.admin.StudentLogin(ctx, state(ctx).session, req.Id, req.Body)
	if err != nil {
		return nil, err
	}
	return SetAdvisingStudentLogin200JSONResponse(v), nil
}
