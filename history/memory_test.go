package history

import (
	"testing"

	"less-router/core"
)

func mustLoc(t *testing.T, raw string) core.Location {
	t.Helper()
	loc, err := core.ParseLocation(raw)
	if err != nil {
		t.Fatalf("ParseLocation(%q): %v", raw, err)
	}
	return loc
}

func pathStrings(entries []core.Location) []string {
	out := make([]string, len(entries))
	for i, l := range entries {
		out[i] = l.String()
	}
	return out
}

func TestMemoryPushReplaceGo(t *testing.T) {
	root := mustLoc(t, "/")
	m := NewMemory(root)
	if got := m.Current().String(); got != "/" {
		t.Fatalf("initial current = %q, want /", got)
	}
	if err := m.Push(mustLoc(t, "/a")); err != nil {
		t.Fatal(err)
	}
	if err := m.Push(mustLoc(t, "/b?x=1")); err != nil {
		t.Fatal(err)
	}
	if got := pathStrings(m.Entries()); len(got) != 3 || got[1] != "/a" || got[2] != "/b?x=1" {
		t.Fatalf("entries after pushes = %v", got)
	}
	if err := m.Replace(mustLoc(t, "/b?x=2")); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().String(); got != "/b?x=2" {
		t.Fatalf("current after replace = %q", got)
	}
	if got := len(m.Entries()); got != 3 {
		t.Fatalf("len after replace = %d, want 3", got)
	}
	if err := m.Back(); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().String(); got != "/a" {
		t.Fatalf("current after back = %q", got)
	}
	if err := m.Forward(); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().String(); got != "/b?x=2" {
		t.Fatalf("current after forward = %q", got)
	}
}

func TestMemoryPushTruncatesForward(t *testing.T) {
	m := NewMemory(mustLoc(t, "/"))
	m.Push(mustLoc(t, "/a"))
	m.Push(mustLoc(t, "/b"))
	m.Back()
	m.Back()
	m.Push(mustLoc(t, "/c"))
	got := pathStrings(m.Entries())
	if len(got) != 2 || got[0] != "/" || got[1] != "/c" {
		t.Fatalf("entries after forward push = %v", got)
	}
}

func TestMemoryGoClamps(t *testing.T) {
	m := NewMemory(mustLoc(t, "/"))
	m.Push(mustLoc(t, "/a"))
	if err := m.Go(-10); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().String(); got != "/" || m.Index() != 0 {
		t.Fatalf("clamped current = %q index %d", got, m.Index())
	}
	if err := m.Go(10); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().String(); got != "/a" || m.Index() != 1 {
		t.Fatalf("clamped current = %q index %d", got, m.Index())
	}
}

func TestMemoryChangeNotification(t *testing.T) {
	m := NewMemory(mustLoc(t, "/"))
	if _, ok := m.TakeChange(); ok {
		t.Fatal("unexpected change on fresh history")
	}
	m.Push(mustLoc(t, "/a"))
	c, ok := m.TakeChange()
	if !ok || c.Kind != ChangePush || c.Location.String() != "/a" {
		t.Fatalf("push change = %+v, ok %v", c, ok)
	}
	if _, ok := m.TakeChange(); ok {
		t.Fatal("change was not consumed")
	}
	m.Back()
	c, ok = m.TakeChange()
	if !ok || c.Kind != ChangeBack || c.Delta != -1 {
		t.Fatalf("back change = %+v, ok %v", c, ok)
	}
	m.Replace(mustLoc(t, "/z"))
	c, ok = m.TakeChange()
	if !ok || c.Kind != ChangeReplace {
		t.Fatalf("replace change = %+v, ok %v", c, ok)
	}
}

func TestMemoryLimit(t *testing.T) {
	m := NewMemory(mustLoc(t, "/"), 3)
	m.Push(mustLoc(t, "/a"))
	m.Push(mustLoc(t, "/b"))
	m.Push(mustLoc(t, "/c"))
	got := pathStrings(m.Entries())
	if len(got) != 3 || got[0] != "/a" || got[2] != "/c" {
		t.Fatalf("capped entries = %v", got)
	}
}

func TestNewMemoryFrom(t *testing.T) {
	m, err := NewMemoryFrom("/", "/a", "/b?x=1")
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Current().String(); got != "/b?x=1" {
		t.Fatalf("current = %q", got)
	}
	if _, err := NewMemoryFrom("/bad%zz"); err == nil {
		t.Fatal("expected parse error")
	}
}
