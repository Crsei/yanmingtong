package httpapi

import "context"

func (s *server) ListSystemDepartments(ctx context.Context, _ ListSystemDepartmentsRequestObject) (ListSystemDepartmentsResponseObject, error) {
	rows, err := s.auth.SystemDepartments(ctx, state(ctx).session)
	if err != nil {
		return nil, err
	}
	return ListSystemDepartments200JSONResponse(rows), nil
}

func (s *server) EnterSystemPreview(ctx context.Context, req EnterSystemPreviewRequestObject) (EnterSystemPreviewResponseObject, error) {
	input := req.Body
	token, expires, err := s.auth.SwitchSystemPreview(ctx, state(ctx).session, input.DepartmentId, string(input.Role), optionalString(input.BindingId), optionalString(input.StudentId))
	if err != nil {
		return nil, err
	}
	cookie := sessionCookie(token, expires).String()
	return EnterSystemPreview204Response{Headers: EnterSystemPreview204ResponseHeaders{SetCookie: &cookie}}, nil
}

func (s *server) LeaveSystemPreview(ctx context.Context, _ LeaveSystemPreviewRequestObject) (LeaveSystemPreviewResponseObject, error) {
	token, expires, err := s.auth.LeaveSystemPreview(ctx, state(ctx).session)
	if err != nil {
		return nil, err
	}
	cookie := sessionCookie(token, expires).String()
	return LeaveSystemPreview204Response{Headers: LeaveSystemPreview204ResponseHeaders{SetCookie: &cookie}}, nil
}

func (s *server) ListPreviewTargets(ctx context.Context, _ ListPreviewTargetsRequestObject) (ListPreviewTargetsResponseObject, error) {
	rows, err := s.auth.PreviewTargets(ctx, state(ctx).session)
	if err != nil {
		return nil, err
	}
	targets := make(ListPreviewTargets200JSONResponse, len(rows))
	for i, row := range rows {
		targets[i] = PreviewTarget{BindingId: row.BindingID, DepartmentId: row.DepartmentID, DepartmentName: row.DepartmentName, Role: Role(row.Role), DisplayName: row.DisplayName}
	}
	return targets, nil
}

func (s *server) SwitchPreview(ctx context.Context, req SwitchPreviewRequestObject) (SwitchPreviewResponseObject, error) {
	token, expires, err := s.auth.SwitchPreview(ctx, state(ctx).session, req.Body.BindingId)
	if err != nil {
		return nil, err
	}
	cookie := sessionCookie(token, expires).String()
	return SwitchPreview204Response{Headers: SwitchPreview204ResponseHeaders{SetCookie: &cookie}}, nil
}
