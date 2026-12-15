package httpapi

import "context"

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
