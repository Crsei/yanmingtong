package httpapi

import (
	"context"

	"yanmingtong/backend/internal/academic"
)

func (s *server) ListAcademicDeliveryReminders(ctx context.Context, req ListAcademicDeliveryRemindersRequestObject) (ListAcademicDeliveryRemindersResponseObject, error) {
	v, err := academic.DeliveryReminders(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return ListAcademicDeliveryReminders200JSONResponse(v), nil
}

func (s *server) SendAcademicDeliveryReminder(ctx context.Context, req SendAcademicDeliveryReminderRequestObject) (SendAcademicDeliveryReminderResponseObject, error) {
	v, err := academic.SendDeliveryReminder(ctx, s.workflow, state(ctx).session.Actor, req.Id, *req.Body, req.Params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	return SendAcademicDeliveryReminder201JSONResponse(v), nil
}

func (s *server) GetAcademicDeliveryReminder(ctx context.Context, req GetAcademicDeliveryReminderRequestObject) (GetAcademicDeliveryReminderResponseObject, error) {
	v, err := academic.GetDeliveryReminder(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAcademicDeliveryReminder200JSONResponse(v), nil
}
