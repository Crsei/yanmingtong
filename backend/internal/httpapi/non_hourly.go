package httpapi

import "context"

func (s *server) ListNonHourlyRecords(ctx context.Context, req ListNonHourlyRecordsRequestObject) (ListNonHourlyRecordsResponseObject, error) {
	p := req.Params
	page, err := s.admin.ListNonHourlyRecords(ctx, state(ctx).session, optionalString(p.Department), optionalString(p.Cursor), p.Limit)
	if err != nil {
		return nil, err
	}
	return ListNonHourlyRecords200JSONResponse(page), nil
}

func (s *server) CreateNonHourlyRecord(ctx context.Context, req CreateNonHourlyRecordRequestObject) (CreateNonHourlyRecordResponseObject, error) {
	record, err := s.admin.CreateNonHourlyRecord(ctx, state(ctx).session, *req.Body)
	if err != nil {
		return nil, err
	}
	return CreateNonHourlyRecord201JSONResponse(record), nil
}

func (s *server) ReviewNonHourlyRecord(ctx context.Context, req ReviewNonHourlyRecordRequestObject) (ReviewNonHourlyRecordResponseObject, error) {
	record, err := s.admin.ReviewNonHourlyRecord(ctx, state(ctx).session, req.Id, *req.Body)
	if err != nil {
		return nil, err
	}
	return ReviewNonHourlyRecord200JSONResponse(record), nil
}
