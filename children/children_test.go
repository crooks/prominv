package children

import (
	"errors"
	"reflect"
	"testing"
)

func TestNewChildren(t *testing.T) {
	c := NewChildren()
	if c == nil {
		t.Fatal("NewChildren() returned nil map")
	}
	if len(c) != 0 {
		t.Errorf("NewChildren() len = %d, want 0", len(c))
	}
	// Must be writable (i.e. initialised, not a nil map).
	if err := c.AddChild("web"); err != nil {
		t.Errorf("AddChild on new collection: unexpected error %v", err)
	}
}

func TestAddChild(t *testing.T) {
	t.Run("creates empty group", func(t *testing.T) {
		c := NewChildren()
		if err := c.AddChild("web"); err != nil {
			t.Fatalf("AddChild() error = %v, want nil", err)
		}
		got, ok := c["web"]
		if !ok {
			t.Fatal("group 'web' not present after AddChild")
		}
		if got.Name != "web" {
			t.Errorf("Name = %q, want %q", got.Name, "web")
		}
		if got.Members == nil {
			t.Error("Members map is nil, want initialised map")
		}
		if len(got.Members) != 0 {
			t.Errorf("len(Members) = %d, want 0", len(got.Members))
		}
	})

	t.Run("duplicate returns ErrChildExists", func(t *testing.T) {
		c := NewChildren()
		_ = c.AddChild("web")
		err := c.AddChild("web")
		if !errors.Is(err, ErrChildExists) {
			t.Errorf("AddChild() error = %v, want %v", err, ErrChildExists)
		}
	})

	t.Run("duplicate does not clobber existing members", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "host1")
		if err := c.AddChild("web"); !errors.Is(err, ErrChildExists) {
			t.Fatalf("AddChild() error = %v, want %v", err, ErrChildExists)
		}
		members, err := c.MemberSlice("web")
		if err != nil {
			t.Fatalf("MemberSlice() error = %v", err)
		}
		if want := []string{"host1"}; !reflect.DeepEqual(members, want) {
			t.Errorf("members = %v, want %v", members, want)
		}
	})

	t.Run("group created implicitly by AddMember also exists", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("db", "host1")
		if err := c.AddChild("db"); !errors.Is(err, ErrChildExists) {
			t.Errorf("AddChild() error = %v, want %v", err, ErrChildExists)
		}
	})
}

func TestDelChild(t *testing.T) {
	t.Run("removes existing group", func(t *testing.T) {
		c := NewChildren()
		_ = c.AddChild("web")
		c.DelChild("web")
		if _, ok := c["web"]; ok {
			t.Error("group 'web' still present after DelChild")
		}
		if _, err := c.GetChild("web"); !errors.Is(err, ErrChildNotFound) {
			t.Errorf("GetChild() error = %v, want %v", err, ErrChildNotFound)
		}
	})

	t.Run("missing group is a no-op", func(t *testing.T) {
		c := NewChildren()
		_ = c.AddChild("web")
		c.DelChild("nope") // must not panic
		if len(c) != 1 {
			t.Errorf("len = %d, want 1", len(c))
		}
	})

	t.Run("does not affect other groups", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		c.AddMember("db", "h2")
		c.DelChild("web")
		got, err := c.MemberSlice("db")
		if err != nil {
			t.Fatalf("MemberSlice(db) error = %v", err)
		}
		if want := []string{"h2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("db members = %v, want %v", got, want)
		}
	})

	t.Run("can re-add after delete with fresh members", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		c.DelChild("web")
		if err := c.AddChild("web"); err != nil {
			t.Fatalf("AddChild() after delete error = %v", err)
		}
		got, _ := c.MemberSlice("web")
		if len(got) != 0 {
			t.Errorf("members = %v, want empty", got)
		}
	})
}

func TestGetChild(t *testing.T) {
	c := NewChildren()
	c.AddMember("web", "h1")

	t.Run("found", func(t *testing.T) {
		got, err := c.GetChild("web")
		if err != nil {
			t.Fatalf("GetChild() error = %v, want nil", err)
		}
		if got.Name != "web" {
			t.Errorf("Name = %q, want %q", got.Name, "web")
		}
		if _, ok := got.Members["h1"]; !ok {
			t.Error("expected member h1 in returned child")
		}
	})

	t.Run("not found", func(t *testing.T) {
		got, err := c.GetChild("missing")
		if !errors.Is(err, ErrChildNotFound) {
			t.Errorf("GetChild() error = %v, want %v", err, ErrChildNotFound)
		}
		if got.Name != "" || got.Members != nil {
			t.Errorf("GetChild() = %+v, want zero Child", got)
		}
	})
}

func TestGetAllChildren(t *testing.T) {
	tests := []struct {
		name       string
		groups     []string
		includeAll bool
		want       []string
	}{
		{"empty collection", nil, true, []string{}},
		{"empty collection excluding all", nil, false, []string{}},
		{"sorted output", []string{"web", "db", "app"}, false, []string{"app", "db", "web"}},
		{"includeAll true keeps all", []string{"web", "all", "db"}, true, []string{"all", "db", "web"}},
		{"includeAll false drops all", []string{"web", "all", "db"}, false, []string{"db", "web"}},
		{"only all, excluded", []string{"all"}, false, []string{}},
		{"only all, included", []string{"all"}, true, []string{"all"}},
		{"similar names are not dropped", []string{"all", "all2", "ball"}, false, []string{"all2", "ball"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewChildren()
			for _, g := range tt.groups {
				if err := c.AddChild(g); err != nil {
					t.Fatalf("AddChild(%q) error = %v", g, err)
				}
			}
			got := c.GetAllChildren(tt.includeAll)
			if got == nil {
				t.Fatal("GetAllChildren() returned nil, want non-nil slice")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("GetAllChildren(%v) = %v, want %v", tt.includeAll, got, tt.want)
			}
		})
	}
}

func TestMemberSlice(t *testing.T) {
	t.Run("returns sorted members", func(t *testing.T) {
		c := NewChildren()
		for _, h := range []string{"web3", "web1", "web2"} {
			c.AddMember("web", h)
		}
		got, err := c.MemberSlice("web")
		if err != nil {
			t.Fatalf("MemberSlice() error = %v", err)
		}
		want := []string{"web1", "web2", "web3"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("MemberSlice() = %v, want %v", got, want)
		}
	})

	t.Run("empty group returns empty non-nil slice", func(t *testing.T) {
		c := NewChildren()
		_ = c.AddChild("empty")
		got, err := c.MemberSlice("empty")
		if err != nil {
			t.Fatalf("MemberSlice() error = %v", err)
		}
		if got == nil {
			t.Error("MemberSlice() = nil, want empty non-nil slice")
		}
		if len(got) != 0 {
			t.Errorf("len = %d, want 0", len(got))
		}
	})

	t.Run("missing group returns ErrChildNotFound", func(t *testing.T) {
		c := NewChildren()
		got, err := c.MemberSlice("missing")
		if !errors.Is(err, ErrChildNotFound) {
			t.Errorf("error = %v, want %v", err, ErrChildNotFound)
		}
		if got != nil {
			t.Errorf("MemberSlice() = %v, want nil", got)
		}
	})

	t.Run("returned slice is a copy", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		got, _ := c.MemberSlice("web")
		got[0] = "mutated"
		again, _ := c.MemberSlice("web")
		if want := []string{"h1"}; !reflect.DeepEqual(again, want) {
			t.Errorf("members after mutating returned slice = %v, want %v", again, want)
		}
	})
}

func TestAddMember(t *testing.T) {
	t.Run("creates group if missing", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		got, err := c.GetChild("web")
		if err != nil {
			t.Fatalf("GetChild() error = %v", err)
		}
		if got.Name != "web" {
			t.Errorf("Name = %q, want %q", got.Name, "web")
		}
		if _, ok := got.Members["h1"]; !ok {
			t.Error("member h1 not found")
		}
	})

	t.Run("adds to existing group", func(t *testing.T) {
		c := NewChildren()
		_ = c.AddChild("web")
		c.AddMember("web", "h1")
		c.AddMember("web", "h2")
		got, _ := c.MemberSlice("web")
		if want := []string{"h1", "h2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("members = %v, want %v", got, want)
		}
	})

	t.Run("duplicate host is idempotent", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		c.AddMember("web", "h1")
		got, _ := c.MemberSlice("web")
		if want := []string{"h1"}; !reflect.DeepEqual(got, want) {
			t.Errorf("members = %v, want %v", got, want)
		}
	})

	t.Run("same host in multiple groups", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		c.AddMember("db", "h1")
		for _, g := range []string{"web", "db"} {
			got, err := c.MemberSlice(g)
			if err != nil {
				t.Fatalf("MemberSlice(%q) error = %v", g, err)
			}
			if want := []string{"h1"}; !reflect.DeepEqual(got, want) {
				t.Errorf("%s members = %v, want %v", g, got, want)
			}
		}
	})

	t.Run("groups are independent", func(t *testing.T) {
		c := NewChildren()
		c.AddMember("web", "h1")
		c.AddMember("db", "h2")
		got, _ := c.MemberSlice("web")
		if want := []string{"h1"}; !reflect.DeepEqual(got, want) {
			t.Errorf("web members = %v, want %v", got, want)
		}
	})
}
