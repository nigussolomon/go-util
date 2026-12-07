package gopipe

import (
	"context"
	"strings"
	"testing"
)

func TestTriggerManual(t *testing.T) {
	var trig Trigger = ManualTrigger{}
	if trig.Kind() != "manual" {
		t.Fatalf("ManualTrigger.Kind() = %q", trig.Kind())
	}
}

func TestDefaultPermissions(t *testing.T) {
	p := effectivePermissions(PipePermissions{})
	if p.List != PermPipesRead || p.Upload != PermPipesCreate || p.Enable != PermPipesEnable ||
		p.Disable != PermPipesDisable || p.Run != PermPipesRun || p.GetRun != PermPipesRead ||
		p.ReadAudit != PermAuditRead {
		t.Fatalf("unexpected default permissions: %+v", p)
	}
}

func TestGetRunReturnsExportedRun(t *testing.T) {
	csv := writeCSV(t, "id,name\n1,Ann\n")
	doc := strings.Replace(tEngineCSV, "__PATH__", csv, 1)
	def, _ := ParseDefinition([]byte(doc))

	eng, err := New(Options{DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	info, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), info.ID)
	res, err := eng.Run(context.Background(), info.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Compile-time and runtime check that GetRun exposes the exported Run type.
	var got Run
	got, err = eng.GetRun(context.Background(), res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != res.ID || got.PipeID != info.ID || got.Counts.Written != 1 {
		t.Fatalf("unexpected Run: %+v", got)
	}
}

func TestIdentityMapWrittenOnUpsert(t *testing.T) {
	csv := writeCSV(t, "id,name\n1,Ann\n2,Bob\n")
	doc := strings.Replace(tEngineCSV, "__PATH__", csv, 1)
	def, _ := ParseDefinition([]byte(doc))

	dataDB := newDB(t, "data")
	eng, err := New(Options{DataDB: dataDB, ControlDB: newDB(t, "control"), AuditSink: &captureSink{}, Secrets: fakeSecrets{}})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	info, _ := eng.Register(context.Background(), def)
	_ = eng.Enable(context.Background(), info.ID)
	if _, err := eng.Run(context.Background(), info.ID); err != nil {
		t.Fatal(err)
	}

	var n int64
	if err := dataDB.Table("pipe_identity_map").Count(&n).Error; err != nil {
		t.Fatalf("pipe_identity_map not created: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2 identity links, got %d", n)
	}
	var links []identityMapRow
	if err := dataDB.Table("pipe_identity_map").Find(&links).Error; err != nil {
		t.Fatal(err)
	}
	for _, l := range links {
		if l.ExternalID != l.LocalID || l.PipeID != info.ID || l.Table != "accounts" {
			t.Fatalf("unexpected identity link: %+v", l)
		}
	}
}

func TestMTLSProvidesOptionalTLSConfig(t *testing.T) {
	secrets := fakeSecrets{}
	prov, err := NewAuthProvider(context.Background(), &AuthConfig{
		Type: "mtls", CertRef: "secret:CERT", KeyRef: "secret:KEY",
	}, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := prov.(TLSConfigProvider); !ok {
		t.Fatalf("mtls provider must implement TLSConfigProvider")
	}

	bearer, err := NewAuthProvider(context.Background(), &AuthConfig{Type: "bearer", Ref: "secret:T"}, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bearer.(TLSConfigProvider); ok {
		t.Fatalf("bearer provider must NOT implement TLSConfigProvider")
	}
}
