package di_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/di"
)

type (
	manager struct{ closed bool }
	named   interface{ Name() string }
	feature struct {
		name    string
		manager *manager
	}
	port  func() int
	first struct{}
	last  struct{}
)

func (f *feature) Name() string { return f.name }

// Shutdown matches the library's own shutdown interface on purpose.
func (m *manager) Shutdown(context.Context) error {
	m.closed = true

	return nil
}

func contribute(name string) di.Module {
	return func(r *di.Registry) {
		di.Contribute(r, func(r *di.Resolver) (named, error) {
			return &feature{name: name, manager: di.Need[*manager](r)}, nil
		})
	}
}

func TestGroupKeepsItsOrderAndSharesTheOwner(t *testing.T) {
	t.Parallel()

	owner := new(manager)

	// The owner comes last: the order of registration does not matter for it.
	c, err := di.New(contribute("z"), contribute("a"), contribute("m"), func(r *di.Registry) { di.Value(r, owner) })
	if err != nil {
		t.Fatal(err)
	}

	members, err := di.All[named](c)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(members))

	for _, member := range members {
		names = append(names, member.Name())

		if value, ok := member.(*feature); !ok || value.manager != owner {
			t.Errorf("%s got another owner", member.Name())
		}
	}

	if !slices.Equal(names, []string{"z", "a", "m"}) {
		t.Errorf("order=%v", names)
	}

	if got, err := di.Get[*manager](c); err != nil || got != owner || owner.closed {
		t.Errorf("owner=%+v error=%v", got, err)
	}
}

func TestNewReportsBrokenGraphs(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")

	for _, tt := range []struct {
		name    string
		modules []di.Module
		want    []string
	}{
		{name: "every missing dependency", want: []string{"manager", "di_test.port"}, modules: []di.Module{
			contribute("x"),
			func(r *di.Registry) {
				di.Provide(r, func(r *di.Resolver) (*first, error) { _ = di.Need[port](r); return new(first), nil })
			},
		}},
		{name: "repeated", want: []string{"registered twice"}, modules: []di.Module{
			func(r *di.Registry) { di.Value(r, new(manager)); di.Value(r, new(manager)) },
		}},
		{name: "nil port", want: []string{"port is nil"}, modules: []di.Module{
			func(r *di.Registry) { di.Value[port](r, nil) },
		}},
		{name: "types without a name", want: []string{"string has no type name", "func() int has no type name"}, modules: []di.Module{
			func(r *di.Registry) { di.Value(r, "folder"); di.Value(r, func() int { return 1 }) },
		}},
		{name: "cycle", want: []string{"circular"}, modules: []di.Module{func(r *di.Registry) {
			di.Provide(r, func(r *di.Resolver) (*first, error) { _ = di.Need[*last](r); return new(first), nil })
			di.Provide(r, func(r *di.Resolver) (*last, error) { _ = di.Need[*first](r); return new(last), nil })
		}}},
		{name: "every fault at once", want: []string{"registered twice", "port is nil", "string has no type name", "boom"}, modules: []di.Module{func(r *di.Registry) {
			di.Value(r, new(manager))
			di.Value(r, new(manager))
			di.Value[port](r, nil)
			di.Value(r, "folder")
			di.Provide(r, func(*di.Resolver) (*first, error) { return nil, boom })
		}}},
		{name: "constructor error", want: []string{"boom"}, modules: []di.Module{func(r *di.Registry) {
			di.Provide(r, func(*di.Resolver) (*first, error) { return nil, boom })
		}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := di.New(tt.modules...)
			if err == nil {
				t.Fatal("no error")
			}

			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}

func TestLazyBuildsOnlyWhatIsAskedFor(t *testing.T) {
	t.Parallel()

	built := map[string]int{}

	c, err := di.Lazy(func(r *di.Registry) {
		di.Provide(r, func(r *di.Resolver) (*first, error) {
			_ = di.Need[*manager](r)
			built["first"]++

			return new(first), nil
		})
		di.Provide(r, func(*di.Resolver) (*manager, error) { built["manager"]++; return new(manager), nil })
		di.Provide(r, func(*di.Resolver) (*last, error) { built["last"]++; return new(last), nil })
	})
	if err != nil || len(built) != 0 {
		t.Fatalf("built=%v error=%v", built, err)
	}

	for range 2 {
		if _, err := di.Get[*first](c); err != nil {
			t.Fatal(err)
		}
	}

	if built["first"] != 1 || built["manager"] != 1 || built["last"] != 0 {
		t.Fatalf("built=%v", built)
	}

	if _, err := di.Get[port](c); err == nil || !strings.Contains(err.Error(), "di_test.port") {
		t.Fatalf("missing service=%v", err)
	}
}

func TestResolverStopsWhenItsServiceIsBuilt(t *testing.T) {
	t.Parallel()

	c, err := di.Lazy(func(r *di.Registry) {
		di.Value(r, new(manager))
		di.Provide(r, func(r *di.Resolver) (port, error) {
			return func() int { _ = di.Need[*manager](r); return 1 }, nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	keeps, err := di.Get[port](c)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if recover() == nil {
			t.Error("a kept Resolver still resolves")
		}
	}()

	keeps()
}
