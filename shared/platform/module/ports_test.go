package module

import "testing"

func TestPortRegistryFeatureWins(t *testing.T) {
	reg := NewPortRegistry()
	Provide[PortID](reg, "test", "app.solian.local", KindFeature, PortID("local"))
	Provide[PortID](reg, "test", "app.solian.remote", KindIntegration, PortID("remote"))

	value, ok := Get[PortID](reg, "test")
	if !ok || value != "local" {
		t.Fatalf("Get = %v, %v; want local", value, ok)
	}
}

func TestPortRegistryExplicitSelection(t *testing.T) {
	reg := NewPortRegistry()
	Provide[PortID](reg, "test", "app.solian.local", KindFeature, PortID("local"))
	Provide[PortID](reg, "test", "app.solian.remote", KindIntegration, PortID("remote"))
	reg.Select(map[string]string{"test": "app.solian.remote"})

	value, ok := Get[PortID](reg, "test")
	if !ok || value != "remote" {
		t.Fatalf("Get = %v, %v; want remote", value, ok)
	}
}

func TestPortRegistryAmbiguousIntegrationsFail(t *testing.T) {
	reg := NewPortRegistry()
	Provide[PortID](reg, "test", "app.solian.one", KindIntegration, PortID("one"))
	Provide[PortID](reg, "test", "app.solian.two", KindIntegration, PortID("two"))
	if _, err := reg.Resolve("test"); err == nil {
		t.Fatal("expected ambiguous provider error")
	}
}

func TestPortRegistryMissing(t *testing.T) {
	reg := NewPortRegistry()
	if _, ok := Get[PortID](reg, "missing"); ok {
		t.Fatal("missing port resolved")
	}
}

func TestPortRegistryProvidersOrderedAndSelectByName(t *testing.T) {
	reg := NewPortRegistry()
	Provide[PortID](reg, "test", "app.solian.gitlab", KindIntegration, PortID("gitlab"))
	Provide[PortID](reg, "test", "app.solian.github", KindIntegration, PortID("github"))

	providers := reg.Providers("test")
	if len(providers) != 2 || providers[0].Impl != PortID("github") || providers[1].Impl != PortID("gitlab") {
		t.Fatalf("Providers = %v, want both providers ordered by module ID", providers)
	}
	if value, ok := Select[PortID](reg, "test", "app.solian.gitlab"); !ok || value != "gitlab" {
		t.Fatalf("Select = %v, %v; want the gitlab provider", value, ok)
	}
	if _, ok := Select[PortID](reg, "test", "app.solian.missing"); ok {
		t.Fatal("Select accepted an unknown module")
	}
	if reg.Has("missing") {
		t.Fatal("Has reported a port that was never provided")
	}
}

func TestPortRegistryNilReceiverGuards(t *testing.T) {
	var reg *PortRegistry
	reg.Provide("test", Provider{})
	reg.Select(map[string]string{"test": "app.solian.local"})
	if reg.Has("test") {
		t.Fatal("nil registry reported a provider")
	}
	if providers := reg.Providers("test"); providers != nil {
		t.Fatal("nil registry returned providers")
	}
	if _, err := reg.Resolve("test"); err == nil {
		t.Fatal("nil registry resolved a port")
	}
	if _, ok := Select[PortID](reg, "test", "app.solian.local"); ok {
		t.Fatal("Select accepted a nil registry")
	}
}
