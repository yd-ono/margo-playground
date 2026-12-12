package margo

import (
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
	for _, f := range []string{"DesiredState-001.yaml", "DesiredState-002.yaml", "gateway-directed.yaml", "gateway-autonomous.yaml"} {
		b, err := os.ReadFile(filepath.Join(d, "margo-management-interface/resources/examples/valid", f))
		if err != nil {
			t.Fatal(err)
		}
		var ad ApplicationDeployment
		if err := yaml.Unmarshal(b, &ad); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if ad.ID == "" || !ValidDeploymentDeviceID(ad.Metadata.DeviceID) || len(ad.Spec.DeploymentProfile.Components) == 0 {
			t.Errorf("When decoding %s it should yield id, deviceId and components", f)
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
	 {"key":"margo.org/nameplate","properties":{"vendor":"Vendor Name"}},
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
		{"When rule sets are OR'd one true set should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/nameplate","property":"/vendor","operator":"In","values":["Other"]}]},{"matchExpressions":[{"key":"margo.org/nameplate","property":"/vendor","operator":"In","values":["Vendor Name"]}]}]`, true},
		{"When strings differ in case it should not match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/nameplate","property":"/vendor","operator":"In","values":["vendor name"]}]}]`, false},
		{"When DoesNotExist targets an absent key it should match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/x","operator":"DoesNotExist"}]}]`, true},
		{"When NotIn excludes the vendor it should not match", "margo.org/deployment/compose", `[{"matchExpressions":[{"key":"margo.org/nameplate","property":"/vendor","operator":"NotIn","values":["Vendor Name"]}]}]`, false},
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
