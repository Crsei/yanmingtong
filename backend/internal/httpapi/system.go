package httpapi

import (
	"context"
	"net/url"

	"yanmingtong/backend/internal/identity"
)

func (s *server) GetBootstrapStatus(ctx context.Context, _ GetBootstrapStatusRequestObject) (GetBootstrapStatusResponseObject, error) {
	available, err := s.auth.BootstrapAvailable(ctx)
	if err != nil {
		return nil, err
	}
	return GetBootstrapStatus200JSONResponse{Available: available}, nil
}

func (s *server) BootstrapSystem(ctx context.Context, req BootstrapSystemRequestObject) (BootstrapSystemResponseObject, error) {
	b := req.Body
	err := s.auth.Bootstrap(ctx, identity.BootstrapInput{
		Code: *b.Code, Identifier: b.Identifier, Name: b.Name, Password: *b.Password,
		Department: b.Department, DepartmentName: b.DepartmentName,
	})
	if err != nil {
		return nil, err
	}
	return BootstrapSystem204Response{}, nil
}

func (s *server) ReadAdministration(ctx context.Context, req ReadAdministrationRequestObject) (ReadAdministrationResponseObject, error) {
	p := req.Params
	if p.StudentId != nil && req.Section != "lessons" && req.Section != "students" {
		return nil, invalidInput()
	}
	filters := url.Values{}
	for key, value := range map[string]*string{
		"q": p.Q, "department": p.Department, "role": p.Role, "offset": p.Offset,
		"cursor": p.Cursor, "from": p.From, "until": p.Until, "action": p.Action, "studentId": p.StudentId,
	} {
		if value != nil {
			filters.Set(key, *value)
		}
	}
	rows, err := s.admin.Read(ctx, state(ctx).session, req.Section, filters)
	if err != nil {
		return nil, err
	}
	return ReadAdministration200JSONResponse(rows), nil
}

func (s *server) ExecuteAdministration(ctx context.Context, req ExecuteAdministrationRequestObject) (ExecuteAdministrationResponseObject, error) {
	if err := s.admin.Execute(ctx, state(ctx).session, req.Section, req.Body.Data); err != nil {
		return nil, err
	}
	return ExecuteAdministration204Response{}, nil
}

func (s *server) GetSystemOverview(ctx context.Context, req GetSystemOverviewRequestObject) (GetSystemOverviewResponseObject, error) {
	view, err := s.admin.Overview(ctx, state(ctx).session, optionalString(req.Params.Department))
	if err != nil {
		return nil, err
	}
	return GetSystemOverview200JSONResponse(view), nil
}
