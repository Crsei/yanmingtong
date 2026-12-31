package finance

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type LessonTrack struct {
	Track      string   `json:"track"`
	Categories []string `json:"categories"`
}

type LessonCategories struct {
	Tracks   []LessonTrack      `json:"tracks"`
	Policies []LessonRatePolicy `json:"policies"`
}

// The track belongs to the approved policy, not to a department's display
// name or a teacher's qualifications. Permission alone never creates a rate.
var lessonTracks = []LessonTrack{
	{"design", []string{"portfolio", "design_software", "paper", "patent", "competition", "other"}},
	{"engineering", []string{"gpa", "paper", "patent", "competition", "other"}},
	{"humanities", []string{"gpa", "paper", "patent", "competition", "other"}},
}

// LessonTracks returns the read-only publication choices shared by both desks.
func LessonTracks() []LessonTrack {
	tracks := slices.Clone(lessonTracks)
	for i := range tracks {
		tracks[i].Categories = slices.Clone(tracks[i].Categories)
	}
	return tracks
}

func PermitsLessonCategory(track, category string) bool {
	for _, t := range lessonTracks {
		if t.Track == track {
			return slices.Contains(t.Categories, category)
		}
	}
	return false
}

func lessonCategory(category string) bool {
	for _, t := range lessonTracks {
		if slices.Contains(t.Categories, category) {
			return true
		}
	}
	return false
}

// Both category history and personal-rate proposals reference the very same
// immutable records used by fin_lesson_quote, including expired versions.
const lessonPoliciesSQL = `SELECT coalesce(jsonb_agg(jsonb_build_object(
 'id',p.id,'track',fin_track(p.track),'category',p.category,'version',p.version,'approvalRef',p.approval_ref,
 'validFrom',p.valid_from,'validUntil',p.valid_until,'currency',p.currency,'rate',p.rate::text,
 'minutesPerUnit',p.minutes_per_unit,'digits',p.digits,'rounding',p.rounding,
 'allowPartial',p.allow_partial,'allowCrossMonth',p.allow_cross_month)
 ORDER BY p.category,p.valid_from DESC,p.version),'[]')
 FROM fin_effective_policies p WHERE p.department_id=$1 AND p.kind='lesson'`

func ListLessonCategories(ctx context.Context, s *domain.Store, a core.Actor) (LessonCategories, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (LessonCategories, error) {
		policies, err := domain.ScanJSON[[]LessonRatePolicy](tx.QueryRow(ctx, lessonPoliciesSQL, a.DepartmentID))
		if err != nil {
			return LessonCategories{}, err
		}
		tracks := LessonTracks()
		rows, err := tx.Query(ctx, `SELECT track,category FROM fin_department_categories WHERE department_id=$1
 UNION SELECT fin_track(track),category FROM fin_effective_policies WHERE department_id=$1 AND kind='lesson' ORDER BY 1,2`, a.DepartmentID)
		if err != nil {
			return LessonCategories{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var track, key string
			if err := rows.Scan(&track, &key); err != nil {
				return LessonCategories{}, err
			}
			for i := range tracks {
				if tracks[i].Track == track && !slices.Contains(tracks[i].Categories, key) {
					tracks[i].Categories = append(tracks[i].Categories, key)
				}
			}
		}
		return LessonCategories{Tracks: tracks, Policies: policies}, rows.Err()
	})
}

// A user's label is preserved in entry_category. It must never become an
// arbitrary payroll policy key or confer a new teaching qualification.
func LessonPricingCategory(label string) string {
	switch label {
	case "工资", "报销", "奖金":
		return ""
	case "作品集":
		return "portfolio"
	case "论文":
		return "paper"
	case "专利":
		return "patent"
	case "竞赛":
		return "competition"
	case "绩点辅导":
		return "gpa"
	case "设计软件":
		return "design_software"
	default:
		return "other"
	}
}
