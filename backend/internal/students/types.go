package students

type Program struct {
	LeadID        string `json:"leadId"`
	SchoolMajor   string `json:"schoolMajor"`
	Source        string `json:"source"`
	ClassType     string `json:"classType"`
	Cohort        string `json:"cohort"`
	TargetSchool  string `json:"targetSchool,omitempty"`
	ServiceStatus string `json:"serviceStatus,omitempty"`
}

type Profile struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	School           *string   `json:"school,omitempty"`
	Grade            *string   `json:"grade,omitempty"`
	Major            *string   `json:"major,omitempty"`
	Programs         []Program `json:"programs"`
	AdmissionActions []string  `json:"admissionActions,omitempty"`
}

type EducationInput struct {
	School string `json:"school"`
	Grade  string `json:"grade"`
	Major  string `json:"major"`
}

type Task struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	Content   string  `json:"content"`
	Target    string  `json:"target"`
	Status    string  `json:"status"`
	Completed bool    `json:"completed"`
	Deadline  *string `json:"deadline,omitempty"`
	TeacherID *string `json:"teacherId,omitempty"`
	AdvisorID *string `json:"advisorId,omitempty"`
	Version   int64   `json:"version"`
}

type Progress struct {
	ID          string `json:"id"`
	DeliveryID  string `json:"deliveryId"`
	Percent     int    `json:"percent"`
	Description string `json:"description"`
	CreatedAt   string `json:"createdAt"`
}

type Message struct {
	ID         string  `json:"id"`
	SenderID   string  `json:"senderId"`
	SenderRole string  `json:"senderRole"`
	Body       string  `json:"body"`
	FileID     *string `json:"fileId,omitempty"`
	DispatchID *string `json:"dispatchId,omitempty"`
	CreatedAt  string  `json:"createdAt"`
}

type CaseDetail struct {
	Status      *string `json:"status,omitempty"`
	Percent     *int    `json:"percent,omitempty"`
	ResultURL   *string `json:"resultUrl,omitempty"`
	Attribution *string `json:"attribution,omitempty"`
}

type Case struct {
	DeliveryID string     `json:"deliveryId"`
	Kind       string     `json:"kind"`
	Detail     CaseDetail `json:"detail"`
}

type Material struct {
	ID         string  `json:"id"`
	FileID     string  `json:"fileId"`
	Category   string  `json:"category"`
	Title      string  `json:"title"`
	DeliveryID *string `json:"deliveryId,omitempty"`
	CreatedAt  string  `json:"createdAt"`
}

type MaterialInput struct {
	FileID     string  `json:"fileId"`
	Category   string  `json:"category"`
	Title      string  `json:"title"`
	DeliveryID *string `json:"deliveryId,omitempty"`
}

type MaterialShare struct {
	DeliveryID *string `json:"deliveryId,omitempty"`
}

type Dashboard struct {
	Profile   Profile    `json:"profile"`
	Tasks     []Task     `json:"tasks"`
	Progress  []Progress `json:"progress"`
	Outcomes  []Case     `json:"outcomes"`
	Messages  []Message  `json:"messages"`
	Materials []Material `json:"materials"`
}

type Weekly struct {
	ID              string `json:"id"`
	OccurredOn      string `json:"occurredOn"`
	ContactResult   string `json:"contactResult"`
	Output          string `json:"output"`
	Feedback        string `json:"feedback"`
	TeacherProgress string `json:"teacherProgress"`
	Issue           string `json:"issue"`
	RiskLevel       string `json:"riskLevel"`
	Risk            string `json:"risk"`
}

type Lesson struct {
	ID          string  `json:"id"`
	DeliveryID  string  `json:"deliveryId"`
	TeacherID   string  `json:"teacherId"`
	OccurredOn  string  `json:"occurredOn"`
	Minutes     int     `json:"minutes"`
	Units       string  `json:"units"`
	ProofFileID *string `json:"proofFileId,omitempty"`
	ProofURL    *string `json:"proofUrl,omitempty"`
}

type Ticket struct {
	ID        string  `json:"id"`
	Content   string  `json:"content"`
	CreatedAt string  `json:"createdAt"`
	ClosedAt  *string `json:"closedAt,omitempty"`
}

type Learning struct {
	Tickets   []Ticket   `json:"tickets"`
	Tasks     []Task     `json:"tasks"`
	Progress  []Progress `json:"progress"`
	Weekly    []Weekly   `json:"weekly"`
	Lessons   []Lesson   `json:"lessons"`
	Outcomes  []Case     `json:"outcomes"`
	Materials []Material `json:"materials"`
}

type Contract struct {
	ID          string  `json:"id"`
	Currency    string  `json:"currency"`
	Receivable  string  `json:"receivable"`
	Received    string  `json:"received"`
	Outstanding string  `json:"outstanding"`
	DueOn       *string `json:"dueOn,omitempty"`
}

type Contracts struct {
	Contracts []Contract `json:"contracts"`
	Tasks     []Task     `json:"tasks"`
}

type Services struct {
	Tasks []Task `json:"tasks"`
}

type Balance struct {
	Currency string `json:"currency"`
	Accrued  string `json:"accrued"`
	Paid     string `json:"paid"`
}

type CostLine struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	Category     string  `json:"category"`
	PayeeID      string  `json:"payeeId"`
	Currency     string  `json:"currency"`
	Direction    string  `json:"direction"`
	Amount       string  `json:"amount"`
	Paid         string  `json:"paid"`
	Outstanding  string  `json:"outstanding"`
	State        string  `json:"state"`
	SettlementID *string `json:"settlementId,omitempty"`
}

type Finance struct {
	Lines     []CostLine `json:"lines"`
	Contracts []Contract `json:"contracts"`
	Costs     []Balance  `json:"costs"`
}

type ApplyInput struct {
	OpportunityID string  `json:"opportunityId"`
	Note          *string `json:"note,omitempty"`
}

type Transition struct {
	Stage           string `json:"stage"`
	ExpectedVersion int64  `json:"expectedVersion"`
	Note            string `json:"note"`
}

type ApplicationEvent struct {
	Version    int64  `json:"version"`
	Stage      string `json:"stage"`
	Note       string `json:"note"`
	RecordedAt string `json:"recordedAt"`
}

type Application struct {
	ID            string             `json:"id"`
	OpportunityID string             `json:"opportunityId"`
	Title         string             `json:"title"`
	Kind          string             `json:"kind"`
	School        string             `json:"school"`
	Stage         string             `json:"stage"`
	Version       int64              `json:"version"`
	History       []ApplicationEvent `json:"history"`
}

type OutcomeInput struct {
	Outcome       string  `json:"outcome"`
	Destination   *string `json:"destination,omitempty"`
	ApplicationID *string `json:"applicationId,omitempty"`
	Reason        string  `json:"reason"`
}

type CorrectInput struct {
	ExpectedVersion int64   `json:"expectedVersion"`
	Outcome         string  `json:"outcome"`
	Destination     *string `json:"destination,omitempty"`
	ApplicationID   *string `json:"applicationId,omitempty"`
	Reason          string  `json:"reason"`
}

type DecisionInput struct {
	ExpectedVersion int64  `json:"expectedVersion"`
	Reason          string `json:"reason"`
}

type Admission struct {
	Outcome       string  `json:"outcome"`
	Destination   string  `json:"destination"`
	ApplicationID *string `json:"applicationId,omitempty"`
	Frozen        bool    `json:"frozen"`
	Version       int64   `json:"version"`
}

type AdmissionEvent struct {
	Action        string  `json:"action"`
	Outcome       string  `json:"outcome"`
	Destination   string  `json:"destination"`
	ApplicationID *string `json:"applicationId,omitempty"`
	Frozen        bool    `json:"frozen"`
	Version       int64   `json:"version"`
	Reason        string  `json:"reason"`
	ActorID       string  `json:"actorId"`
	BindingID     string  `json:"bindingId"`
	ApprovalRef   *string `json:"approvalRef,omitempty"`
	RecordedAt    string  `json:"recordedAt"`
}

type Results struct {
	Applications []Application    `json:"applications"`
	Admission    *Admission       `json:"admission,omitempty"`
	History      []AdmissionEvent `json:"history"`
}

type OwnResults struct {
	Applications []Application `json:"applications"`
	Admission    *Admission    `json:"admission,omitempty"`
}
