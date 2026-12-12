package margo

import (
	"fmt"
	"strings"
)

// ExpressionResult records the evaluation of one match expression.
type ExpressionResult struct {
	Expression string `json:"expression"`
	Matched    bool   `json:"matched"`
	Reason     string `json:"reason"`
}

// RuleSetResult records one matchExpressions rule set (AND of expressions).
type RuleSetResult struct {
	Matched     bool               `json:"matched"`
	Expressions []ExpressionResult `json:"expressions"`
}

// PlacementResult is the outcome of evaluating a deployment profile against a
// workload target profile.
type PlacementResult struct {
	Eligible     bool            `json:"eligible"`
	KeySupported bool            `json:"keySupported"` // deployment technology key Exists
	Key          string          `json:"key"`
	RuleSets     []RuleSetResult `json:"ruleSets"`
	Summary      string          `json:"summary"`
}

// EvaluatePlacement applies the Margo rules:
//   - the deployment profile key MUST exist as a characteristic (equivalent of Exists)
//   - eligible = OR over rule sets ( AND over expressions in a rule set )
//   - no placementConstraints => no additional criteria
func EvaluatePlacement(chars []Characteristic, key string, pcs []PlacementConstraints) PlacementResult {
	idx := map[string]interface{}{}
	for _, c := range chars {
		idx[c.Key] = normalizeJSON(c.Properties)
	}
	res := PlacementResult{Key: key}
	_, res.KeySupported = idx[key]
	if !res.KeySupported {
		res.Summary = fmt.Sprintf("workload target does not report deployment technology %q", key)
		return res
	}
	if len(pcs) == 0 {
		res.Eligible = true
		res.Summary = "deployment technology supported; no additional placement constraints"
		return res
	}
	for _, pc := range pcs {
		rs := RuleSetResult{Matched: true}
		for _, me := range pc.MatchExpressions {
			ok, reason := evalExpression(idx, me)
			rs.Expressions = append(rs.Expressions, ExpressionResult{Expression: describe(me), Matched: ok, Reason: reason})
			if !ok {
				rs.Matched = false
			}
		}
		res.RuleSets = append(res.RuleSets, rs)
		if rs.Matched {
			res.Eligible = true
		}
	}
	if res.Eligible {
		res.Summary = "placement constraints satisfied"
	} else {
		res.Summary = "no placement constraint rule set is satisfied"
	}
	return res
}

func describe(me MatchExpression) string {
	s := me.Key
	if me.Property != "" {
		s += me.Property
	}
	s += " " + me.Operator
	if len(me.Values) > 0 {
		s += fmt.Sprintf(" %v", me.Values)
	}
	if me.ItemSelector != nil {
		parts := []string{}
		for _, ie := range me.ItemSelector.MatchExpressions {
			parts = append(parts, fmt.Sprintf("%s %s %v", ie.Property, ie.Operator, ie.Values))
		}
		s += " {" + strings.Join(parts, ", ") + "}"
	}
	return s
}

func evalExpression(idx map[string]interface{}, me MatchExpression) (bool, string) {
	props, keyExists := idx[me.Key]
	switch me.Operator {
	case "Exists":
		if !keyExists {
			return false, "characteristic absent"
		}
		if me.Property == "" {
			return true, "characteristic present"
		}
		if _, ok := jsonPointer(props, me.Property); ok {
			return true, "property present"
		}
		return false, "property absent"
	case "DoesNotExist":
		if !keyExists {
			return true, "characteristic absent"
		}
		if me.Property == "" {
			return false, "characteristic present"
		}
		if _, ok := jsonPointer(props, me.Property); ok {
			return false, "property present"
		}
		return true, "property absent"
	}
	if !keyExists {
		return false, "characteristic absent"
	}
	sel, ok := jsonPointer(props, me.Property)
	if !ok {
		return false, fmt.Sprintf("property %s not found", me.Property)
	}
	switch me.Operator {
	case "ContainsAll", "ContainsAny":
		arr, isArr := sel.([]interface{})
		if !isArr || me.ItemSelector == nil {
			return false, "selected value is not an array of objects"
		}
		for i, el := range arr {
			if _, isObj := el.(map[string]interface{}); !isObj {
				continue
			}
			if itemMatches(el, me.ItemSelector.MatchExpressions, me.Operator == "ContainsAll") {
				return true, fmt.Sprintf("element [%d] satisfies item selector", i)
			}
		}
		return false, "no array element satisfies item selector"
	}
	return evalScalar(sel, me.Operator, me.Values)
}

func itemMatches(el interface{}, ies []ItemMatchExpression, all bool) bool {
	for _, ie := range ies {
		var ok bool
		switch ie.Operator {
		case "Exists":
			_, ok = jsonPointer(el, ie.Property)
		case "DoesNotExist":
			_, found := jsonPointer(el, ie.Property)
			ok = !found
		case "ContainsAll", "ContainsAny":
			ok = false // nested item selectors are not defined
		default:
			v, found := jsonPointer(el, ie.Property)
			if found {
				ok, _ = evalScalar(v, ie.Operator, ie.Values)
			}
		}
		if all && !ok {
			return false
		}
		if !all && ok {
			return true
		}
	}
	return all
}

// evalScalar evaluates In/NotIn/Gt/GtEq/Lt/LtEq on a selected value.
func evalScalar(sel interface{}, op string, values []interface{}) (bool, string) {
	switch sel.(type) {
	case map[string]interface{}, nil:
		return false, "selected value has an unsupported JSON type"
	}
	if arr, isArr := sel.([]interface{}); isArr {
		for _, e := range arr {
			switch e.(type) {
			case map[string]interface{}, []interface{}:
				return false, "array of objects requires ContainsAll/ContainsAny"
			}
		}
		switch op {
		case "In":
			for _, e := range arr {
				if containsValue(values, e) {
					return true, fmt.Sprintf("array contains %v", e)
				}
			}
			return false, "array contains none of the values"
		case "NotIn":
			for _, e := range arr {
				if containsValue(values, e) {
					return false, fmt.Sprintf("array contains %v", e)
				}
			}
			return true, "array contains none of the values"
		default:
			return false, "numeric comparison on an array"
		}
	}
	switch op {
	case "In":
		if containsValue(values, sel) {
			return true, fmt.Sprintf("%v is in %v", sel, values)
		}
		return false, fmt.Sprintf("%v is not in %v", sel, values)
	case "NotIn":
		if containsValue(values, sel) {
			return false, fmt.Sprintf("%v is in %v", sel, values)
		}
		return true, fmt.Sprintf("%v is not in %v", sel, values)
	case "Gt", "GtEq", "Lt", "LtEq":
		if len(values) != 1 {
			return false, "exactly one comparison value is required"
		}
		a, ok1 := numberOnly(sel)
		b, ok2 := toFloat(values[0])
		if !ok1 || !ok2 {
			return false, "value is not numeric"
		}
		var r bool
		switch op {
		case "Gt":
			r = a > b
		case "GtEq":
			r = a >= b
		case "Lt":
			r = a < b
		case "LtEq":
			r = a <= b
		}
		return r, fmt.Sprintf("%v %s %v", a, op, b)
	}
	return false, "unsupported operator"
}

func numberOnly(v interface{}) (float64, bool) {
	if _, isStr := v.(string); isStr {
		return 0, false
	}
	return toFloat(v)
}

// containsValue compares exactly (strings case-sensitive, numbers numerically).
func containsValue(values []interface{}, v interface{}) bool {
	for _, x := range values {
		if fx, ok := numberOnly(x); ok {
			if fv, ok2 := numberOnly(v); ok2 && fx == fv {
				return true
			}
			continue
		}
		if x == v {
			return true
		}
	}
	return false
}

// jsonPointer resolves an RFC 6901 JSON Pointer.
func jsonPointer(doc interface{}, ptr string) (interface{}, bool) {
	if ptr == "" {
		return doc, true
	}
	if !strings.HasPrefix(ptr, "/") {
		return nil, false
	}
	cur := doc
	for _, tok := range strings.Split(ptr[1:], "/") {
		tok = strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
		switch c := cur.(type) {
		case map[string]interface{}:
			v, ok := c[tok]
			if !ok {
				return nil, false
			}
			cur = v
		case []interface{}:
			var i int
			if _, err := fmt.Sscanf(tok, "%d", &i); err != nil || i < 0 || i >= len(c) {
				return nil, false
			}
			cur = c[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// normalizeJSON converts YAML-decoded maps (map[string]interface{} with ints)
// into JSON-like values so pointers and comparisons behave uniformly.
func normalizeJSON(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		m := make(map[string]interface{}, len(t))
		for k, x := range t {
			m[k] = normalizeJSON(x)
		}
		return m
	case map[interface{}]interface{}:
		m := make(map[string]interface{}, len(t))
		for k, x := range t {
			m[fmt.Sprint(k)] = normalizeJSON(x)
		}
		return m
	case []interface{}:
		a := make([]interface{}, len(t))
		for i, x := range t {
			a[i] = normalizeJSON(x)
		}
		return a
	case int:
		return float64(t)
	case int64:
		return float64(t)
	}
	return v
}

// JSONPointer is exported for use by clients (gateway autonomous placement).
func JSONPointer(doc interface{}, ptr string) (interface{}, bool) {
	return jsonPointer(normalizeJSON(doc), ptr)
}
