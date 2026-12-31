// Package acquisition owns the acquisition-to-contract transaction and its role-specific projections.
package acquisition

import "time"

// Amounts are decimal strings, IDs are UUID strings. Civil dates use YYYY-MM-DD.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}
type PageQuery struct {
	Cursor string
	Limit  int
}
type LeadQuery struct {
	PageQuery
	Search, Status, Origin string
	FilterFollow           bool
}
type PromotionInput struct {
	Platform string `json:"platform"`
	Account  string `json:"account"`
	URL      string `json:"url"`
	Notes    string `json:"notes,omitempty"`
}
type Promotion struct {
	PromotionInput
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
}
type ReferralInput struct {
	WechatName   string    `json:"wechatName"`
	CustomerName string    `json:"customerName,omitempty"`
	GroupedAt    time.Time `json:"groupedAt"`
	Direction    string    `json:"direction"`
	Intention    string    `json:"intention"`
	Source       string    `json:"source"`
	UnitPrice    string    `json:"unitPrice"`
	Currency     string    `json:"currency"`
	PromotionID  string    `json:"promotionId,omitempty"`
}
type Referral struct {
	ReferralInput
	ID     string `json:"id"`
	Signed bool   `json:"signed"`
}

// The sales inbox identifies a same-department referral without exposing another seller's lead or contract.
type ReferralOffer struct {
	ID           string    `json:"id"`
	WechatName   string    `json:"wechatName"`
	CustomerName string    `json:"customerName,omitempty"`
	Direction    string    `json:"direction"`
	Source       string    `json:"source"`
	Intention    string    `json:"intention"`
	GroupedAt    time.Time `json:"groupedAt"`
}
type LeadInput struct {
	Phone         string `json:"phone,omitempty"`
	Note          string `json:"note,omitempty"`
	ResponsibleID string `json:"responsibleId,omitempty"`
	InitialStatus string `json:"initialStatus,omitempty"`
	CustomerName  string `json:"customerName"`
	Nickname      string `json:"nickname,omitempty"`
	Date          string `json:"date"`
	Source        string `json:"source"`
	Project       string `json:"project"`
	SchoolMajor   string `json:"schoolMajor"`
	TeacherID     string `json:"teacherId,omitempty"`
	QuotedAmount  string `json:"quotedAmount,omitempty"`
	Currency      string `json:"currency"`
	ReferralID    string `json:"referralId,omitempty"`
	MatchReason   string `json:"matchReason,omitempty"`
}
type LeadEdit struct {
	FollowStatus    string    `json:"followStatus,omitempty"`
	ExpectedVersion int64     `json:"expectedVersion"`
	Profile         LeadInput `json:"profile"`
}
type Lead struct {
	FollowStatus    string     `json:"followStatus,omitempty"`
	CustomerNumber  string     `json:"customerNumber,omitempty"`
	ResponsibleName string     `json:"responsibleName,omitempty"`
	UpdatedAt       *time.Time `json:"updatedAt,omitempty"`
	UpdatedBy       string     `json:"updatedBy,omitempty"`
	OriginalName    string     `json:"originalName,omitempty"`
	AcademicHead    string     `json:"academicHead,omitempty"`
	Unassigned      int        `json:"unassigned,omitempty"`
	CollectionView
	LeadInput
	ID             string `json:"id"`
	SalesID        string `json:"salesId"`
	DepartmentID   string `json:"departmentId"`
	Origin         string `json:"origin"`
	Status         string `json:"status"`
	Signed         bool   `json:"signed"`
	Version        int64  `json:"version"`
	ContractAmount string `json:"contractAmount,omitempty"`
	StudentID      string `json:"studentId,omitempty"`
	ContractID     string `json:"contractId,omitempty"`
	OriginalFileID string `json:"originalFileId,omitempty"`
	SignedOn       string `json:"signedOn,omitempty"`

	ContractNumber     string `json:"contractNumber,omitempty"`
	BusinessDepartment string `json:"businessDepartment,omitempty"`
	BloggerName        string `json:"bloggerName,omitempty"`
	Intermediary       string `json:"intermediary,omitempty"`
	Referrer           string `json:"referrer,omitempty"`
}
type FollowInput struct {
	ExpectedVersion int64  `json:"expectedVersion"`
	Status          string `json:"status"`
	Note            string `json:"note"`
}
type Follow struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Note      string    `json:"note"`
	ActorID   string    `json:"actorId"`
	CreatedAt time.Time `json:"createdAt"`
	Version   int64     `json:"version"`
}
type LinkInput struct {
	ExpectedVersion int64  `json:"expectedVersion"`
	ReferralID      string `json:"referralId"`
	MatchReason     string `json:"matchReason"`
}
type Candidate struct {
	StudentID    string `json:"studentId"`
	CustomerName string `json:"customerName"`
	Nickname     string `json:"nickname,omitempty"`
}
type ServiceProfile struct {
	MajorName     string `json:"majorName,omitempty"`
	Level         string `json:"level,omitempty"`
	TargetSchool  string `json:"targetSchool,omitempty"`
	Destination   string `json:"destination,omitempty"`
	EntryDate     string `json:"entryDate,omitempty"`
	Cohort        string `json:"cohort,omitempty"`
	ClassType     string `json:"classType,omitempty"`
	MajorID       string `json:"majorId,omitempty"`
	AdvisorID     string `json:"advisorId,omitempty"`
	ServiceStatus string `json:"serviceStatus,omitempty"`
}
type Deliverable struct {
	Category    string `json:"category,omitempty"`
	TeacherName string `json:"teacherName,omitempty"`
	Content     string `json:"content"`
	Target      string `json:"target,omitempty"`
	Deadline    string `json:"deadline,omitempty"`
	Status      string `json:"status,omitempty"`
	Notes       string `json:"notes,omitempty"`
}
type Delivery struct {
	Deliverable
	ID string `json:"id,omitempty"`
}
type PlanInput struct {
	ExpectedVersion int64          `json:"expectedVersion"`
	ServiceProfile  ServiceProfile `json:"serviceProfile"`
	DeliveryItems   []Delivery     `json:"deliveryItems"`
}
type PlanView struct {
	Template       *DeliveryTemplate `json:"template,omitempty"`
	ServiceProfile ServiceProfile    `json:"serviceProfile"`
	DeliveryItems  []Delivery        `json:"deliveryItems"`
	Version        int64             `json:"version"`
}
type SignInput struct {
	Template        *DeliveryTemplate `json:"template,omitempty"`
	Plan            *PlanInput        `json:"plan,omitempty"`
	Collection      *Collection       `json:"collection,omitempty"`
	ExpectedVersion int64             `json:"expectedVersion"`
	StudentChoice   string            `json:"studentChoice"`
	StudentID       string            `json:"studentId,omitempty"`
	MatchReason     string            `json:"matchReason"`
	OriginalFileID  string            `json:"originalFileId"`
	Amount          string            `json:"amount"`
	Currency        string            `json:"currency"`
	SignedOn        string            `json:"signedOn"`
}
type SignResult struct {
	ContractID string `json:"contractId"`
	StudentID  string `json:"studentId"`
	Version    int64  `json:"version"`
}
type Staff struct {
	SalesID   string `json:"salesId,omitempty"`
	TeacherID string `json:"teacherId,omitempty"`
	AdvisorID string `json:"advisorId,omitempty"`
}
type AcademicIntake struct {
	CustomerNumber string         `json:"customerNumber,omitempty"`
	SalesName      string         `json:"salesName,omitempty"`
	Project        string         `json:"project,omitempty"`
	SchoolMajor    string         `json:"schoolMajor,omitempty"`
	Phone          string         `json:"phone,omitempty"`
	Nickname       string         `json:"nickname,omitempty"`
	Note           string         `json:"note,omitempty"`
	ID             string         `json:"id"`
	Direct         bool           `json:"direct,omitempty"`
	StudentID      string         `json:"studentId"`
	CustomerName   string         `json:"customerName"`
	ServiceProfile ServiceProfile `json:"serviceProfile"`
	DeliveryItems  []Delivery     `json:"deliveryItems"`
	AssignedStaff  Staff          `json:"assignedStaff"`
}
type FinanceIntake struct {
	Template *DeliveryTemplate `json:"template,omitempty"`
	CollectionView
	ContractNumber  string `json:"contractNumber,omitempty"`
	ID              string `json:"id"`
	ContractID      string `json:"contractId"`
	StudentID       string `json:"studentId"`
	CustomerName    string `json:"customerName"`
	Nickname        string `json:"nickname,omitempty"`
	Source          string `json:"source"`
	Project         string `json:"project"`
	SchoolMajor     string `json:"schoolMajor"`
	SalesID         string `json:"salesId"`
	TeacherID       string `json:"teacherId,omitempty"`
	Amount          string `json:"amount"`
	Currency        string `json:"currency"`
	OriginalFileRef string `json:"originalFileRef"`
	SignedOn        string `json:"signedOn"`
	ReceiptStatus   string `json:"receiptStatus"`
}
type FeeTotals struct {
	Total  string `json:"total"`
	Paid   string `json:"paid"`
	Unpaid string `json:"unpaid"`
}
type FeeGroup struct {
	Group string `json:"group"`
	FeeTotals
}
type FeeSource struct {
	ID          string `json:"id"`
	ContractID  string `json:"contractId"`
	StudentID   string `json:"studentId"`
	Category    string `json:"category"`
	Group       string `json:"group"`
	PayeeID     string `json:"payeeId"`
	Currency    string `json:"currency"`
	Month       string `json:"month"`
	RuleVersion string `json:"ruleVersion"`
	FeeTotals
}
type FeeStatement struct {
	StudentID string          `json:"studentId"`
	Currency  string          `json:"currency"`
	Overall   FeeTotals       `json:"overall"`
	Groups    []FeeGroup      `json:"groups"`
	Sources   Page[FeeSource] `json:"sources"`
}
