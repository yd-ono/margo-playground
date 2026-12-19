package margo

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	reAppID              = regexp.MustCompile(`^[a-z0-9-]{1,200}$`)
	reOCIRepo            = regexp.MustCompile(`^oci://.+`)
	reRevision           = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:_([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
	reTimeout            = regexp.MustCompile(`^\d+m\d+s$`)
	reEmail              = regexp.MustCompile(`.*@[a-z0-9.-]*`)
	reExtension          = regexp.MustCompile(`^x-[a-z][a-z0-9-]*-extensions$`)
	reWorkloadTargetID   = regexp.MustCompile(`^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$`)
	reWorkloadTargetIDWC = regexp.MustCompile(`^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*(/\*)?$`)
)

// FieldError is a field-level validation error (RFC 9457 "errors" extension member).
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type FieldErrors []FieldError

func (f *FieldErrors) add(field, format string, a ...interface{}) {
	*f = append(*f, FieldError{Field: field, Message: fmt.Sprintf(format, a...)})
}

func (f FieldErrors) Error() string {
	parts := make([]string, 0, len(f))
	for _, e := range f {
		parts = append(parts, e.Field+": "+e.Message)
	}
	return strings.Join(parts, "; ")
}

func IsExtensionKey(k string) bool         { return reExtension.MatchString(k) }
func ValidWorkloadTargetID(id string) bool { return reWorkloadTargetID.MatchString(id) }
func ValidDeploymentWorkloadTargetID(id string) bool {
	return reWorkloadTargetIDWC.MatchString(id)
}

// TargetRouteParam returns a workloadTargetId as the {workloadTargetId} route
// parameter: each "/" separator of a child id is percent-encoded as %2F so the
// value forms a single path segment (profiles §Route Parameters). The ids
// themselves contain only unreserved characters and need no encoding.
func TargetRouteParam(id string) string { return strings.ReplaceAll(id, "/", "%2F") }

var validOperators = map[string]bool{"In": true, "NotIn": true, "Exists": true, "DoesNotExist": true,
	"Gt": true, "Lt": true, "GtEq": true, "LtEq": true, "ContainsAll": true, "ContainsAny": true}

var validDataTypes = map[string]bool{"string": true, "integer": true, "double": true, "boolean": true,
	"array[string]": true, "array[integer]": true, "array[double]": true, "array[boolean]": true}

// ParseApplicationDescription parses and validates an Application Description
// YAML document. Unknown x-*-extensions targeting the WFM are ignored (kept
// aside, never propagated); device-targeted extensions on deployment profiles and
// components are retained for propagation.
func ParseApplicationDescription(raw []byte) (*ApplicationDescription, FieldErrors, error) {
	var ad ApplicationDescription
	if err := yaml.Unmarshal(raw, &ad); err != nil {
		return nil, nil, fmt.Errorf("malformed YAML: %w", err)
	}
	var errs FieldErrors
	ad.WFMExtensions = map[string]interface{}{}
	for k, v := range ad.Extra {
		if IsExtensionKey(k) {
			if _, ok := v.(map[string]interface{}); !ok {
				errs.add(k, "specification extension value MUST be an object")
			}
			ad.WFMExtensions[k] = v // ignored by this WFM (unknown extension) — never propagated
		} else {
			errs.add(k, "unknown attribute")
		}
	}
	ad.Extra = nil

	if ad.APIVersion != "v1" {
		errs.add("apiVersion", `MUST be "v1" (got %q)`, ad.APIVersion)
	}
	if !reAppID.MatchString(ad.ID) {
		errs.add("id", "MUST be lower case letters, numbers and dashes, max 200 characters")
	}
	if ad.Metadata.Name == "" {
		errs.add("metadata.name", "required")
	}
	if ad.Metadata.Version == "" {
		errs.add("metadata.version", "required")
	}
	if len(ad.Metadata.Catalog.Organization) == 0 {
		errs.add("metadata.catalog.organization", "required (at least one organization)")
	}
	for i, o := range ad.Metadata.Catalog.Organization {
		if o.Name == "" {
			errs.add(fmt.Sprintf("metadata.catalog.organization[%d].name", i), "required")
		}
	}
	for i, a := range ad.Metadata.Catalog.Author {
		if a.Email != "" && !reEmail.MatchString(a.Email) {
			errs.add(fmt.Sprintf("metadata.catalog.author[%d].email", i), "invalid email")
		}
	}
	if len(ad.DeploymentProfiles) == 0 {
		errs.add("deploymentProfiles", "at least one deployment profile is required")
	}
	componentNames := map[string]bool{}
	for i, dp := range ad.DeploymentProfiles {
		p := fmt.Sprintf("deploymentProfiles[%d]", i)
		if dp.Key == "" {
			errs.add(p+".key", "required")
		}
		if len(dp.Components) == 0 {
			errs.add(p+".components", "at least one component is required")
		}
		filterExtensions(&dp.Extensions, p, &errs)
		for j := range dp.Components {
			c := &dp.Components[j]
			cp := fmt.Sprintf("%s.components[%d]", p, j)
			filterExtensions(&c.Extensions, cp, &errs)
			if c.Name == "" {
				errs.add(cp+".name", "required")
			}
			componentNames[c.Name] = true
			validateComponentProperties(dp.Key, c.Properties, cp+".properties", &errs)
		}
		ad.DeploymentProfiles[i] = dp
		validatePlacement(dp.PlacementConstraints, p+".placementConstraints", &errs)
	}
	for name, prm := range ad.Parameters {
		p := "parameters." + name
		if len(prm.Targets) == 0 {
			errs.add(p+".targets", "at least one target is required")
		}
		for ti, t := range prm.Targets {
			if t.Pointer == "" {
				errs.add(fmt.Sprintf("%s.targets[%d].pointer", p, ti), "required")
			}
			if len(t.Components) == 0 {
				errs.add(fmt.Sprintf("%s.targets[%d].components", p, ti), "required")
			}
			for _, cn := range t.Components {
				if !componentNames[cn] {
					errs.add(fmt.Sprintf("%s.targets[%d].components", p, ti), "unknown component %q", cn)
				}
			}
		}
	}
	if ad.Configuration != nil {
		schemas := map[string]Schema{}
		for i, s := range ad.Configuration.Schema {
			if s.Name == "" {
				errs.add(fmt.Sprintf("configuration.schema[%d].name", i), "required")
			}
			if !validDataTypes[s.DataType] {
				errs.add(fmt.Sprintf("configuration.schema[%d].dataType", i), "invalid data type %q", s.DataType)
			}
			if s.RegexMatch != "" {
				if _, err := regexp.Compile(s.RegexMatch); err != nil {
					errs.add(fmt.Sprintf("configuration.schema[%d].regexMatch", i), "invalid regular expression")
				}
			}
			schemas[s.Name] = s
		}
		for si, sec := range ad.Configuration.Sections {
			if sec.Name == "" {
				errs.add(fmt.Sprintf("configuration.sections[%d].name", si), "required")
			}
			for ti, st := range sec.Settings {
				p := fmt.Sprintf("configuration.sections[%d].settings[%d]", si, ti)
				if _, ok := ad.Parameters[st.Parameter]; !ok {
					errs.add(p+".parameter", "unknown parameter %q", st.Parameter)
				}
				if st.Name == "" {
					errs.add(p+".name", "required")
				}
				if _, ok := schemas[st.Schema]; !ok {
					errs.add(p+".schema", "unknown schema %q", st.Schema)
				}
			}
		}
	}
	return &ad, errs, nil
}

func filterExtensions(m *map[string]interface{}, path string, errs *FieldErrors) {
	if *m == nil {
		return
	}
	for k, v := range *m {
		if !IsExtensionKey(k) {
			errs.add(path+"."+k, "unknown attribute")
			delete(*m, k)
			continue
		}
		if _, ok := v.(map[string]interface{}); !ok {
			errs.add(path+"."+k, "specification extension value MUST be an object")
		}
	}
	if len(*m) == 0 {
		*m = nil
	}
}

func validateComponentProperties(key string, p ComponentProperties, path string, errs *FieldErrors) {
	if key != DeploymentKeyHelm && key != DeploymentKeyCompose {
		return // custom deployment technology: properties are vendor-defined
	}
	if !reOCIRepo.MatchString(p.Repository) {
		errs.add(path+".repository", "MUST be an oci:// reference")
	}
	if !reRevision.MatchString(p.Revision) {
		errs.add(path+".revision", "MUST be a SemVer 2.0 string without leading v (build metadata uses _)")
	}
	if p.Timeout != "" && !reTimeout.MatchString(p.Timeout) {
		errs.add(path+".timeout", "MUST use the ##m##s format")
	}
}

func validatePlacement(pcs []PlacementConstraints, path string, errs *FieldErrors) {
	for i, pc := range pcs {
		if len(pc.MatchExpressions) == 0 {
			errs.add(fmt.Sprintf("%s[%d].matchExpressions", path, i), "at least one expression is required")
		}
		for j, me := range pc.MatchExpressions {
			validateMatchExpression(me, fmt.Sprintf("%s[%d].matchExpressions[%d]", path, i, j), errs)
		}
	}
}

func validateMatchExpression(me MatchExpression, p string, errs *FieldErrors) {
	if me.Key == "" {
		errs.add(p+".key", "required")
	}
	if !validOperators[me.Operator] {
		errs.add(p+".operator", "invalid operator %q", me.Operator)
		return
	}
	switch me.Operator {
	case "In", "NotIn":
		if me.Property == "" {
			errs.add(p+".property", "MUST be present for %s", me.Operator)
		}
		validateInValues(me.Values, p, errs)
	case "Gt", "GtEq", "Lt", "LtEq":
		if me.Property == "" {
			errs.add(p+".property", "MUST be present for %s", me.Operator)
		}
		if len(me.Values) != 1 {
			errs.add(p+".values", "MUST contain a single number")
		} else if _, ok := toFloat(me.Values[0]); !ok {
			errs.add(p+".values", "MUST be parsable as a number")
		}
	case "Exists", "DoesNotExist":
		if len(me.Values) > 0 {
			errs.add(p+".values", "MUST be omitted for %s", me.Operator)
		}
	case "ContainsAll", "ContainsAny":
		if me.Property == "" {
			errs.add(p+".property", "MUST be present for %s", me.Operator)
		}
		if len(me.Values) > 0 {
			errs.add(p+".values", "MUST be omitted for %s", me.Operator)
		}
		if me.ItemSelector == nil || len(me.ItemSelector.MatchExpressions) == 0 {
			errs.add(p+".itemSelector", "MUST be present with one or more expressions for %s", me.Operator)
		} else {
			for k, ie := range me.ItemSelector.MatchExpressions {
				ip := fmt.Sprintf("%s.itemSelector.matchExpressions[%d]", p, k)
				if ie.Property == "" {
					errs.add(ip+".property", "required")
				}
				if !validOperators[ie.Operator] {
					errs.add(ip+".operator", "invalid operator %q", ie.Operator)
				}
			}
		}
	}
}

func validateInValues(vals []interface{}, p string, errs *FieldErrors) {
	if len(vals) == 0 {
		errs.add(p+".values", "MUST contain one or more values")
		return
	}
	kind := ""
	for _, v := range vals {
		k := jsonKind(v)
		if k == "boolean" && len(vals) > 1 {
			errs.add(p+".values", "only one boolean value is allowed")
			return
		}
		if k != "string" && k != "number" && k != "boolean" {
			errs.add(p+".values", "values MUST be strings, numbers, or one boolean")
			return
		}
		if kind != "" && kind != k {
			errs.add(p+".values", "values MUST all be the same data type")
			return
		}
		kind = k
	}
}

func jsonKind(v interface{}) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	case int, int64, float64, float32, uint64, int32:
		return "number"
	case []interface{}:
		return "array"
	case map[string]interface{}:
		return "object"
	case nil:
		return "null"
	}
	return "unknown"
}

func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// Parameter value validation (configuration.schema)
// ---------------------------------------------------------------------------

// SchemaFor returns the setting and schema governing a parameter, if any.
func (ad *ApplicationDescription) SchemaFor(param string) (*Setting, *Schema) {
	if ad.Configuration == nil {
		return nil, nil
	}
	for _, sec := range ad.Configuration.Sections {
		for _, st := range sec.Settings {
			if st.Parameter == param {
				for _, sc := range ad.Configuration.Schema {
					if sc.Name == st.Schema {
						s, c := st, sc
						return &s, &c
					}
				}
				s := st
				return &s, nil
			}
		}
	}
	return nil, nil
}

// CoerceAndValidate converts a user provided value (typically a JSON value from
// the UI) to the schema's data type and validates it against every rule.
// It returns (value, present, error). present==false means "leave unspecified".
func CoerceAndValidate(sc *Schema, v interface{}) (interface{}, bool, error) {
	empty := v == nil
	if s, ok := v.(string); ok && s == "" {
		empty = true
	}
	if arr, ok := v.([]interface{}); ok && len(arr) == 0 {
		empty = true
	}
	if sc == nil {
		if empty {
			return nil, false, nil
		}
		return v, true, nil
	}
	if empty {
		if sc.AllowEmpty {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("a value is required")
	}
	if strings.HasPrefix(sc.DataType, "array[") || (sc.Multiselect && len(sc.Options) > 0) {
		elemType := strings.TrimSuffix(strings.TrimPrefix(sc.DataType, "array["), "]")
		arr, ok := v.([]interface{})
		if !ok {
			arr = []interface{}{v}
		}
		out := make([]interface{}, 0, len(arr))
		for _, e := range arr {
			cv, err := coerceScalar(elemType, e)
			if err != nil {
				return nil, false, err
			}
			if err := checkRules(sc, cv); err != nil {
				return nil, false, err
			}
			out = append(out, cv)
		}
		if len(sc.Options) > 0 && !sc.Multiselect && len(out) > 1 {
			return nil, false, fmt.Errorf("only one option may be selected")
		}
		return out, true, nil
	}
	cv, err := coerceScalar(sc.DataType, v)
	if err != nil {
		return nil, false, err
	}
	if err := checkRules(sc, cv); err != nil {
		return nil, false, err
	}
	return cv, true, nil
}

func coerceScalar(dt string, v interface{}) (interface{}, error) {
	switch dt {
	case "string":
		switch t := v.(type) {
		case string:
			return t, nil
		default:
			return fmt.Sprint(t), nil
		}
	case "integer":
		f, ok := toFloat(v)
		if !ok || f != math.Trunc(f) {
			return nil, fmt.Errorf("must be an integer")
		}
		return int64(f), nil
	case "double":
		f, ok := toFloat(v)
		if !ok {
			return nil, fmt.Errorf("must be a number")
		}
		return f, nil
	case "boolean":
		switch t := v.(type) {
		case bool:
			return t, nil
		case string:
			b, err := strconv.ParseBool(t)
			if err != nil {
				return nil, fmt.Errorf("must be true or false")
			}
			return b, nil
		}
		return nil, fmt.Errorf("must be true or false")
	}
	return v, nil
}

func checkRules(sc *Schema, v interface{}) error {
	if len(sc.Options) > 0 {
		found := false
		for _, o := range sc.Options {
			if fmt.Sprint(o) == fmt.Sprint(v) {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("must be one of the allowed options")
		}
	}
	switch t := v.(type) {
	case string:
		n := len([]rune(t))
		if sc.MinLength != nil && n < *sc.MinLength {
			return fmt.Errorf("must be at least %d characters", *sc.MinLength)
		}
		if sc.MaxLength != nil && n > *sc.MaxLength {
			return fmt.Errorf("must be at most %d characters", *sc.MaxLength)
		}
		if sc.RegexMatch != "" {
			re, err := regexp.Compile(sc.RegexMatch)
			if err == nil && !re.MatchString(t) {
				return fmt.Errorf("does not match the required pattern")
			}
		}
	case int64:
		if sc.MinValue != nil && float64(t) < *sc.MinValue {
			return fmt.Errorf("must be >= %v", *sc.MinValue)
		}
		if sc.MaxValue != nil && float64(t) > *sc.MaxValue {
			return fmt.Errorf("must be <= %v", *sc.MaxValue)
		}
	case float64:
		if sc.MinValue != nil && t < *sc.MinValue {
			return fmt.Errorf("must be >= %v", *sc.MinValue)
		}
		if sc.MaxValue != nil && t > *sc.MaxValue {
			return fmt.Errorf("must be <= %v", *sc.MaxValue)
		}
		prec := precision(t)
		if sc.MinPrecision != nil && prec < *sc.MinPrecision {
			return fmt.Errorf("must have at least %d decimal places", *sc.MinPrecision)
		}
		if sc.MaxPrecision != nil && prec > *sc.MaxPrecision {
			return fmt.Errorf("must have at most %d decimal places", *sc.MaxPrecision)
		}
	}
	return nil
}

func precision(f float64) int {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return len(s) - i - 1
	}
	return 0
}

// SortedKeys returns the keys of a map sorted.
func SortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
