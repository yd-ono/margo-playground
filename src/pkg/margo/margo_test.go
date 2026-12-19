package margo

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func specDir(t *testing.T) string {
	d := os.Getenv("MARGO_SPEC")
	if d == "" {
		d = "../../../references/specification/src/specification"
	}
	if _, err := os.Stat(d); err != nil {
		t.Skip("specification sources not available")
	}
	return d
}

func TestSpecApplicationDescriptionExamples(t *testing.T) {
	d := specDir(t)
	for _, f := range []string{"ApplicationDescription-001.yaml", "ApplicationDescription-002.yaml"} {
		b, err := os.ReadFile(filepath.Join(d, "applications/resources/examples/valid", f))
		if err != nil {
			t.Fatal(err)
		}
		_, errs, err := ParseApplicationDescription(b)
		if err != nil || len(errs) > 0 {
			t.Errorf("When parsing valid example %s it should succeed: %v %v", f, err, errs)
		}
	}
	b, _ := os.ReadFile(filepath.Join(d, "applications/resources/examples/invalid/ApplicationDescription-001.yaml"))
	_, errs, err := ParseApplicationDescription(b)
	if err == nil && len(errs) == 0 {
		t.Errorf("When parsing the invalid example it should report errors")
	}
}

func TestSpecDesiredStateExamplesRoundTrip(t *testing.T) {
	d := specDir(t)
	for _, f := range []string{"DesiredState-001.yaml", "gateway-directed.yaml", "gateway-autonomous.yaml"} {
		b, err := os.ReadFile(filepath.Join(d, "margo-management-interface/resources/examples/valid", f))
		if err != nil {
			t.Fatal(err)
		}
		var ad ApplicationDeployment
		if err := yaml.Unmarshal(b, &ad); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if ad.ID == "" || !ValidDeploymentWorkloadTargetID(ad.Metadata.WorkloadTargetID) || len(ad.Spec.DeploymentProfile.Components) == 0 {
			t.Errorf("When decoding %s it should yield id, workloadTargetId and components", f)
		}
	}
}

func chars(t *testing.T, s string) []Characteristic {
	var p Profile
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		t.Fatal(err)
	}
	return p.Characteristics
}

func TestPlacement(t *testing.T) {
	prof := chars(t, `{"characteristics":[
	 {"key":"example.com/nameplate","properties":{"vendor":"Vendor Name"}},
	 {"key":"margo.org/resource/cpu","properties":{"cpus":[{"cores":24,"architecture":"amd64"}]}},
	 {"key":"margo.org/resource/memory","properties":{"available":59}},
	 {"key":"margo.org/peripherals","properties":{"peripherals":[{"type":"gpu","manufacturer":"NVIDIA"}]}},
	 {"key":"margo.org/interfaces","properties":{"interfaces":[{"type":"ethernet"},{"type":"wifi"}]}},
	 {"key":"margo.org/deployment/compose","properties":{}}]}`)
	cases := []struct {
		name string
		key  string
		pcs  string
		want bool
	}{
		{"When the deployment key is missing it should not match", "margo.org/deployment/helm", ``, false},
		{"When there are no constraints it should match on the key", "margo.org/deployment/compose", ``, true},
		{"When memory GtEq is satisfied it should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/resource/memory","property":"/available","operator":"GtEq","values":[32]}]}]`, true},
		{"When memory Gt fails it should not match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/resource/memory","property":"/available","operator":"Gt","values":[64]}]}]`, false},
		{"When ContainsAll needs gpu AND NVIDIA it should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/peripherals","property":"/peripherals","operator":"ContainsAll","itemSelector":{"matchExpressions":[{"property":"/type","operator":"In","values":["gpu"]},{"property":"/manufacturer","operator":"In","values":["NVIDIA"]}]}}]}]`, true},
		{"When ContainsAll needs camera it should not match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/peripherals","property":"/peripherals","operator":"ContainsAll","itemSelector":{"matchExpressions":[{"property":"/type","operator":"In","values":["camera"]}]}}]}]`, false},
		{"When ContainsAny has one satisfied expression it should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/interfaces","property":"/interfaces","operator":"ContainsAny","itemSelector":{"matchExpressions":[{"property":"/type","operator":"In","values":["canbus"]},{"property":"/type","operator":"In","values":["wifi"]}]}}]}]`, true},
		{"When In is applied to an array of objects it should be false", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/interfaces","property":"/interfaces","operator":"In","values":["wifi"]}]}]`, false},
		{"When rule sets are OR'd one true set should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"example.com/nameplate","property":"/vendor","operator":"In","values":["Other"]}]},{"matchExpressions":[{"key":"example.com/nameplate","property":"/vendor","operator":"In","values":["Vendor Name"]}]}]`, true},
		{"When strings differ in case it should not match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"example.com/nameplate","property":"/vendor","operator":"In","values":["vendor name"]}]}]`, false},
		{"When DoesNotExist targets an absent key it should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/x","operator":"DoesNotExist"}]}]`, true},
		{"When NotIn excludes the vendor it should not match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"example.com/nameplate","property":"/vendor","operator":"NotIn","values":["Vendor Name"]}]}]`, false},
	}
	for _, c := range cases {
		var pcs []PlacementConstraints
		if c.pcs != "" {
			_ = json.Unmarshal([]byte(c.pcs), &pcs)
		}
		if got := EvaluatePlacement(prof, c.key, pcs).Eligible; got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestCanonicalJSON(t *testing.T) {
	m := StateManifest{ManifestVersion: 18446744073709551615, Deployments: []DeploymentManifestRef{}}
	b, _ := CanonicalJSON(m)
	want := `{"bundle":null,"deployments":[],"manifestVersion":18446744073709551615}`
	if string(b) != want {
		t.Errorf("When canonicalising it should sort keys and keep uint64 precision: %s", b)
	}
}

func TestParameterValidation(t *testing.T) {
	min, max := 30.0, 360.0
	sc := &Schema{Name: "poll", DataType: "integer", MinValue: &min, MaxValue: &max}
	if _, _, err := CoerceAndValidate(sc, 10); err == nil {
		t.Error("When below minValue it should fail")
	}
	if v, ok, err := CoerceAndValidate(sc, "45"); err != nil || !ok || v.(int64) != 45 {
		t.Error("When a numeric string is in range it should coerce to integer")
	}
	p := 1
	d := &Schema{DataType: "double", MaxPrecision: &p}
	if _, _, err := CoerceAndValidate(d, 1.25); err == nil {
		t.Error("When precision exceeds maxPrecision it should fail")
	}
	e := &Schema{DataType: "string", AllowEmpty: true}
	if _, present, err := CoerceAndValidate(e, ""); err != nil || present {
		t.Error("When allowEmpty and empty it should be omitted")
	}
}

func TestUpgradeStoredJSON(t *testing.T) {
	old := `{"targets":{"gw-01|gw-01/sensor-b":{"clientId":"gw-01","deviceId":"gw-01/sensor-b"}},
	 "deployments":{"d1":{"deviceId":"gw-01/*","doc":{"metadata":{"deviceId":"gw-01/*"}},
	   "status":{"deploymentId":"d1","deviceId":"gw-01/sensor-b","adoptedManifestVersion":18446744073709551615},
	   "statusHistory":[{"deviceId":"gw-01/sensor-b"},{"deviceId":"old","workloadTargetId":"new"}]}}}`
	out := UpgradeStoredJSON([]byte(old))
	if bytes.Contains(out, []byte(`"deviceId"`)) {
		t.Fatalf("When upgrading it should leave no deviceId member: %s", out)
	}
	var v struct {
		Targets     map[string]struct{ WorkloadTargetID string }
		Deployments map[string]struct {
			WorkloadTargetID string
			Doc              ApplicationDeployment
			Status           DeploymentStatusManifest
			StatusHistory    []struct{ WorkloadTargetID string }
		}
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	d := v.Deployments["d1"]
	if v.Targets["gw-01|gw-01/sensor-b"].WorkloadTargetID != "gw-01/sensor-b" || d.WorkloadTargetID != "gw-01/*" ||
		d.Doc.Metadata.WorkloadTargetID != "gw-01/*" || d.Status.WorkloadTargetID != "gw-01/sensor-b" || d.StatusHistory[0].WorkloadTargetID != "gw-01/sensor-b" {
		t.Errorf("When upgrading it should rename deviceId at every level: %s", out)
	}
	if d.Status.AdoptedManifestVersion != 18446744073709551615 {
		t.Errorf("When upgrading it should keep uint64 precision: %d", d.Status.AdoptedManifestVersion)
	}
	if d.StatusHistory[1].WorkloadTargetID != "new" {
		t.Errorf("When both names are present it should keep workloadTargetId: %q", d.StatusHistory[1].WorkloadTargetID)
	}
	cur := []byte(`{"targets":{"a|a":{"workloadTargetId":"a"}}, "n": 1.50}`)
	if got := UpgradeStoredJSON(cur); !bytes.Equal(got, cur) {
		t.Errorf("When the state is current it should be returned untouched: %s", got)
	}
	bad := []byte(`{"deviceId": `)
	if got := UpgradeStoredJSON(bad); !bytes.Equal(got, bad) {
		t.Errorf("When the input is not JSON it should be returned untouched")
	}
}

func TestWorkloadTargetIDs(t *testing.T) {
	for id, want := range map[string]bool{"edge-01": true, "gw-01/sensor-b": true, "a/b/c": true, "gw-01/*": false,
		"": false, "/a": false, "a/": false, "a//b": false, "a b": false, "gw-01%2Fsensor-b": false} {
		if got := ValidWorkloadTargetID(id); got != want {
			t.Errorf("ValidWorkloadTargetID(%q) = %v, want %v", id, got, want)
		}
	}
	for id, want := range map[string]bool{"edge-01": true, "gw-01/sensor-b": true, "gw-01/*": true, "*": false, "gw-01/*/x": false} {
		if got := ValidDeploymentWorkloadTargetID(id); got != want {
			t.Errorf("ValidDeploymentWorkloadTargetID(%q) = %v, want %v", id, got, want)
		}
	}
	if got := TargetRouteParam("gw-01/line-2/sensor-b"); got != "gw-01%2Fline-2%2Fsensor-b" {
		t.Errorf("When building the route parameter it should encode every separator as %%2F: %s", got)
	}
	if got := TargetRouteParam("edge-01"); got != "edge-01" {
		t.Errorf("When the id has no separator it should be unchanged: %s", got)
	}
}

func TestValidateStatusWorkloadTargetID(t *testing.T) {
	field := func(errs FieldErrors, f string) bool {
		for _, e := range errs {
			if e.Field == f {
				return true
			}
		}
		return false
	}
	s := DeploymentStatusManifest{DeploymentID: "d1", AdoptedManifestVersion: 1, Status: OverallStatus{State: StateInstalled},
		Components: []ComponentStatus{{Name: "web", State: StateInstalled}}}
	if errs := ValidateStatus(&s); !field(errs, "workloadTargetId") {
		t.Errorf("When workloadTargetId is missing it should be reported: %v", errs)
	}
	s.WorkloadTargetID = "gw-01/*"
	if errs := ValidateStatus(&s); !field(errs, "workloadTargetId") {
		t.Errorf("When workloadTargetId is a wildcard it should be rejected: %v", errs)
	}
	s.WorkloadTargetID = "gw-01/sensor-b"
	if errs := ValidateStatus(&s); len(errs) != 0 {
		t.Errorf("When the report is complete it should validate: %v", errs)
	}
	// the wire carries the Preview Release 4 name only
	var old DeploymentStatusManifest
	_ = json.Unmarshal([]byte(`{"deploymentId":"d1","deviceId":"edge-01","adoptedManifestVersion":1,"status":{"state":"installed"},"components":[]}`), &old)
	if errs := ValidateStatus(&old); !field(errs, "workloadTargetId") {
		t.Errorf("When a report uses the old deviceId name it should fail validation: %v", errs)
	}
	b, _ := json.Marshal(s)
	if !bytes.Contains(b, []byte(`"workloadTargetId":"gw-01/sensor-b"`)) || bytes.Contains(b, []byte("deviceId")) {
		t.Errorf("When encoding a report it should carry workloadTargetId: %s", b)
	}
}

func TestApplicationDeploymentMetadataName(t *testing.T) {
	ad := ApplicationDeployment{ID: "d1", Metadata: DeploymentMetadata{Name: "n", Namespace: "margo", WorkloadTargetID: "gw-01/*"}}
	y, err := yaml.Marshal(ad)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(y, []byte("workloadTargetId: gw-01/*")) || bytes.Contains(y, []byte("deviceId")) {
		t.Errorf("When rendering the document it should use metadata.workloadTargetId: %s", y)
	}
}
