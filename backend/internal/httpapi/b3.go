package httpapi

import (
	"context"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/teaching"
)

func (s *server) ListAdvisees(ctx context.Context, req ListAdviseesRequestObject) (ListAdviseesResponseObject, error) {
	v, err := teaching.ListAdvisees(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return ListAdvisees200JSONResponse(v), nil
}

func (s *server) RecordWeeklyFollowUp(ctx context.Context, req RecordWeeklyFollowUpRequestObject) (RecordWeeklyFollowUpResponseObject, error) {
	v, err := teaching.RecordWeeklyFollowUp(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return RecordWeeklyFollowUp201JSONResponse(v), nil
}

func (s *server) SendAdvisingMessages(ctx context.Context, req SendAdvisingMessagesRequestObject) (SendAdvisingMessagesResponseObject, error) {
	v, err := teaching.SendAdvisingMessages(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return SendAdvisingMessages201JSONResponse(v), nil
}

func (s *server) ListTeachingLibrary(ctx context.Context, req ListTeachingLibraryRequestObject) (ListTeachingLibraryResponseObject, error) {
	v, err := teaching.ListTeachingLibrary(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return ListTeachingLibrary200JSONResponse(v), nil
}

func (s *server) CreateTeachingMaterial(ctx context.Context, req CreateTeachingMaterialRequestObject) (CreateTeachingMaterialResponseObject, error) {
	v, err := teaching.CreateTeachingMaterial(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateTeachingMaterial201JSONResponse(v), nil
}

func (s *server) ReplaceMaterialAudience(ctx context.Context, req ReplaceMaterialAudienceRequestObject) (ReplaceMaterialAudienceResponseObject, error) {
	v, err := teaching.ReplaceMaterialAudience(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return ReplaceMaterialAudience200JSONResponse(v), nil
}

func (s *server) GetTeachingOverview(ctx context.Context, req GetTeachingOverviewRequestObject) (GetTeachingOverviewResponseObject, error) {
	v, err := teaching.GetTeachingOverview(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return GetTeachingOverview200JSONResponse(v), nil
}

func (s *server) GetTeachingTask(ctx context.Context, req GetTeachingTaskRequestObject) (GetTeachingTaskResponseObject, error) {
	v, err := teaching.GetTeachingTask(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetTeachingTask200JSONResponse(v), nil
}

func (s *server) RecordTeachingProgress(ctx context.Context, req RecordTeachingProgressRequestObject) (RecordTeachingProgressResponseObject, error) {
	v, err := teaching.RecordTeachingProgress(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return RecordTeachingProgress201JSONResponse(v), nil
}

func (s *server) GetLessonQuote(ctx context.Context, req GetLessonQuoteRequestObject) (GetLessonQuoteResponseObject, error) {
	p := req.Params
	v, err := teaching.GetLessonQuote(ctx, s.workflow, state(ctx).session.Actor, req.Id, p.OccurredOn, p.Category, p.Minutes, p.ActualHours)
	if err != nil {
		return nil, err
	}
	return GetLessonQuote200JSONResponse(v), nil
}

func (s *server) RecordTeachingLesson(ctx context.Context, req RecordTeachingLessonRequestObject) (RecordTeachingLessonResponseObject, error) {
	v, err := teaching.RecordTeachingLesson(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return RecordTeachingLesson201JSONResponse(v), nil
}

func (s *server) GetCompetitionCase(ctx context.Context, req GetCompetitionCaseRequestObject) (GetCompetitionCaseResponseObject, error) {
	v, err := teaching.GetCompetitionCase(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetCompetitionCase200JSONResponse(v), nil
}

func (s *server) SetCompetitionProgress(ctx context.Context, req SetCompetitionProgressRequestObject) (SetCompetitionProgressResponseObject, error) {
	v, err := teaching.SetCompetitionProgress(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return SetCompetitionProgress200JSONResponse(v), nil
}

func (s *server) SendCompetitionReminder(ctx context.Context, req SendCompetitionReminderRequestObject) (SendCompetitionReminderResponseObject, error) {
	v, err := teaching.SendCompetitionReminder(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return SendCompetitionReminder201JSONResponse(v), nil
}

func (s *server) GetPatentCase(ctx context.Context, req GetPatentCaseRequestObject) (GetPatentCaseResponseObject, error) {
	v, err := teaching.GetPatentCase(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetPatentCase200JSONResponse(v), nil
}

func (s *server) SetPatentProgress(ctx context.Context, req SetPatentProgressRequestObject) (SetPatentProgressResponseObject, error) {
	v, err := teaching.SetPatentProgress(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return SetPatentProgress200JSONResponse(v), nil
}

func (s *server) SendPatentReminder(ctx context.Context, req SendPatentReminderRequestObject) (SendPatentReminderResponseObject, error) {
	v, err := teaching.SendPatentReminder(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return SendPatentReminder201JSONResponse(v), nil
}

func (s *server) GetLessonProofPassword(ctx context.Context, req GetLessonProofPasswordRequestObject) (GetLessonProofPasswordResponseObject, error) {
	sess := state(ctx).session
	if sess.SystemPreview || sess.PreviewAdminID != "" {
		return nil, core.Fail(403, "preview_read_only", "岗位预览不能读取录屏密码。")
	}
	v, err := academic.LessonProofPassword(ctx, s.workflow, sess.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetLessonProofPassword200JSONResponse(v), nil
}
