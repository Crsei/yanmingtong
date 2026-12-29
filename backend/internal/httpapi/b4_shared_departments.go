package httpapi

import (
	"context"

	"github.com/google/uuid"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/finance"
)

// A named workspace preview can otherwise have the same Actor as a real login.
func sharedFinanceActor(ctx context.Context) (core.Actor, error) {
	session := state(ctx).session
	if session.SystemPreview || session.PreviewAdminID != "" {
		return core.Actor{}, core.Fail(403, "preview_forbidden", "预览身份不能查看跨部门账目。")
	}
	return session.Actor, nil
}

func (s *server) B4SharedDepartments(ctx context.Context, req B4SharedDepartmentsRequestObject) (B4SharedDepartmentsResponseObject, error) {
	a, err := sharedFinanceActor(ctx)
	if err != nil {
		return nil, err
	}
	v, err := finance.ListSharedDepartments(ctx, s.workflow, a, optionalString(req.Params.DepartmentId))
	if err != nil {
		return nil, err
	}
	return B4SharedDepartments200JSONResponse(v), nil
}

func (s *server) B4CompanyEntries(ctx context.Context, req B4CompanyEntriesRequestObject) (B4CompanyEntriesResponseObject, error) {
	a, err := sharedFinanceActor(ctx)
	if err != nil {
		return nil, err
	}
	q := finance.Filter{DepartmentID: optionalString(req.Params.DepartmentId), Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit}
	v, err := finance.ListCompanyEntries(ctx, s.workflow, a, q, req.Params.Section)
	if err != nil {
		return nil, err
	}
	return B4CompanyEntries200JSONResponse(v), nil
}

func (s *server) B4SharedStudents(ctx context.Context, req B4SharedStudentsRequestObject) (B4SharedStudentsResponseObject, error) {
	a, err := sharedFinanceActor(ctx)
	if err != nil {
		return nil, err
	}
	q := finance.Filter{DepartmentID: req.Id, Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit}
	if q.DepartmentID == "all" {
		q.DepartmentID = ""
	} else if uuid.Validate(q.DepartmentID) != nil {
		return nil, invalidInput()
	}
	v, err := finance.ListSharedStudents(ctx, s.workflow, a, q, optionalString(req.Params.Q))
	if err != nil {
		return nil, err
	}
	return B4SharedStudents200JSONResponse(v), nil
}

func (s *server) B4SharedLessons(ctx context.Context, req B4SharedLessonsRequestObject) (B4SharedLessonsResponseObject, error) {
	a, err := sharedFinanceActor(ctx)
	if err != nil {
		return nil, err
	}
	q := finance.Filter{DepartmentID: req.Id, Cursor: optionalString(req.Params.Cursor), Limit: req.Params.Limit}
	v, err := finance.ListSharedLessons(ctx, s.workflow, a, q, req.Params.StudentId)
	if err != nil {
		return nil, err
	}
	return B4SharedLessons200JSONResponse(v), nil
}
