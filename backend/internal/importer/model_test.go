package importer

import (
	"context"
	"encoding/json"
	"flag"
	"slices"
	"testing"
)

type nopSource struct{}

func (nopSource) Fetch(context.Context, func(string, ...any)) (*Bundle, error) { return &Bundle{}, nil }

func factory(name string) SourceFactory {
	return SourceFactory{Name: name, Usage: "test", Flags: func(*flag.FlagSet) func() (Source, error) {
		return func() (Source, error) { return nopSource{}, nil }
	}}
}

// withRegistry runs fn against an empty registry and restores the original afterwards.
func withRegistry(t *testing.T, fn func()) {
	t.Helper()
	registry.Lock()
	saved := registry.m
	registry.m = map[string]SourceFactory{}
	registry.Unlock()
	defer func() {
		registry.Lock()
		registry.m = saved
		registry.Unlock()
	}()
	fn()
}

func TestRegisterLookupNames(t *testing.T) {
	withRegistry(t, func() {
		Register(factory("zeta"))
		Register(factory("alpha"))
		if got := SourceNames(); !slices.Equal(got, []string{"alpha", "zeta"}) {
			t.Errorf("SourceNames = %v", got)
		}
		f, ok := Lookup("alpha")
		if !ok || f.Name != "alpha" {
			t.Fatalf("Lookup alpha: %v %+v", ok, f)
		}
		src, err := f.Flags(flag.NewFlagSet("alpha", flag.ContinueOnError))()
		if err != nil || src == nil {
			t.Errorf("constructor: %v %v", src, err)
		}
		if _, ok := Lookup("missing"); ok {
			t.Error("Lookup of an unknown source succeeded")
		}
	})
}

func TestRegisterRejectsDuplicatesAndInvalid(t *testing.T) {
	expectPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: no panic", name)
			}
		}()
		fn()
	}
	withRegistry(t, func() {
		Register(factory("jira"))
		expectPanic("duplicate", func() { Register(factory("jira")) })
		expectPanic("empty name", func() { Register(factory("")) })
		expectPanic("no flags", func() { Register(SourceFactory{Name: "x"}) })
	})
}

func TestUserActiveDefaultsToTrue(t *testing.T) {
	var us []User
	if err := json.Unmarshal([]byte(`[{"external_id":"a"},{"external_id":"b","active":false}]`), &us); err != nil {
		t.Fatal(err)
	}
	if !us[0].Active || us[1].Active {
		t.Fatalf("active = %v / %v", us[0].Active, us[1].Active)
	}
}
