package httpapi

import (
	"context"
	"yanmingtong/backend/internal/students"
)

func (s *server) ListDirectorStudents(ctx context.Context, req ListDirectorStudentsRequestObject) (ListDirectorStudentsResponseObject, error) {
	limit := 20
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	v, e := students.ListDirectorStudents(ctx, s.workflow, state(ctx).session.Actor, optionalString(req.Params.Q), optionalString(req.Params.Cursor), limit)
	if e != nil {
		return nil, e
	}
	return ListDirectorStudents200JSONResponse(v), nil
}
func (s *server) GetStudentOverview(ctx context.Context, req GetStudentOverviewRequestObject) (GetStudentOverviewResponseObject, error) {
	v, e := students.GetStudentOverview(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentOverview200JSONResponse(v), nil
}
func (s *server) GetStudentProfile(ctx context.Context, req GetStudentProfileRequestObject) (GetStudentProfileResponseObject, error) {
	v, e := students.GetStudentProfile(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentProfile200JSONResponse(v), nil
}
func (s *server) GetStudentContracts(ctx context.Context, req GetStudentContractsRequestObject) (GetStudentContractsResponseObject, error) {
	v, e := students.GetStudentContracts(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentContracts200JSONResponse(v), nil
}
func (s *server) GetStudentServices(ctx context.Context, req GetStudentServicesRequestObject) (GetStudentServicesResponseObject, error) {
	v, e := students.GetStudentServices(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentServices200JSONResponse(v), nil
}
func (s *server) GetStudentLearning(ctx context.Context, req GetStudentLearningRequestObject) (GetStudentLearningResponseObject, error) {
	v, e := students.GetStudentLearning(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentLearning200JSONResponse(v), nil
}
func (s *server) GetStudentFinance(ctx context.Context, req GetStudentFinanceRequestObject) (GetStudentFinanceResponseObject, error) {
	v, e := students.GetStudentFinance(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentFinance200JSONResponse(v), nil
}
func (s *server) GetStudentAdmissions(ctx context.Context, req GetStudentAdmissionsRequestObject) (GetStudentAdmissionsResponseObject, error) {
	v, e := students.GetStudentAdmissions(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if e != nil {
		return nil, e
	}
	return GetStudentAdmissions200JSONResponse(v), nil
}
func (s *server) GetStudentDashboard(ctx context.Context, req GetStudentDashboardRequestObject) (GetStudentDashboardResponseObject, error) {
	v, e := students.GetStudentDashboard(ctx, s.workflow, state(ctx).session.Actor)
	if e != nil {
		return nil, e
	}
	return GetStudentDashboard200JSONResponse(v), nil
}
func (s *server) PutOwnEducation(ctx context.Context, req PutOwnEducationRequestObject) (PutOwnEducationResponseObject, error) {
	v, e := students.PutOwnEducation(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return PutOwnEducation200JSONResponse(v), nil
}
func (s *server) CreateOwnMaterial(ctx context.Context, req CreateOwnMaterialRequestObject) (CreateOwnMaterialResponseObject, error) {
	v, e := students.CreateOwnMaterial(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return CreateOwnMaterial201JSONResponse(v), nil
}
func (s *server) SetOwnMaterialTask(ctx context.Context, req SetOwnMaterialTaskRequestObject) (SetOwnMaterialTaskResponseObject, error) {
	v, e := students.SetOwnMaterialTask(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return SetOwnMaterialTask200JSONResponse(v), nil
}
func (s *server) GetOwnAdmissions(ctx context.Context, req GetOwnAdmissionsRequestObject) (GetOwnAdmissionsResponseObject, error) {
	v, e := students.GetOwnAdmissions(ctx, s.workflow, state(ctx).session.Actor)
	if e != nil {
		return nil, e
	}
	return GetOwnAdmissions200JSONResponse(v), nil
}
func (s *server) RecordOwnApplication(ctx context.Context, req RecordOwnApplicationRequestObject) (RecordOwnApplicationResponseObject, error) {
	v, e := students.RecordOwnApplication(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return RecordOwnApplication201JSONResponse(v), nil
}
func (s *server) TransitionOwnApplication(ctx context.Context, req TransitionOwnApplicationRequestObject) (TransitionOwnApplicationResponseObject, error) {
	v, e := students.TransitionOwnApplication(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return TransitionOwnApplication200JSONResponse(v), nil
}
func (s *server) RecordOwnOutcome(ctx context.Context, req RecordOwnOutcomeRequestObject) (RecordOwnOutcomeResponseObject, error) {
	v, e := students.RecordOwnOutcome(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if e != nil {
		return nil, e
	}
	return RecordOwnOutcome201JSONResponse(v), nil
}
func (s *server) CorrectStudentOutcome(ctx context.Context, req CorrectStudentOutcomeRequestObject) (CorrectStudentOutcomeResponseObject, error) {
	v, e := students.CorrectStudentOutcome(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return CorrectStudentOutcome200JSONResponse(v), nil
}
func (s *server) ArchiveStudentOutcome(ctx context.Context, req ArchiveStudentOutcomeRequestObject) (ArchiveStudentOutcomeResponseObject, error) {
	v, e := students.ArchiveStudentOutcome(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return ArchiveStudentOutcome200JSONResponse(v), nil
}
func (s *server) ReopenStudentOutcome(ctx context.Context, req ReopenStudentOutcomeRequestObject) (ReopenStudentOutcomeResponseObject, error) {
	v, e := students.ReopenStudentOutcome(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if e != nil {
		return nil, e
	}
	return ReopenStudentOutcome200JSONResponse(v), nil
}
