package httpapi

import (
	"context"

	"yanmingtong/backend/internal/announcements"
)

func (s *server) ListAnnouncementRecipients(ctx context.Context, _ ListAnnouncementRecipientsRequestObject) (ListAnnouncementRecipientsResponseObject, error) {
	v, err := announcements.ListRecipients(ctx, s.workflow, state(ctx).session.Actor)
	if err != nil {
		return nil, err
	}
	return ListAnnouncementRecipients200JSONResponse(v), nil
}

func (s *server) PublishAnnouncement(ctx context.Context, req PublishAnnouncementRequestObject) (PublishAnnouncementResponseObject, error) {
	v, err := announcements.Publish(ctx, s.workflow, state(ctx).session.Actor, *req.Body, req.Params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	return PublishAnnouncement201JSONResponse(v), nil
}

func (s *server) ListAnnouncements(ctx context.Context, req ListAnnouncementsRequestObject) (ListAnnouncementsResponseObject, error) {
	p := req.Params
	v, err := announcements.List(ctx, s.workflow, state(ctx).session.Actor, announcements.Filter{
		Keyword: p.Keyword, From: p.From, To: p.To, Cursor: p.Cursor, Limit: p.Limit,
	})
	if err != nil {
		return nil, err
	}
	return ListAnnouncements200JSONResponse(v), nil
}

func (s *server) GetAnnouncement(ctx context.Context, req GetAnnouncementRequestObject) (GetAnnouncementResponseObject, error) {
	v, err := announcements.Get(ctx, s.workflow, state(ctx).session.Actor, req.Id)
	if err != nil {
		return nil, err
	}
	return GetAnnouncement200JSONResponse(v), nil
}
