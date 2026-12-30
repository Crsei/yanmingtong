package academic

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

var ticketOperators = []string{"academic", "advisor", "director"}

// Only the director's projection includes staff names, task descriptions and
// assignment state. Teachers see only their own continuously assigned mentions.
const ticketJSON = `jsonb_strip_nulls(jsonb_build_object(
 'id',t.id,'studentId',t.student_id,'content',t.content,'source',t.source,'actorId',t.actor_id,
 'createdAt',t.created_at,'closedAt',t.closed_at,'deadline',t.deadline,
 'studentName',CASE WHEN $2='director' THEN s.customer_name END,
 'actorName',CASE WHEN $2='director' THEN (SELECT display_name FROM users WHERE id=t.actor_id) END,
 'closedByName',CASE WHEN $2='director' THEN (SELECT display_name FROM users WHERE id=t.closed_by) END,
 'mentions',coalesce((SELECT jsonb_agg(jsonb_build_object(
   'deliveryId',m.delivery_id,'teacherBindingId',m.teacher_binding_id,
   'teacherName',u.display_name,'content',d.content,'kind',d.kind,
   'active',CASE WHEN $2='director' THEN a.delivery_id IS NOT NULL END) ORDER BY m.delivery_id)
 FROM edu_ticket_mentions m
 LEFT JOIN edu_assigned_ticket_mentions a ON a.ticket_id=m.ticket_id AND a.delivery_id=m.delivery_id
 LEFT JOIN role_bindings b ON $2='director' AND b.id=m.teacher_binding_id AND b.department_id=$1
 LEFT JOIN users u ON u.id=b.user_id
 LEFT JOIN edu_services d ON $2='director' AND d.id=m.delivery_id
 WHERE m.ticket_id=t.id AND ($2<>'teacher' OR a.teacher_binding_id=$3)),'[]'::jsonb)))`

const ticketHistory = `CASE WHEN $2='director' THEN jsonb_build_object('reminders',coalesce((
 SELECT jsonb_agg(jsonb_build_object('id',r.id,'senderName',u.display_name,'createdAt',r.created_at,
   'teacherNames',(SELECT jsonb_agg(tu.display_name ORDER BY tb.id) FROM role_bindings tb
       JOIN users tu ON tu.id=tb.user_id WHERE tb.id=ANY(r.teacher_binding_ids))) ORDER BY r.created_at,r.id)
 FROM edu_ticket_reminders r JOIN role_bindings b ON b.id=r.sender_binding_id JOIN users u ON u.id=b.user_id
 WHERE r.ticket_id=t.id),'[]'::jsonb)) ELSE '{}'::jsonb END`

func DepartmentTickets(ctx context.Context, s *domain.Store, a core.Actor) (TicketDesk, error) {
	return domain.Run(ctx, s, a, []string{"director"}, func(tx pgx.Tx) (TicketDesk, error) {
		return domain.ScanJSON[TicketDesk](tx.QueryRow(ctx, `SELECT jsonb_build_object(
 'items',coalesce((SELECT jsonb_agg(`+ticketJSON+` ORDER BY t.created_at DESC,t.id DESC)
 FROM edu_tickets t JOIN edu_visible_students s ON s.id=t.student_id WHERE s.department_id=$1),'[]'::jsonb),
 'tasks',coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
   'id',d.id,'content',d.content,'studentId',s.id,'studentName',s.customer_name,
   'teacherId',u.id,'teacherName',u.display_name,'deadline',d.deadline))
   ORDER BY s.customer_name,s.id,d.deadline,d.id)
 FROM edu_delivery_scope d JOIN edu_visible_students s ON s.id=d.student_id AND s.department_id=d.department_id
 JOIN users u ON u.id=d.teacher_id WHERE d.department_id=$1),'[]'::jsonb))`, a.DepartmentID, a.Role, a.BindingID))
	})
}

func readTicket(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (Ticket, error) {
	return domain.ScanJSON[Ticket](tx.QueryRow(ctx, `SELECT `+ticketJSON+` || `+ticketHistory+`
 FROM edu_tickets t JOIN edu_visible_students s ON s.id=t.student_id
 WHERE t.id=$4 AND s.department_id=$1 AND ($2 IN ('academic','director')
 OR ($2='advisor' AND edu_can_advise($3,s.id,true))
 OR ($2='teacher' AND EXISTS(SELECT FROM edu_assigned_ticket_mentions m WHERE m.ticket_id=t.id AND m.teacher_binding_id=$3)))`,
		a.DepartmentID, a.Role, a.BindingID, id))
}
func GetTicket(ctx context.Context, s *domain.Store, a core.Actor, id string) (Ticket, error) {
	return domain.Run(ctx, s, a, []string{"academic", "advisor", "teacher", "director"}, func(tx pgx.Tx) (Ticket, error) { return readTicket(ctx, tx, a, id) })
}
func CreateTicket(ctx context.Context, s *domain.Store, a core.Actor, in TicketInput) (Ticket, error) {
	return domain.Run(ctx, s, a, ticketOperators, func(tx pgx.Tx) (Ticket, error) {
		if !validID(in.StudentID) || strings.TrimSpace(in.Content) == "" || strings.TrimSpace(in.Source) == "" || len(in.DeliveryIDs) == 0 || len(in.DeliveryIDs) > 32 {
			return Ticket{}, domain.Invalid("ticket")
		}
		if in.Deadline != nil && (!validDate(*in.Deadline) || strings.HasPrefix(*in.Deadline, "0000-")) {
			return Ticket{}, domain.Invalid("deadline")
		}
		if a.Role == "advisor" {
			if e := lockOwnedPlans(ctx, tx, a, in.StudentID); e != nil {
				return Ticket{}, e
			}
		}
		for i, id := range in.DeliveryIDs {
			in.DeliveryIDs[i] = strings.ToLower(id)
		}
		sort.Strings(in.DeliveryIDs)
		var ticket string
		grants := make(map[string]struct{}, len(in.DeliveryIDs))
		for i, id := range in.DeliveryIDs {
			if i > 0 && in.DeliveryIDs[i-1] == id {
				return Ticket{}, domain.Invalid("deliveryIds")
			}
			d, e := lockDelivery(ctx, tx, a.DepartmentID, id)
			if e != nil {
				return Ticket{}, e
			}
			if d.StudentID != in.StudentID || d.TeacherBindingID == nil {
				return Ticket{}, domain.NotFound()
			}
			if e = eligibleTeacher(ctx, tx, d.LeadID, d.Kind, d.TeacherBindingID); e != nil {
				return Ticket{}, e
			}
			// All affected plans stay locked until commit. A major-only advisor can't write a follow-up on another advisor's student.
			if i == 0 {
				e = tx.QueryRow(ctx, `INSERT INTO edu_tickets(student_id,actor_id,actor_binding_id,content,source,deadline,created_at)
 SELECT id,$2,$3,$4,$5,$6,statement_timestamp() FROM edu_visible_students
 WHERE id=$1 AND department_id=$7 AND ($8 IN ('academic','director') OR edu_can_advise($3,$1,true)) RETURNING id::text`,
					in.StudentID, a.UserID, a.BindingID, in.Content, in.Source, in.Deadline, a.DepartmentID, a.Role).Scan(&ticket)
				if e != nil {
					return Ticket{}, scopedErr(e)
				}
			}
			_, e = tx.Exec(ctx, `INSERT INTO edu_ticket_mentions(ticket_id,delivery_id,teacher_binding_id,delivery_version) VALUES($1,$2,$3,$4)`, ticket, id, *d.TeacherBindingID, d.Version)
			if e != nil {
				return Ticket{}, e
			}
			grants[*d.TeacherBindingID] = struct{}{}
		}
		for grant := range grants {
			if e := notify(ctx, s, tx, grant, "edu.ticket.mention", ticket, 1); e != nil {
				return Ticket{}, e
			}
		}
		if e := domain.Audit(ctx, tx, a, "edu.ticket.create", "edu_ticket", ticket, "学生问题协同", 1); e != nil {
			return Ticket{}, e
		}
		return readTicket(ctx, tx, a, ticket)
	})
}
func lockOwnedPlans(ctx context.Context, tx pgx.Tx, a core.Actor, student string) error {
	tag, e := tx.Exec(ctx, `SELECT lead_id FROM edu_visible_plans WHERE student_id=$1 AND department_id=$2 AND advisor_binding_id=$3 ORDER BY lead_id FOR SHARE`, student, a.DepartmentID, a.BindingID)
	if e != nil {
		return e
	}
	if tag.RowsAffected() == 0 {
		return domain.NotFound()
	}
	return nil
}

// Closing and reminding serialize on the same department-scoped row.
func lockTicket(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (bool, error) {
	var student string
	var closed bool
	err := tx.QueryRow(ctx, `SELECT s.id::text,t.closed_at IS NOT NULL
 FROM edu_tickets t JOIN edu_visible_students s ON s.id=t.student_id
 WHERE t.id=$1 AND s.department_id=$2 AND ($3 IN ('academic','director') OR edu_can_advise($4,s.id,true))
 FOR UPDATE OF t FOR SHARE OF s`, id, a.DepartmentID, a.Role, a.BindingID).Scan(&student, &closed)
	if err == nil && a.Role == "advisor" {
		err = lockOwnedPlans(ctx, tx, a, student)
	}
	return closed, err
}

func CloseTicket(ctx context.Context, s *domain.Store, a core.Actor, id string) (Ticket, error) {
	return domain.Run(ctx, s, a, ticketOperators, func(tx pgx.Tx) (Ticket, error) {
		closed, err := lockTicket(ctx, tx, a, id)
		if err != nil {
			return Ticket{}, err
		}
		if !closed {
			if _, err = tx.Exec(ctx, `UPDATE edu_tickets SET closed_at=statement_timestamp(),closed_by=$2 WHERE id=$1`, id, a.UserID); err != nil {
				return Ticket{}, err
			}
			if err = domain.Audit(ctx, tx, a, "edu.ticket.close", "edu_ticket", id, "问题已处理", 2); err != nil {
				return Ticket{}, err
			}
		}
		return readTicket(ctx, tx, a, id)
	})
}

func SendTicketReminder(ctx context.Context, s *domain.Store, a core.Actor, id, key string) (Ticket, error) {
	return domain.Run(ctx, s, a, []string{"director"}, func(tx pgx.Tx) (Ticket, error) {
		if strings.TrimSpace(key) == "" || len(key) > 128 {
			return Ticket{}, domain.Invalid("Idempotency-Key")
		}
		closed, err := lockTicket(ctx, tx, a, id)
		if err != nil {
			return Ticket{}, err
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT ticket_id=$3 FROM edu_ticket_reminders WHERE sender_binding_id=$1 AND request_key=$2`, a.BindingID, key, id).Scan(&same)
		if same {
			return readTicket(ctx, tx, a, id)
		}
		conflict := func() error { return domain.Conflict("idempotency_conflict", "该幂等键已用于另一工单") }
		if err == nil {
			return Ticket{}, conflict()
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Ticket{}, err
		}
		if closed {
			return Ticket{}, domain.Conflict("ticket_closed", "工单已关闭，不能再催办")
		}
		// Lock the underlying grants and services first. A separate statement
		// then resolves current scope after any concurrent reassignment commits.
		_, err = tx.Exec(ctx, `SELECT d.id FROM edu_ticket_mentions m
 JOIN edu_services d ON d.id=m.delivery_id JOIN edu_visible_plans p USING(lead_id)
 JOIN role_bindings b ON b.id=m.teacher_binding_id JOIN users u ON u.id=b.user_id
 JOIN edu_teacher_eligibility e ON e.binding_id=b.id AND e.kind=d.kind
 WHERE m.ticket_id=$1 ORDER BY d.id FOR SHARE OF p,d,b,u,e`, id)
		if err != nil {
			return Ticket{}, err
		}
		var reminderID string
		var expected, delivered int
		err = tx.QueryRow(ctx, `WITH recipients AS MATERIALIZED (
 SELECT DISTINCT teacher_binding_id,teacher_id FROM edu_current_ticket_mentions WHERE ticket_id=$1
), receipt AS (
 INSERT INTO edu_ticket_reminders(ticket_id,sender_binding_id,request_key,teacher_binding_ids)
 SELECT $1,$2,$3,array_agg(teacher_binding_id ORDER BY teacher_binding_id) FROM recipients HAVING count(*)>0
 ON CONFLICT(sender_binding_id,request_key) DO NOTHING RETURNING id
), sent AS (
 INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id)
 SELECT teacher_id,teacher_binding_id,'edu.ticket.reminder:'||receipt.id::text,'edu.ticket.reminder',$1
 FROM recipients CROSS JOIN receipt RETURNING id
)
 SELECT coalesce((SELECT id::text FROM receipt),''),(SELECT count(*) FROM recipients),(SELECT count(*) FROM sent)`,
			id, a.BindingID, key).Scan(&reminderID, &expected, &delivered)
		if err != nil {
			return Ticket{}, err
		}
		if expected > 0 && reminderID == "" {
			return Ticket{}, conflict()
		}
		if expected == 0 || expected != delivered {
			return Ticket{}, domain.Conflict("assignment_changed", "没有可催办的关联老师或指派已变更，请重新核对")
		}
		if err = domain.Audit(ctx, tx, a, "edu.ticket.remind", "edu_ticket_reminder", reminderID, "负责人催办问题", 1); err != nil {
			return Ticket{}, err
		}
		return readTicket(ctx, tx, a, id)
	})
}
