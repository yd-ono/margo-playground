package margo

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Digest returns the canonical Margo digest "sha256:<64 lowercase hex>".
func Digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

var reDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// ValidDigest reports whether d is a supported, well-formed digest.
func ValidDigest(d string) bool { return reDigest.MatchString(d) }

// CanonicalJSON serializes v per RFC 8785 (JSON Canonicalization Scheme):
// sorted object members, no insignificant whitespace, ES6 number formatting.
func CanonicalJSON(v interface{}) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic interface{}
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := writeJCS(&buf, generic); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJCS(buf *bytes.Buffer, v interface{}) error {
	switch t := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if t {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case json.Number:
		f, err := t.Float64()
		if err != nil {
			return err
		}
		buf.WriteString(es6Number(f, string(t)))
	case string:
		writeJCSString(buf, t)
	case []interface{}:
		buf.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeJCS(buf, e); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]interface{}:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		// RFC 8785: sort by UTF-16 code units
		sort.Slice(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJCSString(buf, k)
			buf.WriteByte(':')
			if err := writeJCS(buf, t[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("unsupported type %T", v)
	}
	return nil
}

func utf16Less(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

func es6Number(f float64, lit string) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		// integers: keep full precision for uint64 values beyond 2^53
		if !strings.ContainsAny(lit, ".eE") {
			return strings.TrimPrefix(lit, "+")
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func writeJCSString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
}

// BundleFile is one ApplicationDeployment YAML in a deployment bundle.
type BundleFile struct {
	Name    string
	Content []byte
}

// BuildBundle creates a deterministic gzip-compressed tar archive whose root
// contains the given ApplicationDeployment YAML files (sorted by name, fixed
// timestamps) so that identical content always yields an identical digest.
func BuildBundle(files []BundleFile) ([]byte, error) {
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	var out bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	gz.Header.ModTime = time_zero
	gz.Header.OS = 255
	tw := tar.NewWriter(gz)
	for _, f := range files {
		hdr := &tar.Header{Name: f.Name, Mode: 0o644, Size: int64(len(f.Content)), ModTime: time_zero, Format: tar.FormatPAX, Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.Content); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ---------------------------------------------------------------------------
// RFC 9457 problem details with Margo problem types
// ---------------------------------------------------------------------------

const ProblemBase = "https://docs.margo.org/specification/problem-types#"

type Problem struct {
	Type              string       `json:"type"`
	Title             string       `json:"title"`
	Status            int          `json:"status"`
	Detail            string       `json:"detail,omitempty"`
	Instance          string       `json:"instance,omitempty"`
	Retryable         *bool        `json:"retryable,omitempty"`
	RetryAfterSeconds int          `json:"retryAfterSeconds,omitempty"`
	BackoffStrategy   string       `json:"backoffStrategy,omitempty"`
	Errors            []FieldError `json:"errors,omitempty"`
}

func (p *Problem) Error() string { return fmt.Sprintf("%d %s: %s", p.Status, p.Title, p.Detail) }

func NewProblem(kind string, status int, title, detail, instance string) *Problem {
	t := "about:blank"
	if kind != "" {
		t = ProblemBase + kind
	}
	no := false
	p := &Problem{Type: t, Title: title, Status: status, Detail: detail, Instance: instance}
	switch status {
	case 429, 503, 500:
		yes := true
		p.Retryable = &yes
		p.BackoffStrategy = "exponential"
	default:
		p.Retryable = &no
		p.BackoffStrategy = "none"
	}
	return p
}

// ParseProfile parses and validates a profile request body, returning
// (profile, problemKind, fieldErrors).  problemKind is "" on success,
// "invalid-request" (400) or "semantic-error" (422).
func ParseProfile(body []byte) (*Profile, string, FieldErrors) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, "invalid-request", FieldErrors{{Field: "", Message: "malformed JSON: " + err.Error()}}
	}
	var errs FieldErrors
	p := &Profile{Extensions: map[string]interface{}{}, Characteristics: []Characteristic{}}
	chRaw, ok := raw["characteristics"]
	if !ok {
		return nil, "invalid-request", FieldErrors{{Field: "characteristics", Message: "required"}}
	}
	for k, v := range raw {
		if k == "characteristics" {
			continue
		}
		if IsExtensionKey(k) {
			var obj map[string]interface{}
			if json.Unmarshal(v, &obj) != nil {
				errs.add(k, "specification extension value MUST be an object")
			}
			p.Extensions[k] = obj // unknown extensions are ignored, never fail the import
			continue
		}
		errs.add(k, "unknown attribute")
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(chRaw, &items); err != nil {
		return nil, "invalid-request", FieldErrors{{Field: "characteristics", Message: "MUST be an array of characteristic objects"}}
	}
	seen := map[string]bool{}
	for i, it := range items {
		f := fmt.Sprintf("characteristics[%d]", i)
		var key string
		if kr, ok := it["key"]; !ok || json.Unmarshal(kr, &key) != nil || key == "" {
			errs.add(f+".key", "required string")
			continue
		}
		pr, ok := it["properties"]
		if !ok {
			errs.add(f+".properties", "required")
			continue
		}
		for k := range it {
			if k != "key" && k != "properties" {
				errs.add(f+"."+k, "unknown attribute")
			}
		}
		if seen[key] {
			errs.add(f+".key", "each key MUST occur at most once (%s)", key)
		}
		seen[key] = true
		var props interface{}
		_ = json.Unmarshal(pr, &props)
		errs = append(errs, validateCommonCharacteristic(f, key, props)...)
		p.Characteristics = append(p.Characteristics, Characteristic{Key: key, Properties: props})
	}
	if len(errs) > 0 {
		return p, "semantic-error", errs
	}
	return p, "", nil
}

// validateCommonCharacteristic checks the characteristics the Helm and Compose
// deployment technology specifications define with the same schema (CPUs,
// memory, storage, peripherals, interfaces). Any other key is an opaque
// property bag.
func validateCommonCharacteristic(f, key string, props interface{}) FieldErrors {
	var errs FieldErrors
	m, _ := props.(map[string]interface{})
	need := func(field string) {
		if m == nil {
			errs.add(f+".properties", "MUST be an object")
			return
		}
		if _, ok := m[field]; !ok {
			errs.add(f+".properties."+field, "%s", "required")
		}
	}
	enumArray := func(field string, allowed map[string]bool) {
		need(field)
		arr, _ := m[field].([]interface{})
		for i, e := range arr {
			o, _ := e.(map[string]interface{})
			t, _ := o["type"].(string)
			if !allowed[t] {
				errs.add(fmt.Sprintf("%s.properties.%s[%d].type", f, field, i), "invalid type %q", t)
			}
		}
	}
	switch key {
	case "margo.org/resource/cpu":
		need("cpus")
		arr, _ := m["cpus"].([]interface{})
		for i, e := range arr {
			o, _ := e.(map[string]interface{})
			if _, ok := o["cores"].(float64); !ok {
				errs.add(fmt.Sprintf("%s.properties.cpus[%d].cores", f, i), "required number")
			}
			if a, ok := o["architecture"]; ok && a != "amd64" && a != "arm64" && a != "arm" {
				errs.add(fmt.Sprintf("%s.properties.cpus[%d].architecture", f, i), "MUST be amd64, arm64 or arm")
			}
		}
	case "margo.org/resource/memory", "margo.org/resource/storage":
		need("available")
	case "margo.org/peripherals":
		enumArray("peripherals", map[string]bool{"gpu": true, "display": true, "camera": true, "microphone": true, "speaker": true})
	case "margo.org/interfaces":
		enumArray("interfaces", map[string]bool{"ethernet": true, "wifi": true, "cellular": true, "bluetooth": true, "usb": true, "canbus": true, "rs232": true})
	}
	return errs
}

// ValidateStatus validates a deployment status report body against the API schema.
func ValidateStatus(s *DeploymentStatusManifest) FieldErrors {
	var errs FieldErrors
	if s.DeploymentID == "" {
		errs.add("deploymentId", "required")
	}
	if s.AdoptedManifestVersion < 1 {
		errs.add("adoptedManifestVersion", "required, MUST be >= 1")
	}
	if !ValidStates[s.Status.State] {
		errs.add("status.state", "MUST be one of pending, installing, installed, removing, removed, failed")
	}
	if s.WorkloadTargetID == "" {
		errs.add("workloadTargetId", "required")
	} else if !ValidWorkloadTargetID(s.WorkloadTargetID) {
		errs.add("workloadTargetId", "MUST be {workloadTargetId}[/{workloadTargetId}...] with unreserved characters only")
	}
	for i, c := range s.Components {
		if c.Name == "" {
			errs.add(fmt.Sprintf("components[%d].name", i), "required")
		}
		if !ValidStates[c.State] {
			errs.add(fmt.Sprintf("components[%d].state", i), "invalid state")
		}
	}
	return errs
}

// UpgradeStoredJSON rewrites a state file this Playground persisted before it
// followed Preview Release 4, where the Workload Target was named "deviceId".
// It renames that member to "workloadTargetId" at every level so the stored
// records load into the current types. It only touches the Playground's own
// files on disk; nothing on the wire accepts the old name.
func UpgradeStoredJSON(b []byte) []byte {
	if !bytes.Contains(b, []byte(`"deviceId"`)) {
		return b
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return b
	}
	var walk func(x interface{})
	walk = func(x interface{}) {
		switch t := x.(type) {
		case map[string]interface{}:
			if old, ok := t["deviceId"]; ok {
				if _, has := t["workloadTargetId"]; !has {
					t["workloadTargetId"] = old
				}
				delete(t, "deviceId")
			}
			for _, e := range t {
				walk(e)
			}
		case []interface{}:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	out, err := json.Marshal(v)
	if err != nil {
		return b
	}
	return out
}
