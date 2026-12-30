package finance

type ClaimInput struct {
	Kind        string `json:"kind"`
	SourceID    string `json:"sourceId"`
	EvidenceID  string `json:"evidenceId,omitempty"`
	Description string `json:"description"`
	Units       string `json:"units,omitempty"`
}

type RevisionInput struct {
	Revision int64 `json:"revision"`
}

type ResubmitInput struct {
	Revision    int64  `json:"revision"`
	EvidenceID  string `json:"evidenceId"`
	Description string `json:"description"`
	Units       string `json:"units,omitempty"`
}

type ReviewInput struct {
	Revision   int64  `json:"revision"`
	Decision   string `json:"decision"`
	Amount     string `json:"amount,omitempty"`
	EvidenceID string `json:"evidenceId,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

type SettlementInput struct {
	Month     string `json:"month"`
	Currency  string `json:"currency"`
	PayeeID   string `json:"payeeId"`
	Direction string `json:"direction"`
}

type PaymentInput struct {
	Key        string `json:"key"`
	PaidOn     string `json:"paidOn"`
	Amount     string `json:"amount"`
	EvidenceID string `json:"evidenceId"`
}

type ReceiptInput struct {
	Key         string `json:"key"`
	ReceivedOn  string `json:"receivedOn"`
	DueOn       string `json:"dueOn,omitempty"`
	Amount      string `json:"amount"`
	AccountType string `json:"accountType"`
	Company     string `json:"company"`
	EvidenceID  string `json:"evidenceId"`
}

type ExpenseInput struct {
	BudgetID    string `json:"budgetId"`
	Amount      string `json:"amount"`
	EvidenceID  string `json:"evidenceId"`
	Description string `json:"description"`
}

type BookInput struct {
	Name string `json:"name"`
}

type Book struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Claim struct {
	ID            string       `json:"id"`
	Revision      int64        `json:"revision"`
	State         string       `json:"state"`
	CanSubmit     bool         `json:"canSubmit"`
	CanResubmit   bool         `json:"canResubmit"`
	CanReview     bool         `json:"canReview"`
	Kind          string       `json:"kind"`
	Category      string       `json:"category"`
	SourceID      string       `json:"sourceId"`
	PayeeID       string       `json:"payeeId"`
	StudentID     string       `json:"studentId,omitempty"`
	OccurredOn    string       `json:"occurredOn"`
	Currency      string       `json:"currency"`
	Amount        string       `json:"amount"`
	Paid          string       `json:"paid"`
	Unpaid        string       `json:"unpaid"`
	Direction     string       `json:"direction"`
	Description   string       `json:"description"`
	EvidenceID    string       `json:"evidenceId,omitempty"`
	PolicyVersion string       `json:"policyVersion"`
	Units         string       `json:"units"`
	UnitRate      string       `json:"unitRate"`
	SettlementID  string       `json:"settlementId,omitempty"`
	LastPaymentOn string       `json:"lastPaymentOn,omitempty"`
	Lesson        *Lesson      `json:"lesson,omitempty"`
	Origin        *Origin      `json:"origin,omitempty"`
	Reviews       []Review     `json:"reviews"`
	Revisions     []Revision   `json:"revisions"`
	Allocations   []Allocation `json:"allocations"`
}

type Origin struct {
	Name            string `json:"name"`
	Reference       string `json:"reference"`
	Group           string `json:"group"`
	Basis           string `json:"basis"`
	Rate            string `json:"rate"`
	PatentID        string `json:"patentId,omitempty"`
	PatentType      string `json:"patentType,omitempty"`
	PatentName      string `json:"patentName,omitempty"`
	BookID          string `json:"bookId,omitempty"`
	OriginalClaimID string `json:"originalClaimId,omitempty"`
}

type Lesson struct {
	TeacherID        string       `json:"teacherId"`
	StudentID        string       `json:"studentId"`
	TeacherName      string       `json:"teacherName,omitempty"`
	StudentName      string       `json:"studentName,omitempty"`
	DeliveryID       string       `json:"deliveryId"`
	StartedAt        string       `json:"startedAt,omitempty"`
	EndedAt          string       `json:"endedAt,omitempty"`
	Minutes          int          `json:"minutes"`
	ManualHours      bool         `json:"manualHours,omitempty"`
	HasProofPassword bool         `json:"hasProofPassword,omitempty"`
	RecordedUnits    string       `json:"recordedUnits"`
	ProgressID       string       `json:"progressId"`
	Progress         int          `json:"progress"`
	Content          string       `json:"content"`
	HasProof         bool         `json:"hasProof"`
	HasAttendance    bool         `json:"hasAttendance"`
	ProofFileID      string       `json:"proofFileId,omitempty"`
	ProofURL         string       `json:"proofUrl,omitempty"`
	EntryCategory    string       `json:"entryCategory,omitempty"`
	TeacherNote      string       `json:"teacherNote,omitempty"`
	AttendanceFileID string       `json:"attendanceFileId,omitempty"`
	MinutesPerUnit   int          `json:"minutesPerUnit,omitempty"`
	Quote            *LessonQuote `json:"quote,omitempty"`
}

type Review struct {
	Revision   int64  `json:"revision"`
	Decision   string `json:"decision"`
	Reason     string `json:"reason"`
	ReviewerID string `json:"reviewerId"`
	EvidenceID string `json:"evidenceId,omitempty"`
	ReviewedAt string `json:"reviewedAt"`
}

type Revision struct {
	Revision    int64  `json:"revision"`
	Amount      string `json:"amount"`
	Units       string `json:"units"`
	Description string `json:"description"`
	EvidenceID  string `json:"evidenceId,omitempty"`
	Imported    bool   `json:"imported,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

type Allocation struct {
	PaymentID  string `json:"paymentId"`
	Amount     string `json:"amount"`
	PaidOn     string `json:"paidOn"`
	EvidenceID string `json:"evidenceId"`
}

type Claims struct {
	Items []Claim `json:"items"`
}

type Settlement struct {
	ID        string  `json:"id"`
	Month     string  `json:"month"`
	PayeeID   string  `json:"payeeId"`
	Direction string  `json:"direction"`
	Currency  string  `json:"currency"`
	Total     string  `json:"total"`
	Paid      string  `json:"paid"`
	Unpaid    string  `json:"unpaid"`
	Lines     []Claim `json:"lines"`
}

type Payment struct {
	ID           string `json:"id"`
	Amount       string `json:"amount"`
	SettlementID string `json:"settlementId"`
	PaidOn       string `json:"paidOn"`
	EvidenceID   string `json:"evidenceId"`
}

type Receipt struct {
	ID          string `json:"id"`
	ContractID  string `json:"contractId"`
	Currency    string `json:"currency"`
	Amount      string `json:"amount"`
	Receivable  string `json:"receivable"`
	Received    string `json:"received"`
	Outstanding string `json:"outstanding"`
	ReceivedOn  string `json:"receivedOn"`
	DueOn       string `json:"dueOn,omitempty"`
	AccountType string `json:"accountType"`
	Company     string `json:"company"`
	EvidenceID  string `json:"evidenceId"`
}

type Balance struct {
	Currency  string `json:"currency"`
	Accrued   string `json:"accrued"`
	Paid      string `json:"paid"`
	Unpaid    string `json:"unpaid"`
	Estimated string `json:"estimated"`
}

type StudentBook struct {
	StudentID string    `json:"studentId"`
	Totals    []Balance `json:"totals"`
	Entries   []Claim   `json:"entries"`
}

type TeacherBook struct {
	TeacherID string    `json:"teacherId"`
	Months    []Monthly `json:"months"`
	Entries   []Claim   `json:"entries"`
}

type Monthly struct {
	Month    string `json:"month"`
	Currency string `json:"currency"`
	Accrued  string `json:"accrued"`
	Paid     string `json:"paid"`
	Unpaid   string `json:"unpaid"`
}

type DepartmentBook struct {
	DepartmentID string    `json:"departmentId"`
	Students     int       `json:"students"`
	Totals       []Balance `json:"totals"`
	Costs        []Cost    `json:"costs"`
	Entries      []Claim   `json:"entries"`
}

type Cost struct {
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Currency string `json:"currency"`
	Accrued  string `json:"accrued"`
	Paid     string `json:"paid"`
}

type Performance struct {
	Students   int              `json:"students"`
	Currencies []Operating      `json:"currencies"`
	Entries    []OperatingEntry `json:"entries"`
}
type OperatingEntry struct {
	ID          string `json:"id"`
	StudentID   string `json:"studentId,omitempty"`
	Kind        string `json:"kind"`
	Category    string `json:"category"`
	OccurredOn  string `json:"occurredOn"`
	Description string `json:"description"`
	State       string `json:"state"`
	Currency    string `json:"currency"`
	Accrued     string `json:"accrued"`
	Paid        string `json:"paid"`
}

type Operating struct {
	Currency    string `json:"currency"`
	Receivable  string `json:"receivable"`
	Received    string `json:"received"`
	Outstanding string `json:"outstanding"`
	Accrued     string `json:"accrued"`
	Paid        string `json:"paid"`
	Estimated   string `json:"estimated"`
	CashBalance string `json:"cashBalance"`
}

type Quality struct {
	Students         int    `json:"students"`
	AverageProgress  string `json:"averageProgress"`
	OverdueTasks     int    `json:"overdueTasks"`
	RiskStudents     int    `json:"riskStudents"`
	FollowedStudents int    `json:"followedStudents"`
	FollowupEligible int    `json:"followupEligible"`
	FollowupPercent  string `json:"followupPercent,omitempty"`
	LessonMinutes    int    `json:"lessonMinutes"`
	Outcomes         int    `json:"outcomes"`
}

type People struct {
	Items []Person `json:"items"`
}

type Person struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

type Dividend struct {
	ID             string `json:"id"`
	DepartmentID   string `json:"departmentId"`
	DepartmentName string `json:"departmentName"`
	Currency       string `json:"currency"`
	Amount         string `json:"amount"`
	SettledOn      string `json:"settledOn,omitempty"`
	EvidenceRef    string `json:"evidenceRef,omitempty"`
}

type DividendDepartment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

type Dividends struct {
	Departments []DividendDepartment `json:"departments"`
	Items       []Dividend           `json:"items"`
	Totals      []Sum                `json:"totals"`
}

type Sum struct {
	Currency  string `json:"currency"`
	Amount    string `json:"amount"`
	Settled   string `json:"settled"`
	Unsettled string `json:"unsettled"`
	Count     int    `json:"count"`
}

type Source struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Category    string  `json:"category"`
	OccurredOn  string  `json:"occurredOn"`
	PayeeID     string  `json:"payeeId"`
	StudentID   string  `json:"studentId,omitempty"`
	Currency    string  `json:"currency,omitempty"`
	Basis       string  `json:"basis"`
	Description string  `json:"description"`
	Lesson      *Lesson `json:"lesson,omitempty"`
}

type Sources struct {
	Items []Source `json:"items"`
}
