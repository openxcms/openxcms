package testenv

import (
	"errors"
	"reflect"
	"testing"
)

func TestMain(m *testing.M) { Main(m) }

type leaf struct {
	Name string
	kept *int
}

type tree struct {
	Ptr, Same *leaf
	List      []leaf
	None      []leaf
	ByName    map[string]*leaf
	Nested    map[string][]string
	Pair      [2][]int
	Self      *tree
	Any       any
}

func TestCopyIsIndependent(t *testing.T) {
	n := 7
	l := &leaf{"ñandú", &n}
	from := &tree{Ptr: l, Same: l, List: []leaf{{Name: "a"}}, ByName: map[string]*leaf{"x": l, "nil": nil}, Nested: map[string][]string{"k": {"v"}}, Pair: [2][]int{{1}, nil}, Any: 3}
	from.Self = from
	got := Copy(from)
	if got == from || !reflect.DeepEqual(got, from) {
		t.Fatalf("the copy differs: %+v", got)
	}
	if got.Ptr != got.Same || got.ByName["x"] != got.Ptr || got.Self != got || got.None != nil {
		t.Error("pointers to one value no longer are, or nil became empty")
	}
	if got.Ptr.kept != &n {
		t.Error("an unexported field was not carried over")
	}
	got.Ptr.Name, got.List[0].Name, got.Nested["k"][0], got.Pair[0][0] = "changed", "changed", "changed", 9
	delete(got.ByName, "nil")
	if from.Ptr.Name != "ñandú" || from.List[0].Name != "a" || from.Nested["k"][0] != "v" || from.Pair[0][0] != 1 || len(from.ByName) != 2 {
		t.Errorf("changing the copy changed the original: %+v", from)
	}
}

func TestLoadedReadsOnce(t *testing.T) {
	reads := 0
	load := Loaded(func() ([]string, error) { reads++; return []string{"a"}, nil })
	load(t)[0] = "changed"
	if got := load(t); got[0] != "a" || reads != 1 {
		t.Errorf("got %v after %d reads", got, reads)
	}
	failing := Loaded(func() (int, error) { return 0, errors.New("no file") })
	r := &recorder{TB: t}
	func() {
		defer func() { _ = recover() }()
		failing(r)
	}()
	if !r.failed {
		t.Error("a file that cannot be read did not fail the test")
	}
}

type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Helper()      {}
func (r *recorder) Fatal(...any) { r.failed = true; panic("stop") }
