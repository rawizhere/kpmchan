package board

import (
	"errors"
	"testing"
	"time"
)

func TestWhoMayWrite(t *testing.T) {
	const (
		readOnly = Invalid("Only moderators can post on this board.")
		closed   = Invalid("Posting is temporarily closed.")
		archived = Invalid("This thread is archived. You cannot reply.")
		locked   = Invalid("This thread is locked.")
	)
	people := map[Role]*Staff{Visitor: nil, Admin: {IsAdmin: true}}
	for _, role := range BoardRoles {
		people[role] = &Staff{Roles: map[string]Role{"kpop": role}}
	}
	now := time.Now()
	for role, person := range people {
		for bits := range 8 {
			b := Board{Slug: "kpop", StaffOnly: bits&1 != 0, ReadOnly: bits&2 != 0}
			open := bits&4 != 0
			var want error
			switch {
			case b.StaffOnly && role == Visitor:
				want = ErrNotFound
			case b.ReadOnly && (role == Visitor || role == Janitor):
				want = readOnly
			case !open && role == Visitor:
				want = closed
			}
			if got := person.MayPost(b, open); !errors.Is(got, want) {
				t.Errorf("role %d, board %+v, posting open %v: got %v, want %v", role, b, open, got, want)
			}
		}
		for bits := range 4 {
			thread := Thread{Board: "kpop", Locked: bits&1 != 0}
			var want error
			if thread.Locked && (role == Visitor || role == Janitor) {
				want = locked
			}
			if bits&2 != 0 {
				thread.ArchivedAt, want = &now, archived
			}
			if got := person.MayReply(thread); !errors.Is(got, want) {
				t.Errorf("role %d, locked %v, archived %v: got %v, want %v", role, thread.Locked, thread.ArchivedAt != nil, got, want)
			}
		}
	}
	if err := people[Owner].MayPost(Board{Slug: "other", ReadOnly: true}, true); !errors.Is(err, readOnly) {
		t.Errorf("a role works on another board: %v", err)
	}
	if err := people[Owner].MayReply(Thread{Board: "other", Locked: true}); !errors.Is(err, locked) {
		t.Errorf("a role works on another board: %v", err)
	}
}
