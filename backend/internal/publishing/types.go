package publishing

import "time"

type Batch struct {
	ID         string     `json:"id"`
	SourceID   string     `json:"sourceId"`
	URL        string     `json:"url"`
	PolicyRef  string     `json:"policyRef"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Status     string     `json:"status"`
	Detail     string     `json:"detail"`
}

type Candidate struct {
	ID         string     `json:"id"`
	ResourceID string     `json:"resourceId"`
	BatchID    string     `json:"batchId"`
	SourceURL  string     `json:"sourceUrl"`
	CapturedAt time.Time  `json:"capturedAt"`
	Version    int64      `json:"version"`
	Classifier string     `json:"classifier"`
	Title      string     `json:"title"`
	Topic      string     `json:"topic"`
	School     string     `json:"school"`
	Deadline   *time.Time `json:"deadline,omitempty"`
	Body       string     `json:"body"`
}

type ReviewInput struct {
	Decision     string     `json:"decision"`
	Reason       string     `json:"reason"`
	Title        string     `json:"title"`
	Topic        string     `json:"topic"`
	School       string     `json:"school"`
	Deadline     *time.Time `json:"deadline,omitempty"`
	Preview      string     `json:"preview"`
	PublicListed bool       `json:"publicListed"`
	PublicFull   bool       `json:"publicFull,omitempty"`
	AssetID      *string    `json:"assetId,omitempty"`
}

type Review struct {
	ID           string     `json:"id"`
	CandidateID  string     `json:"candidateId"`
	Sequence     int64      `json:"sequence"`
	Decision     string     `json:"decision"`
	Reason       string     `json:"reason"`
	ActorID      string     `json:"actorId"`
	CreatedAt    time.Time  `json:"createdAt"`
	Title        string     `json:"title"`
	Topic        string     `json:"topic"`
	School       string     `json:"school"`
	Deadline     *time.Time `json:"deadline,omitempty"`
	Preview      string     `json:"preview"`
	PublicListed bool       `json:"publicListed"`
	PublicFull   bool       `json:"publicFull"`
	AssetID      *string    `json:"assetId,omitempty"`
}

type PublishInput struct {
	ReviewID         string `json:"reviewId"`
	ExpectedRevision int64  `json:"expectedRevision"`
	Reason           string `json:"reason"`
}

type WithdrawInput struct {
	ExpectedRevision int64  `json:"expectedRevision"`
	Reason           string `json:"reason"`
}

type Change struct {
	ID         string    `json:"id"`
	ResourceID string    `json:"resourceId"`
	ReviewID   string    `json:"reviewId"`
	Revision   int64     `json:"revision"`
	Action     string    `json:"action"`
	Reason     string    `json:"reason"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Preview struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Title    string     `json:"title"`
	Topic    string     `json:"topic"`
	School   string     `json:"school"`
	Deadline *time.Time `json:"deadline,omitempty"`
	Preview  string     `json:"preview"`
	Revision int64      `json:"revision"`
}

type Content struct {
	ID            string `json:"id"`
	Revision      int64  `json:"revision"`
	Title         string `json:"title"`
	Body          string `json:"body"`
	HasAttachment bool   `json:"hasAttachment"`
}

type Attachment struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type SubscribeInput struct {
	Enabled bool `json:"enabled"`
}

type Subscription struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

type Offer struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Product         string   `json:"product"`
	Version         int64    `json:"version"`
	Amount          int64    `json:"amount"`
	Currency        string   `json:"currency"`
	DurationSeconds int64    `json:"durationSeconds"`
	Resources       []string `json:"resources"`
}

type OrderInput struct {
	OfferID string `json:"offerId"`
}

type Order struct {
	ID             string `json:"id"`
	OfferID        string `json:"offerId"`
	Amount         int64  `json:"amount"`
	Currency       string `json:"currency"`
	ClientSecret   string `json:"clientSecret"`
	PublishableKey string `json:"publishableKey"`
}

type Entitlement struct {
	OrderID   string    `json:"orderId"`
	OfferID   string    `json:"offerId"`
	Resources []string  `json:"resources"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	Revoked   bool      `json:"revoked"`
}
