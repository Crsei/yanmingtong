// Package academic controls signed fulfillment plans and task assignments.
package academic

type PlanPatch struct {
	LeadID           string  `json:"leadId"`
	ExpectedVersion  int64   `json:"expectedVersion"`
	Level            *string `json:"level,omitempty"`
	TargetSchool     *string `json:"targetSchool,omitempty"`
	Destination      *string `json:"destination,omitempty"`
	EntryDate        *string `json:"entryDate,omitempty"`
	ClearEntryDate   *bool   `json:"clearEntryDate,omitempty"`
	Cohort           *string `json:"cohort,omitempty"`
	ClassType        *string `json:"classType,omitempty"`
	MajorID          *string `json:"majorId,omitempty"`
	ClearMajor       *bool   `json:"clearMajor,omitempty"`
	AdvisorBindingID *string `json:"advisorBindingId,omitempty"`
	ClearAdvisor     *bool   `json:"clearAdvisor,omitempty"`
	ServiceStatus    *string `json:"serviceStatus,omitempty"`
}

type Plan struct {
	LeadID           string  `json:"leadId"`
	StudentID        string  `json:"studentId"`
	Version          int64   `json:"version"`
	Level            string  `json:"level"`
	TargetSchool     string  `json:"targetSchool"`
	Destination      string  `json:"destination"`
	EntryDate        *string `json:"entryDate,omitempty"`
	Cohort           string  `json:"cohort"`
	ClassType        string  `json:"classType"`
	MajorID          *string `json:"majorId,omitempty"`
	AdvisorBindingID *string `json:"advisorBindingId,omitempty"`
	ServiceStatus    string  `json:"serviceStatus"`
}

type PlanList struct {
	Items []Plan `json:"items"`
}

type ServiceInput struct {
	LeadID           string  `json:"leadId"`
	Kind             string  `json:"kind"`
	Content          string  `json:"content"`
	Target           string  `json:"target"`
	Deadline         *string `json:"deadline,omitempty"`
	Status           string  `json:"status"`
	Notes            *string `json:"notes,omitempty"`
	TeacherBindingID *string `json:"teacherBindingId,omitempty"`
}

type DeliveryPatch struct {
	ExpectedVersion int64   `json:"expectedVersion"`
	Kind            *string `json:"kind,omitempty"`
	Content         *string `json:"content,omitempty"`
	Target          *string `json:"target,omitempty"`
	Deadline        *string `json:"deadline,omitempty"`
	ClearDeadline   *bool   `json:"clearDeadline,omitempty"`
	Status          *string `json:"status,omitempty"`
	Notes           *string `json:"notes,omitempty"`
}

type Assignment struct {
	ExpectedVersion  int64   `json:"expectedVersion"`
	TeacherBindingID *string `json:"teacherBindingId,omitempty"`
}

type Delivery struct {
	Category         string  `json:"category,omitempty"`
	ID               string  `json:"id"`
	LeadID           string  `json:"leadId"`
	StudentID        string  `json:"studentId"`
	Kind             string  `json:"kind"`
	Content          string  `json:"content"`
	Target           string  `json:"target"`
	Deadline         *string `json:"deadline,omitempty"`
	Status           string  `json:"status"`
	Notes            string  `json:"notes"`
	TeacherID        *string `json:"teacherId,omitempty"`
	TeacherBindingID *string `json:"teacherBindingId,omitempty"`
	AdvisorID        *string `json:"advisorId,omitempty"`
	Completed        bool    `json:"completed"`
	Version          int64   `json:"version"`
}

type DeliveryHistory struct {
	Items []Delivery `json:"items"`
}

type TicketInput struct {
	StudentID   string   `json:"studentId"`
	Content     string   `json:"content"`
	Source      string   `json:"source"`
	DeliveryIDs []string `json:"deliveryIds"`
	Deadline    *string  `json:"deadline,omitempty"`
}

type Mention struct {
	DeliveryID       string `json:"deliveryId"`
	TeacherBindingID string `json:"teacherBindingId"`
	TeacherName      string `json:"teacherName,omitempty"`
	Content          string `json:"content,omitempty"`
	Kind             string `json:"kind,omitempty"`
	Active           *bool  `json:"active,omitempty"`
}

type Ticket struct {
	ID           string           `json:"id"`
	StudentID    string           `json:"studentId"`
	Content      string           `json:"content"`
	Source       string           `json:"source"`
	ActorID      string           `json:"actorId"`
	CreatedAt    string           `json:"createdAt"`
	ClosedAt     *string          `json:"closedAt,omitempty"`
	Mentions     []Mention        `json:"mentions"`
	Deadline     *string          `json:"deadline,omitempty"`
	StudentName  string           `json:"studentName,omitempty"`
	ActorName    string           `json:"actorName,omitempty"`
	ClosedByName string           `json:"closedByName,omitempty"`
	Reminders    []TicketReminder `json:"reminders,omitempty"`
}

type TicketChoice struct {
	ID          string  `json:"id"`
	Content     string  `json:"content"`
	StudentID   string  `json:"studentId"`
	StudentName string  `json:"studentName"`
	TeacherID   string  `json:"teacherId"`
	TeacherName string  `json:"teacherName"`
	Deadline    *string `json:"deadline,omitempty"`
}

type TicketDesk struct {
	Items []Ticket       `json:"items"`
	Tasks []TicketChoice `json:"tasks"`
}

type TicketReminder struct {
	ID           string   `json:"id"`
	SenderName   string   `json:"senderName"`
	TeacherNames []string `json:"teacherNames"`
	CreatedAt    string   `json:"createdAt"`
}

type OverviewItem struct {
	Delivery       Delivery `json:"delivery"`
	StudentName    string   `json:"studentName"`
	TeacherName    *string  `json:"teacherName,omitempty"`
	AdvisorName    *string  `json:"advisorName,omitempty"`
	LatestLesson   *string  `json:"latestLesson,omitempty"`
	LatestLessonOn *string  `json:"latestLessonOn,omitempty"`
	LatestFollowUp *string  `json:"latestFollowUp,omitempty"`
	ContactResult  *string  `json:"contactResult,omitempty"`
	Feedback       *string  `json:"feedback,omitempty"`
	Alert          *string  `json:"alert,omitempty"`
}

type Overview struct {
	Policy        Policy         `json:"policy"`
	PolicyVersion int64          `json:"policyVersion"`
	BusinessDate  string         `json:"businessDate"`
	NearDays      int            `json:"nearDays"`
	Items         []OverviewItem `json:"items"`
}

type StudentRef struct {
	StudentID string `json:"studentId"`
	Name      string `json:"name"`
}

type RiskReason struct {
	Kind            string  `json:"kind"`
	DeliveryID      *string `json:"deliveryId,omitempty"`
	DeliveryVersion *int64  `json:"deliveryVersion,omitempty"`
	Deadline        *string `json:"deadline,omitempty"`
	FollowUpID      *string `json:"followUpId,omitempty"`
	RiskLevel       *string `json:"riskLevel,omitempty"`
	Detail          *string `json:"detail,omitempty"`
}

type RiskStudent struct {
	StudentID string       `json:"studentId"`
	Name      string       `json:"name"`
	Reasons   []RiskReason `json:"reasons"`
}

type Supervision struct {
	PolicyVersion    int64         `json:"policyVersion"`
	WeekStart        string        `json:"weekStart"`
	WeekEndExclusive string        `json:"weekEndExclusive"`
	Students         int           `json:"students"`
	Due              int           `json:"due"`
	Followed         int           `json:"followed"`
	CompletionRate   *float64      `json:"completionRate"`
	DueStudents      []StudentRef  `json:"dueStudents"`
	FollowedStudents []StudentRef  `json:"followedStudents"`
	MissingStudents  []StudentRef  `json:"missingStudents"`
	RiskStudents     []RiskStudent `json:"riskStudents"`
	OverdueStudents  []StudentRef  `json:"overdueStudents"`
}
