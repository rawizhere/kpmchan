package board

// Role is a staff level on one board. Each level includes the ones below it.
type Role int16

const (
	Visitor Role = iota
	Janitor
	Moderator
	Owner
	Admin
)

var roleNames = map[Role]string{
	Janitor:   "Уборщик",
	Moderator: "Модератор",
	Owner:     "Владелец доски",
	Admin:     "Админ",
}

func (r Role) String() string { return roleNames[r] }

// BoardRoles are the roles an admin can hand out per board.
var BoardRoles = []Role{Janitor, Moderator, Owner}

type BoardRole struct {
	Board string
	Role  Role
}

type Staff struct {
	ID      int64
	Name    string
	IsAdmin bool
	Roles   map[string]Role
}

// RoleOn works on a nil Staff, which is an ordinary visitor.
func (s *Staff) RoleOn(slug string) Role {
	switch {
	case s == nil:
		return Visitor
	case s.IsAdmin:
		return Admin
	}
	return s.Roles[slug]
}

// BoardsWith lists the boards where the role is at least minimum. For an admin it returns nil, which means all.
func (s *Staff) BoardsWith(minimum Role) []string {
	if s.IsAdmin {
		return nil
	}
	out := []string{}
	for slug, role := range s.Roles {
		if role >= minimum {
			out = append(out, slug)
		}
	}
	return out
}

// CanView hides staff boards from visitors.
func (s *Staff) CanView(b Board) bool { return !b.StaffOnly || s.RoleOn(b.Slug) >= Janitor }

// CanPost also applies to boards where only moderators write.
func (s *Staff) CanPost(b Board) bool {
	return s.CanView(b) && (!b.ReadOnly || s.RoleOn(b.Slug) >= Moderator)
}
