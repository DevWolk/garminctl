// Package di builds the graph of services of one process. It is the only
// package that imports the container library: the providers of the features and
// app register and resolve through it, and nothing else sees it.
//
// A graph never closes anything. The process runtime and the shells own
// shutdown.
package di

import (
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"

	"github.com/samber/do/v2"
)

// Module registers what one feature, or app itself, adds to a graph.
type Module func(*Registry)

// Registry collects the registrations of the modules.
type Registry struct {
	injector *do.RootScope
	names    map[string]bool
	groups   map[string][]string
	builds   []func() error
	errs     []error
}

// Resolver hands a build function its dependencies. It stops working when that
// function returns, so a service cannot keep it and look things up later.
type Resolver struct {
	injector do.Injector
	done     atomic.Bool
}

// Container is a graph of registered services.
type Container struct {
	injector *do.RootScope
	groups   map[string][]string
}

// New registers the modules in order and builds every service at once. It
// reports all missing, repeated, nil and circular dependencies together, so a
// broken graph stops a server before its first request.
func New(modules ...Module) (*Container, error) {
	r := collect(modules)
	if len(r.errs) == 0 {
		for _, build := range r.builds {
			r.errs = append(r.errs, build())
		}
	}

	return r.container()
}

// Lazy registers the modules in order and builds a service, with what it needs,
// when Get first asks for it. A command that uses one service opens no file
// that only the others read.
func Lazy(modules ...Module) (*Container, error) { return collect(modules).container() }

func collect(modules []Module) *Registry {
	r := &Registry{injector: do.New(), names: map[string]bool{}, groups: map[string][]string{}}
	for _, module := range modules {
		module(r)
	}

	return r
}

func (r *Registry) container() (*Container, error) {
	if err := errors.Join(r.errs...); err != nil {
		return nil, fmt.Errorf("build the service graph: %w", err)
	}

	return &Container{injector: r.injector, groups: r.groups}, nil
}

// Value registers something that already exists, such as a process owner.
func Value[T any](r *Registry, value T) {
	Provide(r, func(*Resolver) (T, error) { return value, nil })
}

// Provide registers the one instance of T.
func Provide[T any](r *Registry, build func(*Resolver) (T, error)) {
	name := do.NameOf[T]()
	if r.names[name] {
		r.errs = append(r.errs, fmt.Errorf("%s is registered twice", name))

		return
	}

	register(r, name, build)
}

// Contribute adds one member to the group of T, such as the routes of a feature.
func Contribute[T any](r *Registry, build func(*Resolver) (T, error)) {
	group := do.NameOf[T]()
	name := fmt.Sprintf("%s#%d", group, len(r.groups[group]))
	r.groups[group] = append(r.groups[group], name)

	register(r, name, build)
}

// Need returns a dependency inside a build function. A missing one ends the
// build, and the error names it.
func Need[T any](r *Resolver) T {
	if r.done.Load() {
		panic(fmt.Errorf("%s was looked up after its service was built", do.NameOf[T]()))
	}

	return do.MustInvokeNamed[T](r.injector, do.NameOf[T]())
}

// Get returns the one instance of T.
func Get[T any](c *Container) (T, error) {
	return do.InvokeNamed[T](c.injector, do.NameOf[T]())
}

// All returns the group of T in the order of registration.
func All[T any](c *Container) ([]T, error) {
	names := c.groups[do.NameOf[T]()]
	members := make([]T, 0, len(names))

	for _, name := range names {
		member, err := do.InvokeNamed[T](c.injector, name)
		if err != nil {
			return nil, err
		}

		members = append(members, member)
	}

	return members, nil
}

func register[T any](r *Registry, name string, build func(*Resolver) (T, error)) {
	r.names[name] = true

	// The type is the key, so two unrelated strings or plain functions would be
	// one service.
	if !named(reflect.TypeFor[T]()) {
		r.errs = append(r.errs, fmt.Errorf("%s has no type name of its own", name))

		return
	}

	do.ProvideNamed(r.injector, name, func(i do.Injector) (T, error) {
		resolver := &Resolver{injector: i}
		defer resolver.done.Store(true)

		value, err := build(resolver)
		if err == nil && isNil(value) {
			err = fmt.Errorf("%s is nil", name)
		}

		return value, err
	})

	r.builds = append(r.builds, func() error {
		if _, err := do.InvokeNamed[T](r.injector, name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		return nil
	})
}

func named(t reflect.Type) bool {
	if t.Name() == "" && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t.PkgPath() != ""
}

func isNil(value any) bool {
	v := reflect.ValueOf(value)

	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
